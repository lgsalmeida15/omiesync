<template>
  <div class="perfil-page">
    <div class="page-head">
      <div>
        <div class="section-title">CONTA</div>
        <h1 class="page-title">Meu perfil</h1>
        <p class="page-sub">Seus dados de acesso, preferencias de exibicao e seguranca da conta.</p>
      </div>
    </div>

    <div class="cols">
      <!-- ── Identidade ──
           Fica fixa enquanto a coluna de acoes rola: e a referencia de QUEM e
           ONDE a pessoa esta enquanto ela mexe em senha e preferencias. -->
      <aside class="card ident">
        <div class="ident-top">
          <div class="avatar-xl">{{ initials }}</div>
          <div>
            <div class="ident-nome">{{ auth.user?.nome }}</div>
            <div class="ident-email">{{ auth.user?.email }}</div>
          </div>
          <div class="ident-pills">
            <span class="pill pill-accent">{{ auth.user?.role }}</span>
            <span class="pill pill-gray"><span class="dot" />{{ rotuloContexto }}</span>
          </div>
        </div>

        <div class="ident-rows">
          <div class="row">
            <span class="k">Contexto</span>
            <span class="v">{{ rotuloContexto }}</span>
          </div>
          <div v-if="auth.nomeGrupoAtivo" class="row">
            <span class="k">Grupo ativo</span>
            <span class="v">{{ auth.nomeGrupoAtivo }}</span>
          </div>
          <div v-if="qtdGrupos" class="row">
            <span class="k">Grupos</span>
            <span class="v">{{ qtdGrupos }} {{ qtdGrupos === 1 ? 'grupo' : 'grupos' }}</span>
          </div>
        </div>

        <!-- So aparece para quem tem para onde trocar: com um unico destino, o
             botao levaria a uma tela que escolhe o que ja esta escolhido. -->
        <div v-if="podeTrocar" class="ident-foot">
          <button class="btn-secondary" @click="trocarContexto">Trocar de contexto</button>
        </div>
      </aside>

      <div class="stack">
        <section class="card">
          <div class="panel-head">
            <div>
              <h2>Preferencias</h2>
              <p>Valem apenas para este navegador.</p>
            </div>
          </div>
          <div class="panel-body panel-body-tight">
            <div class="pref">
              <div>
                <div class="lbl">Tema da interface</div>
                <div class="hint">Claro para ambientes iluminados, escuro para uso prolongado.</div>
              </div>
              <div class="seg" role="group" aria-label="Tema da interface">
                <button
                  :class="{ on: ui.theme === 'light' }"
                  :aria-pressed="ui.theme === 'light'"
                  @click="ui.theme = 'light'"
                >Claro</button>
                <button
                  :class="{ on: ui.theme === 'dark' }"
                  :aria-pressed="ui.theme === 'dark'"
                  @click="ui.theme = 'dark'"
                >Escuro</button>
              </div>
            </div>
          </div>
        </section>

        <section class="card">
          <div class="panel-head">
            <div>
              <h2>Seguranca</h2>
              <p>Alterar a senha exige confirmar a senha atual.</p>
            </div>
          </div>
          <div class="panel-body">
            <div class="senha">
              <div class="senha-campos">
                <div class="field">
                  <label for="pw-atual">SENHA ATUAL</label>
                  <input id="pw-atual" v-model="pw.atual" type="password" class="input-el" placeholder="Sua senha de hoje" />
                </div>
                <div class="senha-dupla">
                  <div class="field">
                    <label for="pw-nova">NOVA SENHA</label>
                    <input id="pw-nova" v-model="pw.p1" type="password" class="input-el" placeholder="Minimo 8 caracteres" />
                  </div>
                  <div class="field">
                    <label for="pw-conf">CONFIRMAR SENHA</label>
                    <input id="pw-conf" v-model="pw.p2" type="password" class="input-el" placeholder="Repita a senha" />
                  </div>
                </div>

                <p v-if="pwErr" class="msg err">{{ pwErr }}</p>
                <p v-if="pwOk" class="msg ok">Senha alterada com sucesso.</p>

                <div class="actions">
                  <button class="btn-primary" :disabled="savingPw" @click="savePwd">
                    {{ savingPw ? '...' : 'Salvar Senha' }}
                  </button>
                  <span class="hint">Voce continuara conectado.</span>
                </div>
              </div>

              <!-- Os requisitos acompanham a digitacao em vez de so aparecerem
                   como erro depois do clique em salvar. -->
              <div class="reqs">
                <div class="t">A NOVA SENHA PRECISA</div>
                <div class="req" :class="{ ok: reqTamanho }"><span class="mark">&check;</span>Ter ao menos 8 caracteres</div>
                <div class="req" :class="{ ok: reqDiferente }"><span class="mark">&check;</span>Ser diferente da atual</div>
                <div class="req" :class="{ ok: reqConfere }"><span class="mark">&check;</span>Conferir com a confirmacao</div>
              </div>
            </div>
          </div>
        </section>

        <section class="card danger-zone">
          <div class="panel-head">
            <div>
              <h2>Sessao</h2>
              <p>Encerra o acesso neste navegador.</p>
            </div>
            <button class="btn-danger" @click="confirmLogout = true">Sair da conta</button>
          </div>
        </section>
      </div>
    </div>

    <div v-if="confirmLogout" class="modal-overlay" @mousedown.self="confirmLogout=false">
      <div class="modal-box" style="max-width:380px">
        <div class="modal-header">
          <span style="font-size: var(--fs-md);font-weight:700">Confirmar saida</span>
          <button class="btn-close" @click="confirmLogout=false">x</button>
        </div>
        <div class="modal-body"><p style="font-size: var(--fs-sm);color:var(--text-muted)">Deseja encerrar sua sessao?</p></div>
        <div class="modal-footer">
          <button class="btn-ghost" @click="confirmLogout=false">Cancelar</button>
          <button class="btn-danger" @click="logout">Sair</button>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed } from "vue"
import { useRouter } from "vue-router"
import { useAuthStore } from "@/stores/auth"
import { useUiStore } from "@/stores/ui"
const auth = useAuthStore(); const ui = useUiStore(); const router = useRouter()
const initials = computed(() => (auth.user?.nome ?? "").split(" ").map((w:string)=>w[0]).slice(0,2).join("").toUpperCase())
const pw = ref({ atual:"", p1:"", p2:"" }); const pwErr=ref(""); const pwOk=ref(false); const savingPw=ref(false)
const confirmLogout = ref(false)

const rotuloContexto = computed(() => auth.noContextoPlataforma ? 'Plataforma' : 'Grupo')
const qtdGrupos = computed(() => auth.meusGrupos.length)
// Trocar so faz sentido com mais de um destino — varios grupos, ou um grupo
// mais a Plataforma para quem pode entrar nela.
const podeTrocar = computed(() => qtdGrupos.value > 1 || auth.podePlataforma)

const reqTamanho   = computed(() => pw.value.p1.length >= 8)
const reqDiferente = computed(() => !!pw.value.p1 && pw.value.p1 !== pw.value.atual)
const reqConfere   = computed(() => !!pw.value.p1 && pw.value.p1 === pw.value.p2)

function trocarContexto() {
  router.push('/select-grupo')
}
/*
 * Troca a propria senha pelo endpoint proprio, provando a senha atual.
 *
 * Esta tela chamava o endpoint ADMINISTRATIVO
 * (/admin/grupos/{id}/usuarios/{id}/password), que exige papel de admin — e por
 * isso um viewer recebia 403 numa tela feita para ele. Um admin conseguia, mas
 * sem provar a senha atual: um token roubado bastava para tomar a conta.
 */
async function savePwd() {
  pwErr.value=""; pwOk.value=false
  if(!pw.value.atual){pwErr.value="Informe a senha atual";return}
  if(pw.value.p1.length<8){pwErr.value="Minimo 8 caracteres";return}
  if(pw.value.p1!==pw.value.p2){pwErr.value="Senhas nao conferem";return}
  savingPw.value=true
  try {
    await auth.trocarSenha(pw.value.atual, pw.value.p1)
    pw.value={atual:"",p1:"",p2:""}; pwOk.value=true
  } catch(e:any){pwErr.value=e?.response?.data?.message??"Erro"} finally{savingPw.value=false}
}
async function logout() {
  await auth.logout()   // não rejeita; limpa o estado local em qualquer cenário
  router.replace("/login")
}
</script>

<style scoped>
/* A tela vivia num max-width de 560px, com estilos inline em quase toda tag.
   O limite estreito deixava duas faixas de vazio no desktop e empilhava o
   formulario de senha numa coluna alta demais. */
.perfil-page { max-width: 1180px; padding: var(--sp-5) var(--sp-5) var(--sp-7); }

.page-head { display: flex; align-items: flex-end; justify-content: space-between; gap: var(--sp-4); flex-wrap: wrap; margin-bottom: var(--sp-5); }
.page-title { font-size: var(--fs-xl); font-weight: 700; letter-spacing: -.02em; }
.page-sub { font-size: var(--fs-sm); color: var(--text-muted); margin-top: 2px; }

.cols { display: grid; grid-template-columns: 340px 1fr; gap: var(--sp-4); align-items: start; }

/* ── Identidade ── */
.ident { overflow: hidden; position: sticky; top: var(--sp-5); }
.ident-top {
  padding: var(--sp-5) var(--sp-5) var(--sp-4);
  display: flex; flex-direction: column; align-items: center; text-align: center; gap: var(--sp-3);
  background: linear-gradient(180deg, var(--primary-weak), transparent);
  border-bottom: 1px solid var(--divider);
}
.avatar-xl {
  width: 76px; height: 76px; border-radius: var(--r-lg);
  background: linear-gradient(135deg, var(--primary), var(--primary-line));
  display: grid; place-items: center; color: var(--text-oncolor);
  font-size: var(--fs-xl); font-weight: 800; letter-spacing: -.02em;
  box-shadow: 0 2px 0 var(--depth-primary);
}
.ident-nome { font-size: var(--fs-md); font-weight: 700; }
.ident-email { font-size: var(--fs-xs); color: var(--text-dim); word-break: break-all; }
.ident-pills { display: flex; gap: 6px; flex-wrap: wrap; justify-content: center; }

.ident-rows { padding: var(--sp-4) var(--sp-5); display: flex; flex-direction: column; gap: var(--sp-3); }
.row { display: flex; align-items: center; justify-content: space-between; gap: var(--sp-3); }
.row .k { font-size: var(--fs-xs); color: var(--text-dim); text-transform: uppercase; letter-spacing: .06em; font-weight: 600; }
.row .v { font-size: var(--fs-sm); font-weight: 600; text-align: right; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }

.ident-foot { padding: var(--sp-3) var(--sp-5) var(--sp-5); border-top: 1px solid var(--divider); }
.ident-foot .btn-secondary { width: 100%; }

/* ── Painéis ── */
.stack { display: flex; flex-direction: column; gap: var(--sp-4); }
.panel-head {
  display: flex; align-items: center; justify-content: space-between; gap: var(--sp-3);
  padding: var(--sp-3) var(--sp-5); border-bottom: 1px solid var(--divider);
  background: var(--card-header-bg); border-radius: var(--r) var(--r) 0 0;
}
.panel-head h2 { font-size: var(--fs-base); font-weight: 700; }
.panel-head p { font-size: var(--fs-xs); color: var(--text-dim); margin-top: 1px; }
.panel-body { padding: var(--sp-5); }
.panel-body-tight { padding-top: var(--sp-2); padding-bottom: var(--sp-2); }

.pref { display: flex; align-items: center; justify-content: space-between; gap: var(--sp-4); padding: var(--sp-3) 0; }
.pref .lbl { font-size: var(--fs-sm); font-weight: 600; }
.hint { font-size: var(--fs-xs); color: var(--text-dim); margin-top: 1px; }

/* Segmented control: o botao antigo dizia "Mudar para Claro" sem mostrar em
   qual tema a pessoa esta. Aqui o estado e visivel antes do clique. */
.seg { display: inline-flex; background: var(--surface-2); border: 1px solid var(--border-strong); border-radius: var(--r-sm); padding: 2px; gap: 2px; flex-shrink: 0; }
.seg button {
  display: inline-flex; align-items: center; gap: 6px; height: 26px; padding: 0 12px;
  border: none; background: transparent; border-radius: var(--r-xs);
  font: inherit; font-size: var(--fs-xs); font-weight: 600; color: var(--text-dim);
  cursor: pointer; transition: var(--transition);
}
.seg button.on { background: var(--surface); color: var(--text); box-shadow: var(--shadow-sm); }

/* ── Senha ── */
.senha { display: grid; grid-template-columns: 1fr 260px; gap: var(--sp-5); }
.senha-campos { display: flex; flex-direction: column; gap: var(--sp-3); }
.senha-dupla { display: grid; grid-template-columns: 1fr 1fr; gap: var(--sp-3); }

.reqs {
  background: var(--surface-2); border: 1px solid var(--border); border-radius: var(--r-sm);
  padding: var(--sp-4); display: flex; flex-direction: column; gap: var(--sp-2); align-self: start;
}
.reqs .t { font-size: var(--fs-xs); font-weight: 700; text-transform: uppercase; letter-spacing: .06em; color: var(--text-dim); margin-bottom: 2px; }
.req { display: flex; align-items: center; gap: 8px; font-size: var(--fs-xs); color: var(--text-dim); }
.req .mark { width: 14px; height: 14px; border-radius: var(--r-pill); border: 1.5px solid var(--border-strong); display: grid; place-items: center; flex-shrink: 0; font-size: var(--fs-xs); color: transparent; }
.req.ok { color: var(--success); }
.req.ok .mark { border-color: var(--success); background: var(--success-weak); color: var(--success); }

.msg { font-size: var(--fs-xs); border-radius: var(--r-sm); padding: 8px 12px; }
.msg.err { color: var(--danger); background: var(--danger-weak); }
.msg.ok { color: var(--success); background: var(--success-weak); }
.actions { display: flex; align-items: center; gap: var(--sp-3); margin-top: var(--sp-2); flex-wrap: wrap; }

.danger-zone { border-color: var(--danger-weak); }
.danger-zone .panel-head { background: var(--danger-weak); border-bottom-color: var(--danger-weak); border-radius: var(--r); }
.danger-zone .panel-head h2 { color: var(--danger); }

@media (max-width: 1000px) {
  .cols { grid-template-columns: 1fr; }
  .ident { position: static; }
  .senha { grid-template-columns: 1fr; }
}
@media (max-width: 640px) {
  .perfil-page { padding: var(--sp-4) var(--sp-4) var(--sp-6); }
  .senha-dupla { grid-template-columns: 1fr; }
  .pref { flex-direction: column; align-items: flex-start; gap: var(--sp-3); }
}
</style>
