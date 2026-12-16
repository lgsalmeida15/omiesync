package dados

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

/*
Ajuste de Saldo: o saldo inicial de cada conta corrente, lançado como uma
categoria de Transferência na aba Resultado, no mês da data desse saldo.

Origem: contas_correntes.saldo_inicial (cadastro do Omie) e a data em
raw->>'saldo_data' (dd/mm/aaaa), que o ETL grava no raw mas não em coluna.
Conta sem data ou com data fora do formato fica de fora — sem data não há mês
em que lançar.

O valor vai COM SINAL: conta aberta no negativo é um ajuste que reduz o
resultado. Por isso a linha é de transferência e nunca "Saída de
Transferência": a regra de sinal do rodapé (despesa e saída subtraem) somaria o
valor como veio, e é o próprio sinal que decide.

O lançamento entra só no mês dele, e o ACUMULADO da tela, que parte do saldo
real de 1º de janeiro e vai somando o resultado, o carrega para os meses
seguintes — é o que faz o acumulado bater com o saldo real do mês seguinte, que
já inclui a conta.

Não sai da view materializada porque não é movimento: é cadastro. Por isso os
filtros são traduzidos aqui, pelo significado, como em buildFiltroInadimplencia.
*/

// CategoriaAjusteSaldo é o nome da categoria criada pelo sistema, nos níveis de
// categoria superior e final. O frontend reconhece a linha por este nome para
// colori-la pelo sinal.
const CategoriaAjusteSaldo = "Ajuste de Saldo"

// buildFiltroAjusteSaldo devolve o WHERE da consulta do ajuste, ou incluir=false
// quando o recorte pedido não tem como conter um saldo de conta:
//
//   - departamento e cliente são dimensões do lançamento, e o ajuste não tem;
//   - incluir categorias é recorte, e o ajuste só entra se for uma delas;
//   - excluir a categoria tira o ajuste, como qualquer outra;
//   - trilha só "previsto": o saldo inicial é fato, não provisão.
//
// $1 é sempre o ano da data do saldo.
func buildFiltroAjusteSaldo(p DashboardParams) (where string, args []any, incluir bool) {
	if len(p.Departamentos) > 0 || p.Cliente != "" {
		return "", nil, false
	}
	if len(p.Categorias) > 0 && !slices.Contains(p.Categorias, CategoriaAjusteSaldo) {
		return "", nil, false
	}
	if slices.Contains(p.CategoriasExcluir, CategoriaAjusteSaldo) {
		return "", nil, false
	}
	if fontes := trilhasParaFonte(p.Trilhas); fontes != nil && !slices.Contains(fontes, "mov") {
		return "", nil, false
	}

	conds := []string{
		"e.deleted_at IS NULL",
		"d.saldo_data IS NOT NULL",
		"EXTRACT(YEAR FROM d.saldo_data) = $1",
		"COALESCE(cc.saldo_inicial, 0) <> 0",
	}
	args = []any{p.Ano}
	add := func(cond string, val any) {
		args = append(args, val)
		conds = append(conds, fmt.Sprintf(cond, len(args)))
	}

	if p.OcultarNaoConsideradas {
		// Mesmo critério de condContaConsiderada, sobre a marca do cadastro.
		conds = append(conds, "UPPER(TRIM(COALESCE(cc.fluxo_caixa, ''))) <> 'N'")
	}
	if len(p.Empresas) > 0 {
		add("cc.empresa_id::text = ANY($%d)", p.Empresas)
	}
	if len(p.ContasCorrentes) > 0 {
		add("cc.codigo_conta_corrente::text = ANY($%d)", p.ContasCorrentes)
	}

	return strings.Join(conds, "\n\t\t  AND "), args, true
}

// queryAjusteSaldo devolve uma linha do pivô por conta corrente (no nível de
// cliente, que é o que identifica a origem do valor), com o saldo inicial no
// mês da data do saldo.
func queryAjusteSaldo(ctx context.Context, pool *pgxpool.Pool, safe string, p DashboardParams) ([]PivotLinha, error) {
	where, args, incluir := buildFiltroAjusteSaldo(p)
	if !incluir {
		return nil, nil
	}

	sql := fmt.Sprintf(`
		SELECT
			COALESCE(NULLIF(cc.descricao, ''), 'Conta ' || cc.codigo_conta_corrente) AS conta,
			EXTRACT(MONTH FROM d.saldo_data)::int                                      AS mes,
			SUM(cc.saldo_inicial)::float8                                              AS valor
		FROM %s.contas_correntes cc
		JOIN _etl.empresas e ON e.id = cc.empresa_id
		CROSS JOIN LATERAL (
			SELECT CASE WHEN cc.raw ->> 'saldo_data' ~ '^\d{2}/\d{2}/\d{4}$'
			            THEN TO_DATE(cc.raw ->> 'saldo_data', 'DD/MM/YYYY') END AS saldo_data
		) AS d
		WHERE %s
		GROUP BY 1, 2
		ORDER BY 1, 2
	`, safe, where)

	rows, err := pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("dados.queryAjusteSaldo: %w", err)
	}
	defer rows.Close()

	porConta := map[string]*PivotLinha{}
	var ordem []string
	for rows.Next() {
		var conta string
		var mes int
		var valor float64
		if err := rows.Scan(&conta, &mes, &valor); err != nil {
			return nil, fmt.Errorf("dados.queryAjusteSaldo scan: %w", err)
		}
		if mes < 1 || mes > totalMeses {
			continue
		}
		l, ok := porConta[conta]
		if !ok {
			l = &PivotLinha{
				Tipo:              "transferencia",
				CategoriaSuperior: CategoriaAjusteSaldo,
				CategoriaFinal:    CategoriaAjusteSaldo,
				Cliente:           conta,
			}
			porConta[conta] = l
			ordem = append(ordem, conta)
		}
		l.Meses[mes-1] += valor
		l.Total += valor
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("dados.queryAjusteSaldo rows: %w", err)
	}

	linhas := make([]PivotLinha, 0, len(ordem))
	for _, conta := range ordem {
		linhas = append(linhas, *porConta[conta])
	}
	return linhas, nil
}
