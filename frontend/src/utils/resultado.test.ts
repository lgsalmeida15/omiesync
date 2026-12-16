import { describe, it, expect } from 'vitest'
import {
  calcularResultado, chaveSuperior, larguraAoArrastar, alturaDisponivel, totalVisivel, acumularResultado,
  CATEGORIA_AJUSTE_SALDO, corPorSinal,
} from './resultado'
import type { PivotLinha } from '@/api/pivot'

function l(p: Partial<PivotLinha>): PivotLinha {
  return {
    tipo: 'receita', categoria_superior: 'Receitas', categoria_final: 'Vendas',
    cliente: 'ACME', meses: Array(12).fill(0), total: 0, ...p,
  } as PivotLinha
}

/** Valor só em janeiro, para facilitar a conferência mês a mês. */
function emJaneiro(v: number): number[] {
  const m = Array(12).fill(0)
  m[0] = v
  return m
}

// Transferência agora é seu próprio tipo (não mais sob receita/despesa), com
// entrada e saída como categorias finais DENTRO da mesma categoria superior
// 'Transferência' — por isso as duas compartilham a mesma chaveSuperior.
const linhas: PivotLinha[] = [
  l({ tipo: 'receita', categoria_superior: 'Receitas',      meses: emJaneiro(10000), total: 10000 }),
  l({ tipo: 'despesa', categoria_superior: 'Despesas',      meses: emJaneiro(4000), total: 4000 }),
  l({ tipo: 'transferencia', categoria_superior: 'Transferência', categoria_final: 'Entrada de Transferência',
      meses: emJaneiro(3000), total: 3000 }),
  l({ tipo: 'transferencia', categoria_superior: 'Transferência', categoria_final: 'Saída de Transferência',
      meses: emJaneiro(1000), total: 1000 }),
]

describe('calcularResultado', () => {
  // Este é o teste de regressão: sem exclusão nenhuma, o valor tem de ser o mesmo
  // que o backend soma. Receita 10.000 − despesa 4.000 + transferência líquida
  // (3.000 entrada − 1.000 saída) = 8.000.
  it('sem exclusões reproduz a soma do servidor', () => {
    const r = calcularResultado(linhas)
    expect(r.total).toBe(8000)
    expect(r.meses[0]).toBe(8000)
  })

  it('lista vazia devolve zeros nos doze meses', () => {
    const r = calcularResultado([])
    expect(r.total).toBe(0)
    expect(r.meses).toHaveLength(12)
    expect(r.meses.every(v => v === 0)).toBe(true)
  })

  // Transferência nunca deixou de contar no resultado — só deixou de ficar
  // diluída em receita/despesa. Entrada soma, saída subtrai, como receita e
  // despesa sempre somaram/subtraíram.
  it('transferência soma a entrada e subtrai a saída', () => {
    const r = calcularResultado([
      l({ tipo: 'transferencia', categoria_superior: 'Transferência', categoria_final: 'Entrada de Transferência',
          meses: emJaneiro(500), total: 500 }),
    ])
    expect(r.total).toBe(500)

    const rSaida = calcularResultado([
      l({ tipo: 'transferencia', categoria_superior: 'Transferência', categoria_final: 'Saída de Transferência',
          meses: emJaneiro(500), total: 500 }),
    ])
    expect(rSaida.total).toBe(-500)
  })

  it('excluir uma despesa AUMENTA o resultado', () => {
    const semExclusao = calcularResultado(linhas).total
    const r = calcularResultado(linhas, new Set([chaveSuperior('despesa', 'Despesas')]))
    expect(r.total).toBe(12000)
    expect(r.total).toBeGreaterThan(semExclusao)
  })

  it('excluir uma receita DIMINUI o resultado', () => {
    const semExclusao = calcularResultado(linhas).total
    const r = calcularResultado(linhas, new Set([chaveSuperior('receita', 'Receitas')]))
    expect(r.total).toBeLessThan(semExclusao)
  })

  // Entrada e saída de transferência compartilham a mesma categoria superior
  // ('Transferência') sob o mesmo tipo ('transferencia'), então um único clique
  // no bloco tira as duas pontas do resultado de uma vez — diferente de
  // receita/despesa, que precisam de uma chave por tipo.
  it('excluir a categoria superior Transferência tira entrada e saída juntas', () => {
    const r = calcularResultado(linhas, new Set([chaveSuperior('transferencia', 'Transferência')]))
    expect(r.total).toBe(6000)   // 10.000 − 4.000, sem a transferência
  })

  it('excluir tudo zera', () => {
    const todas = new Set(linhas.map(x => chaveSuperior(x.tipo, x.categoria_superior)))
    const r = calcularResultado(linhas, todas)
    expect(r.total).toBe(0)
    expect(r.meses.every(v => v === 0)).toBe(true)
  })

  it('exclusão desconhecida não altera nada', () => {
    const r = calcularResultado(linhas, new Set(['receita|Nao Existe']))
    expect(r.total).toBe(8000)
  })

  // O servidor só envia receita, despesa ou transferencia: o ELSE de
  // grupo_financeiro, na view, já entrega o não classificado como despesa, e é
  // assim que ele chega aqui.
  it('lançamento sem classificação chega como despesa e subtrai', () => {
    const r = calcularResultado([
      l({ tipo: 'receita', meses: emJaneiro(1000), total: 1000 }),
      l({ tipo: 'despesa', categoria_superior: 'Sem categoria', meses: emJaneiro(400), total: 400 }),
    ])
    expect(r.total).toBe(600)
  })

  it('soma mês a mês, não só o total', () => {
    const dez = Array(12).fill(0); dez[11] = 500
    const r = calcularResultado([l({ tipo: 'receita', meses: dez, total: 500 })])
    expect(r.meses[11]).toBe(500)
    expect(r.meses[0]).toBe(0)
  })

  // Sem cópia, somar sobre o array de entrada corromperia os dados do pivô a cada
  // clique do usuário.
  it('não modifica as linhas recebidas', () => {
    const original = linhas.map(x => [...x.meses])
    calcularResultado(linhas, new Set([chaveSuperior('despesa', 'Despesas')]))
    expect(linhas.map(x => x.meses)).toEqual(original)
  })
})

describe('chaveSuperior', () => {
  it('separa tipo de categoria', () => {
    expect(chaveSuperior('receita', 'Transferência')).toBe('receita|Transferência')
    expect(chaveSuperior('receita', 'X')).not.toBe(chaveSuperior('despesa', 'X'))
  })
})

describe('larguraAoArrastar', () => {
  it('soma o deslocamento à largura inicial', () => {
    expect(larguraAoArrastar(280, 40)).toBe(320)
    expect(larguraAoArrastar(280, -40)).toBe(240)
  })

  // Sem o piso, arrastar para a esquerda alem da origem daria largura negativa e
  // a coluna sumiria sem como recuperar.
  it('nunca desce abaixo do mínimo', () => {
    expect(larguraAoArrastar(280, -500)).toBe(60)
    expect(larguraAoArrastar(100, -100, 80)).toBe(80)
  })

  it('arredonda para pixel inteiro', () => {
    expect(larguraAoArrastar(280, 10.6)).toBe(291)
  })

  it('deslocamento zero devolve a largura inicial', () => {
    expect(larguraAoArrastar(280, 0)).toBe(280)
  })
})

describe('alturaDisponivel', () => {
  it('ocupa o que sobra abaixo do topo, descontando a folga', () => {
    expect(alturaDisponivel(240, 900)).toBe(628)   // 900 − 240 − 32
  })

  // É o ganho do modo foco: sem a faixa de abas o topo sobe e a tabela cresce
  // na mesma medida — o que o número fixo não fazia.
  it('topo mais alto na tela rende mais altura', () => {
    const normal = alturaDisponivel(240, 900)
    const foco   = alturaDisponivel(160, 900)
    expect(foco).toBeGreaterThan(normal)
    expect(foco - normal).toBe(80)
  })

  it('janela maior rende mais altura', () => {
    expect(alturaDisponivel(240, 1200) - alturaDisponivel(240, 900)).toBe(300)
  })

  // Sem o piso, janela baixa ou topo grande fariam a tabela sumir.
  it('nunca desce abaixo do mínimo', () => {
    expect(alturaDisponivel(240, 400)).toBe(320)
    expect(alturaDisponivel(900, 500)).toBe(320)
  })

  it('nunca devolve altura negativa', () => {
    expect(alturaDisponivel(2000, 600)).toBeGreaterThan(0)
  })

  it('folga e mínimo são configuráveis', () => {
    expect(alturaDisponivel(240, 900, 0)).toBe(660)
    expect(alturaDisponivel(240, 400, 32, 100)).toBe(128)
  })
})

describe('calcularResultado — meses visíveis', () => {
  // Linhas com valor em janeiro e em fevereiro, para recortar entre eles.
  const doisMeses: PivotLinha[] = [
    l({ tipo: 'receita', meses: [100, 200, ...Array(10).fill(0)], total: 300 }),
    l({ tipo: 'despesa', categoria_superior: 'Despesas',
        meses: [40, 60, ...Array(10).fill(0)], total: 100 }),
  ]

  it('sem recorte soma o ano, como antes', () => {
    expect(calcularResultado(doisMeses).total).toBe(200)   // 300 − 100
  })

  it('recorte soma só os meses escolhidos', () => {
    expect(calcularResultado(doisMeses, new Set(), new Set([1])).total).toBe(60)   // 100 − 40
    expect(calcularResultado(doisMeses, new Set(), new Set([2])).total).toBe(140)  // 200 − 60
  })

  // O ponto do ajuste: o total nao pode vir de l.total, que e sempre o ano
  // fechado — sob um recorte ele mostraria o anual embaixo de colunas parciais.
  it('o total ignora l.total e soma os meses', () => {
    const mentiroso = [l({ tipo: 'receita', meses: [10, ...Array(11).fill(0)], total: 99999 })]
    expect(calcularResultado(mentiroso, new Set(), new Set([1])).total).toBe(10)
  })

  it('meses fora do recorte ficam zerados no vetor', () => {
    const r = calcularResultado(doisMeses, new Set(), new Set([1]))
    expect(r.meses[0]).toBe(60)
    expect(r.meses[1]).toBe(0)
  })

  it('recorte vazio zera tudo', () => {
    const r = calcularResultado(doisMeses, new Set(), new Set())
    expect(r.total).toBe(0)
    expect(r.meses.every(v => v === 0)).toBe(true)
  })

  it('recorte e exclusão de categoria se combinam', () => {
    const r = calcularResultado(doisMeses, new Set([chaveSuperior('despesa', 'Despesas')]), new Set([1]))
    expect(r.total).toBe(100)   // só a receita de janeiro
  })
})

describe('totalVisivel', () => {
  it('soma só os meses escolhidos', () => {
    expect(totalVisivel([10, 20, 30, ...Array(9).fill(0)], new Set([1, 3]))).toBe(40)
  })

  it('sem recorte soma tudo', () => {
    expect(totalVisivel([10, 20, 30, ...Array(9).fill(0)])).toBe(60)
  })

  it('recorte vazio devolve zero', () => {
    expect(totalVisivel([10, 20], new Set())).toBe(0)
  })
})

/*
 * A linha ACUMULADO.
 *
 * A conta vem do relatório de fluxo de caixa do Omie, e o teste equivalente do
 * lado Go (internal/dados/acumulado_omie_test.go) confere os mesmos números
 * contra uma extração real. Aqui o que importa é que o recorte da tela — meses
 * desmarcados e categorias excluídas por clique — não quebre a escada.
 */
describe('acumularResultado', () => {
  it('parte da âncora e soma mês a mês', () => {
    expect(acumularResultado(1000, [100, -40, 25])).toEqual([1100, 1060, 1085])
  })

  // Âncora zero não é ausência de dado: é o acumulado do recorte, quando o saldo
  // das contas não responde ao filtro aplicado.
  it('âncora zero acumula a partir do zero', () => {
    expect(acumularResultado(0, [100, 100])).toEqual([100, 200])
  })

  it('mês sem movimento repete o acumulado', () => {
    expect(acumularResultado(500, [0, 0, 0])).toEqual([500, 500, 500])
  })

  /*
   * O recorte de meses é o caso que mais fácil sai errado: o mês escondido não
   * pode entrar na soma, senão a escada mostra um degrau que a coluna ao lado
   * não explica.
   */
  it('ignora os meses fora do recorte, e não os preenche', () => {
    const visiveis = new Set([2, 3])

    expect(acumularResultado(1000, [999, 100, 50], visiveis)).toEqual([null, 1100, 1150])
  })

  it('devolve um array do mesmo tamanho da entrada', () => {
    expect(acumularResultado(0, Array(12).fill(1))).toHaveLength(12)
  })

  // A escada tem de fechar no mesmo lugar que a linha RESULTADO: último
  // acumulado = âncora + total. Se divergirem, uma das duas está errada.
  it('fecha no mesmo valor que o total do resultado', () => {
    const meses = [100, -40, 25, 10]
    const total = meses.reduce((a, b) => a + b, 0)

    const acum = acumularResultado(1000, meses)

    expect(acum[acum.length - 1]).toBe(1000 + total)
  })
})

// Ajuste de Saldo: saldo inicial da conta, com sinal, no mês da data do saldo.
describe('Ajuste de Saldo', () => {
  const ajuste = (meses: number[]) => l({
    tipo: 'transferencia', categoria_superior: CATEGORIA_AJUSTE_SALDO,
    categoria_final: CATEGORIA_AJUSTE_SALDO, cliente: 'Banco A', meses,
    total: meses.reduce((a, b) => a + b, 0),
  })

  it('positivo soma ao resultado no mês dele', () => {
    const r = calcularResultado([ajuste(emJaneiro(500))])
    expect(r.meses[0]).toBe(500)
    expect(r.total).toBe(500)
  })

  it('negativo subtrai pelo próprio sinal, não pela regra da saída', () => {
    const r = calcularResultado([...linhas, ajuste(emJaneiro(-700))])
    // 10000 - 4000 + 3000 - 1000 = 8000; menos 700 do ajuste.
    expect(r.meses[0]).toBe(7300)
  })

  it('o acumulado carrega o ajuste para os meses seguintes', () => {
    const m = Array(12).fill(0)
    m[2] = 250 // março
    const acc = acumularResultado(1000, calcularResultado([ajuste(m)]).meses)
    expect(acc[1]).toBe(1000)
    expect(acc[2]).toBe(1250)
    expect(acc[11]).toBe(1250)
  })

  it('desmarcar a categoria tira o ajuste do resultado', () => {
    const excl = new Set([chaveSuperior('transferencia', CATEGORIA_AJUSTE_SALDO)])
    expect(calcularResultado([ajuste(emJaneiro(500))], excl).total).toBe(0)
  })

  it('cor pelo sinal: positivo verde, negativo vermelho, zero neutro', () => {
    expect(corPorSinal(10)).toBe('receita')
    expect(corPorSinal(-10)).toBe('despesa')
    expect(corPorSinal(0)).toBe('transferencia')
  })
})
