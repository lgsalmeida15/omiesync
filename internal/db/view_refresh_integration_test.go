package db_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"omie-sync-api/internal/db"
	"omie-sync-api/internal/testdb"
)

const grupoIT = "grupo_it"

// novoGrupo cria o schema pelo provisioner de verdade e grava n títulos, cada um com
// um movimento realizado e uma provisão. Dados fictícios.
func novoGrupo(t *testing.T, n int) *pgxpool.Pool {
	t.Helper()
	pool := testdb.Novo(t)
	ctx := context.Background()
	if err := db.NewProvisioner(pool).ProvisionSchema(ctx, grupoIT); err != nil {
		t.Fatalf("provisionar: %v", err)
	}
	for _, sql := range []string{
		`INSERT INTO grupo_it.categorias (empresa_id, codigo, descricao)
		 SELECT e, c, 'Categoria ' || c FROM unnest($1::uuid[]) e, unnest(ARRAY['2.01','2.01.01','2.01.02']) c
		 WHERE $2::int > 0`,
		`INSERT INTO grupo_it.contas_pagar (empresa_id, codigo_lancamento, valor_documento, raw)
		 SELECT ($1::uuid[])[1 + i % 3], i, 100, jsonb_build_object(
		   'categorias', jsonb_build_array(
		     jsonb_build_object('codigo_categoria','2.01.01','percentual',60,'valor',60),
		     jsonb_build_object('codigo_categoria','2.01.02','percentual',40,'valor',40)),
		   'distribuicao', jsonb_build_array(jsonb_build_object('cCodDep','D1','nPerDep',100,'nValDep',100)))
		 FROM generate_series(1, $2::int) i`,
		`INSERT INTO grupo_it.movimentos_financeiros (empresa_id, codigo_titulo, codigo_categoria, codigo_conta_corrente, raw)
		 SELECT ($1::uuid[])[1 + i % 3], i, '2.01.01', 1, jsonb_build_object(
		   'detalhes', jsonb_build_object('cGrupo','CONTA_CORRENTE_PAG','cStatus','PAGO',
		                                  'dDtPagamento', to_char(CURRENT_DATE,'DD/MM/YYYY')),
		   'resumo', jsonb_build_object('nValLiquido', '100'))
		 FROM generate_series(1, $2::int) i`,
		`INSERT INTO grupo_it.extrato (empresa_id, codigo_lancamento, data_lancamento, valor, codigo_conta_corrente, raw)
		 SELECT ($1::uuid[])[1 + i % 3], i, CURRENT_DATE + 400, -50, 1,
		        jsonb_build_object('cSituacao','Previsto','nCodLancamento', i::text, 'cCodCategoria','2.01.02')
		 FROM generate_series(1, $2::int) i`,
	} {
		if _, err := pool.Exec(ctx, sql, []string{
			"11111111-1111-1111-1111-111111111111",
			"22222222-2222-2222-2222-222222222222",
			"33333333-3333-3333-3333-333333333333",
		}, n); err != nil {
			t.Fatalf("gravar dados: %v", err)
		}
	}
	if _, err := pool.Exec(ctx, "ANALYZE"); err != nil {
		t.Fatal(err)
	}
	return pool
}

func conteudo(t *testing.T, pool *pgxpool.Pool) (linhas int, md5 string) {
	t.Helper()
	// mv_id fica de fora: é só um número de linha, sem significado.
	if err := pool.QueryRow(context.Background(), `
		SELECT count(*), COALESCE(md5(string_agg(l, '|' ORDER BY l)), '')
		FROM (SELECT (to_jsonb(v) - 'mv_id')::text AS l FROM grupo_it.matvw_gerencial_ano_corrente v) x
	`).Scan(&linhas, &md5); err != nil {
		t.Fatalf("ler view: %v", err)
	}
	return
}

func TestIntegration_Refresh_PrimeiraCargaDepoisConcorrente(t *testing.T) {
	pool := novoGrupo(t, 30)
	ctx := context.Background()
	v := db.NewViewRefresher(pool)

	for _, view := range []string{db.ViewAnoCorrente, db.ViewHistorico} {
		if ok, err := v.Populada(ctx, grupoIT, view); err != nil || ok {
			t.Fatalf("%s antes: populada=%v err=%v", view, ok, err)
		}
		if conc, err := v.Refresh(ctx, grupoIT, view, time.Second); err != nil || conc {
			t.Fatalf("%s primeira carga: concorrente=%v err=%v", view, conc, err)
		}
		if conc, err := v.Refresh(ctx, grupoIT, view, time.Second); err != nil || !conc {
			t.Fatalf("%s segunda: concorrente=%v err=%v", view, conc, err)
		}
		if ok, err := v.Populada(ctx, grupoIT, view); err != nil || !ok {
			t.Fatalf("%s depois: populada=%v err=%v", view, ok, err)
		}
	}

	antes, _ := conteudo(t, pool)
	if _, err := pool.Exec(ctx, `DELETE FROM grupo_it.extrato WHERE codigo_lancamento = 1`); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Refresh(ctx, grupoIT, db.ViewAnoCorrente, time.Second); err != nil {
		t.Fatal(err)
	}
	if depois, _ := conteudo(t, pool); antes == 0 || depois >= antes {
		t.Errorf("o recálculo não refletiu a exclusão: %d -> %d linhas", antes, depois)
	}
}

// O ajuste do planner muda o caminho do cálculo, nunca o resultado.
func TestIntegration_Refresh_MesmoResultadoSemOAjuste(t *testing.T) {
	pool := novoGrupo(t, 200)
	ctx := context.Background()

	if _, err := pool.Exec(ctx, "REFRESH MATERIALIZED VIEW grupo_it.matvw_gerencial_ano_corrente"); err != nil {
		t.Fatal(err)
	}
	nSem, md5Sem := conteudo(t, pool)
	if _, err := db.NewViewRefresher(pool).Refresh(ctx, grupoIT, db.ViewAnoCorrente, time.Second); err != nil {
		t.Fatal(err)
	}
	nCom, md5Com := conteudo(t, pool)
	if nSem == 0 || nSem != nCom || md5Sem != md5Com {
		t.Errorf("conteúdo difere: %d linhas (%s) sem ajuste, %d (%s) com", nSem, md5Sem, nCom, md5Com)
	}
}

func TestIntegration_Refresh_UmPorVezNoServidor(t *testing.T) {
	pool := novoGrupo(t, 5)
	ctx := context.Background()
	v := db.NewViewRefresher(pool)

	// Um primeiro recálculo fica preso numa tabela travada, segurando a vez.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "LOCK TABLE grupo_it.extrato IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	primeiro := make(chan error, 1)
	go func() {
		_, err := v.Refresh(ctx, grupoIT, db.ViewAnoCorrente, time.Second)
		primeiro <- err
	}()
	esperarBloqueado(t, pool)

	// Outra view, outro "processo": mesmo assim espera, e desiste no prazo.
	inicio := time.Now()
	_, err = db.NewViewRefresher(pool).Refresh(ctx, grupoIT, db.ViewHistorico, 300*time.Millisecond)
	if !errors.Is(err, db.ErrRecalculoOcupado) {
		t.Errorf("segundo recálculo: got %v want ErrRecalculoOcupado", err)
	}
	if d := time.Since(inicio); d > 5*time.Second {
		t.Errorf("demorou %s para desistir", d)
	}

	_ = tx.Rollback(ctx)
	if err := <-primeiro; err != nil {
		t.Errorf("primeiro recálculo: %v", err)
	}
	if _, err := v.Refresh(ctx, grupoIT, db.ViewHistorico, time.Second); err != nil {
		t.Errorf("a trava não foi solta: %v", err)
	}
}

// Regressão: após cancelamento, o código antigo repetia em modo bloqueante e tirava
// o dashboard do ar.
func TestIntegration_Refresh_CancelamentoNaoBloqueiaLeitura(t *testing.T) {
	pool := novoGrupo(t, 5)
	ctx := context.Background()
	v := db.NewViewRefresher(pool)
	if _, err := v.Refresh(ctx, grupoIT, db.ViewAnoCorrente, time.Second); err != nil {
		t.Fatal(err)
	}
	antes, md5Antes := conteudo(t, pool)

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "LOCK TABLE grupo_it.extrato IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}

	fim := make(chan error, 1)
	go func() {
		_, err := v.Refresh(ctx, grupoIT, db.ViewAnoCorrente, time.Second)
		fim <- err
	}()
	pid := esperarBloqueado(t, pool)
	if _, err := pool.Exec(ctx, "SELECT pg_cancel_backend($1)", pid); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-fim:
		if err == nil {
			t.Fatal("o cancelamento deveria virar erro")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("continuou tentando depois de cancelado")
	}
	if n, md5 := conteudo(t, pool); n != antes || md5 != md5Antes {
		t.Error("o conteúdo anterior não foi preservado")
	}
}

func TestIntegration_Refresh_AjustesNaoVazamParaAConexao(t *testing.T) {
	base := novoGrupo(t, 5)
	ctx := context.Background()
	cfg := base.Config().Copy()
	cfg.MaxConns = 1 // força reaproveitar a mesma conexão
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	ler := func() (s string) {
		if err := pool.QueryRow(ctx, `SELECT concat_ws(' ', current_setting('enable_nestloop'),
			current_setting('statement_timeout'), current_setting('lock_timeout'))`).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return
	}
	antes := ler()
	v := db.NewViewRefresher(pool)
	if _, err := v.Refresh(ctx, grupoIT, db.ViewAnoCorrente, time.Second); err != nil {
		t.Fatal(err)
	}
	if got := ler(); got != antes {
		t.Errorf("após sucesso: got %q want %q", got, antes)
	}
	if _, err := v.Refresh(ctx, grupoIT, "view_que_nao_existe", time.Second); err == nil {
		t.Error("view inexistente deveria dar erro")
	}
	if got := ler(); got != antes {
		t.Errorf("após erro: got %q want %q", got, antes)
	}
}

// Volume em que o plano com nested loop deixa de ser viável.
func TestIntegration_Refresh_Volume(t *testing.T) {
	if testing.Short() {
		t.Skip("teste de volume")
	}
	pool := novoGrupo(t, 20000)
	inicio := time.Now()
	if _, err := db.NewViewRefresher(pool).Refresh(context.Background(), grupoIT, db.ViewAnoCorrente, time.Second); err != nil {
		t.Fatal(err)
	}
	d := time.Since(inicio)
	t.Logf("20 mil títulos recalculados em %s", d)
	if d > 30*time.Second {
		t.Errorf("recálculo levou %s; o ajuste do planner deixou de valer?", d)
	}
}

// esperarBloqueado aguarda um REFRESH parado em trava e devolve o PID dele.
func esperarBloqueado(t *testing.T, pool *pgxpool.Pool) (pid int32) {
	t.Helper()
	for fim := time.Now().Add(10 * time.Second); time.Now().Before(fim); time.Sleep(20 * time.Millisecond) {
		if err := pool.QueryRow(context.Background(), `
			SELECT pid FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock' AND query LIKE 'REFRESH%'
			LIMIT 1`).Scan(&pid); err == nil {
			return pid
		}
	}
	t.Fatal("nenhum REFRESH ficou bloqueado")
	return 0
}
