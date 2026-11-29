<template>
  <div style="padding:24px">
    <div v-if="successMsg" style="margin-bottom:16px;padding:12px 16px;background:var(--primary-weak);border:1px solid var(--primary);border-radius:8px;font-size: var(--fs-sm);color:var(--primary)">
      {{ successMsg }}
    </div>
    <div style="display:flex;align-items:center;justify-content:space-between;margin-bottom:16px">
      <div class="section-title" style="margin:0">USUARIOS</div>
      <button class="btn-primary" :disabled="!grupoId" @click="openCreate">+ Novo Usuario</button>
    </div>
    <div class="table-card">
      
    <!-- Seletor de grupo para admin_global -->
    <div v-if="auth.isAdminGlobal && grupos.length > 0" style="margin-bottom:16px">
      <label style="font-family:var(--font-body);font-size: var(--fs-xs);color:var(--text-dim);letter-spacing:1.5px;text-transform:uppercase;display:block;margin-bottom:6px">GRUPO</label>
      <select v-model="grupoId" class="input-el" style="max-width:320px" @change="load">
        <option value="">Selecione um grupo...</option>
        <option v-for="g in grupos" :key="g.id" :value="g.id">{{ g.nome }}</option>
      </select>
    </div>
<!-- Sem grupo escolhido nao ha lista: dizer isso e melhor do que a mensagem de
         lista vazia, que sugeriria um grupo sem nenhum usuario. -->
    <div v-if="!grupoId" style="padding:48px;text-align:center;font-family:var(--font-body);font-size: var(--fs-xs);color:var(--text-dim)">Selecione um grupo para gerenciar os usuarios.</div>
    <div v-else-if="loading" style="padding:48px;text-align:center"><div class="spinner"></div></div>
      <div v-else-if="error" style="padding:32px;text-align:center;font-family:var(--font-body);font-size: var(--fs-xs);color:var(--danger)">{{ error }}</div>
      <div v-else-if="usuarios.length===0" style="padding:48px;text-align:center;font-family:var(--font-body);font-size: var(--fs-xs);color:var(--text-dim)">Nenhum usuario cadastrado.</div>
      <div v-else style="overflow-x:auto">
        <table>
          <thead><tr><th>NOME</th><th>EMAIL</th><th>ROLE</th><th>ATIVO</th><th>CRIADO EM</th><th style="text-align:right">ACOES</th></tr></thead>
          <tbody>
            <tr v-for="u in usuarios" :key="u.id">
              <td style="font-weight:600">{{ u.nome }}</td>
              <td style="font-family:var(--font-body);font-size: var(--fs-xs);color:var(--text-dim)">{{ u.email }}</td>
              <td><span :class="['pill', roleCls(u.role)]">{{ rotuloPapel(u.role) }}</span></td>
              <td><span :class="['pill', u.ativo?'pill-green':'pill-gray']">{{ u.ativo?"Ativo":"Inativo" }}</span></td>
              <td style="font-family:var(--font-body);font-size: var(--fs-xs);color:var(--text-dim)">{{ fmt(u.created_at) }}</td>
              <td style="text-align:right;white-space:nowrap">
                <button class="btn-ghost" @click="openPwd(u)" style="margin-right:6px;font-size: var(--fs-xs)">Senha</button>
                <button class="btn-ghost" @click="openEdit(u)" style="margin-right:6px">Editar</button>
                <button class="btn-ghost" @click="confirmDel(u)" style="margin-right:6px">Remover do grupo</button>
                <button v-if="auth.isAdminGlobal" class="btn-danger" @click="confirmExcluir(u)">Excluir</button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <!-- Modal criar/editar -->
    <div v-if="showModal" class="modal-overlay" @mousedown.self="showModal=false">
      <div class="modal-box">
        <div class="modal-header"><span style="font-size: var(--fs-md);font-weight:700">{{ editing?"Editar Usuario":"Novo Usuario" }}</span><button @click="showModal=false" class="btn-close">x</button></div>
        <div class="modal-body">
          <div class="field"><label>NOME</label><input v-model="form.nome" class="input-el" placeholder="Nome completo" /><p v-if="fe.nome" class="err">{{ fe.nome }}</p></div>
          <div v-if="!editing" class="field"><label>EMAIL</label><input v-model="form.email" class="input-el" placeholder="email@empresa.com" /><p v-if="fe.email" class="err">{{ fe.email }}</p></div>
          <div v-if="!editing" class="field"><label>SENHA</label><input v-model="form.password" type="password" class="input-el" placeholder="Minimo 8 caracteres" /><p v-if="fe.password" class="err">{{ fe.password }}</p></div>
          <div class="field">
            <label>ROLE</label>
            <select v-model="form.role" class="input-el">
              <option v-for="r in roles" :key="r.value" :value="r.value">{{ r.label }}</option>
            </select>
          </div>
          <div v-if="editing" class="field" style="flex-direction:row;align-items:center;gap:10px">
            <input type="checkbox" v-model="form.ativo" id="ativo" style="width:16px;height:16px;accent-color:var(--primary)" />
            <label for="ativo" style="text-transform:none;letter-spacing:0;font-size: var(--fs-sm);color:var(--text-muted)">Usuario ativo</label>
          </div>
          <p v-if="saveErr" class="err-box">{{ saveErr }}</p>
        </div>
        <div class="modal-footer"><button class="btn-ghost" @click="showModal=false">Cancelar</button><button class="btn-primary" :disabled="saving" @click="save">{{ saving?"...":"Salvar" }}</button></div>
      </div>
    </div>

    <!-- Modal senha -->
    <div v-if="showPwd" class="modal-overlay" @mousedown.self="showPwd=false">
      <div class="modal-box" style="max-width:420px">
        <div class="modal-header"><span style="font-size: var(--fs-md);font-weight:700">Alterar Senha</span><button @click="showPwd=false" class="btn-close">x</button></div>
        <div class="modal-body">
          <div class="field"><label>NOVA SENHA</label><input v-model="pwd.p1" type="password" class="input-el" placeholder="Minimo 8 caracteres" /></div>
          <div class="field"><label>CONFIRMAR SENHA</label><input v-model="pwd.p2" type="password" class="input-el" placeholder="Repita a senha" /></div>
          <p v-if="pwdErr" class="err-box">{{ pwdErr }}</p>
        </div>
        <div class="modal-footer"><button class="btn-ghost" @click="showPwd=false">Cancelar</button><button class="btn-primary" :disabled="savingPwd" @click="savePwd">{{ savingPwd?"...":"Salvar" }}</button></div>
      </div>
    </div>

    <!-- Confirmar remocao do grupo -->
    <div v-if="showConfirm" class="modal-overlay" @mousedown.self="showConfirm=false">
      <div class="modal-box" style="max-width:460px">
        <div class="modal-header"><span style="font-size: var(--fs-md);font-weight:700">Remover do grupo</span><button @click="showConfirm=false" class="btn-close">x</button></div>
        <div class="modal-body">
          <p style="font-size: var(--fs-sm);color:var(--text-muted)">Remover <strong style="color:var(--text)">{{ delTarget?.nome }}</strong> deste grupo?</p>
          <p style="font-size: var(--fs-xs);color:var(--text-dim)">O cadastro continua existindo e o acesso aos demais grupos e mantido.</p>
          <p v-if="delErr" class="err-box" style="margin-top:10px">{{ delErr }}</p>
        </div>
        <div class="modal-footer"><button class="btn-ghost" @click="showConfirm=false">Cancelar</button><button class="btn-danger" :disabled="deleting" @click="doRemoverDoGrupo">{{ deleting?"...":"Remover" }}</button></div>
      </div>
    </div>

    <!-- Confirmar exclusao da plataforma (admin_global) -->
    <div v-if="showExcluir" class="modal-overlay" @mousedown.self="showExcluir=false">
      <div class="modal-box" style="max-width:460px">
        <div class="modal-header"><span style="font-size: var(--fs-md);font-weight:700">Excluir da plataforma</span><button @click="showExcluir=false" class="btn-close">x</button></div>
        <div class="modal-body">
          <p style="font-size: var(--fs-sm);color:var(--text-muted)">Excluir <strong style="color:var(--text)">{{ excluirTarget?.nome }}</strong> da plataforma?</p>
          <p style="font-size: var(--fs-xs);color:var(--danger)">O usuario perde acesso a TODOS os grupos e nao consegue mais entrar. Esta acao nao e desfeita pela interface.</p>
          <p v-if="excluirErr" class="err-box" style="margin-top:10px">{{ excluirErr }}</p>
        </div>
        <div class="modal-footer"><button class="btn-ghost" @click="showExcluir=false">Cancelar</button><button class="btn-danger" :disabled="excluindo" @click="doExcluir">{{ excluindo?"...":"Excluir" }}</button></div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted } from "vue"
import { useAuthStore } from "@/stores/auth"
import api from "@/api/client"
import { usuariosApi } from "@/api/usuarios"
import { papeisAtribuiveis, rotuloPapel } from "@/utils/papeis"
interface Usuario { id:string;nome:string;email:string;role:string;ativo:boolean;created_at:string }
const auth = useAuthStore()
const grupos = ref<{id:string;nome:string}[]>([])
const grupoId = ref(auth.user?.grupo_id ?? "")
async function loadGrupos() {
  if(auth.isAdminGlobal) {
    try { const r=await api.get("/admin/grupos?page=1&per_page=100"); grupos.value=r.data.data??[] }
    catch{}
  }
}
const usuarios = ref<Usuario[]>([])
const loading=ref(false); const error=ref("")
const showModal=ref(false); const showPwd=ref(false); const showConfirm=ref(false); const showExcluir=ref(false)
const editing=ref<Usuario|null>(null); const pwdTarget=ref<Usuario|null>(null); const delTarget=ref<Usuario|null>(null); const excluirTarget=ref<Usuario|null>(null)
const form=ref({nome:"",email:"",password:"",role:"viewer",ativo:true})
const fe=ref({nome:"",email:"",password:""})
const saveErr=ref(""); const pwdErr=ref(""); const delErr=ref(""); const excluirErr=ref("")
const saving=ref(false); const savingPwd=ref(false); const deleting=ref(false); const excluindo=ref(false)
const successMsg=ref("")
const pwd=ref({p1:"",p2:""})
// Admin Global saiu do seletor: era conceder, por uma rota de grupo, o papel que
// manda na plataforma inteira. Ver utils/papeis.ts.
const roles = computed(() => papeisAtribuiveis())
async function load() {
  if(!grupoId.value) return
  loading.value=true; error.value=""
  try { const r=await api.get(`/admin/grupos/${grupoId.value}/usuarios?page=1&per_page=100`); usuarios.value=r.data.data??[] }
  catch(e:any){error.value=e?.response?.data?.message??"Erro"}
  finally{loading.value=false}
}
function openCreate(){editing.value=null;form.value={nome:"",email:"",password:"",role:"viewer",ativo:true};fe.value={nome:"",email:"",password:""};saveErr.value="";showModal.value=true}
function openEdit(u:Usuario){editing.value=u;form.value={nome:u.nome,email:u.email,password:"",role:u.role,ativo:u.ativo};fe.value={nome:"",email:"",password:""};saveErr.value="";showModal.value=true}
function openPwd(u:Usuario){pwdTarget.value=u;pwd.value={p1:"",p2:""};pwdErr.value="";showPwd.value=true}
function confirmDel(u:Usuario){delTarget.value=u;delErr.value="";showConfirm.value=true}
function confirmExcluir(u:Usuario){excluirTarget.value=u;excluirErr.value="";showExcluir.value=true}
async function save() {
  fe.value={nome:"",email:"",password:""}; saveErr.value=""; successMsg.value=""
  if(!form.value.nome.trim()){fe.value.nome="Obrigatorio";return}
  if(!editing.value && !form.value.email.trim()){fe.value.email="Obrigatorio";return}
  if(!editing.value && form.value.password.length<8){fe.value.password="Minimo 8 caracteres";return}
  saving.value=true
  try {
    if(editing.value) {
      await api.put(`/admin/grupos/${grupoId.value}/usuarios/${editing.value.id}`,{nome:form.value.nome,role:form.value.role,ativo:form.value.ativo})
      showModal.value=false; await load()
    } else {
      const r = await api.post(`/admin/grupos/${grupoId.value}/usuarios`,{nome:form.value.nome,email:form.value.email,password:form.value.password,role:form.value.role})
      showModal.value=false; await load()
      if(r.data?.data?.added_to_group) {
        successMsg.value="Usuário já existia no sistema e foi adicionado a este grupo. Role e senha não foram alterados."
        setTimeout(()=>successMsg.value="",6000)
      }
    }
  } catch(e:any){saveErr.value=e?.response?.data?.message??"Erro"} finally{saving.value=false}
}
async function savePwd() {
  pwdErr.value=""
  if(pwd.value.p1.length<8){pwdErr.value="Minimo 8 caracteres";return}
  if(pwd.value.p1!==pwd.value.p2){pwdErr.value="Senhas nao conferem";return}
  savingPwd.value=true
  try { await api.put(`/admin/grupos/${grupoId.value}/usuarios/${pwdTarget.value!.id}/password`,{password:pwd.value.p1}); showPwd.value=false }
  catch(e:any){pwdErr.value=e?.response?.data?.message??"Erro"} finally{savingPwd.value=false}
}
// Remove so o vinculo com o grupo. O 409 do ultimo grupo volta com a mensagem
// da API e e mostrado no proprio modal.
async function doRemoverDoGrupo() {
  if(!delTarget.value) return
  deleting.value=true; delErr.value=""
  try { await usuariosApi.removerDoGrupo(grupoId.value, delTarget.value.id); showConfirm.value=false; await load() }
  catch(e:any){delErr.value=e?.response?.data?.message??"Erro"} finally{deleting.value=false}
}
async function doExcluir() {
  if(!excluirTarget.value) return
  excluindo.value=true; excluirErr.value=""
  try { await usuariosApi.excluirDaPlataforma(excluirTarget.value.id); showExcluir.value=false; await load() }
  catch(e:any){excluirErr.value=e?.response?.data?.message??"Erro"} finally{excluindo.value=false}
}
function roleCls(r:string){return r==="admin_global"?"pill-accent":r==="admin_grupo"?"pill-blue":"pill-gray"}
function fmt(d:string){return d?new Date(d).toLocaleDateString("pt-BR"):"-"}
onMounted(()=>{ loadGrupos(); if(grupoId.value) load() })
</script>

<style scoped>
.spinner{width:24px;height:24px;border:2px solid var(--border-strong);border-top-color:var(--primary);border-radius:50%;animation:spin 0.7s linear infinite;margin:0 auto}
@keyframes spin{to{transform:rotate(360deg)}}
</style>


