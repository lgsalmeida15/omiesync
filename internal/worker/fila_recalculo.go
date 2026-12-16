package worker

import (
	"context"
	"sync"
	"time"

	"github.com/rs/zerolog"

	"omie-sync-api/internal/db"
)

// esperaRecalculo é quanto a fila aguarda a trava do banco. Só há disputa com o
// botão manual ou com outra versão da API no ar durante um deploy.
const esperaRecalculo = 15 * time.Minute

// recalculador é o que a fila precisa do banco. db.ViewRefresher satisfaz.
type recalculador interface {
	Populada(ctx context.Context, schema, view string) (bool, error)
	Refresh(ctx context.Context, schema, view string, espera time.Duration) (bool, error)
}

/*
filaRecalculo recalcula as views gerenciais um schema por vez, em ordem de chegada.

As views são do grupo e o sync é por empresa: sem fila, cinco empresas sincronizando
geravam cinco recálculos idênticos, e vários grupos recalculavam ao mesmo tempo.

Pedido repetido de um schema que ainda espera é absorvido. Pedido que chega durante
o recálculo do próprio schema volta para o fim da fila, porque os dados dele podem
ter sido gravados depois do início do cálculo.

Vive em memória de propósito: se a API reiniciar, o próximo sync do grupo recalcula.
*/
type filaRecalculo struct {
	rec recalculador
	log zerolog.Logger

	mu      sync.Mutex
	ordem   []string
	full    map[string]bool // presença = aguardando; valor = inclui a histórica
	rodando bool
}

func novaFilaRecalculo(rec recalculador, log zerolog.Logger) *filaRecalculo {
	return &filaRecalculo{rec: rec, log: log, full: make(map[string]bool)}
}

// Agendar nunca bloqueia.
func (f *filaRecalculo) Agendar(schema string, full bool) {
	f.mu.Lock()
	defer f.mu.Unlock()

	jaFull, aguardando := f.full[schema]
	f.full[schema] = jaFull || full
	if !aguardando {
		f.ordem = append(f.ordem, schema)
	}
	if !f.rodando {
		f.rodando = true
		go f.processar()
	}
}

func (f *filaRecalculo) processar() {
	for {
		f.mu.Lock()
		if len(f.ordem) == 0 {
			f.rodando = false
			f.mu.Unlock()
			return
		}
		schema := f.ordem[0]
		f.ordem = f.ordem[1:]
		full := f.full[schema]
		delete(f.full, schema)
		f.mu.Unlock()

		f.recalcular(schema, full)
	}
}

func (f *filaRecalculo) recalcular(schema string, full bool) {
	ctx := context.Background()
	f.refresh(ctx, schema, db.ViewAnoCorrente)

	if !full {
		// Histórica vazia é erro na tela, não resultado vazio. Sem isto ela ficaria
		// assim até o próximo sync completo, dias depois.
		populada, err := f.rec.Populada(ctx, schema, db.ViewHistorico)
		if err != nil {
			f.log.Warn().Err(err).Str("schema", schema).Msg("worker: não foi possível verificar a view histórica")
			return
		}
		full = !populada
	}
	if full {
		f.refresh(ctx, schema, db.ViewHistorico)
	}
}

func (f *filaRecalculo) refresh(ctx context.Context, schema, view string) {
	inicio := time.Now()
	concorrente, err := f.rec.Refresh(ctx, schema, view, esperaRecalculo)
	if err != nil {
		f.log.Error().Err(err).Str("schema", schema).Str("view", view).
			Dur("duracao", time.Since(inicio)).Msg("worker: recálculo da view falhou; conteúdo anterior mantido")
		return
	}
	f.log.Info().Str("schema", schema).Str("view", view).Bool("concorrente", concorrente).
		Dur("duracao", time.Since(inicio)).Msg("worker: view gerencial atualizada")
}
