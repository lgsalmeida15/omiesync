// Package testdb cria bancos PostgreSQL descartáveis para testes de integração.
//
//	TEST_DATABASE_URL=postgres://postgres@localhost:5432/postgres go test ./...
//
// Cada chamada cria um banco NOVO, aplica as migrations e o apaga no fim. O banco
// indicado na variável só serve para emitir CREATE/DROP DATABASE: nada do que já
// existe nele é lido ou alterado. Sem a variável, o teste é pulado.
package testdb

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func Novo(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL não definida — teste de integração pulado")
	}
	ctx := context.Background()

	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("testdb: conectar: %v", err)
	}
	nome := fmt.Sprintf("visio_teste_%d_%d", os.Getpid(), time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+nome); err != nil {
		admin.Close()
		t.Fatalf("testdb: criar banco: %v", err)
	}

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("testdb: dsn: %v", err)
	}
	cfg.ConnConfig.Database = nome
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("testdb: conectar no banco de teste: %v", err)
	}
	t.Cleanup(func() {
		pool.Close()
		if _, err := admin.Exec(ctx, "DROP DATABASE IF EXISTS "+nome+" WITH (FORCE)"); err != nil {
			t.Logf("testdb: apagar %s: %v", nome, err)
		}
		admin.Close()
	})

	_, aqui, _, _ := runtime.Caller(0)
	arquivos, err := filepath.Glob(filepath.Join(filepath.Dir(aqui), "..", "..", "db", "migrations", "*.up.sql"))
	if err != nil || len(arquivos) == 0 {
		t.Fatalf("testdb: migrations não encontradas: %v", err)
	}
	sort.Strings(arquivos)
	for _, a := range arquivos {
		sql, err := os.ReadFile(a)
		if err != nil {
			t.Fatalf("testdb: ler %s: %v", a, err)
		}
		if _, err := pool.Exec(ctx, string(sql)); err != nil {
			t.Fatalf("testdb: migration %s: %v", filepath.Base(a), err)
		}
	}
	return pool
}
