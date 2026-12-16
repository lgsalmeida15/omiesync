package worker

import (
	"context"
	"errors"
	"testing"

	"omie-sync-api/internal/omie"
	syncsvc "omie-sync-api/internal/sync"
)

type agendaFalsa struct{ pedidos []bool } // um item por pedido; valor = full

func (a *agendaFalsa) Agendar(_ string, full bool) { a.pedidos = append(a.pedidos, full) }

type provFalso struct{ precisa bool }

func (p provFalso) NeedsProvisioning(context.Context, string) bool { return p.precisa }
func (p provFalso) ProvisionSchema(context.Context, string) error  { return nil }

func TestWorker_QuandoRecalcula(t *testing.T) {
	falha := errors.New("timeout da API")
	credencial := omie.OmieError{FaultCode: omie.ErrCodeCredencialInvalida, FaultString: "Credencial inválida"}

	casos := []struct {
		nome           string
		tipo           string
		erros          []error // um por módulo, na ordem
		reprovisionado bool
		want           []bool
	}{
		{"sucesso incremental", "automatico", []error{nil, nil}, false, []bool{false}},
		{"sucesso completo inclui histórica", "full", []error{nil, nil}, false, []bool{true}},
		{"falha parcial recalcula", "automatico", []error{falha, nil}, false, []bool{false}},
		{"todos falharam não recalcula", "automatico", []error{falha, falha}, false, nil},
		{"credencial recusada no meio recalcula o que entrou", "automatico", []error{nil, credencial}, false, []bool{false}},
		{"credencial recusada no início não recalcula", "automatico", []error{credencial, nil}, false, nil},
		{"schema recriado recalcula tudo mesmo com falha", "automatico", []error{falha, falha}, true, []bool{true}},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			repo := &mockSyncRepo{job: &syncsvc.SyncJob{ID: "j1", EmpresaID: "e1", Tipo: c.tipo}}
			execs := make([]Executor, len(c.erros))
			for i, e := range c.erros {
				execs[i] = &mockExecutor{nome: string(rune('a' + i)), err: e}
			}
			agenda := &agendaFalsa{}
			w := newTestWorker(repo, &mockFetcher{creds: defaultCreds()}, &mockDispatcher{}, execs)
			w.recalculo = agenda
			w.provisioner = provFalso{precisa: c.reprovisionado}

			if err := w.ProcessJob(context.Background(), "j1"); err != nil {
				t.Fatalf("ProcessJob: %v", err)
			}
			if len(agenda.pedidos) != len(c.want) || (len(c.want) == 1 && agenda.pedidos[0] != c.want[0]) {
				t.Errorf("pedidos de recálculo: got %v want %v", agenda.pedidos, c.want)
			}
		})
	}
}
