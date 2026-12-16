package sync

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/rs/zerolog"

	"omie-sync-api/internal/db"
)

type repoRecalculo struct {
	mockRepo
	erro  error
	views []string
	ctxOK bool
}

func (r *repoRecalculo) SchemaDoGrupo(context.Context, string) (string, error) { return "grupo_x", nil }
func (r *repoRecalculo) RefreshView(ctx context.Context, _, view string) (bool, error) {
	r.views = append(r.views, view)
	r.ctxOK = ctx.Err() == nil
	return r.erro == nil, r.erro
}

func TestRefreshViewsGrupo_AvisaQuandoOutroEstaRodando(t *testing.T) {
	repo := &repoRecalculo{erro: fmt.Errorf("sync.repository.RefreshView: %w", db.ErrRecalculoOcupado)}
	out, err := NewService(repo, &mockDispatcher{}, zerolog.Nop()).RefreshViewsGrupo(context.Background(), "g1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out[0].Erro, "Outro recálculo está em andamento") {
		t.Errorf("mensagem: %q", out[0].Erro)
	}
}

// Um erro numa view não impede a outra.
func TestRefreshViewsGrupo_TentaAsDuasViews(t *testing.T) {
	repo := &repoRecalculo{erro: errors.New("falhou")}
	out, _ := NewService(repo, &mockDispatcher{}, zerolog.Nop()).RefreshViewsGrupo(context.Background(), "g1")
	if len(out) != 2 || len(repo.views) != 2 || out[0].Erro == "" || out[1].Erro == "" {
		t.Errorf("resultado=%+v views=%v", out, repo.views)
	}
}

// A tela desiste em 30 s; o recálculo já iniciado precisa continuar.
func TestRefreshViewsGrupo_NaoMorreComARequisicao(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	repo := &repoRecalculo{}
	if _, err := NewService(repo, &mockDispatcher{}, zerolog.Nop()).RefreshViewsGrupo(ctx, "g1"); err != nil {
		t.Fatal(err)
	}
	if !repo.ctxOK {
		t.Error("o recálculo recebeu um contexto já cancelado")
	}
}
