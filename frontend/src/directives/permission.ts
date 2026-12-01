import type { Directive, App } from 'vue'
import { useUserStore } from '@/store/user'

type PermissionValue = string | string[] | undefined

/**
 * v-permission 指令。
 *
 *   v-permission="'auth:user:create'"        任一命中
 *   v-permission="['a', 'b']"                任一命中
 *   v-permission.all="['a', 'b']"            必须全部命中
 *
 * 说明：
 *  - 用 display 切换而不是 removeChild，权限后续变化（如重新登录、
 *    角色调整后拉取 /auth/me）时元素可以恢复；
 *  - 超管由 store.hasPermission 统一直通，指令不重复判断。
 */
function apply(el: HTMLElement, value: PermissionValue, all: boolean) {
  const userStore = useUserStore()
  const allowed = userStore.hasPermission(value || undefined, all)
  el.style.display = allowed ? '' : 'none'
  el.setAttribute('data-permission-hidden', allowed ? 'false' : 'true')
}

export const permissionDirective: Directive<HTMLElement, PermissionValue> = {
  mounted(el, binding) {
    apply(el, binding.value, !!binding.modifiers.all)
  },
  updated(el, binding) {
    apply(el, binding.value, !!binding.modifiers.all)
  },
}

export function setupPermissionDirective(app: App) {
  app.directive('permission', permissionDirective)
}
