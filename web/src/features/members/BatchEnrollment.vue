<script setup lang="ts">
import { computed, onScopeDispose, ref, shallowRef, watch } from 'vue'
import { onBeforeRouteLeave } from 'vue-router'
import { ArrowRight, Download, FileUp, Users } from '@lucide/vue'
import { ApiError, post } from '../../api/client'
import Dialog from '../../components/Dialog.vue'
import { downloadCsv } from '../../shared/csv'
import { useAction } from '../../shared/state'
import InitialPasswords, { type Enrollment } from './InitialPasswords.vue'

interface Preview {
  etag: string
  rows: Array<{ line:number; code:string; displayName:string; accounts:Record<string,string>; issues:string[] }>
}

const emit = defineEmits<{ close: []; enrolled: [accounts: boolean] }>()
const platforms: Record<string,string> = { nowcoder:'牛客', codeforces:'Codeforces', luogu:'洛谷', vjudge:'VJudge' }
const header = ['code','display_name',...Object.keys(platforms)]
const sizeLimit = 512 * 1024
const { busy, error, run } = useAction()
const picker = ref<HTMLInputElement>()
const csv = ref('')
const tooLarge = computed(() => new TextEncoder().encode(csv.value).length > sizeLimit)
const preview = shallowRef<Preview>()
const onlyIssues = ref(false)
const issues = computed(() => preview.value?.rows.filter(row => row.issues.length) ?? [])
const accounts = ref(0)
const items = shallowRef<Enrollment[]>([])
const titles = { input:'批量入队', review:'核对入队名单', confirm:'确认批量入队', saved:'保存初始口令', closing:'清除初始口令？' }
const step = ref<keyof typeof titles>('input')
const canConfirm = computed(() => !!preview.value?.etag && preview.value.rows.length >= 1 &&
  preview.value.rows.length <= 100 && !issues.value.length)

function readFile() {
  const file = picker.value?.files?.[0]
  if (!file) return
  picker.value!.value = ''
  void run(async () => {
    csv.value = ''
    if (file.size > sizeLimit) throw new Error('文件超过 512 KiB，请拆分后上传。')
    try {
      csv.value = new TextDecoder('utf-8',{fatal:true}).decode(await file.arrayBuffer())
    } catch {
      throw new Error('无法读取该文件，请确认文件可用，并另存为 UTF-8 编码的 CSV。')
    }
    if (!csv.value.trim()) throw new Error('文件没有内容，请选择包含队员信息的 CSV。')
  })
}

function check() {
  if (!csv.value.trim() || tooLarge.value) return
  void run(async () => {
    const data = await post<Preview>('/members/batch/preview',{csv:csv.value})
    if (!data.rows.length || data.rows.length > 100) throw new Error('每批名单须包含 1 至 100 名队员。')
    preview.value = data
    accounts.value = data.rows.reduce((sum,row) => sum + Object.keys(row.accounts).length,0)
    onlyIssues.value = false
    step.value = 'review'
  })
}

function confirm() {
  const current = preview.value
  if (!current || !canConfirm.value || step.value !== 'confirm') return
  void run(async () => {
    try {
      const result = await post<{items:Enrollment[]}>('/members/batch/confirm',{csv:csv.value},current.etag)
      items.value = result.items
      csv.value = ''
      preview.value = undefined
      step.value = 'saved'
    } catch (e) {
      // Never replay a possibly committed request. Make the coach review a
      // fresh preview, including any members created while the response was lost.
      preview.value = undefined
      step.value = 'input'
      if (e instanceof ApiError && e.status === 412) throw new Error('名册或绑定信息有变化，请重新预览并核对名单。')
      if (e instanceof ApiError && e.status < 500) throw e
      throw new Error('未收到完整的创建结果。请先检查名册，已入队的账号可逐个重置密码。')
    }
  })
}

function clear() {
  for (const row of items.value) row.initialPassword = ''
  items.value = []
  csv.value = ''
  preview.value = undefined
}
function finish(verify: boolean) {
  clear()
  emit('enrolled',verify)
}
function close() {
  if (step.value === 'closing') step.value = 'saved'
  else if (items.value.length) step.value = 'closing'
  else emit('close')
}

// Protect a one-time response against accidental route changes and refreshes.
const protectedStep = computed(() => !!items.value.length || (step.value === 'confirm' && busy.value))
onBeforeRouteLeave(() => {
  if (!protectedStep.value) return
  if (items.value.length) step.value = 'closing'
  return false
})
function beforeUnload(event: BeforeUnloadEvent) {
  event.preventDefault()
  event.returnValue = true
}
function pageHide() {
  if (items.value.length) {
    clear()
    emit('close')
  }
}
watch(protectedStep, (active,_,cleanup) => {
  if (!active) return
  window.addEventListener('beforeunload',beforeUnload)
  window.addEventListener('pagehide',pageHide)
  cleanup(() => {
    window.removeEventListener('beforeunload',beforeUnload)
    window.removeEventListener('pagehide',pageHide)
  })
})
onScopeDispose(clear)
</script>

<template>
  <Dialog :key="step" :title="titles[step]" :wide="step === 'review' || step === 'saved'" :busy="busy" @close="close">
    <form v-if="step === 'input'" class="flow" @submit.prevent="check">
      <div class="row between">
        <button type="button" class="button small" :disabled="busy" @click="picker?.click()"><FileUp />上传 CSV</button>
        <input hidden ref="picker" type="file" accept=".csv,text/csv" aria-label="选择名单文件" @change="readFile">
        <button type="button" class="text-button" @click="downloadCsv('入队名单模板.csv',[header])"><Download />下载模板</button>
      </div>
      <label class="field">
        <span>名单内容</span>
        <textarea v-model="csv" aria-label="名单内容" :disabled="busy" rows="6" autocomplete="off" spellcheck="false"
          :placeholder="'可直接粘贴 CSV，首行表头为\n' + header.join(',')" @input="error = ''"></textarea>
      </label>
      <p class="mini">UTF-8 编码，限 512 KiB。每批 1 至 100 人。</p>
      <div class="notice">
        <p>必填队内编号（code）和姓名（display_name）。平台列可留空或删除。</p>
        <p>牛客、洛谷填数字 UID，Codeforces、VJudge 填用户名。请勿填写密码或其他凭证。</p>
      </div>
      <p v-if="tooLarge || error" class="notice error" role="alert">{{ tooLarge ? '名单超过 512 KiB，请拆分后录入。' : error }}</p>
      <div class="actions form-actions">
        <button type="button" class="button" :disabled="busy" @click="close">取消</button>
        <button class="button main" :disabled="busy || tooLarge || !csv.trim()">{{ busy ? '正在检查' : '预览名单' }}<ArrowRight /></button>
      </div>
    </form>

    <div v-else-if="step === 'review' && preview" class="flow">
      <div class="row between">
        <div class="row"><strong>{{ preview.rows.length }} 名队员</strong><span class="mini">{{ accounts }} 个平台账号</span></div>
        <label v-if="issues.length" class="row hint"><input type="checkbox" v-model="onlyIssues">仅看问题行（{{ issues.length }}）</label>
      </div>
      <p v-if="issues.length" class="notice warn" role="alert">有 {{ issues.length }} 行需要修改。请返回修正后重新预览，本次尚未创建任何账号。</p>
      <p v-else class="notice ok">名单检查通过。请逐行核对姓名、队内编号和平台账号。</p>
      <div class="table-scroll">
        <table class="compact responsive">
          <thead><tr><th>行号</th><th>姓名 / 队内编号</th><th>平台账号</th><th>检查结果</th></tr></thead>
          <tbody>
            <tr v-for="row in onlyIssues ? issues : preview.rows" :key="row.line">
              <td data-title="行号">{{ row.line }}</td>
              <td><div class="wrap"><strong>{{ row.displayName || '姓名缺失' }}</strong><p class="mini">{{ row.code || '编号缺失' }}</p></div></td>
              <td data-title="平台账号">
                <div class="wrap" v-if="Object.keys(row.accounts).length">
                  <p v-for="(value,key) in row.accounts" :key="key"><span class="mini">{{ platforms[key] ?? key }}</span>　{{ value }}</p>
                </div>
                <span v-else class="mini">未填写</span>
              </td>
              <td data-title="检查结果">
                <div v-if="row.issues.length" class="wrap error"><p v-for="(issue,i) in row.issues" :key="i">{{ issue }}</p></div>
                <span v-else class="tag ok">通过</span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <div class="actions form-actions">
        <button class="button" @click="step = 'input'; preview = undefined">返回修改</button>
        <button class="button main" :disabled="!canConfirm" @click="step = 'confirm'">继续确认<ArrowRight /></button>
      </div>
    </div>

    <div v-else-if="step === 'confirm' && preview" class="flow">
      <h3 class="row"><Users />即将创建 {{ preview.rows.length }} 个队员账号</h3>
      <p v-if="accounts" class="hint">{{ accounts }} 个平台账号将进入待核验列表，核验归属前不会自动采集个人记录。</p>
      <p class="notice warn">初始口令仅在创建成功后提供一次。请在安全环境下保存，分别交给队员。首次登录时须修改密码。</p>
      <div class="actions form-actions">
        <button class="button" :disabled="busy" @click="step = 'review'">返回核对</button>
        <button class="button main" :disabled="busy || !canConfirm" @click="confirm">{{ busy ? '正在创建' : '确认入队' }}</button>
      </div>
    </div>

    <InitialPasswords v-else-if="step === 'saved'" :items="items" :accounts="accounts" @finish="close" />
    <div v-else-if="step === 'closing'" class="flow">
      <p class="notice warn">清除后无法再次查看这批初始口令。请先确认已妥善保存，遗漏的口令可在名册中逐个重置。</p>
      <p v-if="accounts" class="hint">有 {{ accounts }} 个平台账号待核验。请在「平台账号」中确认归属，再同步个人数据。</p>
      <div class="actions form-actions">
        <button class="button" @click="step = 'saved'">返回保存</button>
        <button class="button" :class="{main: !accounts}" @click="finish(false)">清除并关闭</button>
        <button v-if="accounts" class="button main" @click="finish(true)">清除并去核验</button>
      </div>
    </div>
  </Dialog>
</template>

<style scoped>
textarea { font: 13px/1.6 monospace }
.notice p + p { margin-top: 5px }
.table-scroll { max-height: 46dvh; border: 1px solid var(--line); border-radius: 10px }
th { position: sticky; top: 0; z-index: 1 }
@media(min-width:821px) {
  td:nth-child(2), td:nth-child(4) { width: 28% }
}
@media(max-width:820px) {
  .responsive tr { padding-block: 8px }
  .responsive td { font-size: 13px }
}
</style>
