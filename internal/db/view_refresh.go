package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	sqlcgen "omie-sync-api/sqlc/generated"
)

// Views gerenciais de cada schema de grupo.
const (
	ViewAnoCorrente = "matvw_gerencial_ano_corrente"
	ViewHistorico   = "matvw_gerencial_historico"
)

// chaveRecalculo identifica a trava global de recálculo. O valor é arbitrário, só
// precisa ser o mesmo em todas as versões da API e não colidir com outra trava.
const chaveRecalculo int64 = 7_203_110_001

const (
	// tempoMaxRecalculo é imposto pelo PRÓPRIO Postgres. Cancelar só o contexto não
	// basta: o pgx fecha a conexão, mas o servidor segue calculando sem cliente. Foi
	// assim que recálculos ficaram mais de 2 h rodando depois de a API reiniciar.
	tempoMaxRecalculo = 10 * time.Minute

	// esperaTravaTabela limita a disputa com DDL ou leitores longos depois que a vez
	// já chegou, para um recálculo não segurar a fila inteira.
	esperaTravaTabela = time.Minute

	// folgaContexto deixa o limite do servidor vencer antes do limite do cliente.
	folgaContexto = 30 * time.Second
)

// ErrRecalculoOcupado indica que outro recálculo não terminou dentro da espera.
var ErrRecalculoOcupado = errors.New("outro recálculo está em andamento")

// ViewRefresher é o único caminho para recalcular as views gerenciais. Worker e
// botão manual passam por aqui, e por isso respeitam a mesma trava e os mesmos
// limites.
type ViewRefresher struct {
	pool *pgxpool.Pool
}

func NewViewRefresher(pool *pgxpool.Pool) *ViewRefresher {
	return &ViewRefresher{pool: pool}
}

// Populada informa se a view já recebeu o primeiro cálculo.
func (v *ViewRefresher) Populada(ctx context.Context, schema, view string) (bool, error) {
	populada, err := sqlcgen.New(v.pool).ViewEstaPopulada(ctx, sqlcgen.ViewEstaPopuladaParams{
		SchemaNome: schema, ViewNome: view,
	})
	if err != nil {
		return false, fmt.Errorf("db.ViewRefresher.Populada: %w", err)
	}
	return populada, nil
}

/*
Refresh recalcula uma view, esperando no máximo `espera` pela vez.

Devolve true quando usou CONCURRENTLY, que mantém o dashboard disponível. O modo
que bloqueia leitura só é usado na primeira carga, quando o Postgres não aceita
outro e não há conteúdo para ler. Falha nunca cai para o modo bloqueante: isso
repetia um cálculo já lento, agora com o dashboard fora do ar. Em caso de erro, o
conteúdo anterior permanece.
*/
func (v *ViewRefresher) Refresh(ctx context.Context, schema, view string, espera time.Duration) (concorrente bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, espera+tempoMaxRecalculo+folgaContexto)
	defer cancel()

	tx, err := v.pool.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("db.ViewRefresher.Refresh abrir transação: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	q := sqlcgen.New(tx)

	definir := func(nome, valor string) error {
		if err := q.DefinirParametroLocal(ctx, sqlcgen.DefinirParametroLocalParams{Nome: nome, Valor: valor}); err != nil {
			return fmt.Errorf("db.ViewRefresher.Refresh definir %s: %w", nome, err)
		}
		return nil
	}

	// Faz o servidor abandonar o cálculo se a conexão cair. Nem toda plataforma
	// aceita (Windows recusa), daí o savepoint: a recusa não invalida o resto.
	if sp, e := tx.Begin(ctx); e == nil {
		if e = sqlcgen.New(sp).DefinirParametroLocal(ctx, sqlcgen.DefinirParametroLocalParams{
			Nome: "client_connection_check_interval", Valor: "10s",
		}); e == nil {
			_ = sp.Commit(ctx)
		} else {
			_ = sp.Rollback(ctx)
		}
	}

	if err := definir("statement_timeout", emMs(espera+folgaContexto)); err != nil {
		return false, err
	}
	if err := definir("lock_timeout", emMs(espera)); err != nil {
		return false, err
	}
	if err := q.TravarRecalculo(ctx, chaveRecalculo); err != nil {
		if codigoPg(err) == "55P03" { // lock_not_available
			return false, fmt.Errorf("db.ViewRefresher.Refresh: %w", ErrRecalculoOcupado)
		}
		return false, fmt.Errorf("db.ViewRefresher.Refresh aguardar a vez: %w", err)
	}

	// Depois da trava, e não antes: quem estava na frente pode ter acabado de
	// preencher a view.
	populada, err := q.ViewEstaPopulada(ctx, sqlcgen.ViewEstaPopuladaParams{SchemaNome: schema, ViewNome: view})
	if err != nil {
		return false, fmt.Errorf("db.ViewRefresher.Refresh consultar view %s.%s: %w", schema, view, err)
	}

	for _, p := range []struct{ nome, valor string }{
		{"statement_timeout", emMs(tempoMaxRecalculo)},
		{"lock_timeout", emMs(esperaTravaTabela)},
		// O planner estima 1 linha nas CTEs que leem JSON e escolhe nested loop,
		// repetindo a mesma ordenação por linha. Com o nested loop desligado, o
		// mesmo cálculo caiu de mais de 4 min para 12,6 s em produção.
		{"enable_nestloop", "off"},
	} {
		if err := definir(p.nome, p.valor); err != nil {
			return false, err
		}
	}

	if _, err := tx.Exec(ctx, sqlRefresh(schema, view, populada)); err != nil {
		return false, fmt.Errorf("db.ViewRefresher.Refresh %s.%s: %w", schema, view, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("db.ViewRefresher.Refresh confirmar: %w", err)
	}
	return populada, nil
}

func sqlRefresh(schema, view string, populada bool) string {
	modo := ""
	if populada {
		modo = "CONCURRENTLY "
	}
	return "REFRESH MATERIALIZED VIEW " + modo + pgx.Identifier{schema, view}.Sanitize()
}

func emMs(d time.Duration) string { return fmt.Sprintf("%dms", d.Milliseconds()) }

func codigoPg(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}
