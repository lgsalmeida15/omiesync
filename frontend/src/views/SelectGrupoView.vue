<template>
  <div class="select-grupo-page">
    <div class="shell">
      <header class="head">
        <div class="head-main">
          <div class="logo">
            <div class="logo-icon">
              <span class="logo-marca" aria-hidden="true" />
              <span class="logo-letra" aria-hidden="true">V</span>
            </div>
            <div class="logo-text">Visi<span>ON</span></div>
          </div>

          <h1 class="title">{{ podePlataforma ? 'Selecionar contexto' : 'Selecionar grupo' }}</h1>
          <p class="subtitle">{{ subtitulo }}</p>
        </div>
      </header>

      <div v-if="loading" class="loading">Carregando...</div>

      <template v-else>
        <!-- Plataforma primeiro: e o lugar onde o admin global trabalha. Sem
             esta opcao ele entraria num grupo e o painel dele ficaria sem
             caminho de volta que nao fosse deslogar. Faixa de largura total
             porque e um contexto de natureza diferente da lista de grupos. -->
        <button
          v-if="podePlataforma"
          class="plataforma"
          :class="{ selected: selectedId === PLATAFORMA }"
          :disabled="!!selecting"
          @click="entrarNaPlataforma"
        >
          <div class="ico">P</div>
          <div class="info">
            <div class="nome">Plataforma</div>
            <div class="desc">Administracao de todos os grupos</div>
          </div>
          <div v-if="selecting === PLATAFORMA" class="spinner" />
          <svg v-else class="chev" width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><path d="m9 18 6-6-6-6" /></svg>
        </button>

        <div v-if="!podePlataforma && grupos.length === 0" class="empty">
          Nenhum grupo disponivel.
        </div>

        <template v-else-if="grupos.length">
          <!-- A busca so aparece quando a lista e grande o bastante para que
               varrer com os olhos custe mais que digitar. -->
          <div v-if="grupos.length > 8" class="toolbar">
            <div class="search">
              <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><circle cx="11" cy="11" r="7" /><path d="m20 20-3.5-3.5" /></svg>
              <input
                v-model="busca"
                type="search"
                placeholder="Buscar grupo por nome ou slug..."
                aria-label="Buscar grupo"
              />
            </div>
            <div class="count">{{ filtrados.length }} de {{ grupos.length }} grupos</div>
          </div>

          <div class="section-row"><span class="eyebrow">Seus grupos</span></div>

          <div class="grid">
            <button
              v-for="g in filtrados"
              :key="g.id"
              class="card"
              :class="{ selected: selectedId === g.id }"
              :disabled="!!selecting"
              @click="handleSelect(g.id)"
            >
              <div class="ico">{{ g.nome[0].toUpperCase() }}</div>
              <div class="info">
                <div class="nome">{{ g.nome }}</div>
                <div class="slug">{{ g.slug }}</div>
              </div>
              <div v-if="selecting === g.id" class="spinner" />
              <svg v-else class="chev" width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><path d="m9 18 6-6-6-6" /></svg>
            </button>

            <div v-if="!filtrados.length" class="empty">
              Nenhum grupo encontrado para essa busca.
            </div>
          </div>
        </template>
      </template>

      <div v-if="error" class="error">{{ error }}</div>

      <div v-if="isTroca" class="foot">
        <button class="cancel-btn" @click="cancelar">Cancelar</button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { useRouter, useRoute } from 'vue-router'
import { useAuthStore, type GrupoInfo } from '@/stores/auth'
import { destinoAposEntrar } from '@/utils/navegacao'

const auth     = useAuthStore()
const router   = useRouter()
const route    = useRoute()

// isTroca = usuário já autenticado quer trocar de grupo
const isTroca  = computed(() => !!auth.accessToken)

// Valor sentinela para o botao da Plataforma, que nao tem id de grupo.
const PLATAFORMA = '__plataforma__'

const grupos   = ref<GrupoInfo[]>([])
const loading  = ref(false)
const selecting = ref('')
const selectedId = ref('')
const error    = ref('')
const busca    = ref('')
const podePlataforma = ref(auth.podePlataforma)

const subtitulo = computed(() => {
  if (podePlataforma.value) return 'Escolha onde entrar: administrar a plataforma ou trabalhar em um grupo.'
  return isTroca.value ? 'Escolha o grupo para continuar' : 'Você pertence a múltiplos grupos. Escolha um para continuar.'
})

// Busca sem acento: quem digita "ipe" espera achar "Ipê".
function normaliza(s: string) {
  return s.toLowerCase().normalize('NFD').replace(/[̀-ͯ]/g, '')
}

const filtrados = computed(() => {
  const q = normaliza(busca.value.trim())
  if (!q) return grupos.value
  return grupos.value.filter(g => normaliza(`${g.nome} ${g.slug}`).includes(q))
})

onMounted(async () => {
  if (isTroca.value) {
    // Autenticado trocando de contexto: o servidor diz quais sao os destinos.
    loading.value = true
    try {
      const ctxs = await auth.fetchContextos()
      grupos.value = ctxs.grupos
      podePlataforma.value = ctxs.pode_plataforma
    } catch {
      error.value = 'Erro ao carregar contextos.'
    } finally {
      loading.value = false
    }
  } else {
    // Fluxo de login: usa o que veio na resposta do /auth/login.
    grupos.value = auth.pendingGrupos
    podePlataforma.value = auth.podePlataforma
    if (grupos.value.length === 0 && !podePlataforma.value) {
      // Sem estado pendente — redireciona para login
      router.replace('/login')
    }
  }
})

async function entrarNaPlataforma() {
  await entrar(PLATAFORMA, () =>
    isTroca.value ? auth.trocaContexto('plataforma') : auth.selectContexto('plataforma'))
}

async function handleSelect(grupoID: string) {
  await entrar(grupoID, () =>
    isTroca.value ? auth.trocaGrupo(grupoID) : auth.selectGrupo(grupoID))
}

async function entrar(marca: string, acao: () => Promise<void>) {
  if (selecting.value) return
  selecting.value = marca
  selectedId.value = marca
  error.value = ''

  try {
    await acao()
    // destinoAposEntrar recusa redirect externo e cai na tela do contexto
    // quando nao ha redirect — '/' mandaria quem entrou na plataforma para um
    // 403, e ROTA_PLATAFORMA faria o mesmo com quem entrou num grupo.
    router.push(destinoAposEntrar(auth.contexto, route.query.redirect as string))
  } catch {
    error.value = 'Erro ao entrar. Tente novamente.'
    selectedId.value = ''
  } finally {
    selecting.value = ''
  }
}

function cancelar() {
  router.back()
}
</script>

<style scoped>
.select-grupo-page {
  min-height: 100vh;
  background: var(--bg);
  display: flex;
  flex-direction: column;
  padding: var(--sp-6) var(--sp-5) var(--sp-7);
}

/* A pagina inteira em vez de um card estreito: com dezenas de grupos a lista
   vertical virava rolagem longa dentro de uma coluna de 440px. */
.shell {
  width: 100%;
  max-width: 1180px;
  margin: 0 auto;
  display: flex;
  flex-direction: column;
  gap: var(--sp-5);
}

.head { display: flex; align-items: flex-start; justify-content: space-between; gap: var(--sp-4); flex-wrap: wrap; }

.logo {
  display: flex;
  align-items: center;
  gap: 10px;
}

.logo-icon {
  width: 36px; height: 36px;
  display: grid; place-items: center;
}
.logo-icon .logo-marca { width: 36px; height: 36px; }
/* A logo entra como MASCARA e nao como imagem: o PNG tem a forma no canal
   alfa, e a cor vem do token, entao a marca acompanha os dois temas com um
   arquivo so. O lilas claro do arquivo sobre o fundo claro ficaria invisivel. */
.logo-marca {
  display: block;
  background: var(--primary);
  -webkit-mask: url('/logo-vision.png') center / contain no-repeat;
          mask: url('/logo-vision.png') center / contain no-repeat;
}
/* Sem suporte a mascara, volta ao quadrado com gradiente e a letra. */
@supports not ((mask-image: url('/logo-vision.png')) or (-webkit-mask-image: url('/logo-vision.png'))) {
  .logo-marca { display: none; }
  .logo-letra { display: grid; }
}
.logo-letra { display: none; place-items: center; }
@supports not ((mask-image: url('/logo-vision.png')) or (-webkit-mask-image: url('/logo-vision.png'))) {
  .logo-icon {
    border-radius: 10px;
    background: linear-gradient(135deg, var(--primary), var(--primary-line));
    font-size: var(--fs-lg); font-weight: 800; color: var(--text-oncolor);
  }
}

.logo-text {
  font-size: var(--fs-lg); font-weight: 800; color: var(--text);
}
.logo-text span { color: var(--primary); }

.title {
  font-size: var(--fs-xl); font-weight: 700; letter-spacing: -.02em;
  color: var(--text); margin: var(--sp-2) 0 0;
}

.subtitle {
  font-size: var(--fs-sm); color: var(--text-muted);
  margin: var(--sp-1) 0 0; line-height: 1.5; max-width: 56ch;
}

.loading, .empty {
  color: var(--text-dim); font-size: var(--fs-sm); text-align: center; padding: var(--sp-6) 0;
  grid-column: 1 / -1;
}

/* ── Busca ── */
.toolbar { display: flex; align-items: center; gap: var(--sp-3); flex-wrap: wrap; }
.search { position: relative; flex: 1; min-width: 240px; max-width: 420px; }
.search input {
  width: 100%; height: 38px; padding: 0 14px 0 36px;
  border-radius: var(--r-sm); border: 1px solid var(--border);
  background: var(--surface); color: var(--text);
  font: inherit; font-size: var(--fs-sm);
  transition: var(--transition);
}
.search input::placeholder { color: var(--text-dim); }
.search input:focus { outline: none; border-color: var(--primary); box-shadow: 0 0 0 3px var(--primary-weak); }
.search svg { position: absolute; left: 12px; top: 50%; transform: translateY(-50%); color: var(--text-dim); }
.count { font-size: var(--fs-xs); color: var(--text-dim); font-weight: 600; letter-spacing: .04em; text-transform: uppercase; }

.section-row { display: flex; align-items: center; gap: var(--sp-3); }
.section-row::after { content: ""; flex: 1; height: 1px; background: var(--divider); }

/* ── Plataforma ──
   Se destaca de proposito: e o contexto em que uma acao alcanca todos os
   clientes de uma vez, e por isso ocupa a largura toda, acima da grade. */
.plataforma {
  display: flex; align-items: center; gap: var(--sp-4);
  width: 100%; text-align: left;
  padding: var(--sp-4) var(--sp-5);
  border-radius: var(--r);
  border: 1px solid var(--primary-line);
  background: var(--primary-weak);
  color: var(--text); font: inherit; cursor: pointer;
  transition: var(--transition);
  box-shadow: 0 2px 0 var(--depth-primary);
}
.plataforma:hover:not(:disabled) { border-color: var(--primary); transform: translateY(-1px); }
.plataforma:active:not(:disabled) { transform: translateY(2px); box-shadow: none; }
.plataforma .ico {
  width: 42px; height: 42px;
  background: linear-gradient(135deg, var(--primary), var(--primary-line));
  font-size: var(--fs-md);
}
.plataforma .nome { font-size: var(--fs-md); font-weight: 700; }
.plataforma .desc { font-size: var(--fs-sm); color: var(--text-muted); }

/* ── Grade de grupos ── */
.grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(268px, 1fr));
  gap: var(--sp-3);
}

.card {
  display: flex; align-items: center; gap: var(--sp-3);
  padding: var(--sp-3) var(--sp-4);
  min-height: 72px;
  border-radius: var(--r);
  border: 1px solid var(--border);
  background: var(--surface);
  color: var(--text); font: inherit; text-align: left; cursor: pointer;
  transition: var(--transition);
  box-shadow: 0 2px 0 var(--depth);
}
.card:hover:not(:disabled) { border-color: var(--primary); background: var(--primary-weak); transform: translateY(-1px); }
.card:active:not(:disabled) { transform: translateY(2px); box-shadow: none; }

.card.selected, .plataforma.selected { border-color: var(--primary); background: var(--primary-weak); }
.card:disabled, .plataforma:disabled { opacity: .6; cursor: default; }

.ico {
  width: 38px; height: 38px; border-radius: var(--r-sm); flex-shrink: 0;
  display: grid; place-items: center;
  font-size: var(--fs-base); font-weight: 800; color: var(--text-oncolor);
  background: linear-gradient(135deg, var(--primary), var(--primary-line));
}

.info { flex: 1; min-width: 0; }

.nome {
  font-size: var(--fs-base); font-weight: 600; color: var(--text);
  white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
}

.slug {
  font-family: var(--font-body); font-size: var(--fs-xs); color: var(--text-dim);
  white-space: nowrap; overflow: hidden; text-overflow: ellipsis; margin-top: 1px;
}

.chev { margin-left: auto; flex-shrink: 0; color: var(--text-dim); opacity: 0; transition: var(--transition); }
.card:hover .chev, .plataforma:hover .chev { opacity: 1; color: var(--primary); }
.plataforma .chev { opacity: 1; }

.spinner {
  width: 16px; height: 16px; border-radius: 50%; flex-shrink: 0; margin-left: auto;
  border: 2px solid var(--border-strong);
  border-top-color: var(--primary);
  animation: spin 0.7s linear infinite;
}

@keyframes spin { to { transform: rotate(360deg); } }

.error {
  font-size: var(--fs-sm); color: var(--danger);
  background: var(--danger-weak);
  border: 1px solid var(--danger-weak);
  border-radius: var(--r-sm);
  padding: 10px 14px;
}

.foot { display: flex; justify-content: center; margin-top: var(--sp-2); }

.cancel-btn {
  background: transparent;
  border: 1px solid var(--border);
  border-radius: var(--r-sm);
  color: var(--text-muted);
  padding: 10px var(--sp-5);
  cursor: pointer;
  font: inherit;
  font-size: var(--fs-sm);
  transition: var(--transition);
}
.cancel-btn:hover { background: var(--surface-2); color: var(--text); }

@media (max-width: 640px) {
  .select-grupo-page { padding: var(--sp-5) var(--sp-4) var(--sp-6); }
  .title { font-size: var(--fs-lg); }
  .grid { grid-template-columns: 1fr; }
}
</style>
