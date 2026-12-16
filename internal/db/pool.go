package db

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	sqlcgen "omie-sync-api/sqlc/generated"
)

// parametrosConexao fazem o servidor perceber, em cerca de 2 minutos, que a API do
// outro lado deixou de existir: testa após 60 s de silêncio e desiste depois de 4
// tentativas a cada 15 s.
//
// Sem isso vale o padrão do sistema, de 2 horas. Um deploy no meio de um COPY deixava
// a transação aberta esperando dados de um container já removido (observado em
// produção: 1h27), segurando as linhas da empresa e impedindo o VACUUM de limpar o
// banco inteiro. statement_timeout não resolve: ele não interrompe o servidor
// enquanto espera dados do cliente.
//
// Não limita operação demorada. Uma API viva responde ao teste mesmo ocupada.
var parametrosConexao = []struct{ nome, valor string }{
	{"tcp_keepalives_idle", "60"},
	{"tcp_keepalives_interval", "15"},
	{"tcp_keepalives_count", "4"},
	// Mesmo prazo para o caso em que o servidor enviou dados e ninguém confirmou.
	{"tcp_user_timeout", "120000"},
}

// prepararConexao nunca recusa a conexão: se a plataforma não aceitar um parâmetro, a
// API segue sem essa proteção em vez de ficar fora do ar.
func prepararConexao(ctx context.Context, conn *pgx.Conn) error {
	q := sqlcgen.New(conn)
	for _, p := range parametrosConexao {
		_ = q.DefinirParametroSessao(ctx, sqlcgen.DefinirParametroSessaoParams{Nome: p.nome, Valor: p.valor})
	}
	return nil
}

func NewPool(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	return NewPoolWithConcurrency(ctx, databaseURL, 20)
}

// NewPoolWithConcurrency cria o pool dimensionado para o número de workers simultâneos.
// MaxConns = maxConcurrent × 3 + 10 (3 conexões por worker + folga para handlers HTTP).
func NewPoolWithConcurrency(ctx context.Context, databaseURL string, maxConcurrent int) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("db.NewPool parse config: %w", err)
	}

	cfg.MaxConns = int32(maxConcurrent*3 + 10)
	cfg.AfterConnect = prepararConexao

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("db.NewPool: %w", err)
	}

	if err := pool.Ping(ctx); err != nil {
		return nil, fmt.Errorf("db.NewPool ping: %w", err)
	}

	return pool, nil
}
