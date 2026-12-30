import { onScopeDispose, ref, shallowRef, watch, type WatchSource } from 'vue'
import { describeError } from '../api/client'

// One controller for each read. Ignore out-of-order responses after a filter
// change and abort unfinished requests when the page leaves the screen.
export function useResource<T>(read: (signal: AbortSignal) => Promise<T>, sources: WatchSource[] = []) {
  const data = shallowRef<T>()
  const loading = ref(true)
  const error = ref('')
  let active: AbortController | undefined

  async function reload() {
    active?.abort()
    const current = new AbortController()
    active = current
    loading.value = true
    error.value = ''
    try {
      const result = await read(current.signal)
      if (!current.signal.aborted) data.value = result
    } catch (e) {
      if (!current.signal.aborted) error.value = describeError(e)
    } finally {
      if (active === current) loading.value = false
    }
  }
  watch(sources, () => { data.value = undefined; void reload() }, { immediate: true })
  onScopeDispose(() => active?.abort())
  return { data, loading, error, reload }
}

export function useAction() {
  const busy = ref(false)
  const error = ref('')
  async function run(action: () => Promise<void>) {
    if (busy.value) return
    busy.value = true
    error.value = ''
    try { await action() }
    catch (e) { error.value = describeError(e) }
    finally { busy.value = false }
  }
  return { busy, error, run }
}

export const notification = ref('')
let timeout = 0
export function notify(message: string) {
  window.clearTimeout(timeout)
  notification.value = message
  timeout = window.setTimeout(() => { notification.value = '' }, 3500)
}
