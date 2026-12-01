import { defineStore } from 'pinia'
import { ref, computed } from 'vue'
import { login as apiLogin, getMe } from '@/api/auth'
import type { User } from '@/types'

/**
 * 用户状态。
 *
 * 设计约束（v1.2）：
 *  - 权限码只存在内存，**不写 localStorage**，避免角色调整后前端仍用旧权限；
 *  - 刷新页面时 user 为 null，路由守卫会强制调用 /auth/me 重新拉取；
 *  - 仅 token 持久化（用于保持登录态）。
 */
export const useUserStore = defineStore('user', () => {
  const token = ref(localStorage.getItem('token') || '')
  const user = ref<User | null>(null)
  const permissions = ref<string[]>([])

  const username = computed(() => user.value?.nickname || user.value?.username || '')
  const isLoggedIn = computed(() => !!token.value)
  const isSuperAdmin = computed(() => !!user.value?.is_super_admin)

  function setToken(value: string) {
    token.value = value
    localStorage.setItem('token', value)
  }

  function setUser(value: User) {
    user.value = value
    permissions.value = Array.isArray(value.permissions) ? value.permissions : []
  }

  function hasPermission(code?: string | string[], all = false): boolean {
    // 超管直通；后端同样以 is_super_admin 作为唯一判定依据。
    if (isSuperAdmin.value) return true
    const codes = Array.isArray(code) ? code : code ? [code] : []
    if (codes.length === 0) return true
    return all
      ? codes.every((c) => permissions.value.includes(c))
      : codes.some((c) => permissions.value.includes(c))
  }

  async function login(userName: string, password: string) {
    const res = await apiLogin({ username: userName, password })
    const data = res?.data
    if (!data?.access_token) throw new Error('登录响应缺少 access_token')
    setToken(data.access_token)
    if (data.user) setUser(data.user)
    return data
  }

  async function fetchMe() {
    const res = await getMe()
    if (res?.data) setUser(res.data)
    return res?.data
  }

  function logout() {
    token.value = ''
    user.value = null
    permissions.value = []
    localStorage.removeItem('token')
    // 清理旧版本遗留的缓存键。
    localStorage.removeItem('user')
    localStorage.removeItem('permissions')
  }

  return {
    token,
    user,
    permissions,
    username,
    isLoggedIn,
    isSuperAdmin,
    setToken,
    setUser,
    hasPermission,
    login,
    fetchMe,
    logout,
  }
})
