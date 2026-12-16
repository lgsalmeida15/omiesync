package dados

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"omie-sync-api/internal/db"
	"omie-sync-api/internal/testdb"
)

const (
	itGrupo = "99999999-9999-9999-9999-999999999999"
	itA     = "11111111-1111-1111-1111-111111111111"
	itB     = "22222222-2222-2222-2222-222222222222"
)

// novoDashboard monta um grupo fictício com duas empresas no ano corrente.
func novoDashboard(t *testing.T) (*pgxpool.Pool, DashboardParams) {
	t.Helper()
	pool := testdb.Novo(t)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%v\n%s", err, sql)
		}
	}
	exec(`INSERT INTO _etl.grupos (id, nome, slug, schema_name) VALUES ($1, 'G', 'g', 'grupo_it')`, itGrupo)
	exec(`INSERT INTO _etl.empresas (id, grupo_id, nome, cnpj, app_key, app_secret)
	      VALUES ($1, $3, 'A', '1', 'a', 'x'), ($2, $3, 'B', '2', 'b', 'x')`, itA, itB, itGrupo)
	if err := db.NewProvisioner(pool).ProvisionSchema(ctx, "grupo_it"); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO grupo_it.categorias (empresa_id, codigo, descricao)
	      SELECT e, c.codigo, c.nome FROM unnest(ARRAY[$1, $2]::uuid[]) e,
	      (VALUES ('1.01','Receitas'), ('1.01.01','Vendas'), ('2.01','Despesas'), ('2.01.01','Aluguel')) c(codigo, nome)`, itA, itB)
	exec(`INSERT INTO grupo_it.departamentos (empresa_id, codigo, descricao)
	      SELECT e, d, 'Dep ' || d FROM unnest(ARRAY[$1, $2]::uuid[]) e, unnest(ARRAY['1','2']) d`, itA, itB)
	exec(`INSERT INTO grupo_it.clientes (empresa_id, codigo_cliente_omie, nome_fantasia, razao_social)
	      VALUES ($1, 1, 'Alfa', 'Alfa'), ($1, 2, 'Beta', 'Beta'), ($2, 3, 'Gama', 'Gama')`, itA, itB)
	exec(`INSERT INTO grupo_it.contas_correntes (empresa_id, codigo_conta_corrente, descricao, fluxo_caixa)
	      VALUES ($1, 1, 'Considerada', 'S'), ($1, 2, 'Fora', 'N'), ($2, 3, 'Sem marca', NULL)`, itA, itB)

	ano := time.Now().Year()
	mov := func(empresa string, conta, cliente int, grupo, status, cat, dep, valor string) {
		exec(`INSERT INTO grupo_it.movimentos_financeiros (empresa_id, codigo_categoria, codigo_conta_corrente, raw)
		      VALUES ($1, $2, $3, jsonb_build_object(
		        'detalhes', jsonb_build_object('cGrupo', $4::text, 'cStatus', $5::text, 'nCodCliente', $6::int, 'dDtPagamento', $7::text),
		        'resumo', jsonb_build_object('nValLiquido', $8::text),
		        'departamentos', jsonb_build_array(jsonb_build_object('cCodDepartamento', $9::text))))`,
			empresa, cat, conta, grupo, status, cliente, fmt.Sprintf("01/01/%d", ano), valor, dep)
	}
	mov(itA, 1, 1, "CONTA_CORRENTE_REC", "RECEBIDO", "1.01.01", "1", "1000")
	mov(itA, 1, 2, "CONTA_CORRENTE_PAG", "PAGO", "2.01.01", "2", "300")
	mov(itA, 2, 2, "CONTA_CORRENTE_REC", "RECEBIDO", "1.01.01", "2", "50") // conta fora do fluxo
	mov(itB, 3, 3, "CONTA_CORRENTE_PAG", "PAGO", "2.01.01", "1", "200")

	titulo := func(tabela, empresa string, codigo, conta int, venc, status string, valor float64, categorias string) {
		exec(fmt.Sprintf(`INSERT INTO grupo_it.%s (empresa_id, codigo_lancamento, data_vencimento, status_titulo, valor_documento, raw)
		      VALUES ($1, $2, $3::text::date, $4, $5, jsonb_strip_nulls(jsonb_build_object('id_conta_corrente', $6::int, 'categorias', $7::text::jsonb,
		        'distribuicao', '[{"cCodDep":"1"},{"cCodDep":"2"}]'::jsonb)))`, tabela),
			empresa, codigo, venc, status, valor, conta, categorias)
	}
	rateio := `[{"codigo_categoria":"1.01.01","percentual":70},{"codigo_categoria":"1.01","percentual":30}]`
	noAno := func(a int, dm string) string { return fmt.Sprintf("%d-%s", a, dm) }
	titulo("contas_receber", itA, 1, 1, noAno(ano, "01-01"), "ATRASADO", 100, rateio)
	titulo("contas_receber", itA, 2, 1, noAno(ano, "12-31"), "Atrasado", 10, `null`) // sem rateio e em outra caixa
	titulo("contas_receber", itA, 3, 1, noAno(ano-1, "12-31"), "ATRASADO", 5000, rateio)
	titulo("contas_receber", itA, 4, 1, noAno(ano+1, "01-01"), "ATRASADO", 5000, rateio)
	titulo("contas_receber", itA, 5, 1, noAno(ano, "02-01"), "RECEBIDO", 5000, rateio)
	titulo("contas_receber", itA, 6, 2, noAno(ano, "02-01"), "ATRASADO", 7, rateio) // conta fora do fluxo
	titulo("contas_pagar", itB, 7, 3, noAno(ano, "03-01"), "ATRASADO", 40, `[{"codigo_categoria":"2.01.01","percentual":100}]`)

	if _, err := db.NewViewRefresher(pool).Refresh(ctx, "grupo_it", db.ViewAnoCorrente, time.Second); err != nil {
		t.Fatal(err)
	}
	return pool, DashboardParams{GrupoID: itGrupo, Ano: ano}
}

func TestIntegration_Dashboard(t *testing.T) {
	pool, base := novoDashboard(t)
	ctx := context.Background()

	t.Run("atrasados: total igual à soma da lista", func(t *testing.T) {
		for nome, c := range map[string]struct {
			mudar func(*DashboardParams)
			want  float64
		}{
			"sem filtro":            {func(*DashboardParams) {}, 100 + 10 + 7 - 40},
			"só contas do fluxo":    {func(p *DashboardParams) { p.OcultarNaoConsideradas = true }, 100 + 10 - 40},
			"uma empresa":           {func(p *DashboardParams) { p.Empresas = []string{itB} }, -40},
			"cliente sem resultado": {func(p *DashboardParams) { p.Cliente = "ninguém" }, 0},
		} {
			p := base
			c.mudar(&p)
			got, err := totalAtrasados(ctx, pool, "grupo_it", p)
			if err != nil {
				t.Fatalf("%s: %v", nome, err)
			}
			linhas, err := queryInadimplencia(ctx, pool, "grupo_it", p, 0)
			if err != nil {
				t.Fatalf("%s: %v", nome, err)
			}
			var lista float64
			for _, l := range linhas {
				if l.Tipo == "receita" {
					lista += l.Valor
				} else {
					lista -= l.Valor
				}
			}
			if math.Abs(got-c.want) > 0.001 || math.Abs(lista-got) > 0.001 {
				t.Errorf("%s: total=%.2f lista=%.2f want=%.2f", nome, got, lista, c.want)
			}
		}
	})

	t.Run("números do mês", func(t *testing.T) {
		p := base
		p.OcultarNaoConsideradas = true
		d, err := QueryDashboard(ctx, pool, p)
		if err != nil {
			t.Fatal(err)
		}
		jan := d.GraficoMensal[0]
		if jan.Receita != 1000 || jan.Despesa != 500 || jan.ResultadoRealizado != 500 {
			t.Errorf("janeiro: %+v", jan)
		}
		if d.SaldosMensais[0].Saldo != 500 || d.SaldosMensais[1].Saldo != 0 {
			t.Errorf("saldos: jan=%v fev=%v", d.SaldosMensais[0].Saldo, d.SaldosMensais[1].Saldo)
		}
	})

	t.Run("filtros em cascata", func(t *testing.T) {
		for nome, c := range map[string]struct {
			mudar          func(*DashboardParams)
			dep, cat, clie []string
		}{
			"sem filtro": {func(*DashboardParams) {},
				[]string{"Dep 1", "Dep 2"}, []string{"Aluguel", "Vendas"}, []string{"Alfa", "Beta", "Gama"}},
			"empresa restringe tudo": {func(p *DashboardParams) { p.Empresas = []string{itB} },
				[]string{"Dep 1"}, []string{"Aluguel"}, []string{"Gama"}},
			"departamento não restringe a própria lista": {func(p *DashboardParams) { p.Departamentos = []string{"Dep 2"} },
				[]string{"Dep 1", "Dep 2"}, []string{"Aluguel", "Vendas"}, []string{"Beta"}},
			"categoria só restringe clientes": {func(p *DashboardParams) { p.Categorias = []string{"Vendas"} },
				[]string{"Dep 1", "Dep 2"}, []string{"Aluguel", "Vendas"}, []string{"Alfa", "Beta"}},
			"as duas juntas": {func(p *DashboardParams) {
				p.Departamentos, p.Categorias = []string{"Dep 1"}, []string{"Aluguel"}
			}, []string{"Dep 1", "Dep 2"}, []string{"Aluguel", "Vendas"}, []string{"Gama"}},
			"ano sem dados devolve listas vazias, não nulas": {func(p *DashboardParams) { p.Ano += 5 },
				[]string{}, []string{}, []string{}},
		} {
			p := base
			c.mudar(&p)
			f, err := QueryFiltros(ctx, pool, p)
			if err != nil {
				t.Fatalf("%s: %v", nome, err)
			}
			if !reflect.DeepEqual(f.Departamentos, c.dep) || !reflect.DeepEqual(f.Categorias, c.cat) || !reflect.DeepEqual(f.Clientes, c.clie) {
				t.Errorf("%s: dep=%v cat=%v cli=%v", nome, f.Departamentos, f.Categorias, f.Clientes)
			}
		}
	})

	// Se o texto do filtro e o do índice divergirem, o Postgres ignora o índice em
	// silêncio e a tela volta a varrer a tabela inteira.
	t.Run("índice de atrasados serve ao filtro", func(t *testing.T) {
		where, args := buildFiltroInadimplencia(base, 0)
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, `DROP INDEX grupo_it.idx_grupo_it_cr_venc; SET LOCAL enable_seqscan = off`); err != nil {
			t.Fatal(err)
		}
		rows, err := tx.Query(ctx, "EXPLAIN SELECT 1 FROM grupo_it.contas_receber t WHERE "+where, args...)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var plano strings.Builder
		for rows.Next() {
			var l string
			_ = rows.Scan(&l)
			plano.WriteString(l + "\n")
		}
		if !strings.Contains(plano.String(), "idx_grupo_it_cr_atrasado") {
			t.Errorf("índice não usado:\n%s", plano.String())
		}
	})
}

// A view de um grupo grande passa de 200 MB: as três listas têm de sair de uma leitura.
func TestSqlFiltrosDaView_LeAViewUmaVez(t *testing.T) {
	sql, args := sqlFiltrosDaView(`"g"`, "minha_view", DashboardParams{
		Ano: 2026, Empresas: []string{"e"}, Departamentos: []string{"d"}, Categorias: []string{"c"},
	})
	if n := strings.Count(sql, "minha_view"); n != 1 {
		t.Errorf("leituras da view: got %d want 1", n)
	}
	if len(args) != 4 || strings.Contains(sql, "$5") || !strings.Contains(sql, "$4") {
		t.Errorf("parâmetros não batem com o SQL: %d argumentos\n%s", len(args), sql)
	}
}
