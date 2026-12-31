import axios, { type AxiosRequestConfig } from 'axios'
import type { ApiResponse } from '@/types'

/**
 * 统一请求实例。
 *
 * 约定：后端响应体为 { code, message, data }，code === 0 表示成功。
 * 拦截器成功后返回整个响应体（调用方使用 res.data）；
 * 失败时 reject 一个普通对象 { code, message, data }。
 */
const baseURL = (import.meta.env.VITE_API_BASE_URL || '') + '/api/v1'

const instance = axios.create({
  baseURL,
  timeout: 20000,
  withCredentials: true,
})

const inflight = new Set<AbortController>()

// cancelAllRequests 在路由切换时取消上一页未完成 GET，避免旧响应覆盖新页面。
export function cancelAllRequests() {
  for (const controller of inflight) {
    controller.abort()
  }
  inflight.clear()
}

function cleanupController(config?: AxiosRequestConfig) {
  const controller = (config as any)?.__abortController as AbortController | undefined
  if (controller) inflight.delete(controller)
}

instance.interceptors.request.use((config) => {
  const token = localStorage.getItem('token')
  if (token) config.headers.Authorization = `Bearer ${token}`
  const method = String(config.method || 'get').toLowerCase()
  if (method === 'get') {
    const controller = new AbortController()
    ;(config as any).__abortController = controller
    config.signal = controller.signal
    inflight.add(controller)
  }
  return config
})

instance.interceptors.response.use(
  (res) => {
    cleanupController(res.config)
    const body = res.data
    if (body && typeof body.code === 'number' && body.code !== 0) {
      return Promise.reject({ code: body.code, message: body.message, data: body.data })
    }
    return body
  },
  (err) => {
    cleanupController(err?.config)
    if (axios.isCancel(err) || err?.code === 'ERR_CANCELED') {
      // 取消是静默状态：不弹错，仅返回结构化 canceled（调用方按需静默处理）
      return Promise.reject({ code: -2, canceled: true, silent: true, message: '' })
    }
    if (err?.code === 'ECONNABORTED' || String(err?.message || '').toLowerCase().includes('timeout')) {
      const ms = Number(err?.config?.timeout || 0)
      const seconds = ms > 0 ? Math.max(1, Math.round(ms / 1000)) : 0
      return Promise.reject({
        code: -3,
        timeout: true,
        message: seconds ? `请求超时（已等待 ${seconds}s）— 可重试或提高超时` : '请求超时 — 可重试或提高超时',
      })
    }
    const response = err?.response
    if (response) {
      const { status, data } = response
      if (status === 401) {
        localStorage.removeItem('token')
        localStorage.removeItem('user')
        localStorage.removeItem('permissions')
        if (!window.location.pathname.startsWith('/login')) {
          window.location.href = '/login'
        }
        return Promise.reject({ code: 10001, message: '登录已过期，请重新登录' })
      }
      return Promise.reject({
        code: status,
        message: data?.message || `请求失败（${status}）`,
        data: data?.data,
      })
    }
    return Promise.reject({ code: -1, message: '网络异常，请检查网络连接' })
  },
)

interface ApiClient {
  get<T = unknown>(url: string, config?: AxiosRequestConfig): Promise<ApiResponse<T>>
  post<T = unknown>(url: string, data?: unknown, config?: AxiosRequestConfig): Promise<ApiResponse<T>>
  put<T = unknown>(url: string, data?: unknown, config?: AxiosRequestConfig): Promise<ApiResponse<T>>
  patch<T = unknown>(url: string, data?: unknown, config?: AxiosRequestConfig): Promise<ApiResponse<T>>
  delete<T = unknown>(url: string, config?: AxiosRequestConfig): Promise<ApiResponse<T>>
}

export default instance as unknown as ApiClient
