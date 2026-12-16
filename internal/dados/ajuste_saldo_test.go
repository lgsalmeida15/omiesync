package dados

import (
	"strings"
	"testing"
)

// O ajuste não sai da view, então cada filtro global é traduzido à mão. Um filtro
// esquecido aqui faz o Ajuste de Saldo aparecer num recorte que não o contém —
// número plausível, e errado.

func TestBuildFiltroAjusteSaldo_SemFiltroIncluiOAno(t *testing.T) {
	where, args, incluir := buildFiltroAjusteSaldo(DashboardParams{Ano: 2026})
	if !incluir {
		t.Fatal("sem filtro o ajuste deveria entrar")
	}
	if len(args) != 1 || args[0] != 2026 {
		t.Errorf("args = %v, esperado [2026]", args)
	}
	for _, esperado := range []string{
		"EXTRACT(YEAR FROM d.saldo_data) = $1", // mês do saldo, ano pedido
		"d.saldo_data IS NOT NULL",             // conta sem data fica fora
		"e.deleted_at IS NULL",                 // empresa em exclusão fica fora
	} {
		if !strings.Contains(where, esperado) {
			t.Errorf("where deveria conter %q; where = %q", esperado, where)
		}
	}
	if strings.Contains(where, "fluxo_caixa") {
		t.Errorf("sem a flag, as contas 'N' não são cortadas; where = %q", where)
	}
}

func TestBuildFiltroAjusteSaldo_OcultaNaoConsideradas(t *testing.T) {
	where, args, _ := buildFiltroAjusteSaldo(DashboardParams{Ano: 2026, OcultarNaoConsideradas: true})
	if !strings.Contains(where, "COALESCE(cc.fluxo_caixa, '')") {
		t.Errorf("deveria cortar as contas 'N' sem perder as sem marca; where = %q", where)
	}
	if len(args) != 1 {
		t.Errorf("o corte é constante; veio %d args", len(args))
	}
}

func TestBuildFiltroAjusteSaldo_EmpresaEContaComPlaceholdersEmOrdem(t *testing.T) {
	where, args, _ := buildFiltroAjusteSaldo(DashboardParams{
		Ano:                    2026,
		OcultarNaoConsideradas: true,
		Empresas:               []string{"e1"},
		ContasCorrentes:        []string{"101"},
	})
	if !strings.Contains(where, "cc.empresa_id::text = ANY($2)") ||
		!strings.Contains(where, "cc.codigo_conta_corrente::text = ANY($3)") {
		t.Errorf("empresa em $2 e conta em $3; where = %q", where)
	}
	if len(args) != 3 {
		t.Errorf("esperado ano + empresa + conta, veio %d args", len(args))
	}
}

// Recortes que um saldo de conta não sabe responder tiram o ajuste da tela.
func TestBuildFiltroAjusteSaldo_RecortesQueExcluem(t *testing.T) {
	casos := []struct {
		nome string
		p    DashboardParams
	}{
		{"departamento", DashboardParams{Ano: 2026, Departamentos: []string{"D1"}}},
		{"cliente", DashboardParams{Ano: 2026, Cliente: "ACME"}},
		{"outra categoria incluída", DashboardParams{Ano: 2026, Categorias: []string{"Vendas"}}},
		{"ajuste excluído", DashboardParams{Ano: 2026, CategoriasExcluir: []string{CategoriaAjusteSaldo}}},
		{"só previsto", DashboardParams{Ano: 2026, Trilhas: []string{TrilhaPrevisto}}},
	}
	for _, c := range casos {
		if _, _, incluir := buildFiltroAjusteSaldo(c.p); incluir {
			t.Errorf("%s: o ajuste não deveria entrar", c.nome)
		}
	}
}

func TestBuildFiltroAjusteSaldo_RecortesQueMantem(t *testing.T) {
	casos := []struct {
		nome string
		p    DashboardParams
	}{
		{"ajuste incluído entre as categorias", DashboardParams{Ano: 2026, Categorias: []string{"Vendas", CategoriaAjusteSaldo}}},
		{"outra categoria excluída", DashboardParams{Ano: 2026, CategoriasExcluir: []string{"Vendas"}}},
		{"só realizado", DashboardParams{Ano: 2026, Trilhas: []string{TrilhaRealizado}}},
		{"as duas trilhas", DashboardParams{Ano: 2026, Trilhas: []string{TrilhaRealizado, TrilhaPrevisto}}},
	}
	for _, c := range casos {
		if _, _, incluir := buildFiltroAjusteSaldo(c.p); !incluir {
			t.Errorf("%s: o ajuste deveria entrar", c.nome)
		}
	}
}
