package db

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// CurrentSchemaVersion é incrementado sempre que ProvisionSchema ganhar novas
// tabelas, views, índices ou blocos de auto-upgrade. O worker só re-provisiona
// quando a versão gravada em _etl.schema_versions for menor que este valor
// (NeedsProvisioning + worker.go:129).
//
// ESQUECER DE INCREMENTAR É SILENCIOSO: o bloco de auto-upgrade novo simplesmente
// nunca executa, e o schema fica com a estrutura antiga sem nenhum erro. Foi o que
// aconteceu com os blocos v6 e v7, ambos entregues com a constante ainda em 5.
//
// Histórico:
//	v5 — remove a matvw_gerencial_resultado unificada
//	v6 — movimentos_financeiros: carga completa, renomeia colunas, recria as matvw
//	v7 — extrato/contas_correntes: coluna fluxo_caixa, recria as matvw
//	v8 — matvw no grão de movimento: remove o DISTINCT ON que descartava baixas parciais
//	v9 — mv_id + índice único nas matvw, para permitir REFRESH ... CONCURRENTLY
//	v10 — ramo ext deixa de filtrar por conta corrente; recria as matvw
//	v11 — tabela contratos (ListarContratos). Não precisa de bloco de auto-upgrade
//	      próprio: o CREATE TABLE IF NOT EXISTS do slice principal já é idempotente
//	      e roda de novo em todo schema cuja versão ficou para trás.
//	v12 — contratos como fallback de departamento/cliente/categoria nas matvw;
//	      recria as duas. Renomeia contratos.codigo_lancamento_omie para
//	      codigo_contrato_omie (ver migration 000037).
//	v13 — tabela saldo_por_contas (ListarExtrato com cExibirApenasSaldo=S):
//	      saldo real por conta corrente no dia 1 de cada mês. Alimenta o cálculo
//	      independente do Resultado Acumulado (ver dados/dashboard.go). Não entra
//	      nas matvw. Não precisa de bloco de auto-upgrade dedicado: o CREATE
//	      TABLE IF NOT EXISTS do slice principal já é idempotente, igual ao v11.
//	v14 — coluna grupo_financeiro: Transferência deixa de ficar diluída em
//	      receita/despesa e vira um 3º grupo próprio, com categoria final sintética
//	      por direção ("Entrada de Transferência" / "Saída de Transferência").
//	v15 — dia corrente passa a somar realizado (mov) + previsto ainda não baixado
//	      (ext), deduplicado por título via CTE titulos_baixados_hoje. Antes o dia
//	      era futuro puro e a baixa do próprio dia não entrava em nenhum dos ramos.
//	      Recria as duas matvw.
const CurrentSchemaVersion = 15

// Provisioner cria e inicializa schemas de tenant.
type Provisioner struct {
	pool *pgxpool.Pool
}

func NewProvisioner(pool *pgxpool.Pool) *Provisioner {
	return &Provisioner{pool: pool}
}

// NeedsProvisioning retorna true se o schema ainda não foi provisionado na
// versão atual (ou se nunca foi provisionado).
func (p *Provisioner) NeedsProvisioning(ctx context.Context, schemaName string) bool {
	var version int
	err := p.pool.QueryRow(ctx,
		`SELECT version FROM _etl.schema_versions WHERE schema_name = $1`,
		schemaName).Scan(&version)
	if err != nil {
		return true // sem entrada = precisa provisionar
	}
	return version < CurrentSchemaVersion
}

// markProvisioned grava (ou atualiza) a versão atual do schema na tabela de controle.
func (p *Provisioner) markProvisioned(ctx context.Context, schemaName string) error {
	_, err := p.pool.Exec(ctx, `
		INSERT INTO _etl.schema_versions (schema_name, version, updated_at)
		VALUES ($1, $2, NOW())
		ON CONFLICT (schema_name) DO UPDATE SET version = $2, updated_at = NOW()
	`, schemaName, CurrentSchemaVersion)
	return err
}

// ProvisionSchema cria o schema do tenant e todas as tabelas Omie necessarias.
// É idempotente — pode ser chamado multiplas vezes sem efeitos colaterais.
// Ao concluir com sucesso, marca a versão em _etl.schema_versions.
func (p *Provisioner) ProvisionSchema(ctx context.Context, schemaName string) error {
	stmts := provisionStatements(schemaName)

	for i, stmt := range stmts {
		if _, err := p.pool.Exec(ctx, stmt); err != nil {
			// Inclui um trecho do statement: sem isso, um erro de sintaxe numa das
			// views gerenciais não diz qual das dezenas de statements falhou.
			trecho := stmt
			if len(trecho) > 200 {
				trecho = trecho[:200] + "..."
			}
			return fmt.Errorf("db.Provisioner.ProvisionSchema [%s] statement %d (%s): %w", schemaName, i, trecho, err)
		}
	}

	if err := p.markProvisioned(ctx, schemaName); err != nil {
		// Não fatal — schema está correto, só o registro de versão falhou
		fmt.Printf("db.Provisioner.ProvisionSchema: markProvisioned falhou para %s: %v\n", schemaName, err)
	}

	return nil
}

// provisionStatements monta o SQL de provisionamento do schema. Separado de
// ProvisionSchema para ser testável sem banco: as views gerenciais são strings com
// dezenas de %s posicionais, e um placeholder a mais ou a menos só apareceria em
// tempo de execução, num REFRESH, contra o schema de um cliente.
func provisionStatements(schemaName string) []string {
	safe := pgx.Identifier{schemaName}.Sanitize()

	return []string{
		// Schema
		fmt.Sprintf("CREATE SCHEMA IF NOT EXISTS %s", safe),

		// Clientes
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s.clientes (
			id                  BIGSERIAL   PRIMARY KEY,
			empresa_id          UUID        NOT NULL,
			codigo_cliente_omie BIGINT      NOT NULL,
			razao_social        TEXT        NOT NULL,
			nome_fantasia       TEXT,
			cnpj_cpf            TEXT,
			email               TEXT,
			telefone1_ddd       TEXT,
			telefone1_numero    TEXT,
			endereco            TEXT,
			cidade              TEXT,
			estado              TEXT,
			cep                 TEXT,
			ativo               BOOLEAN     NOT NULL DEFAULT true,
			data_alteracao      TEXT,
			raw                 JSONB,
			synced_at           TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE(empresa_id, codigo_cliente_omie)
		)`, safe),

		// Categorias
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s.categorias (
			id                BIGSERIAL   PRIMARY KEY,
			empresa_id        UUID        NOT NULL,
			codigo            TEXT        NOT NULL,
			descricao         TEXT        NOT NULL,
			id_conta_corrente BIGINT,
			raw               JSONB,
			synced_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE(empresa_id, codigo)
		)`, safe),

		// Departamentos
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s.departamentos (
			id         BIGSERIAL   PRIMARY KEY,
			empresa_id UUID        NOT NULL,
			codigo     TEXT        NOT NULL,
			descricao  TEXT        NOT NULL,
			inativo    TEXT,
			raw        JSONB,
			synced_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE(empresa_id, codigo)
		)`, safe),

		// Contas Correntes
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s.contas_correntes (
			id                    BIGSERIAL   PRIMARY KEY,
			empresa_id            UUID        NOT NULL,
			codigo_conta_corrente BIGINT      NOT NULL,
			descricao             TEXT        NOT NULL,
			tipo                  TEXT,
			saldo_inicial         NUMERIC(15,2),
			-- Alimentada pelo executor de extrato: o cadastro de /geral/contacorrente/
			-- não traz cFluxoCaixa, só a resposta do ListarExtrato.
			fluxo_caixa           TEXT,
			raw                   JSONB,
			synced_at             TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE(empresa_id, codigo_conta_corrente)
		)`, safe),

		// Contas a Pagar
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s.contas_pagar (
			id                BIGSERIAL   PRIMARY KEY,
			empresa_id        UUID        NOT NULL,
			codigo_lancamento BIGINT      NOT NULL,
			data_vencimento   DATE,
			data_previsao     DATE,
			data_pagamento    DATE,
			valor_documento   NUMERIC(15,2),
			valor_pago        NUMERIC(15,2),
			status_titulo     TEXT,
			codigo_cliente    BIGINT,
			codigo_categoria  TEXT,
			observacao        TEXT,
			raw               JSONB,
			synced_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE(empresa_id, codigo_lancamento)
		)`, safe),

		// Contas a Receber
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s.contas_receber (
			id                BIGSERIAL   PRIMARY KEY,
			empresa_id        UUID        NOT NULL,
			codigo_lancamento BIGINT      NOT NULL,
			data_vencimento   DATE,
			data_previsao     DATE,
			data_recebimento  DATE,
			valor_documento   NUMERIC(15,2),
			valor_recebido    NUMERIC(15,2),
			status_titulo     TEXT,
			codigo_cliente    BIGINT,
			codigo_categoria  TEXT,
			observacao        TEXT,
			raw               JSONB,
			synced_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE(empresa_id, codigo_lancamento)
		)`, safe),

		// Movimentos Financeiros
		// Sem chave de negócio: cada sync apaga e regrava os dados da empresa numa
		// transação. nCodTitulo não é único por movimento (baixa em lote liquida N
		// títulos num só nCodMovCC) e movimentos sem título chegam com nCodTitulo = 0.
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s.movimentos_financeiros (
			id                    BIGSERIAL   PRIMARY KEY,
			empresa_id            UUID        NOT NULL,
			codigo_titulo         BIGINT,
			numero_titulo         TEXT,
			codigo_mov_cc         BIGINT,
			codigo_mov_cc_repet   BIGINT,
			codigo_titrepet       BIGINT,
			data_lancamento       DATE,
			valor                 NUMERIC(15,2),
			tipo                  TEXT,
			codigo_conta_corrente BIGINT,
			codigo_categoria      TEXT,
			raw                   JSONB,
			synced_at             TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`, safe),

		// Extrato — sem UNIQUE pois Omie nao retorna ID por movimento; isolado por empresa_id
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s.extrato (
			id                    BIGSERIAL   PRIMARY KEY,
			empresa_id            UUID        NOT NULL,
			codigo_lancamento     BIGINT,
			data_lancamento       DATE,
			valor                 NUMERIC(15,2),
			tipo_lancamento       TEXT,
			codigo_conta_corrente BIGINT,
			descricao             TEXT,
			-- cFluxoCaixa vem do envelope da resposta do ListarExtrato, não do
			-- cadastro da conta corrente. É a única fonte do campo.
			fluxo_caixa           TEXT,
			raw                   JSONB,
			synced_at             TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`, safe),

		// Ordens de Servico
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s.ordens_servico (
			id              BIGSERIAL   PRIMARY KEY,
			empresa_id      UUID        NOT NULL,
			numero_os       BIGINT      NOT NULL,
			data_abertura   DATE,
			data_previsao   DATE,
			data_fechamento DATE,
			status          TEXT,
			codigo_cliente  BIGINT,
			valor_total     NUMERIC(15,2),
			descricao       TEXT,
			raw             JSONB,
			synced_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE(empresa_id, numero_os)
		)`, safe),

		// Projetos
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s.projetos (
			id             BIGSERIAL   PRIMARY KEY,
			empresa_id     UUID        NOT NULL,
			codigo_projeto BIGINT      NOT NULL,
			nome           TEXT        NOT NULL,
			descricao      TEXT,
			data_inicio    DATE,
			data_fim       DATE,
			status         TEXT,
			raw            JSONB,
			synced_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE(empresa_id, codigo_projeto)
		)`, safe),

		// Contratos de serviço
		// codigo_contrato_omie guarda o nCodCtr do cabeçalho e é a chave de identidade
		// da tabela. A chave de LIGAÇÃO com o extrato é outra: numero_contrato (cNumCtr)
		// contra extrato.raw ->> 'cNumero', confirmado em produção com ~94% de acerto.
		// Rateio por departamento e categorias por item ficam em raw.
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s.contratos (
			id                     BIGSERIAL   PRIMARY KEY,
			empresa_id             UUID        NOT NULL,
			codigo_contrato_omie BIGINT      NOT NULL,
			numero_contrato        TEXT,
			codigo_cliente         BIGINT,
			codigo_situacao        TEXT,
			vigencia_inicial       DATE,
			vigencia_final         DATE,
			dia_faturamento        INT,
			valor_total_mes        NUMERIC(15,2),
			tipo_faturamento       TEXT,
			codigo_categoria       TEXT,
			codigo_projeto         BIGINT,
			codigo_conta_corrente  BIGINT,
			raw                    JSONB,
			synced_at              TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE(empresa_id, codigo_contrato_omie)
		)`, safe),

		// Saldo por conta corrente no dia 1 de cada mês (ListarExtrato com
		// cExibirApenasSaldo=S). Fonte do saldo real que ancora o Resultado
		// Acumulado — ver internal/dados/dashboard.go querySaldoMensalContasCorrentes.
		// Não entra nas matvw: é lida direto pelo pacote dados.
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s.saldo_por_contas (
			id                     BIGSERIAL   PRIMARY KEY,
			empresa_id             UUID        NOT NULL,
			codigo_conta_corrente  BIGINT      NOT NULL,
			data_referencia        DATE        NOT NULL,
			saldo_anterior         NUMERIC(15,2),
			saldo_atual            NUMERIC(15,2),
			saldo_atual_previsto   NUMERIC(15,2),
			raw                    JSONB,
			synced_at              TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE(empresa_id, codigo_conta_corrente, data_referencia)
		)`, safe),

		// Indices de performance
		fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_%s_clientes_cnpj ON %s.clientes (empresa_id, cnpj_cpf)", schemaName, safe),
		fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_%s_cp_venc ON %s.contas_pagar (empresa_id, data_vencimento, status_titulo)", schemaName, safe),
		fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_%s_cr_venc ON %s.contas_receber (empresa_id, data_vencimento, status_titulo)", schemaName, safe),
		// Parcial: só os atrasados, que são poucos, e é o único recorte que o dashboard
		// lê destas tabelas. A expressão precisa ser idêntica à de buildFiltroInadimplencia.
		// Sem subir CurrentSchemaVersion: grupos novos nascem com ele, e nos existentes é
		// criado com CONCURRENTLY, fora da subida da API. A próxima versão cobre quem faltar.
		fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_%s_cp_atrasado ON %s.contas_pagar (data_vencimento) WHERE UPPER(status_titulo) = 'ATRASADO'", schemaName, safe),
		fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_%s_cr_atrasado ON %s.contas_receber (data_vencimento) WHERE UPPER(status_titulo) = 'ATRASADO'", schemaName, safe),
		fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_%s_mov_data ON %s.movimentos_financeiros (empresa_id, data_lancamento)", schemaName, safe),

		// Índices — contratos (dimensionados para o join futuro com o extrato)
		fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_%s_contratos_numero ON %s.contratos (empresa_id, numero_contrato)", schemaName, safe),
		fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_%s_contratos_cliente ON %s.contratos (empresa_id, codigo_cliente)", schemaName, safe),
		fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_%s_contratos_raw ON %s.contratos USING GIN (raw)", schemaName, safe),

		// Índices — saldo_por_contas
		fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_%s_saldo_por_contas_data ON %s.saldo_por_contas (empresa_id, data_referencia)", schemaName, safe),
		fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_%s_saldo_por_contas_cc ON %s.saldo_por_contas (empresa_id, codigo_conta_corrente)", schemaName, safe),
		fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_%s_saldo_por_contas_raw ON %s.saldo_por_contas USING GIN (raw)", schemaName, safe),

		// Índices para as views gerenciais — extrato
		fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_%s_extrato_data ON %s.extrato (empresa_id, data_lancamento)", schemaName, safe),
		fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_%s_extrato_cc ON %s.extrato (empresa_id, codigo_conta_corrente)", schemaName, safe),
		fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_%s_extrato_raw ON %s.extrato USING GIN (raw)", schemaName, safe),

		// Índices para as views gerenciais — movimentos_financeiros
		// codigo_titulo não é único, mas é a chave do join com contas_pagar/contas_receber.
		fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_%s_mf_titulo ON %s.movimentos_financeiros (empresa_id, codigo_titulo)", schemaName, safe),
		fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_%s_mf_mov_cc ON %s.movimentos_financeiros (empresa_id, codigo_mov_cc)", schemaName, safe),
		fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_%s_mf_raw ON %s.movimentos_financeiros USING GIN (raw)", schemaName, safe),

		// Índices para as views gerenciais — contas_pagar / contas_receber
		fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_%s_cp_lancamento ON %s.contas_pagar (empresa_id, codigo_lancamento)", schemaName, safe),
		fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_%s_cp_raw ON %s.contas_pagar USING GIN (raw)", schemaName, safe),
		fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_%s_cr_lancamento ON %s.contas_receber (empresa_id, codigo_lancamento)", schemaName, safe),
		fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_%s_cr_raw ON %s.contas_receber USING GIN (raw)", schemaName, safe),

		// Auto-upgrade v5: remove a view unificada antiga (matvw_gerencial_resultado),
		// substituída pelas views separadas ano_corrente e historico.
		// Engloba os upgrade blocks v3 e v4 — drop incondicional se existir.
		fmt.Sprintf(`DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_class pc
        JOIN pg_namespace pn ON pn.oid = pc.relnamespace
        WHERE pn.nspname = %s AND pc.relname = 'matvw_gerencial_resultado'
          AND pc.relkind = 'm'
    ) THEN
        DROP MATERIALIZED VIEW %s.matvw_gerencial_resultado CASCADE;
    END IF;
END
$$`, "'"+schemaName+"'", safe),

		// Auto-upgrade v6: movimentos_financeiros passa de upsert por título para carga
		// completa. Espelha a migration 000027 para schemas provisionados por binário
		// antigo. Idempotente.
		fmt.Sprintf(`DO $$
BEGIN
    ALTER TABLE %[2]s.movimentos_financeiros DROP CONSTRAINT IF EXISTS movimentos_financeiros_empresa_id_codigo_lancamento_key;
    ALTER TABLE %[2]s.movimentos_financeiros DROP CONSTRAINT IF EXISTS movimentos_financeiros_empresa_codigo_key;
    ALTER TABLE %[2]s.movimentos_financeiros DROP CONSTRAINT IF EXISTS movimentos_financeiros_codigo_lancamento_key;

    IF EXISTS (SELECT 1 FROM information_schema.columns
               WHERE table_schema = %[1]s AND table_name = 'movimentos_financeiros'
                 AND column_name = 'codigo_lancamento') THEN
        ALTER TABLE %[2]s.movimentos_financeiros RENAME COLUMN codigo_lancamento TO codigo_titulo;
    END IF;

    IF EXISTS (SELECT 1 FROM information_schema.columns
               WHERE table_schema = %[1]s AND table_name = 'movimentos_financeiros'
                 AND column_name = 'historico') THEN
        ALTER TABLE %[2]s.movimentos_financeiros RENAME COLUMN historico TO numero_titulo;
    END IF;

    ALTER TABLE %[2]s.movimentos_financeiros ALTER COLUMN codigo_titulo DROP NOT NULL;
    ALTER TABLE %[2]s.movimentos_financeiros ADD COLUMN IF NOT EXISTS codigo_mov_cc       BIGINT;
    ALTER TABLE %[2]s.movimentos_financeiros ADD COLUMN IF NOT EXISTS codigo_mov_cc_repet BIGINT;
    ALTER TABLE %[2]s.movimentos_financeiros ADD COLUMN IF NOT EXISTS codigo_titrepet     BIGINT;
    UPDATE %[2]s.movimentos_financeiros SET codigo_titulo = NULL WHERE codigo_titulo = 0;

    -- As matvw são criadas com IF NOT EXISTS, então uma view já existente manteria a
    -- definição antiga. Dropa apenas se a definição atual for a antiga — detectada pela
    -- ausência do DISTINCT ON introduzido nesta versão. Idempotente: nas execuções
    -- seguintes a condição é falsa e as views são preservadas com seus dados.
    IF EXISTS (SELECT 1 FROM pg_matviews
               WHERE schemaname = %[1]s AND matviewname = 'matvw_gerencial_ano_corrente'
                 AND definition NOT LIKE '%%DISTINCT ON%%') THEN
        DROP MATERIALIZED VIEW %[2]s.matvw_gerencial_ano_corrente CASCADE;
    END IF;
    IF EXISTS (SELECT 1 FROM pg_matviews
               WHERE schemaname = %[1]s AND matviewname = 'matvw_gerencial_historico'
                 AND definition NOT LIKE '%%DISTINCT ON%%') THEN
        DROP MATERIALIZED VIEW %[2]s.matvw_gerencial_historico CASCADE;
    END IF;
END
$$`, "'"+schemaName+"'", safe),

		// Auto-upgrade v7: persiste o cFluxoCaixa, antes descartado. Espelha a migration
		// 000028 para schemas provisionados por binário antigo. Idempotente.
		fmt.Sprintf(`DO $$
BEGIN
    ALTER TABLE %[2]s.extrato          ADD COLUMN IF NOT EXISTS fluxo_caixa TEXT;
    ALTER TABLE %[2]s.contas_correntes ADD COLUMN IF NOT EXISTS fluxo_caixa TEXT;

    -- Recria as views que ainda filtram cFluxoCaixa em contas_correntes.raw, onde o
    -- campo nunca existiu. O marcador é a nova referência a e.fluxo_caixa.
    IF EXISTS (SELECT 1 FROM pg_matviews
               WHERE schemaname = %[1]s AND matviewname = 'matvw_gerencial_ano_corrente'
                 AND definition NOT LIKE '%%fluxo_caixa%%') THEN
        DROP MATERIALIZED VIEW %[2]s.matvw_gerencial_ano_corrente CASCADE;
    END IF;
    -- A histórica perde o ramo ext (extrato só guarda futuro); o marcador é a
    -- ausência da tabela extrato na definição.
    IF EXISTS (SELECT 1 FROM pg_matviews
               WHERE schemaname = %[1]s AND matviewname = 'matvw_gerencial_historico'
                 AND definition LIKE '%%.extrato %%') THEN
        DROP MATERIALIZED VIEW %[2]s.matvw_gerencial_historico CASCADE;
    END IF;
END
$$`, "'"+schemaName+"'", safe),

		// Auto-upgrade v8: as views passam ao grão de movimento. Recria as que ainda
		// têm o DISTINCT ON, que descartava baixas parciais. Idempotente: a definição
		// nova não contém o marcador, então nas execuções seguintes nada acontece.
		fmt.Sprintf(`DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_matviews
               WHERE schemaname = %[1]s AND matviewname = 'matvw_gerencial_ano_corrente'
                 AND definition LIKE '%%DISTINCT ON%%') THEN
        DROP MATERIALIZED VIEW %[2]s.matvw_gerencial_ano_corrente CASCADE;
    END IF;
    IF EXISTS (SELECT 1 FROM pg_matviews
               WHERE schemaname = %[1]s AND matviewname = 'matvw_gerencial_historico'
                 AND definition LIKE '%%DISTINCT ON%%') THEN
        DROP MATERIALIZED VIEW %[2]s.matvw_gerencial_historico CASCADE;
    END IF;
END
$$`, "'"+schemaName+"'", safe),

		// Auto-upgrade v9: recria as views que ainda não têm mv_id, coluna exigida pelo
		// índice único do REFRESH ... CONCURRENTLY.
		fmt.Sprintf(`DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_matviews
               WHERE schemaname = %[1]s AND matviewname = 'matvw_gerencial_ano_corrente'
                 AND definition NOT LIKE '%%mv_id%%') THEN
        DROP MATERIALIZED VIEW %[2]s.matvw_gerencial_ano_corrente CASCADE;
    END IF;
    IF EXISTS (SELECT 1 FROM pg_matviews
               WHERE schemaname = %[1]s AND matviewname = 'matvw_gerencial_historico'
                 AND definition NOT LIKE '%%mv_id%%') THEN
        DROP MATERIALIZED VIEW %[2]s.matvw_gerencial_historico CASCADE;
    END IF;
END
$$`, "'"+schemaName+"'", safe),

		// Auto-upgrade v10: recria a view do ano corrente que ainda restringe o ramo
		// ext por conta corrente. O marcador é 'e.fluxo_caixa' — alias da tabela
		// extrato, que sai da definição nova. Não casa com 'cc.fluxo_caixa', que
		// permanece como coluna conta_considerada. Só a view do ano corrente tem ramo
		// ext, então a histórica não é tocada.
		fmt.Sprintf(`DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_matviews
               WHERE schemaname = %[1]s AND matviewname = 'matvw_gerencial_ano_corrente'
                 AND definition LIKE '%%e.fluxo_caixa%%') THEN
        DROP MATERIALIZED VIEW %[2]s.matvw_gerencial_ano_corrente CASCADE;
    END IF;
END
$$`, "'"+schemaName+"'", safe),

		// Auto-upgrade v12: contratos entram como fallback de departamento, cliente e
		// categoria nos lançamentos sem título em CP/CR. As DUAS views mudam — o ramo
		// mov existe em ambas e também ganha o fallback, via detalhes.cNumCtr. O
		// marcador é a ausência da CTE ctr_distribuicao na definição atual.
		fmt.Sprintf(`DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_matviews
               WHERE schemaname = %[1]s AND matviewname = 'matvw_gerencial_ano_corrente'
                 AND definition NOT LIKE '%%ctr_distribuicao%%') THEN
        DROP MATERIALIZED VIEW %[2]s.matvw_gerencial_ano_corrente CASCADE;
    END IF;
    IF EXISTS (SELECT 1 FROM pg_matviews
               WHERE schemaname = %[1]s AND matviewname = 'matvw_gerencial_historico'
                 AND definition NOT LIKE '%%ctr_distribuicao%%') THEN
        DROP MATERIALIZED VIEW %[2]s.matvw_gerencial_historico CASCADE;
    END IF;
END
$$`, "'"+schemaName+"'", safe),

		// Auto-upgrade v14: Transferência passa a ser um 3º grupo (grupo_financeiro),
		// em vez de ficar diluída em receita/despesa. Recria as que ainda não têm a
		// coluna nova. O marcador é a ausência de 'grupo_financeiro' na definição.
		fmt.Sprintf(`DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_matviews
               WHERE schemaname = %[1]s AND matviewname = 'matvw_gerencial_ano_corrente'
                 AND definition NOT LIKE '%%grupo_financeiro%%') THEN
        DROP MATERIALIZED VIEW %[2]s.matvw_gerencial_ano_corrente CASCADE;
    END IF;
    IF EXISTS (SELECT 1 FROM pg_matviews
               WHERE schemaname = %[1]s AND matviewname = 'matvw_gerencial_historico'
                 AND definition NOT LIKE '%%grupo_financeiro%%') THEN
        DROP MATERIALIZED VIEW %[2]s.matvw_gerencial_historico CASCADE;
    END IF;
END
$$`, "'"+schemaName+"'", safe),

		// Auto-upgrade v15: dia corrente soma realizado + previsto não baixado. Recria
		// as que ainda tratam o dia como futuro puro. O marcador é a ausência da CTE
		// titulos_baixados_hoje na definição atual.
		fmt.Sprintf(`DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_matviews
               WHERE schemaname = %[1]s AND matviewname = 'matvw_gerencial_ano_corrente'
                 AND definition NOT LIKE '%%titulos_baixados_hoje%%') THEN
        DROP MATERIALIZED VIEW %[2]s.matvw_gerencial_ano_corrente CASCADE;
    END IF;
    IF EXISTS (SELECT 1 FROM pg_matviews
               WHERE schemaname = %[1]s AND matviewname = 'matvw_gerencial_historico'
                 AND definition NOT LIKE '%%titulos_baixados_hoje%%') THEN
        DROP MATERIALIZED VIEW %[2]s.matvw_gerencial_historico CASCADE;
    END IF;
END
$$`, "'"+schemaName+"'", safe),

		// ── View: ano corrente + previsões futuras ────────────────────────────────
		// Filtro: ano >= ano atual (captura previsões de extrato para anos futuros).
		// REFRESH: após todo sync (incremental e full) — dataset pequeno, rápido.
		// WITH NO DATA: populada pelo primeiro REFRESH após criação.
		fmt.Sprintf(`CREATE MATERIALIZED VIEW IF NOT EXISTS %s.matvw_gerencial_ano_corrente AS
WITH categorias_processadas AS (
    SELECT empresa_id, codigo, descricao FROM %s.categorias
),
movimentos_unificados AS (
    -- Extrato: provisões com fluxo de caixa do ano corrente em diante
    SELECT
        e.empresa_id,
        e.codigo_conta_corrente::TEXT          AS codigo_conta_corrente,
        e.raw ->> 'nCodCliente'                AS codigo_cliente,
        e.raw ->> 'nCodLancamento'             AS codigo_titulo,
        -- Chave de ligação com contratos, para os lançamentos que não têm título em
        -- contas_pagar/contas_receber. Validado em produção: casamento exato contra
        -- contratos.numero_contrato, sem prefixo nem máscara. Sem filtro por cOrigem
        -- de propósito — amarraria o join a um rótulo de interface que a Omie pode
        -- mudar, e o formato do número já exclui o que não é contrato (ex.: "RPS 1406").
        e.raw ->> 'cNumero'                    AS numero_contrato,
        NULL::TEXT                             AS grupo,
        TO_CHAR(e.data_lancamento, 'DD/MM/YYYY') AS data_pagamento,
        NULL::TEXT                             AS data_previsao,
        e.raw ->> 'cCodCategoria'              AS codigo_categoria,
        NULL::TEXT                             AS status_mov,
        -- COM SINAL: negativo = saída, positivo = entrada. O ABS() anterior apagava
        -- essa informação e classificava toda provisão como receita.
        e.valor                                AS valor_titulo_mov_ext,
        EXTRACT(YEAR  FROM e.data_lancamento)::INT AS ano,
        EXTRACT(MONTH FROM e.data_lancamento)::INT AS mes,
        'ext'::TEXT                            AS mov_ou_extrato,
        NULL::TEXT                             AS departamento_mov,
        e.raw ->> 'cDesCategoria'              AS descricao_categoria_ext,
        e.raw ->> 'cRazCliente'                AS cliente_ext
    FROM %s.extrato e
    -- LEFT: a conta corrente só enriquece. O filtro de fluxo de caixa vem da própria
    -- linha do extrato, porque cFluxoCaixa é campo da resposta do ListarExtrato e não
    -- existe no cadastro de /geral/contacorrente/.
    LEFT JOIN %s.contas_correntes cc
        ON cc.codigo_conta_corrente = e.codigo_conta_corrente
       AND cc.empresa_id = e.empresa_id
    -- Sem corte por e.fluxo_caixa: as provisões de TODAS as contas entram. O corte
    -- anterior era assimétrico — o ramo mov nunca teve equivalente, então o passado
    -- de uma conta não marcada contava nos números e o futuro dela não, sem que ela
    -- sequer aparecesse no filtro. A escolha de contas agora é só do usuário.
    WHERE e.raw ->> 'cSituacao'    = 'Previsto'
      AND e.data_lancamento IS NOT NULL
      AND EXTRACT(YEAR FROM e.data_lancamento) >= EXTRACT(YEAR FROM CURRENT_DATE)

    UNION ALL

    -- Movimentos realizados do ano corrente em diante, no grão de MOVIMENTO.
    --
    -- Houve aqui um DISTINCT ON por título, herdado de quando o ETL fazia upsert e
    -- só guardava um movimento por título. Ele descartava baixas parciais: um título
    -- pago em quatro parcelas aparecia com uma só, e as outras três sumiam do
    -- resultado. Medido em produção: 723 movimentos em 189 títulos, dos quais apenas
    -- 189 chegavam à view.
    --
    -- Cada baixa é uma saída de caixa distinta e todas devem contar. O fan-out com
    -- cp_categorias é correto por construção: os percentuais somam 100, então N
    -- movimentos × M categorias somam exatamente o valor dos N movimentos.
    SELECT
        mf.empresa_id,
        mf.codigo_conta_corrente::TEXT                            AS codigo_conta_corrente,
        mf.raw -> 'detalhes' ->> 'nCodCliente'                   AS codigo_cliente,
        mf.codigo_titulo::TEXT                                    AS codigo_titulo,
        -- O ListarMovimentos traz nCodCtr/cNumCtr nativamente, então o mesmo fallback
        -- de contrato cobre lançamentos realizados sem título.
        mf.raw -> 'detalhes' ->> 'cNumCtr'                       AS numero_contrato,
        mf.raw -> 'detalhes' ->> 'cGrupo'                        AS grupo,
        mf.raw -> 'detalhes' ->> 'dDtPagamento'                  AS data_pagamento,
        mf.raw -> 'detalhes' ->> 'dDtPrevisao'                   AS data_previsao,
        mf.codigo_categoria                                       AS codigo_categoria,
        mf.raw -> 'detalhes' ->> 'cStatus'                       AS status_mov,
        -- nValLiquido e nValPago cobrem o título; nValorMovCC cobre o lançamento
        -- avulso (tarifa, transferência), que não traz os dois primeiros.
        COALESCE(
            NULLIF(mf.raw -> 'resumo'   ->> 'nValLiquido',  '')::NUMERIC,
            NULLIF(mf.raw -> 'resumo'   ->> 'nValPago',     '')::NUMERIC,
            NULLIF(mf.raw -> 'detalhes' ->> 'nValorMovCC',  '')::NUMERIC
        )                                                         AS valor_titulo_mov_ext,
        EXTRACT(YEAR  FROM TO_DATE(NULLIF(mf.raw -> 'detalhes' ->> 'dDtPagamento',''), 'DD/MM/YYYY'))::INT AS ano,
        EXTRACT(MONTH FROM TO_DATE(NULLIF(mf.raw -> 'detalhes' ->> 'dDtPagamento',''), 'DD/MM/YYYY'))::INT AS mes,
        'mov'::TEXT                                               AS mov_ou_extrato,
        -- Departamento do próprio movimento: usado quando não há título, já que
        -- nesse caso não existe linha em cp_distribuicao para casar.
        (SELECT dep ->> 'cCodDepartamento'
           FROM jsonb_array_elements(
                    CASE WHEN jsonb_typeof(mf.raw -> 'departamentos') = 'array'
                         THEN mf.raw -> 'departamentos'
                         ELSE '[]'::JSONB END) AS dep
          LIMIT 1)                                                AS departamento_mov,
        NULL::TEXT                                                AS descricao_categoria_ext,
        NULL::TEXT                                                AS cliente_ext
    FROM %s.movimentos_financeiros mf
    WHERE mf.raw -> 'detalhes' ->> 'cGrupo' IN ('CONTA_CORRENTE_REC','CONTA_CORRENTE_PAG')
      AND NULLIF(mf.raw -> 'detalhes' ->> 'dDtPagamento','') IS NOT NULL
      AND EXTRACT(YEAR FROM TO_DATE(NULLIF(mf.raw -> 'detalhes' ->> 'dDtPagamento',''), 'DD/MM/YYYY'))
          >= EXTRACT(YEAR FROM CURRENT_DATE)
),
cp_categorias AS (
    SELECT
        cp.empresa_id,
        cp.codigo_lancamento::TEXT                      AS id,
        cp.valor_documento,
        (cat_elem ->> 'valor')::NUMERIC                AS valor_categoria,
        (cat_elem ->> 'percentual')::NUMERIC           AS percentual_categoria,
        cat_elem ->> 'codigo_categoria'                AS codigo_categoria,
        'contas_a_pagar'::TEXT                         AS origem
    FROM %s.contas_pagar cp,
         LATERAL jsonb_array_elements(cp.raw -> 'categorias') AS cat_elem
    UNION ALL
    SELECT
        cr.empresa_id,
        cr.codigo_lancamento::TEXT,
        cr.valor_documento,
        (cat_elem ->> 'valor')::NUMERIC,
        (cat_elem ->> 'percentual')::NUMERIC,
        cat_elem ->> 'codigo_categoria',
        'contas_a_receber'::TEXT
    FROM %s.contas_receber cr,
         LATERAL jsonb_array_elements(cr.raw -> 'categorias') AS cat_elem
),
-- No máximo uma distribuição por (empresa, título).
--
-- Diferente de cp_categorias, cujos percentuais somam 100 e portanto rateiam o
-- valor, o valor_final NÃO aplica o percentual do departamento: duas linhas de
-- distribuição duplicariam o valor cheio. A deduplicação acontece AQUI, na CTE,
-- e não num LEFT JOIN LATERAL no consumidor: o Postgres não indexa CTE, então o
-- LATERAL vira laço aninhado varrendo a CTE inteira por linha de movimento.
-- Medido: 171 ms com hash join contra mais de 2 minutos com o LATERAL.
cp_distribuicao AS (
    SELECT DISTINCT ON (empresa_id, id) *
    FROM (
        SELECT
            cp.empresa_id,
            cp.codigo_lancamento::TEXT                     AS id,
            (dist_elem ->> 'nValDep')::NUMERIC             AS valor_distribuido,
            (dist_elem ->> 'nPerDep')::NUMERIC             AS percentual_distribuicao,
            dist_elem ->> 'cCodDep'                        AS codigo_departamento
        FROM %s.contas_pagar cp,
             LATERAL jsonb_array_elements(cp.raw -> 'distribuicao') AS dist_elem
        UNION ALL
        SELECT
            cr.empresa_id,
            cr.codigo_lancamento::TEXT,
            (dist_elem ->> 'nValDep')::NUMERIC,
            (dist_elem ->> 'nPerDep')::NUMERIC,
            dist_elem ->> 'cCodDep'
        FROM %s.contas_receber cr,
             LATERAL jsonb_array_elements(cr.raw -> 'distribuicao') AS dist_elem
    ) dist_todas
    ORDER BY empresa_id, id, codigo_departamento
),
-- Contratos: fallback de enriquecimento para lançamentos sem título em CP/CR.
--
-- Medido em produção antes de escrever isto: a categoria do contrato é IDÊNTICA à
-- que o extrato já traz em cCodCategoria em todas as linhas casadas, então o ganho
-- real aqui é departamento e cliente. codigo_categoria entra só como último recurso,
-- para o caso de cCodCategoria vir vazio.
--
-- No máximo um cabeçalho por (empresa, número de contrato). Hoje a consulta de
-- duplicatas não retorna nada, mas nada no schema garante isso — o UNIQUE é por
-- codigo_contrato_omie. Havendo duplicata, vence o contrato de código mais alto,
-- que é o mais recente.
ctr_cabecalho AS (
    SELECT DISTINCT ON (empresa_id, numero_contrato)
        empresa_id, numero_contrato, codigo_cliente, codigo_categoria,
        -- Na lista de seleção só porque é critério de desempate do ORDER BY.
        -- O DISTINCT ON aceita ordenar por coluna de fora, mas cp_distribuicao
        -- resolve o mesmo problema com SELECT *; manter as duas no mesmo formato.
        codigo_contrato_omie
    FROM %s.contratos
    WHERE numero_contrato IS NOT NULL AND numero_contrato <> ''
    ORDER BY empresa_id, numero_contrato, codigo_contrato_omie DESC
),
-- Mesma regra de cp_distribuicao: NÃO aplica o percentual do departamento, porque
-- duas linhas de rateio duplicariam o valor cheio. Uma só por contrato.
--
-- O guard de jsonb_typeof é obrigatório: contrato sem rateio traz 'departamentos'
-- ausente ou como objeto vazio, e jsonb_array_elements sobre não-array levanta
-- exceção, derrubando o REFRESH inteiro.
ctr_distribuicao AS (
    SELECT DISTINCT ON (empresa_id, numero_contrato) *
    FROM (
        SELECT
            ctr.empresa_id,
            ctr.numero_contrato,
            (dep_elem ->> 'nValDep')::NUMERIC              AS valor_distribuido,
            (dep_elem ->> 'nPerDep')::NUMERIC              AS percentual_distribuicao,
            dep_elem ->> 'cCodDep'                         AS codigo_departamento
        FROM %s.contratos ctr,
             LATERAL jsonb_array_elements(
                 CASE WHEN jsonb_typeof(ctr.raw -> 'departamentos') = 'array'
                      THEN ctr.raw -> 'departamentos'
                      ELSE '[]'::JSONB END) AS dep_elem
        WHERE ctr.numero_contrato IS NOT NULL AND ctr.numero_contrato <> ''
    ) dep_todas
    ORDER BY empresa_id, numero_contrato, codigo_departamento
),
-- Títulos já baixados HOJE. Existe só para o dia corrente, que é o único em que
-- realizado e previsto convivem: o dia tem provisões que já foram processadas e
-- outras que ainda não, e o usuário precisa da soma das duas.
--
-- Defensiva de propósito. Não foi possível confirmar em produção se o Omie tira a
-- provisão do extrato quando o título é baixado (o teste caiu num domingo, sem
-- movimento nenhum). Se tirar, este LEFT JOIN não casa nada e é inócuo; se não
-- tirar, é ele que impede a dupla contagem. Correto nos dois casos.
--
-- DISTINCT + LEFT JOIN, e não NOT EXISTS correlacionado, pelo mesmo motivo de
-- cp_distribuicao: o Postgres não indexa CTE, e o correlacionado viraria laço
-- aninhado varrendo a CTE inteira por linha de movimento.
titulos_baixados_hoje AS (
    SELECT DISTINCT empresa_id, codigo_titulo
    FROM movimentos_unificados
    WHERE mov_ou_extrato = 'mov'
      AND codigo_titulo IS NOT NULL
      AND codigo_titulo <> ''
      AND TO_DATE(NULLIF(data_pagamento,''), 'DD/MM/YYYY') = CURRENT_DATE
),
movimentos_processados AS (
    SELECT
        m.*,
        c.codigo_categoria                             AS categoria_join,
        c.percentual_categoria,
        c.origem,
        -- Precedência: distribuição do título, depois rateio do contrato, por último
        -- o departamento do próprio movimento. O contrato só entra onde não há título.
        COALESCE(d.codigo_departamento, ctrd.codigo_departamento, m.departamento_mov) AS codigo_departamento_join,
        d.percentual_distribuicao                      AS percentual_distribuicao_join,
        d.valor_distribuido                            AS valor_distribuido_join,
        cc.fluxo_caixa                                 AS conta_considerada,
        LEFT(COALESCE(c.codigo_categoria, m.codigo_categoria, ctrc.codigo_categoria), 4) AS cod_categoria_final_superior,
        cat_sup.descricao                              AS descricao_categoria_superior,
        COALESCE(c.codigo_categoria, m.codigo_categoria, ctrc.codigo_categoria) AS cod_categoria_final,
        COALESCE(c.percentual_categoria, 100)          AS percentual_cat_final,
        CASE
            WHEN c.origem = 'contas_a_receber'                                              THEN 'receita'
            WHEN c.origem = 'contas_a_pagar'                                                THEN 'despesa'
            WHEN c.origem IS NULL AND m.mov_ou_extrato = 'mov' AND UPPER(m.status_mov) = 'RECEBIDO' THEN 'receita'
            WHEN c.origem IS NULL AND m.mov_ou_extrato = 'mov' AND UPPER(m.status_mov) = 'PAGO'     THEN 'despesa'
            WHEN c.origem IS NULL AND m.mov_ou_extrato = 'ext' AND m.valor_titulo_mov_ext > 0        THEN 'receita'
            WHEN c.origem IS NULL AND m.mov_ou_extrato = 'ext' AND m.valor_titulo_mov_ext < 0        THEN 'despesa'
        END                                            AS receita_despesa,
        -- Transferência vira um 3º grupo, no mesmo nível de receita/despesa, em vez de
        -- ficar diluída dentro de um dos dois conforme o lado do caixa. ELSE despesa
        -- espelha o fallback de ajuste_receita_despesa logo abaixo, para os dois nunca
        -- divergirem num lançamento não classificado.
        CASE
            WHEN cat_sup.descricao = 'Transferência'                                        THEN 'transferencia'
            WHEN c.origem = 'contas_a_receber'                                              THEN 'receita'
            WHEN c.origem = 'contas_a_pagar'                                                THEN 'despesa'
            WHEN c.origem IS NULL AND m.mov_ou_extrato = 'mov' AND UPPER(m.status_mov) = 'RECEBIDO' THEN 'receita'
            WHEN c.origem IS NULL AND m.mov_ou_extrato = 'mov' AND UPPER(m.status_mov) = 'PAGO'     THEN 'despesa'
            WHEN c.origem IS NULL AND m.mov_ou_extrato = 'ext' AND m.valor_titulo_mov_ext > 0        THEN 'receita'
            WHEN c.origem IS NULL AND m.mov_ou_extrato = 'ext' AND m.valor_titulo_mov_ext < 0        THEN 'despesa'
            ELSE 'despesa'
        END                                            AS grupo_financeiro,
        -- ABS só no ext, cujo valor agora carrega sinal. O dashboard soma receita e
        -- despesa como grandezas positivas e separa pelo ajuste_receita_despesa.
        -- No mov o valor já é positivo, então o ramo fica idêntico ao anterior.
        CASE WHEN m.mov_ou_extrato = 'ext' THEN ABS(m.valor_titulo_mov_ext)
             ELSE m.valor_titulo_mov_ext END
            * COALESCE(c.percentual_categoria, 100) / 100.0 AS valor_final,
        CASE
            WHEN m.mov_ou_extrato = 'ext'                                                   THEN 1
            WHEN m.mov_ou_extrato = 'mov'
             AND m.grupo IN ('CONTA_CORRENTE_PAG','CONTA_CORRENTE_REC')                     THEN 1
            ELSE 0
        END                                            AS movimento_considerado,
        -- Fronteira temporal: passado vem do realizado (mov), futuro vem do previsto
        -- (ext). Sem isso, um pagamento agendado com data futura no mov somaria em
        -- duplicidade com a provisão correspondente do extrato.
        --
        -- O DIA CORRENTE é a exceção, e vem dos dois ramos. Antes ele era tratado
        -- como futuro puro (mov < hoje, ext >= hoje): uma baixa feita hoje não era
        -- elegível por nenhum dos dois lados — tinha saído do previsto e ainda não
        -- valia como passado — e só reaparecia no dia seguinte. Agora o dia soma o
        -- que já foi processado (mov) com o que ainda não foi (ext), e a provisão
        -- de hoje só entra se o título não tiver sido baixado hoje.
        --
        -- Limites conhecidos, a verificar com movimento real em dia útil:
        --   · lançamento sem título (tarifa, transferência, avulso) não tem chave
        --     para casar — se a provisão sobreviver à baixa, duplica no dia;
        --   · baixa parcial exclui a provisão inteira, subestimando o saldo aberto.
        CASE
            WHEN m.mov_ou_extrato = 'mov'
             AND TO_DATE(NULLIF(m.data_pagamento,''), 'DD/MM/YYYY') <= CURRENT_DATE THEN 1
            WHEN m.mov_ou_extrato = 'ext'
             AND TO_DATE(NULLIF(m.data_pagamento,''), 'DD/MM/YYYY') >  CURRENT_DATE THEN 1
            WHEN m.mov_ou_extrato = 'ext'
             AND TO_DATE(NULLIF(m.data_pagamento,''), 'DD/MM/YYYY') =  CURRENT_DATE
             AND bh.codigo_titulo IS NULL                                           THEN 1
            ELSE 0
        END                                            AS considerar_mov_ext,
        -- O extrato traz cDesCategoria e cRazCliente prontos; servem de fallback
        -- quando a categoria ou o cliente ainda não foram sincronizados.
        --
        -- Transferência ganha uma categoria final SINTÉTICA por direção: o Omie não
        -- distingue entrada de saída por categoria (as duas chegam com o mesmo nome,
        -- "Transf. Inter Empresas/Contas"), então a distinção reaproveita a mesma
        -- condição de direção usada em ajuste_receita_despesa. Repetida aqui, e não
        -- lida por alias, porque o Postgres não permite uma expressão do SELECT
        -- referenciar o alias de outra do mesmo nível.
        CASE
            WHEN cat_sup.descricao = 'Transferência' AND (
                     c.origem = 'contas_a_receber'
                  OR (c.origem IS NULL AND m.mov_ou_extrato = 'mov' AND UPPER(m.status_mov) = 'RECEBIDO')
                  OR (c.origem IS NULL AND m.mov_ou_extrato = 'ext' AND m.valor_titulo_mov_ext > 0)
                 ) THEN 'Entrada de Transferência'
            WHEN cat_sup.descricao = 'Transferência'                                      THEN 'Saída de Transferência'
            ELSE COALESCE(cat_final.descricao, m.descricao_categoria_ext)
        END                                            AS descricao_categoria_final,
        -- Título usa a distribuição de contas_pagar/receber; lançamento avulso usa o
        -- array departamentos do próprio movimento.
        CASE
            WHEN COALESCE(d.codigo_departamento, ctrd.codigo_departamento, m.departamento_mov) IS NULL THEN 'Sem departamento'
            ELSE dept.descricao
        END                                            AS departamento_final,
        COALESCE(cli.nome_fantasia, m.cliente_ext, 'Cliente não informado') AS cliente_final,
        emp.nome                                       AS nome_empresa,
        CASE
            WHEN c.origem = 'contas_a_receber'                                              THEN 1
            WHEN c.origem = 'contas_a_pagar'                                                THEN 2
            WHEN c.origem IS NULL AND m.mov_ou_extrato = 'mov' AND UPPER(m.status_mov) = 'RECEBIDO' THEN 1
            WHEN c.origem IS NULL AND m.mov_ou_extrato = 'mov' AND UPPER(m.status_mov) = 'PAGO'     THEN 2
            WHEN c.origem IS NULL AND m.mov_ou_extrato = 'ext' AND m.valor_titulo_mov_ext > 0        THEN 1
            WHEN c.origem IS NULL AND m.mov_ou_extrato = 'ext' AND m.valor_titulo_mov_ext < 0        THEN 2
            ELSE 2
        END                                            AS ajuste_receita_despesa
    FROM movimentos_unificados m
    LEFT JOIN cp_categorias   c    ON m.codigo_titulo = c.id   AND m.empresa_id = c.empresa_id
    -- cp_distribuicao já vem deduplicada por (empresa, título), então este join
    -- não multiplica linhas. Hash join, não laço aninhado.
    LEFT JOIN cp_distribuicao d    ON m.codigo_titulo = d.id   AND m.empresa_id = d.empresa_id
    -- Deduplicação do dia corrente. Já vem DISTINCT por (empresa, título), então
    -- não multiplica linhas. Só é consultada no ramo ext de hoje.
    LEFT JOIN titulos_baixados_hoje bh ON m.codigo_titulo = bh.codigo_titulo
                                  AND m.empresa_id = bh.empresa_id
    -- Contrato só entra onde NÃO há título: a condição c.origem IS NULL está no ON,
    -- não num WHERE, para não transformar o LEFT JOIN em filtro de linhas. Ambas as
    -- CTEs vêm deduplicadas por (empresa, número de contrato), então nenhum destes
    -- dois joins multiplica linhas — se multiplicasse, o valor do lançamento seria
    -- contado duas vezes e os totais da view subiriam em silêncio.
    LEFT JOIN ctr_cabecalho   ctrc ON m.numero_contrato = ctrc.numero_contrato
                                  AND m.empresa_id = ctrc.empresa_id
                                  AND c.origem IS NULL
    LEFT JOIN ctr_distribuicao ctrd ON m.numero_contrato = ctrd.numero_contrato
                                  AND m.empresa_id = ctrd.empresa_id
                                  AND c.origem IS NULL
    LEFT JOIN %s.contas_correntes cc
           ON cc.codigo_conta_corrente::TEXT = m.codigo_conta_corrente
          AND cc.empresa_id = m.empresa_id
    LEFT JOIN categorias_processadas cat_sup
           ON LEFT(COALESCE(c.codigo_categoria, m.codigo_categoria, ctrc.codigo_categoria), 4) = cat_sup.codigo
          AND cat_sup.empresa_id = m.empresa_id
    LEFT JOIN categorias_processadas cat_final
           ON COALESCE(c.codigo_categoria, m.codigo_categoria, ctrc.codigo_categoria) = cat_final.codigo
          AND cat_final.empresa_id = m.empresa_id
    LEFT JOIN %s.departamentos dept
           ON COALESCE(d.codigo_departamento, ctrd.codigo_departamento, m.departamento_mov) = dept.codigo
          AND dept.empresa_id = m.empresa_id
    LEFT JOIN %s.clientes cli
           ON cli.codigo_cliente_omie::TEXT = COALESCE(m.codigo_cliente, ctrc.codigo_cliente::TEXT)
          AND cli.empresa_id = m.empresa_id
    LEFT JOIN _etl.empresas emp
           ON emp.id = m.empresa_id
)
SELECT
    -- Identificador sintético exigido pelo REFRESH ... CONCURRENTLY, que precisa de
    -- um índice único para diferenciar as linhas. A view não tem chave natural no
    -- grão de movimento: uma baixa pode gerar N linhas via rateio de categoria.
    ROW_NUMBER() OVER ()                           AS mv_id,
    empresa_id, nome_empresa, codigo_conta_corrente, codigo_cliente,
    codigo_titulo, numero_contrato, grupo, data_pagamento, data_previsao, codigo_categoria,
    status_mov, valor_titulo_mov_ext, ano, mes, mov_ou_extrato,
    categoria_join, percentual_categoria, origem, codigo_departamento_join,
    percentual_distribuicao_join, valor_distribuido_join, conta_considerada,
    cod_categoria_final_superior, cod_categoria_final, percentual_cat_final,
    receita_despesa, grupo_financeiro, ajuste_receita_despesa, valor_final,
    movimento_considerado, considerar_mov_ext,
    descricao_categoria_superior, descricao_categoria_final,
    departamento_final, cliente_final
FROM movimentos_processados
WHERE movimento_considerado = 1 AND considerar_mov_ext = 1
WITH NO DATA`,
			safe,           // matvw_gerencial_ano_corrente
			safe,           // categorias_processadas: categorias
			safe, safe,     // extrato, contas_correntes
			safe,           // movimentos_financeiros
			safe, safe,     // cp_categorias: contas_pagar, contas_receber
			safe, safe,     // cp_distribuicao: contas_pagar, contas_receber
			safe,           // ctr_cabecalho: contratos
			safe,           // ctr_distribuicao: contratos
			safe,           // movimentos_processados: contas_correntes
			safe,           // movimentos_processados: departamentos
			safe,           // movimentos_processados: clientes
		),

		// Índices: ano_corrente (dataset pequeno — mes é o filtro mais comum)
		// Índice ÚNICO: pré-requisito do REFRESH ... CONCURRENTLY, que sem ele é rejeitado.
		fmt.Sprintf("CREATE UNIQUE INDEX IF NOT EXISTS idx_%s_ac_mvid ON %s.matvw_gerencial_ano_corrente (mv_id)", schemaName, safe),
		fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_%s_ac_mes ON %s.matvw_gerencial_ano_corrente (mes)", schemaName, safe),
		fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_%s_ac_receita ON %s.matvw_gerencial_ano_corrente (receita_despesa)", schemaName, safe),
		fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_%s_ac_categoria ON %s.matvw_gerencial_ano_corrente (cod_categoria_final)", schemaName, safe),
		fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_%s_ac_empresa ON %s.matvw_gerencial_ano_corrente (empresa_id)", schemaName, safe),

		// ── View: histórico (anos anteriores) ────────────────────────────────────
		// Filtro: ano < ano atual.
		// REFRESH: apenas após sync full — dataset grande, muda raramente.
		// WITH NO DATA: populada pelo REFRESH do primeiro full sync após criação.
		fmt.Sprintf(`CREATE MATERIALIZED VIEW IF NOT EXISTS %s.matvw_gerencial_historico AS
WITH categorias_processadas AS (
    SELECT empresa_id, codigo, descricao FROM %s.categorias
),
movimentos_unificados AS (
    -- Sem ramo de extrato: o executor sincroniza de time.Now() até +1 ano e apaga a
    -- conta antes de gravar (extrato.go:88-89, 96), logo nenhuma linha de extrato pode
    -- ter data passada. Um ramo filtrando ano < ano atual seria sempre vazio e só
    -- custaria tempo de REFRESH.
    --
    -- Movimentos realizados de anos anteriores, no grão de MOVIMENTO.
    -- Ver comentário equivalente em matvw_gerencial_ano_corrente sobre a remoção do
    -- DISTINCT ON, que descartava baixas parciais.
    SELECT
        mf.empresa_id,
        mf.codigo_conta_corrente::TEXT                            AS codigo_conta_corrente,
        mf.raw -> 'detalhes' ->> 'nCodCliente'                   AS codigo_cliente,
        mf.codigo_titulo::TEXT                                    AS codigo_titulo,
        -- O ListarMovimentos traz nCodCtr/cNumCtr nativamente, então o mesmo fallback
        -- de contrato cobre lançamentos realizados sem título.
        mf.raw -> 'detalhes' ->> 'cNumCtr'                       AS numero_contrato,
        mf.raw -> 'detalhes' ->> 'cGrupo'                        AS grupo,
        mf.raw -> 'detalhes' ->> 'dDtPagamento'                  AS data_pagamento,
        mf.raw -> 'detalhes' ->> 'dDtPrevisao'                   AS data_previsao,
        mf.codigo_categoria                                       AS codigo_categoria,
        mf.raw -> 'detalhes' ->> 'cStatus'                       AS status_mov,
        COALESCE(
            NULLIF(mf.raw -> 'resumo'   ->> 'nValLiquido',  '')::NUMERIC,
            NULLIF(mf.raw -> 'resumo'   ->> 'nValPago',     '')::NUMERIC,
            NULLIF(mf.raw -> 'detalhes' ->> 'nValorMovCC',  '')::NUMERIC
        )                                                         AS valor_titulo_mov_ext,
        EXTRACT(YEAR  FROM TO_DATE(NULLIF(mf.raw -> 'detalhes' ->> 'dDtPagamento',''), 'DD/MM/YYYY'))::INT AS ano,
        EXTRACT(MONTH FROM TO_DATE(NULLIF(mf.raw -> 'detalhes' ->> 'dDtPagamento',''), 'DD/MM/YYYY'))::INT AS mes,
        'mov'::TEXT                                               AS mov_ou_extrato,
        (SELECT dep ->> 'cCodDepartamento'
           FROM jsonb_array_elements(
                    CASE WHEN jsonb_typeof(mf.raw -> 'departamentos') = 'array'
                         THEN mf.raw -> 'departamentos'
                         ELSE '[]'::JSONB END) AS dep
          LIMIT 1)                                                AS departamento_mov,
        NULL::TEXT                                                AS descricao_categoria_ext,
        NULL::TEXT                                                AS cliente_ext
    FROM %s.movimentos_financeiros mf
    WHERE mf.raw -> 'detalhes' ->> 'cGrupo' IN ('CONTA_CORRENTE_REC','CONTA_CORRENTE_PAG')
      AND NULLIF(mf.raw -> 'detalhes' ->> 'dDtPagamento','') IS NOT NULL
      AND EXTRACT(YEAR FROM TO_DATE(NULLIF(mf.raw -> 'detalhes' ->> 'dDtPagamento',''), 'DD/MM/YYYY'))
          < EXTRACT(YEAR FROM CURRENT_DATE)
),
cp_categorias AS (
    SELECT
        cp.empresa_id,
        cp.codigo_lancamento::TEXT                      AS id,
        cp.valor_documento,
        (cat_elem ->> 'valor')::NUMERIC                AS valor_categoria,
        (cat_elem ->> 'percentual')::NUMERIC           AS percentual_categoria,
        cat_elem ->> 'codigo_categoria'                AS codigo_categoria,
        'contas_a_pagar'::TEXT                         AS origem
    FROM %s.contas_pagar cp,
         LATERAL jsonb_array_elements(cp.raw -> 'categorias') AS cat_elem
    UNION ALL
    SELECT
        cr.empresa_id,
        cr.codigo_lancamento::TEXT,
        cr.valor_documento,
        (cat_elem ->> 'valor')::NUMERIC,
        (cat_elem ->> 'percentual')::NUMERIC,
        cat_elem ->> 'codigo_categoria',
        'contas_a_receber'::TEXT
    FROM %s.contas_receber cr,
         LATERAL jsonb_array_elements(cr.raw -> 'categorias') AS cat_elem
),
-- No máximo uma distribuição por (empresa, título).
--
-- Diferente de cp_categorias, cujos percentuais somam 100 e portanto rateiam o
-- valor, o valor_final NÃO aplica o percentual do departamento: duas linhas de
-- distribuição duplicariam o valor cheio. A deduplicação acontece AQUI, na CTE,
-- e não num LEFT JOIN LATERAL no consumidor: o Postgres não indexa CTE, então o
-- LATERAL vira laço aninhado varrendo a CTE inteira por linha de movimento.
-- Medido: 171 ms com hash join contra mais de 2 minutos com o LATERAL.
cp_distribuicao AS (
    SELECT DISTINCT ON (empresa_id, id) *
    FROM (
        SELECT
            cp.empresa_id,
            cp.codigo_lancamento::TEXT                     AS id,
            (dist_elem ->> 'nValDep')::NUMERIC             AS valor_distribuido,
            (dist_elem ->> 'nPerDep')::NUMERIC             AS percentual_distribuicao,
            dist_elem ->> 'cCodDep'                        AS codigo_departamento
        FROM %s.contas_pagar cp,
             LATERAL jsonb_array_elements(cp.raw -> 'distribuicao') AS dist_elem
        UNION ALL
        SELECT
            cr.empresa_id,
            cr.codigo_lancamento::TEXT,
            (dist_elem ->> 'nValDep')::NUMERIC,
            (dist_elem ->> 'nPerDep')::NUMERIC,
            dist_elem ->> 'cCodDep'
        FROM %s.contas_receber cr,
             LATERAL jsonb_array_elements(cr.raw -> 'distribuicao') AS dist_elem
    ) dist_todas
    ORDER BY empresa_id, id, codigo_departamento
),
-- Contratos: fallback de enriquecimento para lançamentos sem título em CP/CR.
--
-- Medido em produção antes de escrever isto: a categoria do contrato é IDÊNTICA à
-- que o extrato já traz em cCodCategoria em todas as linhas casadas, então o ganho
-- real aqui é departamento e cliente. codigo_categoria entra só como último recurso,
-- para o caso de cCodCategoria vir vazio.
--
-- No máximo um cabeçalho por (empresa, número de contrato). Hoje a consulta de
-- duplicatas não retorna nada, mas nada no schema garante isso — o UNIQUE é por
-- codigo_contrato_omie. Havendo duplicata, vence o contrato de código mais alto,
-- que é o mais recente.
ctr_cabecalho AS (
    SELECT DISTINCT ON (empresa_id, numero_contrato)
        empresa_id, numero_contrato, codigo_cliente, codigo_categoria,
        -- Na lista de seleção só porque é critério de desempate do ORDER BY.
        -- O DISTINCT ON aceita ordenar por coluna de fora, mas cp_distribuicao
        -- resolve o mesmo problema com SELECT *; manter as duas no mesmo formato.
        codigo_contrato_omie
    FROM %s.contratos
    WHERE numero_contrato IS NOT NULL AND numero_contrato <> ''
    ORDER BY empresa_id, numero_contrato, codigo_contrato_omie DESC
),
-- Mesma regra de cp_distribuicao: NÃO aplica o percentual do departamento, porque
-- duas linhas de rateio duplicariam o valor cheio. Uma só por contrato.
--
-- O guard de jsonb_typeof é obrigatório: contrato sem rateio traz 'departamentos'
-- ausente ou como objeto vazio, e jsonb_array_elements sobre não-array levanta
-- exceção, derrubando o REFRESH inteiro.
ctr_distribuicao AS (
    SELECT DISTINCT ON (empresa_id, numero_contrato) *
    FROM (
        SELECT
            ctr.empresa_id,
            ctr.numero_contrato,
            (dep_elem ->> 'nValDep')::NUMERIC              AS valor_distribuido,
            (dep_elem ->> 'nPerDep')::NUMERIC              AS percentual_distribuicao,
            dep_elem ->> 'cCodDep'                         AS codigo_departamento
        FROM %s.contratos ctr,
             LATERAL jsonb_array_elements(
                 CASE WHEN jsonb_typeof(ctr.raw -> 'departamentos') = 'array'
                      THEN ctr.raw -> 'departamentos'
                      ELSE '[]'::JSONB END) AS dep_elem
        WHERE ctr.numero_contrato IS NOT NULL AND ctr.numero_contrato <> ''
    ) dep_todas
    ORDER BY empresa_id, numero_contrato, codigo_departamento
),
-- Títulos já baixados HOJE. Existe só para o dia corrente, que é o único em que
-- realizado e previsto convivem: o dia tem provisões que já foram processadas e
-- outras que ainda não, e o usuário precisa da soma das duas.
--
-- Defensiva de propósito. Não foi possível confirmar em produção se o Omie tira a
-- provisão do extrato quando o título é baixado (o teste caiu num domingo, sem
-- movimento nenhum). Se tirar, este LEFT JOIN não casa nada e é inócuo; se não
-- tirar, é ele que impede a dupla contagem. Correto nos dois casos.
--
-- DISTINCT + LEFT JOIN, e não NOT EXISTS correlacionado, pelo mesmo motivo de
-- cp_distribuicao: o Postgres não indexa CTE, e o correlacionado viraria laço
-- aninhado varrendo a CTE inteira por linha de movimento.
titulos_baixados_hoje AS (
    SELECT DISTINCT empresa_id, codigo_titulo
    FROM movimentos_unificados
    WHERE mov_ou_extrato = 'mov'
      AND codigo_titulo IS NOT NULL
      AND codigo_titulo <> ''
      AND TO_DATE(NULLIF(data_pagamento,''), 'DD/MM/YYYY') = CURRENT_DATE
),
movimentos_processados AS (
    SELECT
        m.*,
        c.codigo_categoria                             AS categoria_join,
        c.percentual_categoria,
        c.origem,
        -- Precedência: distribuição do título, depois rateio do contrato, por último
        -- o departamento do próprio movimento. O contrato só entra onde não há título.
        COALESCE(d.codigo_departamento, ctrd.codigo_departamento, m.departamento_mov) AS codigo_departamento_join,
        d.percentual_distribuicao                      AS percentual_distribuicao_join,
        d.valor_distribuido                            AS valor_distribuido_join,
        cc.fluxo_caixa                                 AS conta_considerada,
        LEFT(COALESCE(c.codigo_categoria, m.codigo_categoria, ctrc.codigo_categoria), 4) AS cod_categoria_final_superior,
        cat_sup.descricao                              AS descricao_categoria_superior,
        COALESCE(c.codigo_categoria, m.codigo_categoria, ctrc.codigo_categoria) AS cod_categoria_final,
        COALESCE(c.percentual_categoria, 100)          AS percentual_cat_final,
        CASE
            WHEN c.origem = 'contas_a_receber'                                              THEN 'receita'
            WHEN c.origem = 'contas_a_pagar'                                                THEN 'despesa'
            WHEN c.origem IS NULL AND m.mov_ou_extrato = 'mov' AND UPPER(m.status_mov) = 'RECEBIDO' THEN 'receita'
            WHEN c.origem IS NULL AND m.mov_ou_extrato = 'mov' AND UPPER(m.status_mov) = 'PAGO'     THEN 'despesa'
            WHEN c.origem IS NULL AND m.mov_ou_extrato = 'ext' AND m.valor_titulo_mov_ext > 0        THEN 'receita'
            WHEN c.origem IS NULL AND m.mov_ou_extrato = 'ext' AND m.valor_titulo_mov_ext < 0        THEN 'despesa'
        END                                            AS receita_despesa,
        -- Transferência vira um 3º grupo, no mesmo nível de receita/despesa, em vez de
        -- ficar diluída dentro de um dos dois conforme o lado do caixa. ELSE despesa
        -- espelha o fallback de ajuste_receita_despesa logo abaixo, para os dois nunca
        -- divergirem num lançamento não classificado.
        CASE
            WHEN cat_sup.descricao = 'Transferência'                                        THEN 'transferencia'
            WHEN c.origem = 'contas_a_receber'                                              THEN 'receita'
            WHEN c.origem = 'contas_a_pagar'                                                THEN 'despesa'
            WHEN c.origem IS NULL AND m.mov_ou_extrato = 'mov' AND UPPER(m.status_mov) = 'RECEBIDO' THEN 'receita'
            WHEN c.origem IS NULL AND m.mov_ou_extrato = 'mov' AND UPPER(m.status_mov) = 'PAGO'     THEN 'despesa'
            WHEN c.origem IS NULL AND m.mov_ou_extrato = 'ext' AND m.valor_titulo_mov_ext > 0        THEN 'receita'
            WHEN c.origem IS NULL AND m.mov_ou_extrato = 'ext' AND m.valor_titulo_mov_ext < 0        THEN 'despesa'
            ELSE 'despesa'
        END                                            AS grupo_financeiro,
        -- ABS só no ext, cujo valor agora carrega sinal. O dashboard soma receita e
        -- despesa como grandezas positivas e separa pelo ajuste_receita_despesa.
        -- No mov o valor já é positivo, então o ramo fica idêntico ao anterior.
        CASE WHEN m.mov_ou_extrato = 'ext' THEN ABS(m.valor_titulo_mov_ext)
             ELSE m.valor_titulo_mov_ext END
            * COALESCE(c.percentual_categoria, 100) / 100.0 AS valor_final,
        CASE
            WHEN m.mov_ou_extrato = 'ext'                                                   THEN 1
            WHEN m.mov_ou_extrato = 'mov'
             AND m.grupo IN ('CONTA_CORRENTE_PAG','CONTA_CORRENTE_REC')                     THEN 1
            ELSE 0
        END                                            AS movimento_considerado,
        -- Fronteira temporal: passado vem do realizado (mov), futuro vem do previsto
        -- (ext). Sem isso, um pagamento agendado com data futura no mov somaria em
        -- duplicidade com a provisão correspondente do extrato.
        --
        -- O DIA CORRENTE é a exceção, e vem dos dois ramos. Antes ele era tratado
        -- como futuro puro (mov < hoje, ext >= hoje): uma baixa feita hoje não era
        -- elegível por nenhum dos dois lados — tinha saído do previsto e ainda não
        -- valia como passado — e só reaparecia no dia seguinte. Agora o dia soma o
        -- que já foi processado (mov) com o que ainda não foi (ext), e a provisão
        -- de hoje só entra se o título não tiver sido baixado hoje.
        --
        -- Limites conhecidos, a verificar com movimento real em dia útil:
        --   · lançamento sem título (tarifa, transferência, avulso) não tem chave
        --     para casar — se a provisão sobreviver à baixa, duplica no dia;
        --   · baixa parcial exclui a provisão inteira, subestimando o saldo aberto.
        CASE
            WHEN m.mov_ou_extrato = 'mov'
             AND TO_DATE(NULLIF(m.data_pagamento,''), 'DD/MM/YYYY') <= CURRENT_DATE THEN 1
            WHEN m.mov_ou_extrato = 'ext'
             AND TO_DATE(NULLIF(m.data_pagamento,''), 'DD/MM/YYYY') >  CURRENT_DATE THEN 1
            WHEN m.mov_ou_extrato = 'ext'
             AND TO_DATE(NULLIF(m.data_pagamento,''), 'DD/MM/YYYY') =  CURRENT_DATE
             AND bh.codigo_titulo IS NULL                                           THEN 1
            ELSE 0
        END                                            AS considerar_mov_ext,
        -- O extrato traz cDesCategoria e cRazCliente prontos; servem de fallback
        -- quando a categoria ou o cliente ainda não foram sincronizados.
        --
        -- Transferência ganha uma categoria final SINTÉTICA por direção: o Omie não
        -- distingue entrada de saída por categoria (as duas chegam com o mesmo nome,
        -- "Transf. Inter Empresas/Contas"), então a distinção reaproveita a mesma
        -- condição de direção usada em ajuste_receita_despesa. Repetida aqui, e não
        -- lida por alias, porque o Postgres não permite uma expressão do SELECT
        -- referenciar o alias de outra do mesmo nível.
        CASE
            WHEN cat_sup.descricao = 'Transferência' AND (
                     c.origem = 'contas_a_receber'
                  OR (c.origem IS NULL AND m.mov_ou_extrato = 'mov' AND UPPER(m.status_mov) = 'RECEBIDO')
                  OR (c.origem IS NULL AND m.mov_ou_extrato = 'ext' AND m.valor_titulo_mov_ext > 0)
                 ) THEN 'Entrada de Transferência'
            WHEN cat_sup.descricao = 'Transferência'                                      THEN 'Saída de Transferência'
            ELSE COALESCE(cat_final.descricao, m.descricao_categoria_ext)
        END                                            AS descricao_categoria_final,
        -- Título usa a distribuição de contas_pagar/receber; lançamento avulso usa o
        -- array departamentos do próprio movimento.
        CASE
            WHEN COALESCE(d.codigo_departamento, ctrd.codigo_departamento, m.departamento_mov) IS NULL THEN 'Sem departamento'
            ELSE dept.descricao
        END                                            AS departamento_final,
        COALESCE(cli.nome_fantasia, m.cliente_ext, 'Cliente não informado') AS cliente_final,
        emp.nome                                       AS nome_empresa,
        CASE
            WHEN c.origem = 'contas_a_receber'                                              THEN 1
            WHEN c.origem = 'contas_a_pagar'                                                THEN 2
            WHEN c.origem IS NULL AND m.mov_ou_extrato = 'mov' AND UPPER(m.status_mov) = 'RECEBIDO' THEN 1
            WHEN c.origem IS NULL AND m.mov_ou_extrato = 'mov' AND UPPER(m.status_mov) = 'PAGO'     THEN 2
            WHEN c.origem IS NULL AND m.mov_ou_extrato = 'ext' AND m.valor_titulo_mov_ext > 0        THEN 1
            WHEN c.origem IS NULL AND m.mov_ou_extrato = 'ext' AND m.valor_titulo_mov_ext < 0        THEN 2
            ELSE 2
        END                                            AS ajuste_receita_despesa
    FROM movimentos_unificados m
    LEFT JOIN cp_categorias   c    ON m.codigo_titulo = c.id   AND m.empresa_id = c.empresa_id
    -- cp_distribuicao já vem deduplicada por (empresa, título), então este join
    -- não multiplica linhas. Hash join, não laço aninhado.
    LEFT JOIN cp_distribuicao d    ON m.codigo_titulo = d.id   AND m.empresa_id = d.empresa_id
    -- Deduplicação do dia corrente. Já vem DISTINCT por (empresa, título), então
    -- não multiplica linhas. Só é consultada no ramo ext de hoje.
    LEFT JOIN titulos_baixados_hoje bh ON m.codigo_titulo = bh.codigo_titulo
                                  AND m.empresa_id = bh.empresa_id
    -- Contrato só entra onde NÃO há título: a condição c.origem IS NULL está no ON,
    -- não num WHERE, para não transformar o LEFT JOIN em filtro de linhas. Ambas as
    -- CTEs vêm deduplicadas por (empresa, número de contrato), então nenhum destes
    -- dois joins multiplica linhas — se multiplicasse, o valor do lançamento seria
    -- contado duas vezes e os totais da view subiriam em silêncio.
    LEFT JOIN ctr_cabecalho   ctrc ON m.numero_contrato = ctrc.numero_contrato
                                  AND m.empresa_id = ctrc.empresa_id
                                  AND c.origem IS NULL
    LEFT JOIN ctr_distribuicao ctrd ON m.numero_contrato = ctrd.numero_contrato
                                  AND m.empresa_id = ctrd.empresa_id
                                  AND c.origem IS NULL
    LEFT JOIN %s.contas_correntes cc
           ON cc.codigo_conta_corrente::TEXT = m.codigo_conta_corrente
          AND cc.empresa_id = m.empresa_id
    LEFT JOIN categorias_processadas cat_sup
           ON LEFT(COALESCE(c.codigo_categoria, m.codigo_categoria, ctrc.codigo_categoria), 4) = cat_sup.codigo
          AND cat_sup.empresa_id = m.empresa_id
    LEFT JOIN categorias_processadas cat_final
           ON COALESCE(c.codigo_categoria, m.codigo_categoria, ctrc.codigo_categoria) = cat_final.codigo
          AND cat_final.empresa_id = m.empresa_id
    LEFT JOIN %s.departamentos dept
           ON COALESCE(d.codigo_departamento, ctrd.codigo_departamento, m.departamento_mov) = dept.codigo
          AND dept.empresa_id = m.empresa_id
    LEFT JOIN %s.clientes cli
           ON cli.codigo_cliente_omie::TEXT = COALESCE(m.codigo_cliente, ctrc.codigo_cliente::TEXT)
          AND cli.empresa_id = m.empresa_id
    LEFT JOIN _etl.empresas emp
           ON emp.id = m.empresa_id
)
SELECT
    -- Identificador sintético exigido pelo REFRESH ... CONCURRENTLY, que precisa de
    -- um índice único para diferenciar as linhas. A view não tem chave natural no
    -- grão de movimento: uma baixa pode gerar N linhas via rateio de categoria.
    ROW_NUMBER() OVER ()                           AS mv_id,
    empresa_id, nome_empresa, codigo_conta_corrente, codigo_cliente,
    codigo_titulo, numero_contrato, grupo, data_pagamento, data_previsao, codigo_categoria,
    status_mov, valor_titulo_mov_ext, ano, mes, mov_ou_extrato,
    categoria_join, percentual_categoria, origem, codigo_departamento_join,
    percentual_distribuicao_join, valor_distribuido_join, conta_considerada,
    cod_categoria_final_superior, cod_categoria_final, percentual_cat_final,
    receita_despesa, grupo_financeiro, ajuste_receita_despesa, valor_final,
    movimento_considerado, considerar_mov_ext,
    descricao_categoria_superior, descricao_categoria_final,
    departamento_final, cliente_final
FROM movimentos_processados
WHERE movimento_considerado = 1 AND considerar_mov_ext = 1
WITH NO DATA`,
			safe,           // matvw_gerencial_historico
			safe,           // categorias_processadas: categorias
			safe,           // movimentos_financeiros (sem ramo ext: extrato só tem futuro)
			safe, safe,     // cp_categorias: contas_pagar, contas_receber
			safe, safe,     // cp_distribuicao: contas_pagar, contas_receber
			safe,           // ctr_cabecalho: contratos
			safe,           // ctr_distribuicao: contratos
			safe,           // movimentos_processados: contas_correntes
			safe,           // movimentos_processados: departamentos
			safe,           // movimentos_processados: clientes
		),

		// Índices: historico (dataset grande — ano é filtro primário)
		// Índice ÚNICO: pré-requisito do REFRESH ... CONCURRENTLY.
		fmt.Sprintf("CREATE UNIQUE INDEX IF NOT EXISTS idx_%s_hist_mvid ON %s.matvw_gerencial_historico (mv_id)", schemaName, safe),
		fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_%s_hist_ano ON %s.matvw_gerencial_historico (ano)", schemaName, safe),
		fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_%s_hist_ano_mes ON %s.matvw_gerencial_historico (ano, mes)", schemaName, safe),
		fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_%s_hist_receita ON %s.matvw_gerencial_historico (receita_despesa)", schemaName, safe),
		fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_%s_hist_categoria ON %s.matvw_gerencial_historico (cod_categoria_final)", schemaName, safe),
		fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_%s_hist_empresa ON %s.matvw_gerencial_historico (empresa_id)", schemaName, safe),
	}
}

// DropSchema remove completamente o schema de um tenant (chamado pelo deletion job).
func (p *Provisioner) DropSchema(ctx context.Context, schemaName string) error {
	safe := pgx.Identifier{schemaName}.Sanitize()
	_, err := p.pool.Exec(ctx, fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", safe))
	if err != nil {
		return fmt.Errorf("db.Provisioner.DropSchema [%s]: %w", schemaName, err)
	}
	// Remove entrada de versão ao dropar o schema
	_, _ = p.pool.Exec(ctx, `DELETE FROM _etl.schema_versions WHERE schema_name = $1`, schemaName)
	return nil
}
