<template>
  <div class="ct">
    <div v-if="carregando" class="ct-state"><AppSpinner /> Carregando carteira...</div>
    <div v-else-if="erro" class="ct-state ct-state--erro">{{ erro }}</div>

    <template v-else-if="dados">
      <!-- Aviso de recorte: o saldo das contas não sabe responder a filtro de
           categoria, departamento ou cliente. Os números continuam corretos
           como acumulado do recorte — o que muda é a pergunta que respondem, e
           calar isso apresentaria um recorte como posição de caixa. -->
      <div v-if="!dados.ancora_aplicavel" class="ct-aviso">
        O recorte por categoria, departamento ou cliente não se aplica ao saldo das
        contas: os valores abaixo são o acumulado do recorte, partindo de zero — não
        a posição de caixa.
      </div>

      <!-- ── Indicadores ─────────────────────────────────────────────── -->
      <section class="ct-kpis">
        <div class="ct-tile">
          <div class="k">{{ dados.ancora_aplicavel ? 'Saldo em contas' : 'Acumulado do recorte' }}</div>
          <div class="v">{{ fmtMoedaExata(r.saldo_atual, 0) }}</div>
          <div class="s">{{ dados.contas.length }} conta(s) · {{ nomeMes }} de {{ dados.ano }}</div>
        </div>
        <div class="ct-tile">
          <div class="k">Entradas realizadas</div>
          <div class="v pos">{{ fmtMoedaExata(r.entradas_realizadas, 0) }}</div>
          <div class="s">previstas {{ fmtMoeda(r.entradas_previstas) }}</div>
        </div>
        <div class="ct-tile">
          <div class="k">Saídas realizadas</div>
          <div class="v neg">{{ fmtMoedaExata(r.saidas_realizadas, 0) }}</div>
          <div class="s">previstas {{ fmtMoeda(r.saidas_previstas) }}</div>
        </div>
        <div class="ct-tile">
          <div class="k">Variação do mês</div>
          <div class="v" :class="r.variacao >= 0 ? 'pos' : 'neg'">
            {{ fmtMoedaExata(r.variacao, 0) }}
          </div>
          <div class="s">abertura {{ fmtMoeda(r.saldo_inicial) }}</div>
        </div>
        <div class="ct-tile">
          <div class="k">Saldo previsto no fim do mês</div>
          <div class="v">{{ fmtMoedaExata(r.saldo_previsto, 0) }}</div>
          <div class="s">com o previsto ainda não baixado</div>
        </div>
      </section>

      <div class="ct-grid">
        <!-- ── Evolução do saldo ─────────────────────────────────────── -->
        <section class="ct-card">
          <div class="ct-card-head">
            <div class="ct-card-title">EVOLUÇÃO DO SALDO</div>
            <div class="ct-card-sub">realizado sólido · previsto tracejado</div>
          </div>
          <div class="ct-card-body">
            <svg v-if="grafico.pontos.length > 1" class="ct-svg"
                 :viewBox="`0 0 ${G.w} ${G.h}`" preserveAspectRatio="none"
                 role="img" aria-label="Saldo consolidado por dia">
              <line v-for="(y, i) in grafico.linhas" :key="i"
                    :x1="G.padL" :y1="y" :x2="G.w - 6" :y2="y" class="ct-grid-line" />
              <path v-if="grafico.area" :d="grafico.area" class="ct-area" />
              <polyline v-if="grafico.real" :points="grafico.real" class="ct-linha" />
              <polyline v-if="grafico.prev" :points="grafico.prev" class="ct-linha ct-linha--prev" />
            </svg>
            <div v-else class="ct-vazio">Sem movimento no mês.</div>
            <div v-if="grafico.pontos.length > 1" class="ct-eixo">
              <span>{{ grafico.pontos[0].data }}</span>
              <span>{{ grafico.pontos[grafico.pontos.length - 1].data }}</span>
            </div>
          </div>
        </section>

        <!-- ── Saldo por conta ───────────────────────────────────────── -->
        <section class="ct-card">
          <div class="ct-card-head">
            <div class="ct-card-title">SALDO POR CONTA</div>
            <div class="ct-card-sub">{{ dados.contas.length }} com movimento no mês</div>
          </div>
          <div class="ct-card-body ct-contas">
            <div v-for="c in contasOrdenadas" :key="c.empresa_id + c.codigo_conta_corrente"
                 class="ct-conta">
              <div class="ct-conta-id">
                <div class="n">{{ c.descricao }}</div>
                <div class="b">
                  {{ c.nome_empresa }}
                  <span v-if="!c.ancora_real" class="ct-sem-ancora"
                        title="Saldo de abertura ainda não sincronizado para este mês">
                    sem saldo de abertura
                  </span>
                </div>
              </div>
              <div class="ct-conta-val">
                <div class="sa" :class="c.saldo_atual < 0 ? 'neg' : ''">
                  {{ fmtMoeda(c.saldo_atual) }}
                </div>
                <div class="sp">previsto {{ fmtMoeda(c.saldo_previsto) }}</div>
              </div>
              <div class="ct-barra">
                <div class="ct-barra-fill"
                     :class="c.saldo_atual < 0 ? 'ct-barra-fill--neg' : ''"
                     :style="{ width: larguraBarra(c.saldo_atual) }"></div>
              </div>
            </div>
            <div v-if="!dados.contas.length" class="ct-vazio">
              Nenhuma conta com movimento no período.
            </div>
          </div>
        </section>
      </div>

      <!-- ── Movimento diário ────────────────────────────────────────── -->
      <section class="ct-card">
        <div class="ct-card-head">
          <div class="ct-card-title">MOVIMENTO DIÁRIO DAS CONTAS</div>
          <div class="ct-card-sub">entradas e saídas por dia · saldo ao fim do dia</div>
        </div>
        <div class="ct-tabela-wrap">
          <table class="ct-tabela">
            <thead>
              <tr>
                <th>Data</th><th>Entradas</th><th>Saídas</th>
                <th>Líquido</th><th>Saldo acumulado</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="d in dados.dias" :key="d.data" :class="{ 'ct-prev': !d.realizado }">
                <td>
                  {{ d.data }}
                  <span v-if="!d.realizado" class="ct-tag">previsto</span>
                </td>
                <td class="pos">{{ fmtMoeda(d.entradas) }}</td>
                <td class="neg">{{ fmtMoeda(-d.saidas) }}</td>
                <td :class="d.liquido >= 0 ? 'pos' : 'neg'">{{ fmtMoeda(d.liquido) }}</td>
                <td>{{ fmtMoeda(d.saldo_acumulado) }}</td>
              </tr>
              <tr v-if="!dados.dias.length">
                <td colspan="5" class="ct-vazio">Sem lançamentos no mês.</td>
              </tr>
            </tbody>
            <tfoot v-if="dados.dias.length">
              <tr>
                <td>{{ nomeMes }}</td>
                <td class="pos">{{ fmtMoeda(r.entradas_realizadas + r.entradas_previstas) }}</td>
                <td class="neg">{{ fmtMoeda(-(r.saidas_realizadas + r.saidas_previstas)) }}</td>
                <td>{{ fmtMoeda(r.saldo_previsto - r.saldo_inicial) }}</td>
                <td>{{ fmtMoeda(r.saldo_previsto) }}</td>
              </tr>
            </tfoot>
          </table>
        </div>
      </section>
    </template>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { fetchCarteira, type CarteiraData } from '@/api/carteira'
import type { DashboardParams } from '@/api/dashboard'
import AppSpinner from '@/components/ui/AppSpinner.vue'
import { fmtMoeda, fmtMoedaExata } from '@/utils/formato'

const props = defineProps<{
  grupoId: string
  filtros: DashboardParams
  mes: number
}>()

const dados = ref<CarteiraData | null>(null)
const carregando = ref(false)
const erro = ref('')

/** Atalho: o resumo é citado em quase todo bloco do template. */
const r = computed(() => dados.value!.resumo)

const NOMES = ['Janeiro','Fevereiro','Março','Abril','Maio','Junho',
               'Julho','Agosto','Setembro','Outubro','Novembro','Dezembro']
const nomeMes = computed(() => NOMES[(dados.value?.mes ?? 1) - 1])

/** Maior saldo é a escala da barra — negativo não entra, a barra dele é vermelha. */
const contasOrdenadas = computed(() =>
  [...(dados.value?.contas ?? [])].sort((a, b) => b.saldo_atual - a.saldo_atual))

const maiorSaldo = computed(() =>
  Math.max(...(dados.value?.contas ?? []).map(c => Math.abs(c.saldo_atual)), 1))

function larguraBarra(v: number): string {
  return `${Math.max(2, (Math.abs(v) / maiorSaldo.value) * 100)}%`
}

/*
 * Gráfico da escada do saldo.
 *
 * Desenhado à mão em SVG, e não com biblioteca, pelo mesmo motivo dos outros
 * gráficos da pasta: é uma série só, sem interação, e a dependência custaria
 * mais que o desenho.
 *
 * O trecho previsto é uma polyline separada que COMEÇA no último ponto
 * realizado — sem esse ponto compartilhado a linha apareceria interrompida no
 * dia de hoje.
 */
const G = { w: 720, h: 200, padL: 8, padT: 12, padB: 16 }

const grafico = computed(() => {
  const vazio = { pontos: [] as { data: string }[], real: '', prev: '', area: '', linhas: [] as number[] }
  const dias = dados.value?.dias ?? []
  if (dias.length < 2) return vazio

  const vals = dias.map(d => d.saldo_acumulado)
  const min = Math.min(...vals, 0)
  const max = Math.max(...vals, 0)
  const span = max - min || 1

  const x = (i: number) => G.padL + (i / (dias.length - 1)) * (G.w - G.padL - 6)
  const y = (v: number) => G.padT + (1 - (v - min) / span) * (G.h - G.padT - G.padB)

  const pts = dias.map((d, i) => ({ x: x(i), y: y(d.saldo_acumulado), data: d.data, real: d.realizado }))

  // Fronteira: último dia realizado. Sem nenhum, tudo é projeção.
  let corte = -1
  pts.forEach((p, i) => { if (p.real) corte = i })

  const serial = (sub: typeof pts) => sub.map(p => `${p.x.toFixed(1)},${p.y.toFixed(1)}`).join(' ')
  const reais = corte >= 0 ? pts.slice(0, corte + 1) : []
  const prevs = corte >= 0 ? pts.slice(corte) : pts // inclui o ponto de corte

  const base = (G.h - G.padB).toFixed(1)
  const area = reais.length > 1
    ? [
        `M${reais[0].x.toFixed(1)},${reais[0].y.toFixed(1)}`,
        ...reais.slice(1).map(p => `L${p.x.toFixed(1)},${p.y.toFixed(1)}`),
        `L${reais[reais.length - 1].x.toFixed(1)},${base}`,
        `L${reais[0].x.toFixed(1)},${base}`,
        'Z',
      ].join(' ')
    : ''

  return {
    pontos: pts,
    real: reais.length > 1 ? serial(reais) : '',
    prev: prevs.length > 1 ? serial(prevs) : '',
    area,
    linhas: [0, 0.25, 0.5, 0.75, 1].map(f => G.padT + f * (G.h - G.padT - G.padB)),
  }
})

async function carregar() {
  if (!props.grupoId) return
  carregando.value = true
  erro.value = ''
  try {
    dados.value = await fetchCarteira(props.grupoId, { ...props.filtros, mes: props.mes })
  } catch (e: unknown) {
    const msg = (e as { response?: { data?: { message?: string } } })?.response?.data?.message
    erro.value = msg || 'Erro ao carregar carteira'
  } finally {
    carregando.value = false
  }
}

watch(() => [props.grupoId, props.filtros, props.mes], carregar, { deep: true, immediate: true })
</script>

<style scoped>
.ct { display: flex; flex-direction: column; gap: 16px; }

.ct-state {
  padding: 48px; text-align: center; gap: 10px;
  display: flex; align-items: center; justify-content: center;
  font-family: var(--font-body); font-size: var(--fs-xs); color: var(--text-dim);
}
.ct-state--erro { color: var(--danger); }

.ct-aviso {
  padding: 8px 12px; border-radius: var(--r-sm);
  background: var(--warning-weak); color: var(--warning);
  font-size: var(--fs-xs);
}

.pos { color: var(--success); }
.neg { color: var(--danger); }

/* ── Indicadores ─────────────────────────────────────────────────────── */
.ct-kpis { display: grid; grid-template-columns: repeat(5, 1fr); gap: 10px; }
.ct-tile {
  background: var(--tile-bg); border: 1px solid var(--tile-border);
  border-radius: 10px; padding: 11px 13px;
}
.ct-tile .k {
  font-size: 9.5px; letter-spacing: .07em; text-transform: uppercase;
  color: var(--text-dim); font-weight: 600;
}
.ct-tile .v {
  font-size: var(--fs-lg); font-weight: 700; margin-top: 4px;
  font-variant-numeric: tabular-nums;
}
.ct-tile .s { font-size: var(--fs-xs); color: var(--text-muted); margin-top: 2px; }

/* ── Cartões ─────────────────────────────────────────────────────────── */
.ct-grid { display: grid; grid-template-columns: 1.35fr 1fr; gap: 14px; }

.ct-card {
  background: var(--surface); border: 1px solid var(--border);
  border-radius: var(--r); box-shadow: var(--shadow-sm); overflow: hidden;
}
.ct-card-head {
  display: flex; justify-content: space-between; align-items: center;
  padding: 9px 13px; background: var(--card-header-bg);
  border-bottom: 1px solid var(--divider);
}
.ct-card-title {
  font-size: var(--fs-xs); letter-spacing: .07em; font-weight: 700;
  color: var(--text-muted);
}
.ct-card-sub { font-size: 10.5px; color: var(--text-dim); }
.ct-card-body { padding: 12px 13px; }

.ct-vazio { padding: 24px; text-align: center; color: var(--text-dim); font-size: var(--fs-xs); }

/* ── Gráfico ─────────────────────────────────────────────────────────── */
.ct-svg { width: 100%; height: 200px; display: block; }
.ct-grid-line { stroke: var(--chart-grid); stroke-width: 1; }
.ct-area { fill: var(--primary); opacity: .10; }
.ct-linha {
  fill: none; stroke: var(--primary); stroke-width: 2;
  vector-effect: non-scaling-stroke;
}
.ct-linha--prev { stroke-dasharray: 4 4; opacity: .6; }
.ct-eixo {
  display: flex; justify-content: space-between;
  font-size: var(--fs-xs); color: var(--chart-axis); margin-top: 4px;
}

/* ── Lista de contas ─────────────────────────────────────────────────── */
.ct-contas { display: flex; flex-direction: column; gap: 7px; }
.ct-conta {
  display: grid; grid-template-columns: 1fr auto; gap: 2px 10px;
  padding: 9px 11px; border: 1px solid var(--tile-border);
  border-radius: 9px; background: var(--tile-bg);
}
.ct-conta-id .n { font-weight: 600; }
.ct-conta-id .b { font-size: 10.5px; color: var(--text-dim); }
.ct-sem-ancora {
  margin-left: 6px; padding: 0 5px; border-radius: 4px;
  background: var(--warning-weak); color: var(--warning); font-weight: 600;
}
.ct-conta-val { text-align: right; }
.ct-conta-val .sa { font-size: var(--fs-md); font-weight: 700; font-variant-numeric: tabular-nums; }
.ct-conta-val .sp { font-size: 10.5px; color: var(--text-dim); }
.ct-barra {
  grid-column: 1 / -1; margin-top: 5px; height: 3px;
  border-radius: 2px; background: var(--divider);
}
.ct-barra-fill { height: 100%; border-radius: 2px; background: var(--primary); opacity: .75; }
.ct-barra-fill--neg { background: var(--danger); }

/* ── Tabela intradia ─────────────────────────────────────────────────── */
.ct-tabela-wrap { max-height: 420px; overflow: auto; }
.ct-tabela { width: 100%; border-collapse: collapse; font-variant-numeric: tabular-nums; }
.ct-tabela th {
  position: sticky; top: 0; z-index: 1; background: var(--surface);
  font-size: 9.5px; letter-spacing: .06em; text-transform: uppercase;
  color: var(--text-dim); font-weight: 600; text-align: right;
  padding: 7px 10px; border-bottom: 1px solid var(--border);
}
.ct-tabela th:first-child, .ct-tabela td:first-child { text-align: left; }
.ct-tabela td {
  padding: 6px 10px; border-bottom: 1px solid var(--divider);
  text-align: right; font-size: 12.5px;
}
.ct-tabela tbody tr:hover { background: var(--surface-2); }
.ct-prev { opacity: .65; }
.ct-tag {
  margin-left: 6px; padding: 1px 5px; border-radius: 4px;
  background: var(--primary-weak); color: var(--primary);
  font-size: 9.5px; font-weight: 700;
}
.ct-tabela tfoot td {
  font-weight: 700; background: var(--card-header-bg);
  border-top: 1px solid var(--border-strong); border-bottom: 0;
  position: sticky; bottom: 0;
}

@media (max-width: 1100px) {
  .ct-kpis { grid-template-columns: repeat(2, 1fr); }
  .ct-grid { grid-template-columns: 1fr; }
}
</style>
