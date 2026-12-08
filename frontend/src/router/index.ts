import { createRouter, createWebHistory } from 'vue-router'
import { useUserStore } from '@/store/user'
import { usePermissionStore } from '@/store/permission'
import { useMenuStore } from '@/store/menu'
import { findFirstMenuPath } from '@/utils/menu'
import { filterRoutableTree } from '@/router/dynamic'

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
      children: [],
    },
    {
      path: '/:pathMatch(.*)*',
      name: 'NotFound',
      component: () => import('@/views/error/404.vue'),
    },
  ],
})

router.beforeEach(async (to) => {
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
    return { path: to.fullPath, replace: true }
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
