import { describe, it, expect } from 'vitest'
import {
  agruparContas, alternarContas, codificarSelecao, contasVisiveis, ehNaoConsiderada, SELECAO_PADRAO,
} from './contas'
import type { ContaCorrenteItem } from '@/api/dashboard'

const c = (codigo: string, descricao: string, fluxo_caixa: string): ContaCorrenteItem =>
  ({ codigo, descricao, fluxo_caixa })

describe('agruparContas', () => {
  it("'S' vai para Consideradas", () => {
    const g = agruparContas([c('1', 'Banco A', 'S')])
    expect(g).toHaveLength(1)
    expect(g[0].id).toBe('consideradas')
    expect(g[0].rotulo).toBe('Consideradas')
  })

  it("'N' vai para Não consideradas", () => {
    const g = agruparContas([c('1', 'Banco A', 'N')])
    expect(g[0].id).toBe('nao_consideradas')
    expect(g[0].rotulo).toBe('Não consideradas')
  })

  it('vazio e nulo vão para Sem marcação, não para Não consideradas', () => {
    const g = agruparContas([
      c('1', 'Banco A', ''),
      { codigo: '2', descricao: 'Banco B' } as ContaCorrenteItem,
    ])
    expect(g).toHaveLength(1)
    expect(g[0].id).toBe('sem_marca')
    expect(g[0].contas).toHaveLength(2)
  })

  it('normaliza caixa e espaços da marca', () => {
    const g = agruparContas([c('1', 'A', ' s '), c('2', 'B', 'n')])
    expect(g.map(x => x.id)).toEqual(['consideradas', 'nao_consideradas'])
  })

  it('marca desconhecida cai em Sem marcação em vez de sumir', () => {
    const g = agruparContas([c('1', 'A', 'X')])
    expect(g[0].id).toBe('sem_marca')
  })

  it('separa os três grupos na ordem fixa', () => {
    const g = agruparContas([c('1', 'A', 'N'), c('2', 'B', ''), c('3', 'C', 'S')])
    expect(g.map(x => x.id)).toEqual(['consideradas', 'nao_consideradas', 'sem_marca'])
  })

  it('omite grupos vazios', () => {
    const g = agruparContas([c('1', 'A', 'S'), c('2', 'B', 'S')])
    expect(g).toHaveLength(1)
  })

  it('preserva a ordem de entrada dentro do grupo', () => {
    const g = agruparContas([c('1', 'Zeta', 'S'), c('2', 'Alfa', 'S')])
    expect(g[0].contas.map(x => x.descricao)).toEqual(['Zeta', 'Alfa'])
  })

  it('lista vazia devolve nenhum grupo', () => {
    expect(agruparContas([])).toEqual([])
  })

  it('nenhuma conta é perdida no agrupamento', () => {
    const itens = [c('1', 'A', 'S'), c('2', 'B', 'N'), c('3', 'C', ''), c('4', 'D', 'S')]
    const total = agruparContas(itens).reduce((s, g) => s + g.contas.length, 0)
    expect(total).toBe(itens.length)
  })
})

describe('seleção de contas com o corte das não consideradas', () => {
  // 1 e 2 consideradas, 3 sem marca, 4 e 5 não consideradas.
  const todas = [
    c('1', 'A', 'S'), c('2', 'B', 'S'), c('3', 'C', ''), c('4', 'D', 'N'), c('5', 'E', ' n '),
  ]
  const padrao = { ...SELECAO_PADRAO }
  const vis = (sel: typeof padrao) => [...contasVisiveis(todas, sel)].sort()

  it('o padrão mostra consideradas e sem marca, e esconde as N', () => {
    expect(vis(padrao)).toEqual(['1', '2', '3'])
  })

  it("normaliza a marca: ' n ' também é não considerada", () => {
    expect(ehNaoConsiderada(c('9', 'X', ' n '))).toBe(true)
    expect(ehNaoConsiderada(c('9', 'X', ''))).toBe(false)
  })

  it('desmarcar uma considerada materializa a lista e mantém o corte', () => {
    const s = alternarContas(todas, padrao, ['1'], false)
    expect(s.ocultarNaoConsideradas).toBe(true)
    expect(s.contas).toEqual(['2', '3'])
    expect(vis(s)).toEqual(['2', '3'])
  })

  it('remarcar volta ao padrão, com lista vazia, para conta nova entrar sozinha', () => {
    const s = alternarContas(todas, alternarContas(todas, padrao, ['1'], false), ['1'], true)
    expect(s).toEqual(padrao)
  })

  it('marcar o grupo das não consideradas desliga o corte e volta a "todas"', () => {
    const s = alternarContas(todas, padrao, ['4', '5'], true)
    expect(s).toEqual({ contas: [], ocultarNaoConsideradas: false })
    expect(vis(s)).toEqual(['1', '2', '3', '4', '5'])
  })

  it('desmarcar o grupo das não consideradas religa o corte', () => {
    const tudo = { contas: [], ocultarNaoConsideradas: false }
    expect(alternarContas(todas, tudo, ['4', '5'], false)).toEqual(padrao)
  })

  it('marcar só uma N desliga o corte e deixa a lista explícita, sem trazer a outra N', () => {
    const s = alternarContas(todas, padrao, ['4'], true)
    expect(s.ocultarNaoConsideradas).toBe(false)
    expect(s.contas).toEqual(['1', '2', '3', '4'])
    expect(vis(s)).toEqual(['1', '2', '3', '4'])
  })

  it('"Marcar todas" (todas visíveis) traz as N e não deixa lista', () => {
    const s = codificarSelecao(todas, new Set(todas.map(x => x.codigo)))
    expect(s).toEqual({ contas: [], ocultarNaoConsideradas: false })
  })

  it('sem nenhuma conta N o corte fica ligado, para uma N futura já nascer fora', () => {
    const semN = todas.slice(0, 3)
    expect(codificarSelecao(semN, new Set(['1', '2', '3']))).toEqual(padrao)
  })

  it('a lista sai na ordem das contas, não na ordem dos cliques', () => {
    const s = alternarContas(todas, { contas: ['3'], ocultarNaoConsideradas: true }, ['1'], true)
    expect(s.contas).toEqual(['1', '3'])
  })
})
