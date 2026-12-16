import type { PivotLinha } from '@/api/pivot'

/**
 * Recalcula a linha RESULTADO do pivô excluindo categorias superiores.
 *
 * O backend já envia `resultado_mes` e `resultado_total` prontos, e havia um bom
 * motivo para isso: somar no servidor mantém o arredondamento igual ao dos cards.
 * Passou a ser insuficiente porque o usuário desmarca categorias na própria tela,
 * e o servidor não sabe da escolha.
 *
 * Por isso a soma aqui replica a do servidor linha a linha: receita soma, despesa
 * subtrai, ambas chegando como magnitude positiva. Com o conjunto de exclusões
 * vazio o resultado tem de bater com o do backend — é o que o teste garante, e é o
 * que impede este cálculo de derivar do outro com o tempo.
 */

/**
 * Chave de exclusão. O nome da superior sozinho não serve: a mesma categoria pode
 * existir sob receita e sob despesa, e desmarcar uma apagaria a outra junto.
 */
export function chaveSuperior(tipo: string, categoriaSuperior: string): string {
  return `${tipo}|${categoriaSuperior}`
}

/**
 * Categoria criada pelo sistema (internal/dados/ajuste_saldo.go): o saldo
 * inicial de cada conta corrente, como transferência, no mês da data do saldo.
 * Vem com sinal — conta aberta no negativo reduz o resultado —, e por isso entra
 * na soma de calcularResultado como está, sem a regra da saída.
 */
export const CATEGORIA_AJUSTE_SALDO = 'Ajuste de Saldo'

/**
 * Cor de uma célula pelo sinal do valor, para linhas que trazem o sinal no
 * próprio número (o Ajuste de Saldo). Zero fica neutro, como no resto da tabela.
 */
export function corPorSinal(v: number): 'receita' | 'despesa' | 'transferencia' {
  return v > 0 ? 'receita' : v < 0 ? 'despesa' : 'transferencia'
}

/** Jan..Dez. Padrão de `mesesVisiveis`, para o chamador que não recorta nada. */
export const TODOS_OS_MESES: Set<number> = new Set([1,2,3,4,5,6,7,8,9,10,11,12])

export interface ResultadoCalculado {
  meses: number[]
  total: number
}

export function calcularResultado(
  linhas: PivotLinha[],
  excluidos: Set<string> = new Set(),
  mesesVisiveis: Set<number> = TODOS_OS_MESES,
): ResultadoCalculado {
  const meses = Array(12).fill(0)
  let total = 0

  for (const l of linhas) {
    if (excluidos.has(chaveSuperior(l.tipo, l.categoria_superior))) continue

    // Mesma regra do servidor: o que não é receita subtrai, com uma exceção —
    // transferência CONTINUA contando no resultado (nunca deixou de contar, só
    // deixou de ficar diluída em receita/despesa), e dentro dela quem subtrai é
    // a saída, não a transferência inteira. O ELSE das demais manda o não
    // classificado para despesa, e replicar isso é o que mantém os dois
    // números iguais.
    const sinal = (l.tipo === 'despesa' ||
      (l.tipo === 'transferencia' && l.categoria_final === 'Saída de Transferência')) ? -1 : 1
    for (let i = 0; i < 12; i++) {
      if (!mesesVisiveis.has(i + 1)) continue
      meses[i] += sinal * l.meses[i]
      // O total soma os meses visíveis em vez de usar l.total, que é sempre o
      // ano inteiro: com um recorte, usar l.total mostraria o total anual sob
      // colunas de um trimestre.
      total += sinal * l.meses[i]
    }
  }

  return { meses, total }
}

/**
 * A linha ACUMULADO do rodapé: onde o caixa fecha a cada mês.
 *
 * É a conta do relatório de fluxo de caixa do Omie, conferida contra uma
 * extração real (ver internal/dados/acumulado_omie_test.go):
 *
 *     acumulado(mês) = âncora + resultado de todos os meses até ele
 *
 * Calculado aqui, e não só no servidor, pelo mesmo motivo de calcularResultado:
 * o usuário desmarca categorias na própria tela e recorta meses, e o servidor
 * não sabe dessas escolhas. Um acumulado que viesse pronto ficaria parado
 * enquanto a linha RESULTADO logo acima se mexe — duas linhas discordando na
 * mesma tabela.
 *
 * `ancora` zero é um caso legítimo, não ausência de dado: é o que acontece
 * quando o recorte não pode partir do saldo das contas, e a série passa a ser o
 * acumulado DO RECORTE. Quem decide isso é o chamador.
 *
 * Meses fora do recorte não entram na soma E não recebem valor: a posição em que
 * eles ficam no array é preenchida com null, para a tabela não desenhar um
 * degrau onde não há coluna.
 */
export function acumularResultado(
  ancora: number,
  mesesResultado: number[],
  mesesVisiveis: Set<number> = TODOS_OS_MESES,
): (number | null)[] {
  const out: (number | null)[] = Array(mesesResultado.length).fill(null)
  let acc = ancora

  for (let i = 0; i < mesesResultado.length; i++) {
    if (!mesesVisiveis.has(i + 1)) continue
    acc += mesesResultado[i]
    out[i] = acc
  }
  return out
}

/**
 * Soma de uma linha nos meses visíveis. Mesmo motivo do total acima: `l.total`
 * e `n.total` guardam o ano fechado, e sob um recorte de meses eles mentiriam.
 */
export function totalVisivel(meses: number[], mesesVisiveis: Set<number> = TODOS_OS_MESES): number {
  let t = 0
  for (let i = 0; i < meses.length; i++) if (mesesVisiveis.has(i + 1)) t += meses[i]
  return t
}

/**
 * Largura de coluna durante o arrasto.
 *
 * O mínimo não é cosmético: sem ele, arrastar para a esquerda além da origem
 * produz largura negativa, e a coluna some sem meio de recuperá-la a não ser
 * recarregando.
 */
export function larguraAoArrastar(inicial: number, dx: number, minimo = 60): number {
  return Math.max(minimo, Math.round(inicial + dx))
}

/**
 * Altura que sobra na janela para a tabela, a partir de onde ela começa.
 *
 * Substituiu um `calc(100vh - 240px)` fixo. O 240 era uma estimativa do que fica
 * acima, mas isso varia em três eixos independentes — barra de filtros aberta ou
 * fechada, modo foco (que remove a faixa de abas) e controles recolhidos. No modo
 * foco o número fixo desperdiçava quase 80px justamente onde o usuário quer área;
 * com os filtros abertos, estourava a tela.
 *
 * `folga` é o respiro abaixo da tabela — o padding inferior da página. Sem ele a
 * tabela encosta na borda e some a sensação de fim de conteúdo.
 *
 * O mínimo evita que uma janela baixa, ou um topo grande demais, produza altura
 * negativa e faça a tabela desaparecer.
 */
export function alturaDisponivel(
  topo: number,
  alturaJanela: number,
  folga = 32,
  minimo = 320,
): number {
  return Math.max(minimo, Math.round(alturaJanela - topo - folga))
}
