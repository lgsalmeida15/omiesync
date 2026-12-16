package db_test

import (
	"context"
	"strings"
	"testing"

	"omie-sync-api/internal/db"
	"omie-sync-api/internal/testdb"
)

// Toda conexão do pool precisa nascer com a proteção, não só a primeira.
func TestIntegration_Pool_DetectaClienteAusente(t *testing.T) {
	base := testdb.Novo(t)
	ctx := context.Background()
	pool, err := db.NewPoolWithConcurrency(ctx, base.Config().ConnString(), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	for i := range 3 {
		conn, err := pool.Acquire(ctx) // sem devolver: cada volta abre outra conexão
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Release()

		var idle, intervalo, count, versao string
		if err := conn.QueryRow(ctx, `SELECT current_setting('tcp_keepalives_idle'),
			current_setting('tcp_keepalives_interval'), current_setting('tcp_keepalives_count'), version()`,
		).Scan(&idle, &intervalo, &count, &versao); err != nil {
			t.Fatal(err)
		}
		if idle != "60" || intervalo != "15" {
			t.Errorf("conexão %d: idle=%s intervalo=%s", i, idle, intervalo)
		}
		// O Windows não permite escolher o número de tentativas.
		if !strings.Contains(strings.ToLower(versao), "windows") && !strings.Contains(versao, "Visual C++") && count != "4" {
			t.Errorf("conexão %d: tentativas=%s want 4", i, count)
		}
	}
}
