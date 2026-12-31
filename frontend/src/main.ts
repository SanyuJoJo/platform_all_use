import { createApp } from 'vue'
import { createPinia } from 'pinia'
import TDesign from 'tdesign-vue-next'
import { MessagePlugin } from 'tdesign-vue-next'
import App from './App.vue'
import router from './router'
import { setupPermissionDirective } from './directives/permission'
import 'tdesign-vue-next/es/style/index.css'
import './styles/table-states.css'

// 统一 Toast 去重：轮询/并发请求同一错误 5 秒内只提示一次。
function installToastDedupe() {
  const seen = new Map<string, number>()
  const wrap = (level: string, raw: (...args: any[]) => any) => (...args: any[]) => {
    const message = String(args[0] ?? '')
    const key = level + '|' + message
    const now = Date.now()
    const last = seen.get(key) || 0
    if (now - last < 5000) return undefined
    seen.set(key, now)
    for (const [k, t] of seen) {
      if (now - t > 60000) seen.delete(k)
    }
    return raw(...args)
  }
  MessagePlugin.error = wrap('error', MessagePlugin.error.bind(MessagePlugin)) as any
  MessagePlugin.warning = wrap('warning', MessagePlugin.warning.bind(MessagePlugin)) as any
  MessagePlugin.success = wrap('success', MessagePlugin.success.bind(MessagePlugin)) as any
}

installToastDedupe()

const app = createApp(App)

app.use(createPinia())
app.use(router)
app.use(TDesign)
setupPermissionDirective(app)

app.mount('#app')
