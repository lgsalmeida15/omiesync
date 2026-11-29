import api from './client'
import { paramsToQuery, type DashboardParams } from './dashboard'

/**
 * Aba Carteira: posição de caixa por conta corrente e movimento diário.
 *
 * Espelha internal/dados/carteira.go — as duas pontas precisam falar dos mesmos
 * campos, e o backend é quem monta a escada do saldo acumulado.
 */

export interface CarteiraConta {
  codigo_conta_corrente: string
  descricao: string
  empresa_id: string
  nome_empresa: string
  /** Saldo real da conta no dia 1 do mês (saldo_por_contas). */
  saldo_inicial: number
  /**
   * Falso quando a conta ainda não foi sincronizada naquele mês: `saldo_inicial`
   * é zero por ausência de dado, não por a conta estar zerada. A tela marca a
   * diferença em vez de apresentar as duas como a mesma coisa.
   */
  ancora_real: boolean

  entradas_realizadas: number
  saidas_realizadas: number
  entradas_previstas: number
  saidas_previstas: number

  /** inicial + realizado do mês. */
  saldo_atual: number
  /** saldo_atual + o que ainda deve entrar e sair até o fim do mês. */
  saldo_previsto: number
}

export interface CarteiraDia {
  dia: number
  data: string // DD/MM/YYYY
  entradas: number
  saidas: number
  liquido: number
  /** Saldo consolidado ao fim do dia — vem pronto do servidor. */
  saldo_acumulado: number
  /** O dia tem ao menos um movimento de conta corrente; falso = só projeção. */
  realizado: boolean
}

export interface CarteiraResumo {
  saldo_inicial: number
  entradas_realizadas: number
  saidas_realizadas: number
  entradas_previstas: number
  saidas_previstas: number
  variacao: number
  saldo_atual: number
  saldo_previsto: number
}

export interface CarteiraData {
  ano: number
  mes: number
  contas: CarteiraConta[]
  dias: CarteiraDia[]
  resumo: CarteiraResumo
  /** Ver DashboardData.ancora_aplicavel. Falso: os saldos partem do zero. */
  ancora_aplicavel: boolean
}

export async function fetchCarteira(
  grupoID: string,
  params: DashboardParams & { mes?: number } = {},
): Promise<CarteiraData> {
  const query = paramsToQuery(params)
  if (params.mes) query.mes = String(params.mes)
  const { data } = await api.get(`/dados/${grupoID}/carteira`, { params: query })
  return data.data as CarteiraData
}
