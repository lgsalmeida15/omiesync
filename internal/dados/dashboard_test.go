package dados

import (
	"strings"
	"testing"
)

// buildFiltro alimenta TODAS as abas do dashboard — visão geral, resultado, fluxo
// de caixa e as duas de contas. Um erro aqui não quebra a tela: ela mostra números
// errados em silêncio, que é pior. Daí o teste.

func TestBuildFiltro_AnoSempreEmPrimeiro(t *testing.T) {
	where, args := buildFiltro(DashboardParams{Ano: 2026}, nivelTodos)

	if !strings.Contains(where, "ano = $1") {
		t.Errorf("ano deveria ser o primeiro placeholder; where = %q", where)
	}
	if len(args) != 1 || args[0] != 2026 {
		t.Errorf("args = %v, esperado [2026]", args)
	}
}

// A categoria filtrada é a FINAL. A superior agrupa demais: marcar "Transferência"
// levava junto todas as finais abaixo dela.
func TestBuildFiltro_CategoriaUsaFinalNaoSuperior(t *testing.T) {
	where, _ := buildFiltro(DashboardParams{
		Ano:        2026,
		Categorias: []string{"Vendas"},
	}, nivelTodos)

	if !strings.Contains(where, "descricao_categoria_final") {
		t.Errorf("filtro deveria usar a categoria final; where = %q", where)
	}
	if strings.Contains(where, "descricao_categoria_superior") {
		t.Errorf("filtro não deveria mais citar a categoria superior; where = %q", where)
	}
}

func TestBuildFiltro_ExclusaoUsaFinalENegativa(t *testing.T) {
	where, args := buildFiltro(DashboardParams{
		Ano:               2026,
		CategoriasExcluir: []string{"Transf. Inter Empresas/Contas"},
	}, nivelTodos)

	if !strings.Contains(where, "NOT (COALESCE(descricao_categoria_final") {
		t.Errorf("exclusão deveria negar sobre a categoria final; where = %q", where)
	}
	// COALESCE porque categoria nula não pode escapar da exclusão por ser nula.
	if !strings.Contains(where, "COALESCE") {
		t.Errorf("exclusão precisa de COALESCE para alcançar nulos; where = %q", where)
	}
	if len(args) != 2 {
		t.Errorf("esperado ano + lista de exclusão, veio %d args", len(args))
	}
}

// A cascata existe para que marcar um filtro não esvazie a lista do seguinte. Cada
// nível só aplica os filtros anteriores a ele.
func TestBuildFiltro_CascataRespeitaNivel(t *testing.T) {
	p := DashboardParams{
		Ano:             2026,
		Empresas:        []string{"e1"},
		ContasCorrentes: []string{"101"},
		Departamentos:   []string{"D1"},
		Categorias:      []string{"Vendas"},
	}

	casos := []struct {
		nivel     nivelFiltro
		contem    []string
		naoContem []string
	}{
		{nivelAno, nil, []string{"empresa_id", "codigo_conta_corrente", "departamento_final", "descricao_categoria_final"}},
		{nivelEmpresas, []string{"empresa_id"}, []string{"codigo_conta_corrente", "departamento_final"}},
		{nivelContas, []string{"empresa_id", "codigo_conta_corrente"}, []string{"departamento_final"}},
		{nivelDepartamentos, []string{"departamento_final"}, []string{"descricao_categoria_final"}},
		{nivelCategorias, []string{"descricao_categoria_final"}, nil},
	}

	for _, c := range casos {
		where, _ := buildFiltro(p, c.nivel)
		for _, esperado := range c.contem {
			if !strings.Contains(where, esperado) {
				t.Errorf("nivel %d deveria conter %q; where = %q", c.nivel, esperado, where)
			}
		}
		for _, proibido := range c.naoContem {
			if strings.Contains(where, proibido) {
				t.Errorf("nivel %d não deveria conter %q; where = %q", c.nivel, proibido, where)
			}
		}
	}
}

// Placeholders fora de ordem fazem o pgx casar argumento com a coluna errada — e o
// resultado é filtro silenciosamente trocado, não erro.
func TestBuildFiltro_PlaceholdersSequenciais(t *testing.T) {
	_, args := buildFiltro(DashboardParams{
		Ano:             2026,
		Empresas:        []string{"e1"},
		ContasCorrentes: []string{"101"},
		Departamentos:   []string{"D1"},
		Categorias:      []string{"Vendas"},
		Cliente:         "ACME",
	}, nivelTodos)

	if len(args) != 6 {
		t.Fatalf("esperado 6 args (ano + 5 filtros), veio %d", len(args))
	}
	where, _ := buildFiltro(DashboardParams{
		Ano:      2026,
		Empresas: []string{"e1"},
	}, nivelTodos)
	if !strings.Contains(where, "$2") {
		t.Errorf("segundo filtro deveria usar $2; where = %q", where)
	}
}

// Cliente é busca parcial: filtrar por igualdade obrigaria o nome exato.
func TestBuildFiltro_ClienteUsaILIKEComCuringas(t *testing.T) {
	where, args := buildFiltro(DashboardParams{Ano: 2026, Cliente: "ACME"}, nivelTodos)

	if !strings.Contains(where, "cliente_final ILIKE") {
		t.Errorf("cliente deveria usar ILIKE; where = %q", where)
	}
	if args[1] != "%ACME%" {
		t.Errorf("cliente deveria vir entre curingas, veio %v", args[1])
	}
}

// Lista vazia não pode virar `= ANY('{}')`, que não casa com nada e esvaziaria a tela.
func TestBuildFiltro_ListasVaziasNaoEntram(t *testing.T) {
	where, args := buildFiltro(DashboardParams{
		Ano:             2026,
		Empresas:        []string{},
		ContasCorrentes: []string{},
		Categorias:      []string{},
	}, nivelTodos)

	if where != "ano = $1" {
		t.Errorf("sem filtros o where deveria ser só o ano; veio %q", where)
	}
	if len(args) != 1 {
		t.Errorf("esperado só o ano, veio %d args", len(args))
	}
}

// Contas 'N' saem; sem marca (NULL) e lançamento sem conta ficam — daí o COALESCE.
func TestBuildFiltro_OcultarNaoConsideradas(t *testing.T) {
	where, args := buildFiltro(DashboardParams{Ano: 2026, OcultarNaoConsideradas: true}, nivelTodos)

	if !strings.Contains(where, condContaConsiderada) {
		t.Errorf("deveria cortar as contas 'N'; where = %q", where)
	}
	if !strings.Contains(condContaConsiderada, "COALESCE(conta_considerada, '')") {
		t.Errorf("conta sem marca não pode sumir por ser NULL; cond = %q", condContaConsiderada)
	}
	if len(args) != 1 {
		t.Errorf("o corte é constante e não consome argumento; veio %d args", len(args))
	}
}

func TestBuildFiltro_OcultarNaoConsideradasDesligadoNaoCorta(t *testing.T) {
	where, _ := buildFiltro(DashboardParams{Ano: 2026}, nivelTodos)
	if strings.Contains(where, "conta_considerada") {
		t.Errorf("sem a flag a resposta deve ser idêntica à de antes; where = %q", where)
	}
}

// O corte não consome placeholder, então os filtros seguintes continuam em $2.
func TestBuildFiltro_OcultarNaoConsideradasNaoDesalinhaPlaceholders(t *testing.T) {
	where, args := buildFiltro(DashboardParams{
		Ano:                    2026,
		OcultarNaoConsideradas: true,
		ContasCorrentes:        []string{"101"},
	}, nivelTodos)

	if !strings.Contains(where, "codigo_conta_corrente = ANY($2)") {
		t.Errorf("a lista de contas deveria usar $2; where = %q", where)
	}
	if len(args) != 2 {
		t.Errorf("esperado ano + contas, veio %d args", len(args))
	}
}

// Segue a cascata: fica fora do nível das empresas, entra a partir das contas.
func TestBuildFiltro_OcultarNaoConsideradasRespeitaNivel(t *testing.T) {
	p := DashboardParams{Ano: 2026, OcultarNaoConsideradas: true}
	if w, _ := buildFiltro(p, nivelEmpresas); strings.Contains(w, "conta_considerada") {
		t.Errorf("nível de empresas não deveria ter o corte; where = %q", w)
	}
	if w, _ := buildFiltro(p, nivelContas); !strings.Contains(w, "conta_considerada") {
		t.Errorf("nível de contas deveria ter o corte; where = %q", w)
	}
}

func TestBuildFiltroInadimplencia_OcultarNaoConsideradas(t *testing.T) {
	where, args := buildFiltroInadimplencia(DashboardParams{Ano: 2026, OcultarNaoConsideradas: true}, 0)
	if !strings.Contains(where, "COALESCE(cc_marca.fluxo_caixa, '')") {
		t.Errorf("deveria cortar títulos de contas 'N'; where = %q", where)
	}
	if len(args) != 1 {
		t.Errorf("esperado só o ano, veio %d args", len(args))
	}
	if !strings.Contains(fonteInadimplencia(`"s"`, "contas_pagar"), "LEFT JOIN \"s\".contas_correntes cc_marca") {
		t.Errorf("a fonte precisa do LEFT JOIN que expõe cc_marca")
	}
}

// ── acumularSaldos ──────────────────────────────────────────────────────────
// É a única aritmética do saldo mensal, e um erro aqui produziria um número
// plausível na tela — o tipo de defeito que não se acha olhando.
//
// Cada mês é independente (saldoMensal[i] vem de saldo_por_contas, um por
// mês) — não há mais encadeamento com o mês anterior.

func TestAcumularSaldos_SemMovimentoRepeteOSaldoDoMes(t *testing.T) {
	s := acumularSaldos(ancoraMensal(10000), [12]float64{})

	if len(s) != 12 {
		t.Fatalf("esperados 12 meses, vieram %d", len(s))
	}
	for _, m := range s {
		if m.Saldo != 10000 {
			t.Errorf("mês %d: sem movimento o saldo deveria seguir 10000, veio %v", m.Mes, m.Saldo)
		}
	}
}

// Cada mês soma só o SEU PRÓPRIO saldo real e o SEU PRÓPRIO movimento — não
// existe mais carregar o movimento de um mês para o próximo.
func TestAcumularSaldos_CadaMesSomaSoOSeuProprio(t *testing.T) {
	var saldoMensal [12]float64
	for i := range saldoMensal {
		saldoMensal[i] = 10000
	}
	s := acumularSaldos(saldoMensal, [12]float64{5000, -2000, 1000})

	esperado := []float64{15000, 8000, 11000, 10000}
	for i, e := range esperado {
		if s[i].Saldo != e {
			t.Errorf("mês %d: esperado %v, veio %v", i+1, e, s[i].Saldo)
		}
	}
}

// O saldo de dezembro NÃO inclui o movimento acumulado do ano inteiro — só o
// saldo real de dezembro mais o movimento de dezembro. É a propriedade que
// elimina o arrasto de erro entre meses.
func TestAcumularSaldos_DezembroNaoCarregaOAnoInteiro(t *testing.T) {
	mov := [12]float64{100, -50, 25, 0, 0, 0, 0, 0, 0, 0, 0, -75}
	s := acumularSaldos(ancoraMensal(1000), mov)

	if s[11].Saldo != 1000-75 {
		t.Errorf("dezembro deveria ser 1000-75 = %v, veio %v", 1000-75.0, s[11].Saldo)
	}
}

// Saldo inicial negativo é conta no vermelho, não erro — não pode ser zerado.
func TestAcumularSaldos_SaldoInicialNegativo(t *testing.T) {
	s := acumularSaldos(ancoraMensal(-500), [12]float64{200})

	if s[0].Saldo != -300 {
		t.Errorf("janeiro: esperado -300, veio %v", s[0].Saldo)
	}
}

func TestAcumularSaldos_NomeDoMesAcompanha(t *testing.T) {
	s := acumularSaldos([12]float64{}, [12]float64{})

	if s[0].MesNome != "Jan" || s[11].MesNome != "Dez" {
		t.Errorf("nomes fora de ordem: %q..%q", s[0].MesNome, s[11].MesNome)
	}
	if s[0].Mes != 1 || s[11].Mes != 12 {
		t.Errorf("numeração fora de ordem: %d..%d", s[0].Mes, s[11].Mes)
	}
}
