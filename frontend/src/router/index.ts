import { createRouter, createWebHistory } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { rotaInicial } from '@/utils/navegacao'

const router = createRouter({
  history: createWebHistory(),
  routes: [
    // ── Público ──────────────────────────────────────────────
    {
      path: '/login',
      name: 'Login',
      component: () => import('@/views/LoginView.vue'),
      meta: { public: true }
    },
    {
      path: '/select-grupo',
      name: 'SelectGrupo',
      component: () => import('@/views/SelectGrupoView.vue'),
      meta: { selectGrupo: true }
    },
    /*
     * Troca obrigatoria de senha provisoria.
     *
     * Fora do MainLayout de proposito: a pessoa esta autenticada, mas o servidor
     * so responde /auth/senha, /auth/me, /auth/logout e /auth/refresh enquanto a
     * senha for provisoria. Montar o menu aqui seria oferecer telas que todas
     * devolveriam 403.
     */
    {
      path: '/trocar-senha',
      name: 'TrocarSenha',
      component: () => import('@/views/TrocarSenhaView.vue'),
      meta: { trocaSenha: true }
    },

    // ── Autenticado ──────────────────────────────────────────
    {
      path: '/',
      component: () => import('@/components/layout/MainLayout.vue'),
      meta: { requiresAuth: true },
      children: [
        // Dashboard: a tela principal do produto. Fica de fora do admin
        // global, que administra a plataforma e nao le dados de grupo.
        // Sem esta restricao o item sumia do menu e a URL seguia aberta.
        {
          path: '',
          name: 'Dashboard',
          component: () => import('@/views/DashboardView.vue'),
          meta: { roles: ['admin_grupo', 'viewer'] }
        },

        // Grupos — admin_global apenas
        {
          path: 'grupos',
          name: 'Grupos',
          component: () => import('@/views/grupos/GruposView.vue'),
          meta: { roles: ['admin_global'] }
        },
        {
          path: 'grupos/:grupoId/empresas',
          name: 'GrupoEmpresas',
          component: () => import('@/views/empresas/EmpresasView.vue'),
          meta: { roles: ['admin_global'] }
        },

        // Empresas — admin_grupo apenas (admin_global acessa via /grupos/:id/empresas)
        {
          path: 'empresas',
          name: 'MinhasEmpresas',
          component: () => import('@/views/empresas/EmpresasView.vue'),
          meta: { roles: ['admin_grupo'] }
        },

        /*
         * Usuarios — admin_grupo no proprio grupo, admin_global em qualquer um.
         *
         * A tela ja trazia o seletor de grupo para o admin global, mas a rota
         * so aceitava admin_grupo: quem administra a plataforma nao tinha como
         * criar, editar ou remover usuario nenhum pela interface.
         */
        {
          path: 'usuarios',
          name: 'Usuarios',
          component: () => import('@/views/usuarios/UsuariosView.vue'),
          meta: { roles: ['admin_global', 'admin_grupo'] }
        },

        // Permissões
        {
          path: 'permissoes',
          name: 'Permissoes',
          component: () => import('@/views/permissoes/PermissoesView.vue'),
          meta: { roles: ['admin_grupo'] }
        },

        // Sync
        {
          path: 'sync',
          name: 'Sync',
          component: () => import('@/views/sync/SyncView.vue'),
          meta: { roles: ['admin_grupo'] }
        },
        {
          path: 'sync/:empresaId',
          name: 'SyncEmpresa',
          component: () => import('@/views/sync/SyncEmpresaView.vue'),
          meta: { roles: ['admin_grupo'] }
        },

        // Config IA e Config Omie — admin_global apenas
        {
          path: 'ia-config',
          name: 'IaConfig',
          component: () => import('@/views/admin/IaConfigView.vue'),
          meta: { roles: ['admin_global'] }
        },
        {
          path: 'omie-config',
          name: 'OmieConfig',
          component: () => import('@/views/admin/OmieConfigView.vue'),
          meta: { roles: ['admin_global'] }
        },
        {
          path: 'admin/sync-control',
          name: 'SyncControlCenter',
          component: () => import('@/views/admin/SyncControlCenter.vue'),
          meta: { roles: ['admin_global'] }
        },

        // SQL Explorer — admin_global e admin_grupo
        {
          path: 'sql-explorer',
          name: 'SqlExplorer',
          component: () => import('@/views/sql/SqlExplorerView.vue'),
          meta: { roles: ['admin_global', 'admin_grupo'] }
        },

        // Perfil — todos
        {
          path: 'perfil',
          name: 'Perfil',
          component: () => import('@/views/PerfilView.vue')
        },

        // 403
        {
          path: '403',
          name: 'Forbidden',
          component: () => import('@/views/ForbiddenView.vue')
        }
      ]
    },

    // Catch-all
    { path: '/:pathMatch(.*)*', redirect: '/' }
  ]
})

// ── Guards ──────────────────────────────────────────────────
router.beforeEach(async to => {
  const auth = useAuthStore()

  /*
   * Senha provisoria bloqueia tudo, menos a propria troca.
   *
   * A trava de verdade esta no servidor — aqui e so para a pessoa nao bater de
   * frente num 403 em toda tela. Por isso a checagem vem ANTES de qualquer
   * outra decisao de rota: nao adianta mandar para o Dashboard primeiro.
   */
  if (to.meta.trocaSenha) {
    if (!auth.isAuthenticated) return { name: 'Login' }
    if (auth.user && !auth.senhaProvisoria) return rotaInicial(auth.contexto)
    return true
  }
  if (auth.isAuthenticated && !to.meta.public) {
    if (!auth.user) await auth.ensureLoaded()
    if (auth.senhaProvisoria) return { name: 'TrocarSenha' }
  }

  // Rota de seleção de grupo
  if (to.meta.selectGrupo) {
    // Permite acesso se tem preAuthToken (fluxo login multi-grupo) OU se já autenticado (fluxo troca-grupo)
    if (!auth.needsGroupSelect && !auth.isAuthenticated) return { name: 'Login' }
    return true
  }

  // Rota pública
  if (to.meta.public) {
    if (auth.needsGroupSelect) return { name: 'SelectGrupo' }
    // Quem ja esta autenticado vai para a tela do contexto em que esta — a
    // plataforma nao tem Dashboard, o grupo nao tem Sync Control. Ver
    // utils/navegacao.ts.
    if (auth.isAuthenticated)  return rotaInicial(auth.contexto)
    return true
  }

  // Seleção de grupo pendente — bloqueia acesso a rotas protegidas até selecionar
  if (auth.needsGroupSelect) return { name: 'SelectGrupo' }

  // Requer autenticação
  if (to.meta.requiresAuth !== false) {
    if (!auth.isAuthenticated) return { name: 'Login' }

    // Carrega dados do usuário se ainda não carregou.
    // ensureLoaded() é deduplicado — compartilha a chamada em voo com App.vue.
    if (!auth.user) {
      await auth.ensureLoaded()
      if (!auth.user) return { name: 'Login' }
    }

    // Verifica role
    const requiredRoles = to.meta.roles as string[] | undefined
    if (requiredRoles && !requiredRoles.includes(auth.user!.role)) {
      return { name: 'Forbidden' }
    }
  }

  return true
})

/*
 * Auto-cura de deploy: quando o index.html em cache ainda aponta pra um chunk
 * com hash que o deploy já substituiu, o import() lazy da rota falha e a
 * navegação aborta SEM erro visível (a pessoa fica presa na tela atual). Em vez
 * de travar, recarregamos a página uma vez — o novo index.html (servido com
 * Cache-Control: no-cache) traz os hashes novos e a navegação segue.
 *
 * O guard contra loop usa sessionStorage: só recarrega se ainda não recarregou
 * nesta navegação.
 */
router.onError((err, to) => {
  const msg = (err as Error)?.message || ''
  const ehChunk = /dynamically imported module|Importing a module script failed|error loading dynamically imported module|Failed to fetch/i.test(msg)
  if (!ehChunk) return
  const marca = 'vision:chunk-reload'
  try {
    if (sessionStorage.getItem(marca)) return
    sessionStorage.setItem(marca, '1')
  } catch { /* modo restrito: segue pro reload mesmo assim */ }
  window.location.assign(to?.fullPath || window.location.pathname)
})

// Limpa a marca após uma navegação bem-sucedida, liberando um novo auto-reload
// num próximo deploy.
router.afterEach(() => {
  try { sessionStorage.removeItem('vision:chunk-reload') } catch { /* noop */ }
})

export default router
