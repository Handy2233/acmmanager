import { onScopeDispose, ref } from 'vue'
import { ApiError, describeError, get, post } from '../api/client'
import type { Job, Resource } from '../api/types'

// Only one local polling loop per operation. Navigating away cancels polling,
// never the actual server job. Status checks are safe to resume.
export function useJob(onDone: (result: Job) => void) {
  const busy = ref(false)
  const error = ref('')
  const message = ref('')
  const paused = ref(false)
  let jobId = ''
  let timer = 0
  const controller = new AbortController()
  const { signal } = controller
  onScopeDispose(() => { controller.abort(); window.clearTimeout(timer) })

  async function poll(started: number) {
    if (signal.aborted) return
    try {
      const result = await get<Job>(`/jobs/${jobId}`, signal)
      if (signal.aborted) return
      if (result.status === 'done') {
        busy.value = false
        message.value = ''
        onDone(result)
      } else if (result.status === 'failed') {
        busy.value = false
        error.value = result.message || '同步失败，请稍后重试。'
      } else if (Date.now() - started >= 90_000) {
        busy.value = false
        paused.value = true
        message.value = '任务仍在后台执行，可稍后查询。'
      } else {
        message.value = result.status === 'queued' ? '等待同步' : '正在同步'
        timer = window.setTimeout(() => { void poll(started) }, 2600)
      }
    } catch (e) {
      busy.value = false
      message.value = ''
      error.value = describeError(e)
      paused.value = !(e instanceof ApiError && e.status < 500)
    }
  }

  async function start(path: string) {
    if (busy.value) return
    busy.value = true
    message.value = '正在提交'
    error.value = ''
    try {
      if (!paused.value) jobId = (await post<Resource>(path)).id
      paused.value = false
      await poll(Date.now())
    } catch (e) {
      busy.value = false
      message.value = ''
      error.value = describeError(e)
    }
  }
  return { busy, error, message, paused, start }
}
