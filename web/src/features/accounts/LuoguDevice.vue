<script setup lang="ts">
import { computed, nextTick, onScopeDispose, ref } from 'vue'
import { Copy, Eye, EyeOff, RefreshCw, ShieldCheck } from '@lucide/vue'
import { get, isCoach, postEmpty, remove } from '../../api/client'
import type { Account } from '../../api/types'
import Dialog from '../../components/Dialog.vue'
import Feedback from '../../components/Feedback.vue'
import { timestamp } from '../../shared/format'
import { useAction, useResource } from '../../shared/state'
import { modes } from './practice'

interface Entry {
  id: string
  submissionId: string
  problemKey: string
  submittedAt: string
  mode: keyof typeof modes
  verdict: string
  score: number | null
  reviewed: boolean
}
const labels = {off:'未配对',pending:'等待配对',paired:'已配对',expired:'已失效'}
interface Status {
  state: keyof typeof labels
  expiresAt: string | null
  lastUploadAt: string | null
  items: Entry[]
  more: boolean
}
const props = defineProps<{ account: Account }>()
const emit = defineEmits<{close:[], review:[csv:string]}>()
const origin = window.location.origin
const url = '/accounts/' + props.account.id + '/luogu-device'
const before = ref('')
const {data,error,loading,reload} = useResource(signal =>
  get<Status>(url+(before.value?'?before='+before.value:''),signal),[before])
const {busy,error:saveError,run} = useAction()
const code = ref('')
const codeInput = ref<HTMLInputElement>()
const revealed = ref(false)
const canCopy = typeof navigator.clipboard?.writeText === 'function'
const copied = ref(false)
const consent = ref(false)
const revoking = ref(false)
const eligible = computed(()=> (data.value?.items ?? []).filter(item =>
  !item.reviewed && !['PENDING','INVALID','UNACCEPTED','UKE'].includes(item.verdict)))
let timer = 0
let hideTimer = 0
function hideCode() {
  clearTimeout(hideTimer)
  revealed.value=false
}
async function toggleCode() {
  if (revealed.value || !code.value) return hideCode()
  revealed.value=true
  hideTimer=window.setTimeout(hideCode,15000)
  await nextTick()
  if (!revealed.value) return
  codeInput.value?.focus()
  codeInput.value?.select()
}
function clear() {
  hideCode()
  clearTimeout(timer)
  code.value=''
  copied.value=false
  consent.value=false
}
function copyCode() {
  void run(async()=>{
    hideCode()
    copied.value=false
    try { await navigator.clipboard.writeText(code.value) }
    catch { throw new Error('浏览器未允许复制。请点击「显示并选中」后手动复制。') }
    copied.value=true
  })
}
window.addEventListener('blur',hideCode)
document.addEventListener('visibilitychange',hideCode)
onScopeDispose(()=>{
  window.removeEventListener('blur',hideCode)
  document.removeEventListener('visibilitychange',hideCode)
  clear()
})
async function refresh() {
  hideCode()
  await reload()
  if(data.value?.state!=='pending') clear()
}
function issue() {
  if(!consent.value || isCoach.value) return
  void run(async()=>{
    const result=await postEmpty<{code:string;expiresAt:string}>(url)
    clear()
    code.value=result.code
    timer=window.setTimeout(clear,Math.max(0,Date.parse(result.expiresAt)-Date.now()))
    await refresh()
  })
}
function revoke() {
  void run(async()=>{
    await remove(url)
    clear()
    revoking.value=false
    await refresh()
  })
}
function review() {
  if (!isCoach.value || !eligible.value.length) return
  const rows = eligible.value.map(item=>[props.account.externalKey,item.submissionId,item.problemKey,item.submittedAt,item.verdict,item.mode].join(','))
  emit('review',['uid,submission_id,problem_id,submitted_at,verdict,mode',...rows].join('\n'))
}
</script>

<template>
  <Dialog :title="isCoach?'设备上报记录':'洛谷记录插件'" :busy="busy" wide @close="emit('close')">
    <Feedback v-if="loading || error" :loading="loading" :error="error" @retry="refresh" />
    <div v-else-if="data" class="flow">
      <div class="row between">
        <div class="row"><strong>洛谷 UID · {{ account.externalKey }}</strong>
          <span class="tag" :class="{ok:data.state==='paired'}">{{ labels[data.state] }}</span>
        </div>
        <button class="text-button" :disabled="busy" @click="refresh"><RefreshCw />刷新</button>
      </div>
      <template v-if="!isCoach">
        <p class="hint">插件仅在你正常提交后读取本人的题号、提交编号、时间、类型和页面显示的评测结果。它不会访问历史列表或上传源码、密码和 Cookie。</p>
        <p v-if="data.expiresAt" class="mini">{{data.state==='pending'?'配对码':'设备授权'}}有效期至 {{ timestamp(data.expiresAt) }}</p>
        <div class="box flow" v-if="code">
          <label for="deviceCode"><strong>一次性配对码</strong></label>
          <div class="row">
            <input ref="codeInput" id="deviceCode" aria-label="一次性配对码" :type="revealed?'text':'password'" autocomplete="off" spellcheck="false" readonly :value="code">
            <button class="button" @click="toggleCode">
              <EyeOff v-if="revealed" /><Eye v-else />{{revealed?'隐藏配对码':'显示并选中'}}
            </button>
            <button v-if="canCopy" class="button" @click="copyCode"><Copy />{{copied?'已复制':'复制配对码'}}</button>
          </div>
          <p class="mini">点击「显示并选中」后可手动复制。15 秒后或切换窗口时自动隐藏。</p>
          <p class="mini">打开独立插件，确认目标服务器是 {{ origin }} 后粘贴。请勿分享。关闭后无法再次查看。</p>
        </div>
        <div v-else-if="!revoking" class="box flow">
          <p>请先阅读<a href="https://www.luogu.com.cn/discuss/1368593" target="_blank" rel="noreferrer noopener">洛谷关于提交记录的公告</a>。即使不主动请求，平台也可能限制此类收集。重新配对会立即停用旧设备。</p>
          <label class="row"><input type="checkbox" v-model="consent">已获允许，同意将本人新提交和评测结果上传到校队</label>
          <div><button class="button main" :disabled="!consent || busy" @click="issue"><ShieldCheck />生成配对码</button></div>
        </div>
        <div v-if="data.state!=='off'" class="row">
          <template v-if="revoking">
            <span>停止接收新记录，保留已有记录？</span>
            <button class="button danger" :disabled="busy" @click="revoke">确认撤销</button>
            <button class="text-button" :disabled="busy" @click="revoking=false">取消</button>
          </template>
          <button v-else class="text-button danger" @click="revoking=true">撤销配对</button>
        </div>
      </template>
      <p v-if="saveError" class="notice error">{{saveError}}</p>
      <div class="row between">
        <h3>设备上报</h3>
        <span class="mini" v-if="data.lastUploadAt">最近接收 {{ timestamp(data.lastUploadAt) }}</span>
      </div>
      <p class="hint">仅供本人和教练核对，未确认的记录不计入正式统计。页面提前关闭可能只收到待判状态。</p>
      <Feedback v-if="!data.items.length" empty="暂无上报记录" />
      <div v-else class="table-scroll">
        <table class="responsive compact">
          <thead><tr><th>提交时间</th><th>提交号</th><th>题号</th><th>类型</th><th>结果</th><th>分数</th><th>已收录</th></tr></thead>
          <tbody><tr v-for="item in data.items" :key="item.id">
            <td data-title="提交时间">{{timestamp(item.submittedAt)}}</td>
            <td data-title="提交号">{{item.submissionId}}</td>
            <td data-title="题号">{{item.problemKey}}</td>
            <td data-title="类型">{{modes[item.mode]}}</td>
            <td data-title="结果"><span class="tag" :class="{ok:item.verdict==='AC'}">{{item.verdict==='PENDING'?'待判':item.verdict}}</span></td>
            <td data-title="分数">{{item.score??'—'}}</td>
            <td data-title="已收录">{{item.reviewed?'是':'否'}}</td>
          </tr></tbody>
        </table>
      </div>
      <div class="row between" v-if="before || data.more">
        <button v-if="before" class="text-button" @click="before=''">回到最新</button>
        <button v-if="data.more" class="text-button" @click="before=data.items[data.items.length-1].id">更早记录</button>
      </div>
      <template v-if="isCoach && data.items.length">
        <p class="mini">仅带入本页可识别且尚未收录的终判。请核对原始依据后再确认。</p>
        <div><button class="button main" :disabled="!eligible.length" @click="review">核对本页 {{ eligible.length }} 条提交</button></div>
      </template>
    </div>
  </Dialog>
</template>
<style scoped>
.box { padding: 15px; background: var(--soft); border-radius: 12px; font-size: 13px }
.box a { color: var(--green); text-decoration: underline; padding: 0 3px }
#deviceCode { flex: 1; min-width: 120px }
td { overflow-wrap: anywhere }
</style>
