package dados

import (
	"math"
	"strings"
	"testing"
)

/*
 * A aba Carteira existe para ser CONFERIDA contra o extrato bancário: o
 * usuário soma as contas e espera o total do topo, lê a última linha da tabela
 * diária e espera o saldo previsto. Se essas duas igualdades quebrarem, a tela
 * não dá erro — mostra dois números diferentes para a mesma coisa, que é pior.
 * Daí estes testes.
 */

const tolerancia = 0.005

func quase(a, b float64) bool { return math.Abs(a-b) < tolerancia }

func contasExemplo() []CarteiraConta {
	return []CarteiraConta{
		{
			EmpresaID: "emp-1", CodigoContaCorrente: "100", Descricao: "Itaú",
			EntradasRealizadas: 1000, SaidasRealizadas: 400,
			EntradasPrevistas: 200, SaidasPrevistas: 150,
		},
		{
			EmpresaID: "emp-2", CodigoContaCorrente: "100", Descricao: "Bradesco",
			EntradasRealizadas: 500, SaidasRealizadas: 900,
			EntradasPrevistas: 0, SaidasPrevistas: 50,
		},
	}
}

func TestConsolidarContas_SaldoPorConta(t *testing.T) {
	contas := contasExemplo()
	saldos := map[string]float64{
		chaveSaldo("emp-1", "100"): 5000,
		chaveSaldo("emp-2", "100"): 2000,
	}

	consolidarContas(contas, saldos)

	// 5000 + 1000 - 400 = 5600; previsto soma +200 -150.
	if !quase(contas[0].SaldoAtual, 5600) {
		t.Errorf("SaldoAtual conta 1 = %v, esperado 5600", contas[0].SaldoAtual)
	}
	if !quase(contas[0].SaldoPrevisto, 5650) {
		t.Errorf("SaldoPrevisto conta 1 = %v, esperado 5650", contas[0].SaldoPrevisto)
	}
	// 2000 + 500 - 900 = 1600; previsto -50.
	if !quase(contas[1].SaldoAtual, 1600) {
		t.Errorf("SaldoAtual conta 2 = %v, esperado 1600", contas[1].SaldoAtual)
	}
	if !quase(contas[1].SaldoPrevisto, 1550) {
		t.Errorf("SaldoPrevisto conta 2 = %v, esperado 1550", contas[1].SaldoPrevisto)
	}
}

// O total do topo tem que ser exatamente a soma das contas listadas abaixo
// dele. É a primeira conferência que qualquer usuário faz nesta aba.
func TestConsolidarContas_ResumoBateComASomaDasContas(t *testing.T) {
	contas := contasExemplo()
	saldos := map[string]float64{
		chaveSaldo("emp-1", "100"): 5000,
		chaveSaldo("emp-2", "100"): 2000,
	}

	r := consolidarContas(contas, saldos)

	var somaAtual, somaPrevisto float64
	for _, c := range contas {
		somaAtual += c.SaldoAtual
		somaPrevisto += c.SaldoPrevisto
	}

	if !quase(r.SaldoAtual, somaAtual) {
		t.Errorf("resumo.SaldoAtual = %v, soma das contas = %v", r.SaldoAtual, somaAtual)
	}
	if !quase(r.SaldoPrevisto, somaPrevisto) {
		t.Errorf("resumo.SaldoPrevisto = %v, soma das contas = %v", r.SaldoPrevisto, somaPrevisto)
	}
	if !quase(r.Variacao, 200) { // (1000+500) - (400+900)
		t.Errorf("resumo.Variacao = %v, esperado 200", r.Variacao)
	}
	if !quase(r.SaldoInicial, 7000) {
		t.Errorf("resumo.SaldoInicial = %v, esperado 7000", r.SaldoInicial)
	}
}

/*
Conta sem linha em saldo_por_contas tem saldo DESCONHECIDO, não zero.

O número em si é o mesmo (zero), e é por isso que o teste existe: o que
distingue os dois casos é AncoraReal, e perdê-lo faria a tela apresentar
ausência de sincronização como conta zerada.
*/
func TestConsolidarContas_SemAncoraNaoEhSaldoZero(t *testing.T) {
	contas := contasExemplo()
	saldos := map[string]float64{chaveSaldo("emp-1", "100"): 5000}

	consolidarContas(contas, saldos)

	if !contas[0].AncoraReal {
		t.Error("conta com saldo sincronizado deveria ter AncoraReal verdadeiro")
	}
	if contas[1].AncoraReal {
		t.Error("conta sem saldo sincronizado não pode se passar por ancorada")
	}
	if !quase(contas[1].SaldoInicial, 0) {
		t.Errorf("conta sem âncora deveria abrir em zero; SaldoInicial = %v", contas[1].SaldoInicial)
	}
}

// O código do Omie só é único DENTRO da empresa. Duas empresas do mesmo grupo
// com a conta 100 não podem compartilhar saldo de abertura.
func TestChaveSaldo_SeparaEmpresas(t *testing.T) {
	if chaveSaldo("emp-1", "100") == chaveSaldo("emp-2", "100") {
		t.Error("contas de empresas diferentes com o mesmo código colidiram na chave")
	}
}

// A última linha da tabela diária é o saldo previsto do resumo. Se divergir, a
// tela mostra dois fechamentos diferentes para o mesmo mês.
func TestAplicarEscadaDeSaldo_FechaNoSaldoPrevisto(t *testing.T) {
	contas := contasExemplo()
	saldos := map[string]float64{
		chaveSaldo("emp-1", "100"): 5000,
		chaveSaldo("emp-2", "100"): 2000,
	}
	r := consolidarContas(contas, saldos)

	// Os mesmos lançamentos das contas, agora distribuídos por dia:
	// entradas 1500, saídas 1300, previstos +200 / -200.
	dias := []CarteiraDia{
		{Dia: 1, Entradas: 1000, Saidas: 400, Liquido: 600, Realizado: true},
		{Dia: 2, Entradas: 500, Saidas: 900, Liquido: -400, Realizado: true},
		{Dia: 3, Entradas: 200, Saidas: 200, Liquido: 0, Realizado: false},
	}
	aplicarEscadaDeSaldo(dias, r.SaldoInicial)

	if !quase(dias[0].SaldoAcumulado, 7600) {
		t.Errorf("dia 1 = %v, esperado 7600", dias[0].SaldoAcumulado)
	}
	if !quase(dias[1].SaldoAcumulado, 7200) {
		t.Errorf("dia 2 = %v, esperado 7200", dias[1].SaldoAcumulado)
	}
	ultimo := dias[len(dias)-1].SaldoAcumulado
	if !quase(ultimo, r.SaldoPrevisto) {
		t.Errorf("última linha da tabela = %v, SaldoPrevisto do resumo = %v", ultimo, r.SaldoPrevisto)
	}
}

func TestAplicarEscadaDeSaldo_SemDiasNaoPanica(t *testing.T) {
	aplicarEscadaDeSaldo(nil, 1234)
	aplicarEscadaDeSaldo([]CarteiraDia{}, 1234)
}

/*
A Carteira precisa responder ao MESMO recorte das outras abas — é a razão de
ela ler a matvw em vez do extrato cru. Este teste trava a decisão de reusar
buildFiltro: trocá-lo por um WHERE próprio faria a aba divergir em silêncio.
*/
func TestCarteira_ReusaBuildFiltroDasOutrasAbas(t *testing.T) {
	where, args := buildFiltro(DashboardParams{
		Ano:             2026,
		Empresas:        []string{"emp-1"},
		ContasCorrentes: []string{"100"},
	}, nivelTodos)

	for _, esperado := range []string{"ano = $1", "empresa_id::text", "codigo_conta_corrente"} {
		if !strings.Contains(where, esperado) {
			t.Errorf("where da carteira deveria conter %q; where = %q", esperado, where)
		}
	}
	if len(args) != 3 {
		t.Errorf("args = %v, esperado ano + empresas + contas", args)
	}
}
