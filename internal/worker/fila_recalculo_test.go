package worker

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"

	"omie-sync-api/internal/db"
)

// recFalso registra os recálculos. `passo`, quando definido, segura cada um até o
// teste liberar.
type recFalso struct {
	mu            sync.Mutex
	feitos        []string
	ativos, pico  int
	historicaVazia bool
	erro          error
	iniciou       chan string
	passo         chan struct{}
}

func (r *recFalso) Populada(context.Context, string, string) (bool, error) {
	return !r.historicaVazia, nil
}

func (r *recFalso) Refresh(_ context.Context, schema, view string, _ time.Duration) (bool, error) {
	r.mu.Lock()
	r.feitos = append(r.feitos, schema+"/"+view)
	r.ativos++
	r.pico = max(r.pico, r.ativos)
	r.mu.Unlock()

	if r.passo != nil {
		r.iniciou <- schema
		<-r.passo
	}

	r.mu.Lock()
	r.ativos--
	r.mu.Unlock()
	return true, r.erro
}

func (r *recFalso) lista() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.feitos...)
}

func esperarFilaVazia(t *testing.T, f *filaRecalculo) {
	t.Helper()
	for fim := time.Now().Add(5 * time.Second); time.Now().Before(fim); time.Sleep(time.Millisecond) {
		f.mu.Lock()
		parada := !f.rodando
		f.mu.Unlock()
		if parada {
			return
		}
	}
	t.Fatal("a fila não esvaziou")
}

func novoRecBloqueado() *recFalso {
	return &recFalso{iniciou: make(chan string, 100), passo: make(chan struct{})}
}

const ac, hist = "/" + db.ViewAnoCorrente, "/" + db.ViewHistorico

func TestFila_NuncaDoisAoMesmoTempo(t *testing.T) {
	rec := &recFalso{}
	f := novaFilaRecalculo(rec, zerolog.Nop())

	var wg sync.WaitGroup
	for i := range 50 {
		wg.Add(1)
		go func() { defer wg.Done(); f.Agendar(fmt.Sprintf("grupo_%d", i%10), i%2 == 0) }()
	}
	wg.Wait()
	esperarFilaVazia(t, f)

	if rec.pico != 1 {
		t.Errorf("recálculos simultâneos: got %d want 1", rec.pico)
	}
	vistos := map[string]bool{}
	for _, v := range rec.lista() {
		vistos[v] = true
	}
	for i := range 10 {
		if !vistos[fmt.Sprintf("grupo_%d%s", i, ac)] {
			t.Errorf("grupo_%d ficou sem recálculo", i)
		}
	}
}

// Cinco empresas do mesmo grupo terminando juntas: um recálculo em andamento e um
// só depois dele, não cinco.
func TestFila_PedidosRepetidosViramUm(t *testing.T) {
	rec := novoRecBloqueado()
	f := novaFilaRecalculo(rec, zerolog.Nop())

	f.Agendar("a", false)
	<-rec.iniciou
	for range 4 {
		f.Agendar("a", false)
	}
	close(rec.passo)
	esperarFilaVazia(t, f)

	if got, want := rec.lista(), []string{"a" + ac, "a" + ac}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
}

func TestFila_RespeitaOrdemDeChegada(t *testing.T) {
	rec := novoRecBloqueado()
	f := novaFilaRecalculo(rec, zerolog.Nop())

	f.Agendar("a", false)
	<-rec.iniciou
	f.Agendar("b", false)
	f.Agendar("a", false) // volta para o fim: não passa na frente de b nem de c
	f.Agendar("c", false)
	f.Agendar("b", false) // já aguarda: mantém o lugar
	close(rec.passo)
	esperarFilaVazia(t, f)

	want := []string{"a" + ac, "b" + ac, "a" + ac, "c" + ac}
	if got := rec.lista(); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
}

// Um pedido completo absorvido por um incremental não pode perder a histórica.
func TestFila_PedidoCompletoNaoSePerdeAoJuntar(t *testing.T) {
	rec := novoRecBloqueado()
	f := novaFilaRecalculo(rec, zerolog.Nop())

	f.Agendar("x", false)
	<-rec.iniciou
	f.Agendar("a", true)
	f.Agendar("a", false)
	close(rec.passo)
	esperarFilaVazia(t, f)

	want := []string{"x" + ac, "a" + ac, "a" + hist}
	if got := rec.lista(); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
}

func TestFila_IncrementalPreencheHistoricaVazia(t *testing.T) {
	rec := &recFalso{historicaVazia: true}
	f := novaFilaRecalculo(rec, zerolog.Nop())
	f.Agendar("a", false)
	esperarFilaVazia(t, f)

	if got, want := rec.lista(), []string{"a" + ac, "a" + hist}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
}

// Um grupo com erro não pode parar os seguintes, nem ser repetido em laço.
func TestFila_ErroNaoInterrompeNemRepete(t *testing.T) {
	rec := &recFalso{erro: errors.New("falhou")}
	f := novaFilaRecalculo(rec, zerolog.Nop())
	f.Agendar("a", false)
	f.Agendar("b", false)
	esperarFilaVazia(t, f)

	if got, want := rec.lista(), []string{"a" + ac, "b" + ac}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
}

func TestFila_VoltaAFuncionarDepoisDeVazia(t *testing.T) {
	rec := &recFalso{}
	f := novaFilaRecalculo(rec, zerolog.Nop())
	for range 3 {
		f.Agendar("a", false)
		esperarFilaVazia(t, f)
	}
	if n := len(rec.lista()); n != 3 {
		t.Errorf("recálculos: got %d want 3", n)
	}
}
