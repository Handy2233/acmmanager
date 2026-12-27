<script setup lang="ts">
import { onScopeDispose, ref } from 'vue'
import { Copy, Download, Eye, EyeOff } from '@lucide/vue'
import { downloadCsv } from '../../shared/csv'

export interface Enrollment {
  id: string
  code: string
  displayName: string
  initialPassword: string
}

const props = defineProps<{ items: Enrollment[]; accounts: number }>()
defineEmits<{ finish: [] }>()
const revealed = ref('')
const copied = ref('')
const message = ref('')
const error = ref('')
let timer = 0

function hide() {
  revealed.value = ''
  window.clearTimeout(timer)
}
function toggle(id: string) {
  const open = revealed.value !== id
  hide()
  if (open) {
    revealed.value = id
    timer = window.setTimeout(hide,15000)
  }
}
document.addEventListener('visibilitychange',hide)
onScopeDispose(() => {
  hide()
  document.removeEventListener('visibilitychange',hide)
})

function download() {
  hide()
  error.value = ''
  try {
    const rows = props.items.map(m => [m.code,m.displayName,m.initialPassword])
    downloadCsv('队员初始口令.csv',[['code','display_name','initial_password'],...rows])
    message.value = '已请求下载，请确认文件已妥善保存。'
  } catch {
    error.value = '浏览器无法下载文件，请逐个复制登录信息。'
  }
}

async function copy(m: Enrollment) {
  hide()
  error.value = ''
  message.value = ''
  copied.value = ''
  try {
    await navigator.clipboard.writeText('队内编号　' + m.code + '\n初始口令　' + m.initialPassword)
    copied.value = m.id
    message.value = '已复制单人登录信息。转交后请清理剪贴板。'
  } catch {
    error.value = '浏览器未允许复制。可单独显示口令，或下载后安全转交。'
  }
}
</script>

<template>
  <div class="flow">
    <div class="row between">
      <h3>已创建 {{ items.length }} 个队员账号</h3>
      <button class="button main" @click="download"><Download />下载初始口令</button>
    </div>
    <p class="notice warn">口令仅在本次提供。下载文件含全部明文口令，请逐人私下转交，完成后删除文件。首次登录须修改密码。</p>
    <p v-if="message || error" class="notice" :class="error ? 'error' : 'ok'" role="status">{{ error || message }}</p>
    <div class="credentials">
      <div class="entry" v-for="m in items" :key="m.id">
        <div class="wrap"><strong>{{ m.displayName }}</strong><p class="mini">{{ m.code }}</p></div>
        <div class="secret">
          <code v-if="revealed === m.id">{{ m.initialPassword }}</code>
          <span v-else class="muted" aria-label="口令已隐藏">••••••••</span>
          <button class="icon-button" :aria-label="(revealed === m.id ? '隐藏' : '显示') + m.code + '的口令'" @click="toggle(m.id)">
            <EyeOff v-if="revealed === m.id" /><Eye v-else />
          </button>
        </div>
        <button class="text-button" :aria-label="'复制' + m.code + '的登录信息'" @click="copy(m)">
          <Copy />{{ copied === m.id ? '已复制' : '复制' }}
        </button>
      </div>
    </div>
    <div class="row between form-actions">
      <span class="mini">{{ accounts ? accounts + ' 个平台账号待核验' : '可稍后绑定平台账号' }}</span>
      <button class="button" @click="$emit('finish')">完成</button>
    </div>
  </div>
</template>

<style scoped>
.credentials { max-height: 44dvh; overflow-y: auto; border-block: 1px solid var(--line); padding-inline: 4px }
.entry { display: grid; align-items: center; grid-template-columns: minmax(0,1fr) minmax(0,1fr) 64px; padding: 9px 1px; gap: 4px 12px }
.entry + .entry { border-top: 1px solid var(--faint) }
.secret { display: flex; align-items: center; gap: 8px }
.secret code { overflow-wrap: anywhere; min-width: 0; user-select: all }
@media(max-width:600px) {
  .entry { grid-template-columns: minmax(0,1fr) 64px }
  .entry .text-button { grid-area: 1 / 2 }
  .secret { grid-column: 1 / -1; justify-content: space-between }
}
</style>
