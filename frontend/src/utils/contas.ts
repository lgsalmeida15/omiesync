import type { ContaCorrenteItem } from '@/api/dashboard'

export interface GrupoContas {
  /** Chave estável para :key e para o estado de expandido. */
  id: 'consideradas' | 'nao_consideradas' | 'sem_marca'
  rotulo: string
  contas: ContaCorrenteItem[]
}

/**
 * Agrupa as contas correntes pela marca cFluxoCaixa do Omie:
 * 'S' = considerada no fluxo de caixa, 'N' = não considerada.
 *
 * Contas sem marca ficam num terceiro grupo em vez de irem para "não
 * consideradas": a ausência do campo significa que o extrato ainda não
 * sincronizou aquela conta, não que ela tenha sido classificada.
 *
 * Grupos vazios são omitidos, e a ordem de entrada é preservada — o servidor já
 * devolve ordenado por descrição.
 */
export function agruparContas(itens: ContaCorrenteItem[]): GrupoContas[] {
  const grupos: GrupoContas[] = [
    { id: 'consideradas',     rotulo: 'Consideradas',     contas: [] },
    { id: 'nao_consideradas', rotulo: 'Não consideradas', contas: [] },
    { id: 'sem_marca',        rotulo: 'Sem marcação',     contas: [] },
  ]

  for (const c of itens) {
    const marca = marcaDe(c)
    if (marca === 'S')      grupos[0].contas.push(c)
    else if (marca === 'N') grupos[1].contas.push(c)
    else                    grupos[2].contas.push(c)
  }

  return grupos.filter(g => g.contas.length > 0)
}

/** Marca normalizada: a mesma regra de agruparContas, num lugar só. */
function marcaDe(c: ContaCorrenteItem): string {
  return (c.fluxo_caixa ?? '').trim().toUpperCase()
}

export function ehNaoConsiderada(c: ContaCorrenteItem): boolean {
  return marcaDe(c) === 'N'
}

/**
 * Seleção de contas como o servidor a entende: uma lista de inclusão (vazia =
 * todas, a convenção dos outros filtros) e o corte das contas marcadas 'N'.
 *
 * O corte é uma flag, e não "a lista menos as 'N'", para que a tela abra sem
 * esperar a lista de contas e uma conta nova marcada 'N' saia sozinha.
 */
export interface SelecaoContas {
  contas: string[]
  ocultarNaoConsideradas: boolean
}

/** Contas que de fato entram nos números com esta seleção. */
export function contasVisiveis(todas: ContaCorrenteItem[], sel: SelecaoContas): Set<string> {
  const lista = new Set(sel.contas)
  return new Set(
    todas
      .filter(c => !(sel.ocultarNaoConsideradas && ehNaoConsiderada(c)))
      .filter(c => lista.size === 0 || lista.has(c.codigo))
      .map(c => c.codigo),
  )
}

/**
 * Traduz o conjunto que o usuário quer ver de volta para a forma mais curta:
 *
 * - nenhuma 'N' marcada → corte ligado (assim uma 'N' nova continua fora);
 * - lista vazia sempre que ela cobrir tudo o que o corte deixa passar (assim
 *   uma conta nova sem 'N' entra sozinha).
 *
 * Com 'N' parcialmente marcadas o corte desliga e a lista fica explícita: é o
 * único caso em que a flag não descreve a escolha.
 */
export function codificarSelecao(todas: ContaCorrenteItem[], visiveis: Set<string>): SelecaoContas {
  const algumaN = todas.some(c => ehNaoConsiderada(c) && visiveis.has(c.codigo))
  const ocultar = !algumaN
  const universo = todas.filter(c => !(ocultar && ehNaoConsiderada(c)))
  const cobreTudo = universo.every(c => visiveis.has(c.codigo))
  return {
    ocultarNaoConsideradas: ocultar,
    contas: cobreTudo ? [] : todas.filter(c => visiveis.has(c.codigo)).map(c => c.codigo),
  }
}

/** Marca ou desmarca contas (uma, ou um grupo inteiro) e devolve a nova seleção. */
export function alternarContas(
  todas: ContaCorrenteItem[],
  sel: SelecaoContas,
  codigos: string[],
  marcar: boolean,
): SelecaoContas {
  const vis = contasVisiveis(todas, sel)
  for (const cod of codigos) {
    if (marcar) vis.add(cod)
    else vis.delete(cod)
  }
  return codificarSelecao(todas, vis)
}

/** Padrão da tela: todas as contas, menos as marcadas 'N'. */
export const SELECAO_PADRAO: Readonly<SelecaoContas> = { contas: [], ocultarNaoConsideradas: true }
