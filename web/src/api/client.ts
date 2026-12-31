import { computed, ref } from 'vue'
import type { Session } from './types'

const session = ref<Session | null>(null)
export const user = computed(() => session.value?.user ?? null)
export const isCoach = computed(() => user.value?.role === 'coach')
export const isAdmin = computed(() => user.value?.role === 'admin')
export const isMember = computed(() => user.value?.role === 'member')
export const isLeader = computed(() => isMember.value && !!user.value?.isLeader && !user.value.archived)

export class ApiError extends Error {
  constructor(message: string, readonly status: number, readonly code: string, readonly requestId?: string) {
    super(message)
  }
}

export function describeError(e: unknown): string {
  if (e instanceof ApiError && e.requestId && e.status >= 500) return `${e.message}（请求 ${e.requestId}）`
  return e instanceof Error ? e.message : '操作未完成，请重试。'
}

interface Options {
  method?: 'POST' | 'PUT' | 'PATCH' | 'DELETE'
  body?: unknown
  ifMatch?: string
  signal?: AbortSignal
}

async function request<T>(path: string, options: Options = {}): Promise<T> {
  const current = session.value
  const { method, body, signal, ifMatch } = options
  const headers = new Headers({ Accept: 'application/json' })
  const multipart = body instanceof FormData
  if (method && current) headers.set('X-CSRF-Token', current.csrfToken)
  if (ifMatch) headers.set('If-Match', ifMatch)
  if (body !== undefined && !multipart) headers.set('Content-Type', 'application/json')

  const controller = new AbortController()
  const stop = () => controller.abort()
  if (signal?.aborted) stop()
  signal?.addEventListener('abort', stop)
  const timer = window.setTimeout(stop, 30_000)
  let response: Response
  let payload: unknown
  try {
    response = await fetch('/api/v1' + path, {
      headers, method, signal: controller.signal,
      body: multipart ? body : JSON.stringify(body),
      cache: 'no-store', credentials: 'same-origin', redirect: 'error',
    })
    if (response.status !== 204 && response.headers.get('content-type')?.includes('application/json')) {
      payload = await response.json()
    }
  } catch (err) {
    if (signal?.aborted) throw err
    if (controller.signal.aborted) throw new Error('请求超时，请检查网络后重试。')
    throw new Error('暂时无法连接校队服务，请稍后重试。')
  } finally {
    window.clearTimeout(timer)
    signal?.removeEventListener('abort', stop)
  }

  if (current !== session.value) throw new Error('登录状态已更改，请重新操作。')
  if (!response.ok) {
    const problem = (payload ?? {}) as { code?: string; message?: string; requestId?: string }
    if (current && response.status === 401) session.value = null
    if (current && problem.code === 'PASSWORD_CHANGE_REQUIRED') {
      session.value = { ...current, user: { ...current.user, mustChangePassword: true } }
    }
    throw new ApiError(problem.message || `请求未成功（${response.status}）`, response.status, problem.code ?? '', problem.requestId)
  }
  if (response.status !== 204 && payload === undefined) throw new Error('服务返回了无法识别的数据。')
  return payload as T
}

export const get = <T>(path: string, signal?: AbortSignal) => request<T>(path, { signal })
export const postEmpty = <T>(path: string) => request<T>(path, { method: 'POST' })
export const post = <T>(path: string, body: unknown = {}, ifMatch?: string) => request<T>(path, { method: 'POST', body, ifMatch })
export const patch = <T>(path: string, body: unknown) => request<T>(path, { method: 'PATCH', body })
export const put = <T>(path: string, body: unknown) => request<T>(path, { method: 'PUT', body })
export const remove = (path: string) => request<void>(path, { method: 'DELETE' })

export async function restoreSession() {
  try {
    session.value = await get<Session>('/session')
  } catch (e) {
    if (e instanceof ApiError && e.status === 401) session.value = null
    else throw e
  }
}
export async function login(code: string, password: string) {
  session.value = await post<Session>('/login', {code, password})
}
export async function logout() {
  if (session.value) await post<void>('/logout')
  session.value = null
}
export async function changePassword(currentPassword: string, newPassword: string) {
  await post<void>('/password', {currentPassword, newPassword})
  session.value = null
}

export function updateAvatarVersion(version: string) {
  // Updating the picture must not invalidate other in-flight requests.
  if (session.value) session.value.user.avatarVersion = version
}
