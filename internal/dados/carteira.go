package dados

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/zerolog/log"
)

/*
 * Aba Carteira — posição de caixa por conta corrente.
 *
 * Responde a duas perguntas que nenhuma outra aba responde:
 *   1. quanto cada conta tem hoje, e quanto deve ter no fim do mês;
 *   2. como o caixa andou dia a dia dentro do mês.
 *
 * Fontes:
 *   saldo_por_contas  → âncora: saldo REAL de cada conta no dia 1 do mês,
 *                       direto do Omie. Mesma âncora do Fluxo de Caixa e da
 *                       Visão Geral (ver aberturaDoMes), para as três não
 *                       discordarem sobre a abertura do mesmo mês.
 *   matvw_gerencial_* → movimento: a view já unifica extrato (previsto) e
 *                       movimentos_financeiros (realizado), já aplica o corte
 *                       de dupla contagem (considerar_mov_ext) e já carrega
 *                       todas as dimensões dos filtros globais. Ler extrato
 *                       cru aqui faria a Carteira responder a um recorte
 *                       diferente do das outras abas, sem erro visível.
 *
 * A direção do lançamento sai de ajuste_receita_despesa (1 = entrada,
 * 2 = saída) e não de grupo_financeiro: para saldo de conta, transferência
 * entre contas é entrada numa e saída na outra — ignorá-la deixaria o saldo
 * errado em ambas.
 *
 * Inadimplência fica DE FORA de propósito. O título vencido e não pago não tem
 * conta corrente nem dia dentro deste mês: somá-lo ao consolidado faria o total
 * deixar de bater com a soma das contas e com a soma dos dias, que é
 * exatamente a conferência que esta aba existe para permitir.
 */

// CarteiraConta é a posição de uma conta corrente no mês selecionado.
type CarteiraConta struct {
	CodigoContaCorrente string `json:"codigo_conta_corrente"`
	Descricao           string `json:"descricao"`
	EmpresaID           string `json:"empresa_id"`
	NomeEmpresa         string `json:"nome_empresa"`

	// SaldoInicial é o saldo real da conta no dia 1 do mês (saldo_por_contas).
	// Zero quando a conta ainda não foi sincronizada naquele mês — AncoraReal
	// distingue os dois casos, para a tela não apresentar ausência de dado como
	// conta zerada.
	SaldoInicial float64 `json:"saldo_inicial"`
	AncoraReal   bool    `json:"ancora_real"`

	EntradasRealizadas float64 `json:"entradas_realizadas"`
	SaidasRealizadas   float64 `json:"saidas_realizadas"`
	EntradasPrevistas  float64 `json:"entradas_previstas"`
	SaidasPrevistas    float64 `json:"saidas_previstas"`

	// SaldoAtual   = inicial + realizado do mês.
	// SaldoPrevisto = SaldoAtual + o que ainda deve entrar e sair até o fim do mês.
	SaldoAtual    float64 `json:"saldo_atual"`
	SaldoPrevisto float64 `json:"saldo_previsto"`
}

// CarteiraDia é uma linha da tabela intradia: o movimento consolidado de um dia
// e o saldo que ele deixa.
type CarteiraDia struct {
	Dia  int    `json:"dia"`
	Data string `json:"data"` // DD/MM/YYYY

	Entradas float64 `json:"entradas"`
	Saidas   float64 `json:"saidas"`
	Liquido  float64 `json:"liquido"`

	// SaldoAcumulado é o saldo consolidado ao FIM do dia: abertura do mês mais
	// o líquido de todos os dias até este, inclusive. Calculado no servidor
	// porque a mesma escada aparece no gráfico e na tabela — derivar na tela
	// abriria espaço para as duas divergirem por arredondamento.
	SaldoAcumulado float64 `json:"saldo_acumulado"`

	// Realizado é verdadeiro quando o dia tem ao menos um movimento de conta
	// corrente — dinheiro que de fato se moveu. O dia corrente costuma ter os
	// dois (baixas já processadas e provisões ainda não), e é por isso que o
	// critério é "tem algum realizado", e não "é só realizado": do contrário
	// hoje apareceria como projeção. A tela usa isso para tracejar o trecho
	// futuro do gráfico e marcar as linhas previstas da tabela.
	Realizado bool `json:"realizado"`
}

type CarteiraResumo struct {
	SaldoInicial float64 `json:"saldo_inicial"`

	EntradasRealizadas float64 `json:"entradas_realizadas"`
	SaidasRealizadas   float64 `json:"saidas_realizadas"`
	EntradasPrevistas  float64 `json:"entradas_previstas"`
	SaidasPrevistas    float64 `json:"saidas_previstas"`

	// Variacao é o líquido já realizado no mês — o que explica a distância
	// entre SaldoInicial e SaldoAtual.
	Variacao      float64 `json:"variacao"`
	SaldoAtual    float64 `json:"saldo_atual"`
	SaldoPrevisto float64 `json:"saldo_previsto"`
}

type CarteiraResponse struct {
	Ano    int             `json:"ano"`
	Mes    int             `json:"mes"`
	Contas []CarteiraConta `json:"contas"`
	Dias   []CarteiraDia   `json:"dias"`
	Resumo CarteiraResumo  `json:"resumo"`

	/*
	 * AncoraAplicavel diz se os saldos partem da posição real das contas ou do
	 * zero. Mesmo critério das outras abas (ver ancoraAplicavel): filtro de
	 * categoria, departamento ou cliente recorta o movimento, mas saldo_por_contas
	 * não sabe responder a esse recorte.
	 *
	 * Quando falso os saldos continuam corretos como ACUMULADO DO RECORTE —
	 * muda a pergunta que respondem, e a tela precisa disso para trocar o
	 * rótulo em vez de apresentar um acumulado filtrado como posição de caixa.
	 */
	AncoraAplicavel bool `json:"ancora_aplicavel"`
}

// QueryCarteira monta a aba Carteira: posição por conta e movimento diário do
// mês selecionado.
func QueryCarteira(ctx context.Context, pool *pgxpool.Pool, p DashboardParams) (*CarteiraResponse, error) {
	schema, err := schemaForGrupo(ctx, pool, p.GrupoID)
	if err != nil {
		return nil, err
	}
	safe := pgx.Identifier{schema}.Sanitize()

	mes := p.Mes
	if mes < 1 || mes > 12 {
		mes = int(time.Now().Month())
	}

	resp := &CarteiraResponse{
		Ano:             p.Ano,
		Mes:             mes,
		Contas:          []CarteiraConta{},
		Dias:            []CarteiraDia{},
		AncoraAplicavel: ancoraAplicavel(p),
	}

	// ── Movimento por conta ──────────────────────────────────────────────────
	contas, err := queryCarteiraPorConta(ctx, pool, safe, p, mes)
	if err != nil {
		if isViewNaoPopulada(err) {
			return nil, ErrViewNaoPopulada
		}
		return nil, fmt.Errorf("dados.QueryCarteira contas: %w", err)
	}

	// ── Âncora: saldo real de cada conta no dia 1 do mês ─────────────────────
	//
	// Degrada em silêncio, como no Fluxo de Caixa: o movimento do mês é o dado
	// principal da aba e não pode cair porque a âncora não sincronizou.
	var saldos map[string]float64
	if resp.AncoraAplicavel {
		saldos, err = querySaldoPorContaDoMes(ctx, pool, safe, p, mes)
		if err != nil {
			log.Warn().Err(err).
				Str("grupo_id", p.GrupoID).
				Msg("dados: saldo inicial por conta indisponível; carteira segue sem âncora")
			resp.AncoraAplicavel = false
			saldos = nil
		}
	}

	resp.Resumo = consolidarContas(contas, saldos)
	resp.Contas = contas

	// ── Movimento diário ─────────────────────────────────────────────────────
	dias, err := queryCarteiraPorDia(ctx, pool, safe, p, mes)
	if err != nil {
		if isViewNaoPopulada(err) {
			return nil, ErrViewNaoPopulada
		}
		return nil, fmt.Errorf("dados.QueryCarteira dias: %w", err)
	}

	aplicarEscadaDeSaldo(dias, resp.Resumo.SaldoInicial)
	resp.Dias = dias

	return resp, nil
}

/*
consolidarContas aplica a âncora a cada conta e soma o resumo do grupo.

Puro de propósito: é a aritmética que faz a aba fechar — o total do resumo
precisa ser exatamente a soma das contas, e a última linha da tabela diária
precisa cair no saldo previsto do resumo. Com a consulta misturada aqui dentro
essa regra só seria verificável com banco de pé.

Modifica contas no lugar: o chamador devolve a mesma fatia na resposta.
*/
func consolidarContas(contas []CarteiraConta, saldos map[string]float64) CarteiraResumo {
	var r CarteiraResumo

	for i := range contas {
		c := &contas[i]

		// Ausência de linha em saldo_por_contas não é saldo zero: é saldo
		// desconhecido. AncoraReal carrega essa diferença até a tela.
		if saldo, ok := saldos[chaveSaldo(c.EmpresaID, c.CodigoContaCorrente)]; ok {
			c.SaldoInicial = saldo
			c.AncoraReal = true
		}
		c.SaldoAtual = c.SaldoInicial + c.EntradasRealizadas - c.SaidasRealizadas
		c.SaldoPrevisto = c.SaldoAtual + c.EntradasPrevistas - c.SaidasPrevistas

		r.SaldoInicial += c.SaldoInicial
		r.EntradasRealizadas += c.EntradasRealizadas
		r.SaidasRealizadas += c.SaidasRealizadas
		r.EntradasPrevistas += c.EntradasPrevistas
		r.SaidasPrevistas += c.SaidasPrevistas
	}

	r.Variacao = r.EntradasRealizadas - r.SaidasRealizadas
	r.SaldoAtual = r.SaldoInicial + r.Variacao
	r.SaldoPrevisto = r.SaldoAtual + r.EntradasPrevistas - r.SaidasPrevistas

	return r
}

// aplicarEscadaDeSaldo preenche SaldoAcumulado dia a dia, partindo da abertura
// do mês e não do zero: é o que torna a última linha da tabela igual ao
// SaldoPrevisto do resumo — a conferência que esta aba existe para permitir.
func aplicarEscadaDeSaldo(dias []CarteiraDia, abertura float64) {
	acumulado := abertura
	for i := range dias {
		acumulado += dias[i].Liquido
		dias[i].SaldoAcumulado = acumulado
	}
}

// chaveSaldo identifica uma conta corrente de forma única no grupo: o código do
// Omie só é único DENTRO da empresa, e um grupo tem várias.
func chaveSaldo(empresaID, codigoConta string) string {
	return empresaID + "|" + codigoConta
}

// queryCarteiraPorConta agrega o movimento do mês por conta corrente.
//
// A descrição vem de contas_correntes por LEFT JOIN: a matvw carrega só o
// código. Conta sem cadastro sincronizado cai no fallback em vez de sumir da
// lista — o movimento dela existe e precisa aparecer no total.
func queryCarteiraPorConta(ctx context.Context, pool *pgxpool.Pool, safe string, p DashboardParams, mes int) ([]CarteiraConta, error) {
	where, args := buildFiltro(p, nivelTodos)
	args = append(args, mes)

	// A agregação vem numa CTE e o cadastro entra só depois, por LEFT JOIN.
	// Juntar as duas no mesmo nível tornaria empresa_id e codigo_conta_corrente
	// ambíguos — as duas relações têm as duas colunas —, e o WHERE que
	// buildFiltro monta usa nomes sem qualificação, compartilhados com as
	// outras abas.
	sql := fmt.Sprintf(`
		WITH mov AS (
			SELECT
				codigo_conta_corrente,
				empresa_id,
				MAX(nome_empresa) AS nome_empresa,
				COALESCE(SUM(CASE WHEN ajuste_receita_despesa = 1 AND mov_ou_extrato = 'mov' THEN valor_final ELSE 0 END), 0) AS entradas_realizadas,
				COALESCE(SUM(CASE WHEN ajuste_receita_despesa = 2 AND mov_ou_extrato = 'mov' THEN valor_final ELSE 0 END), 0) AS saidas_realizadas,
				COALESCE(SUM(CASE WHEN ajuste_receita_despesa = 1 AND mov_ou_extrato = 'ext' THEN valor_final ELSE 0 END), 0) AS entradas_previstas,
				COALESCE(SUM(CASE WHEN ajuste_receita_despesa = 2 AND mov_ou_extrato = 'ext' THEN valor_final ELSE 0 END), 0) AS saidas_previstas
			FROM %s.%s
			WHERE %s
			  AND mes = $%d
			  AND codigo_conta_corrente IS NOT NULL
			GROUP BY codigo_conta_corrente, empresa_id
		)
		SELECT
			mov.codigo_conta_corrente,
			COALESCE(NULLIF(cc.descricao, ''), 'Conta ' || mov.codigo_conta_corrente) AS descricao,
			mov.empresa_id::text,
			COALESCE(mov.nome_empresa, '')                                            AS nome_empresa,
			mov.entradas_realizadas, mov.saidas_realizadas,
			mov.entradas_previstas,  mov.saidas_previstas
		FROM mov
		LEFT JOIN %s.contas_correntes cc
		       ON cc.empresa_id = mov.empresa_id
		      AND cc.codigo_conta_corrente::text = mov.codigo_conta_corrente
		ORDER BY nome_empresa, descricao
	`, safe, viewName(p.Ano), where, len(args), safe)

	rows, err := pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []CarteiraConta{}
	for rows.Next() {
		var c CarteiraConta
		if err := rows.Scan(
			&c.CodigoContaCorrente, &c.Descricao, &c.EmpresaID, &c.NomeEmpresa,
			&c.EntradasRealizadas, &c.SaidasRealizadas,
			&c.EntradasPrevistas, &c.SaidasPrevistas,
		); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// queryCarteiraPorDia agrega o movimento do mês por dia.
//
// Só entram linhas com data de pagamento: sem data não há dia em que colocar o
// lançamento, e ele distorceria a escada do saldo.
func queryCarteiraPorDia(ctx context.Context, pool *pgxpool.Pool, safe string, p DashboardParams, mes int) ([]CarteiraDia, error) {
	where, args := buildFiltro(p, nivelTodos)
	args = append(args, mes)

	sql := fmt.Sprintf(`
		SELECT
			EXTRACT(DAY FROM TO_DATE(data_pagamento, 'DD/MM/YYYY'))::INT AS dia,
			data_pagamento,
			COALESCE(SUM(CASE WHEN ajuste_receita_despesa = 1 THEN valor_final ELSE 0 END), 0) AS entradas,
			COALESCE(SUM(CASE WHEN ajuste_receita_despesa = 2 THEN valor_final ELSE 0 END), 0) AS saidas,
			BOOL_OR(mov_ou_extrato = 'mov')                                                    AS realizado
		FROM %s.%s
		WHERE %s
		  AND mes = $%d
		  AND NULLIF(data_pagamento, '') IS NOT NULL
		GROUP BY dia, data_pagamento
		ORDER BY dia
	`, safe, viewName(p.Ano), where, len(args))

	rows, err := pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []CarteiraDia{}
	for rows.Next() {
		var d CarteiraDia
		if err := rows.Scan(&d.Dia, &d.Data, &d.Entradas, &d.Saidas, &d.Realizado); err != nil {
			return nil, err
		}
		d.Liquido = d.Entradas - d.Saidas
		out = append(out, d)
	}
	return out, rows.Err()
}

/*
querySaldoPorContaDoMes devolve o saldo real de cada conta no dia 1 do mês,
indexado por chaveSaldo(empresa, conta).

Espelha querySaldoMensalContasCorrentes (que soma tudo num número por mês), com
duas diferenças: recorta um mês só e NÃO agrega as contas — a aba precisa da
posição conta a conta.

O corte por cc.fluxo_caixa = 'S' é o mesmo da outra consulta, de propósito: se
a Carteira somasse contas que o resto do produto não soma, o saldo dela nunca
bateria com o da Visão Geral.
*/
func querySaldoPorContaDoMes(ctx context.Context, pool *pgxpool.Pool, safe string, p DashboardParams, mes int) (map[string]float64, error) {
	args := []any{p.GrupoID, p.Ano, mes}

	empresaFilter := ""
	if len(p.Empresas) > 0 {
		empresaFilter = fmt.Sprintf(" AND e.id::text = ANY($%d)", len(args)+1)
		args = append(args, p.Empresas)
	}
	ccFilter := ""
	if len(p.ContasCorrentes) > 0 {
		ccFilter = fmt.Sprintf(" AND spc.codigo_conta_corrente::text = ANY($%d)", len(args)+1)
		args = append(args, p.ContasCorrentes)
	}

	sql := fmt.Sprintf(`
		SELECT spc.empresa_id::text,
		       spc.codigo_conta_corrente::text,
		       COALESCE(SUM(spc.saldo_atual), 0) AS saldo
		FROM %s.saldo_por_contas spc
		JOIN %s.contas_correntes cc ON cc.empresa_id = spc.empresa_id
		                            AND cc.codigo_conta_corrente = spc.codigo_conta_corrente
		JOIN _etl.empresas e ON e.id = spc.empresa_id
		WHERE e.grupo_id = $1
		  AND e.deleted_at IS NULL
		  AND cc.fluxo_caixa = 'S'
		  AND EXTRACT(YEAR  FROM spc.data_referencia) = $2
		  AND EXTRACT(MONTH FROM spc.data_referencia) = $3
		  %s%s
		GROUP BY spc.empresa_id, spc.codigo_conta_corrente
	`, safe, safe, empresaFilter, ccFilter)

	rows, err := pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("dados.querySaldoPorContaDoMes: %w", err)
	}
	defer rows.Close()

	out := map[string]float64{}
	for rows.Next() {
		var empresaID, conta string
		var saldo float64
		if err := rows.Scan(&empresaID, &conta, &saldo); err != nil {
			return nil, fmt.Errorf("dados.querySaldoPorContaDoMes: %w", err)
		}
		out[chaveSaldo(empresaID, conta)] = saldo
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("dados.querySaldoPorContaDoMes: %w", err)
	}
	return out, nil
}
