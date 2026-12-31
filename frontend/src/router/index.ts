import { createRouter, createWebHistory } from 'vue-router'
import { useUserStore } from '@/store/user'
import { usePermissionStore } from '@/store/permission'
import { useMenuStore } from '@/store/menu'
import { findFirstMenuPath } from '@/utils/menu'
import { filterRoutableTree } from '@/router/dynamic'
import { cancelAllRequests } from '@/utils/request'

const router = createRouter({
  history: createWebHistory(),
  routes: [
    {
      path: '/login',
      name: 'Login',
      component: () => import('@/views/login/index.vue'),
      meta: { public: true },
    },
    {
      path: '/403',
      name: 'Forbidden',
      component: () => import('@/views/error/403.vue'),
      meta: { public: true },
    },
    {
      path: '/',
      name: 'Layout',
      component: () => import('@/layouts/enterprise/index.vue'),
      children: [
        // stage4 M0：稳定详情 URL。菜单仍由后端动态注册，
        // 这些详情页不依赖菜单是否存在，刷新/分享/后退都可用。
        { path: '/pentest/overview', name: 'PentestOverview', component: () => import('@/views/pentest/overview/index.vue'), meta: { title: '渗透测试总览' } },
        { path: '/pentest/inbox', name: 'PentestInbox', component: () => import('@/views/pentest/inbox/index.vue'), meta: { title: '待办 Inbox' } },
        { path: '/pentest/scans/new', name: 'PentestScanWizard', component: () => import('@/views/pentest/scans/new.vue'), meta: { title: '发起扫描' } },
        { path: '/pentest/workbench', name: 'PentestWorkbench', component: () => import('@/views/pentest/workbench/index.vue'), meta: { title: '请求工作台' } },
        { path: '/pentest/chains', name: 'PentestChains', component: () => import('@/views/pentest/chains/index.vue'), meta: { title: '攻击链编排' } },
        { path: '/pentest/stage4', name: 'PentestStage4', component: () => import('@/views/pentest/stage4/index.vue'), meta: { title: '阶段4 能力工作台' } },
        { path: '/pentest/projects/:id', name: 'PentestProjectDetail', component: () => import('@/views/pentest/projects/detail.vue'), meta: { title: '项目详情' } },
        { path: '/pentest/findings/:id', name: 'PentestFindingDetail', component: () => import('@/views/pentest/findings/detail.vue'), meta: { title: '发现详情' } },
        { path: '/pentest/assets/:id', name: 'PentestAssetDetail', component: () => import('@/views/pentest/assets/detail.vue'), meta: { title: '资产详情' } },
        { path: '/pentest/endpoints/:id', name: 'PentestEndpointDetail', component: () => import('@/views/pentest/endpoints/detail.vue'), meta: { title: '入口详情' } },
        { path: '/pentest/runs/:id', name: 'PentestRunDetail', component: () => import('@/views/pentest/runs/detail.vue'), meta: { title: '扫描详情' } },
        { path: '/pentest/reports/:id', name: 'PentestReportDetail', component: () => import('@/views/pentest/reports/detail.vue'), meta: { title: '报告阅读器' } },
        { path: '/pentest/retests/:id', name: 'PentestRetestDetail', component: () => import('@/views/pentest/retests/detail.vue'), meta: { title: '复测详情' } },
      ],
    },
    // 旧入口兼容：/pentest 没有页面，统一落到总览。
    { path: '/pentest', redirect: '/pentest/overview' },
    {
      path: '/:pathMatch(.*)*',
      name: 'NotFound',
      component: () => import('@/views/error/404.vue'),
    },
  ],
})

router.beforeEach(async (to) => {
  cancelAllRequests()
  const userStore = useUserStore()
  const permissionStore = usePermissionStore()
  const menuStore = useMenuStore()
  const token = userStore.token || localStorage.getItem('token')

  if (to.meta.public) {
    if (token && to.path === '/login') return { path: '/' }
    return true
  }

  if (!token) {
    return { path: '/login', query: { redirect: to.fullPath } }
  }

  // 刷新后强制拉取 /auth/me（权限码只存在内存，不读 localStorage）。
  // 用户信息与权限码用于头部展示、v-permission 和后端二次校验。
  if (!userStore.user) {
    try {
      await userStore.fetchMe()
    } catch (e) {
      console.warn('[router] 拉取当前用户失败', e)
      userStore.logout()
      return { path: '/login', query: { redirect: to.fullPath } }
    }
  }

  // 首次进入（或刷新）时拉取后端菜单并注册动态路由
  if (!permissionStore.loaded) {
    try {
      const tree = await permissionStore.fetchRouters()
      // 菜单与路由必须来自同一棵“可注册”的树：
      // 组件缺失的菜单不再显示，避免点击后无路由可跳转。
      const routableTree = filterRoutableTree(tree)
      permissionStore.setRouteTree(routableTree)
      permissionStore.registerRoutes(router)
      menuStore.buildMenus(routableTree)
    } catch (e) {
      console.error('[router] 动态路由加载失败', e)
      userStore.logout()
      return { path: '/login' }
    }
    return { path: to.path, query: to.query, hash: to.hash, replace: true }
  }

  if (to.path === '/') {
    const first = findFirstMenuPath(permissionStore.routeTree)
    if (first) return { path: first, replace: true }
    return true
  }

  // 后端已按权限过滤菜单树，动态路由里出现的页面均视为可访问，
  // 不再依赖客户端 permissions 数组重复校验（避免因权限数组为空误跳 403）。
  return true
})

export default router
