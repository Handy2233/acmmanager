<script setup lang="ts">
import { onScopeDispose, ref } from 'vue'
import { Download } from '@lucide/vue'
import { notify } from '../../shared/state'
import { luoguExtension as extension, prepareExtension } from './extension'

const emit = defineEmits<{ started: [] }>()
const busy = ref(false)
const error = ref('')
let active: AbortController | undefined
onScopeDispose(() => {
  active?.abort()
  active = undefined
})

async function download() {
  if (busy.value) return
  const controller = new AbortController()
  active = controller
  busy.value = true
  error.value = ''
  const timer = window.setTimeout(() => controller.abort(), 15000)
  try {
    const response = await fetch(extension.url, { signal: controller.signal, redirect: 'error', credentials: 'omit' })
    if (!response.ok) throw new Error()
    const bytes = new Uint8Array(await response.arrayBuffer())
    // Do not save a proxy error or an SPA fallback as a plugin.
    if (bytes.length !== extension.size || bytes[0] !== 0x50 || bytes[1] !== 0x4b ||
        bytes[2] !== 3 || bytes[3] !== 4) throw new Error()
    if (active !== controller) return
    const archive = Uint8Array.from(prepareExtension(bytes))
    const url = URL.createObjectURL(new Blob([archive], { type: 'application/zip' }))
    const link = document.createElement('a')
    link.href = url
    link.download = extension.filename
    document.body.appendChild(link)
    try {
      link.click()
    } finally {
      link.remove()
      window.setTimeout(() => URL.revokeObjectURL(url), 30000)
    }
    notify('已发起下载，请在浏览器下载列表中查看。')
    emit('started')
  } catch {
    if (active === controller) error.value = '未能下载插件，请刷新页面后重试。'
  } finally {
    window.clearTimeout(timer)
    busy.value = false
    active = undefined
  }
}
</script>

<template>
  <button class="button main" :disabled="busy" @click="download">
    <Download />{{ busy ? '准备下载…' : '' }}<slot v-if="!busy">下载插件</slot>
  </button>
  <p v-if="error" role="alert" class="error">{{ error }}</p>
</template>

<style scoped>
.error { flex-basis: 100%; font-size: 13px }
</style>
