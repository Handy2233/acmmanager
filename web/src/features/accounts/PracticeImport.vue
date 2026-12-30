<script setup lang="ts">
import { computed, onScopeDispose, ref, shallowRef } from 'vue'
import { ArrowRight, Download, FileUp } from '@lucide/vue'
import { ApiError, post } from '../../api/client'
import { downloadCsv } from '../../shared/csv'
import { useAction } from '../../shared/state'
import Dialog from '../../components/Dialog.vue'
import type { PracticeImport } from './practice'

const emit = defineEmits<{close: []; confirmed: []; open: [id:string]}>()
const required = ['uid','submission_id','problem_id','submitted_at','verdict','mode']
const header = [...required,'problem_name']
const maxBytes = 2 * 1024 * 1024
const {busy,error,run} = useAction()
const picker = ref<HTMLInputElement>()
const props = defineProps<{ initialCsv?: string }>()
const csv = ref(props.initialCsv ?? '')
const reason = ref('')
const preview = shallowRef<PracticeImport>()
const confirmed = ref(false)
const tooLarge = computed(() => new TextEncoder().encode(csv.value).length > maxBytes)
const hasChanges = computed(() => !!preview.value && preview.value.added + preview.value.updated > 0)
const canSave = computed(() => !!preview.value?.etag && hasChanges.value && !confirmed.value &&
  (!preview.value.updated || !!reason.value.trim()))
const title = computed(() => confirmed.value ? '提交导入结果' : preview.value ? '核对洛谷提交' : '导入洛谷提交')

function chooseFile() {
  const file = picker.value?.files?.[0]
  if (!file) return
  picker.value!.value = ''
  void run(async () => {
    csv.value = ''
    if (file.size > maxBytes) throw new Error('文件超过 2 MiB，请拆分后导入。')
    try {
      csv.value = new TextDecoder('utf-8',{fatal:true}).decode(await file.arrayBuffer())
    } catch {
      throw new Error('无法读取文件，请选择 UTF-8 编码的 CSV。')
    }
    if (!csv.value.trim()) throw new Error('文件没有内容，请检查后重新上传。')
  })
}

function check() {
  if (!csv.value.trim() || tooLarge.value) return
  void run(async () => {
    // Do not upload files containing unexpected columns, such as source code.
    const lines = csv.value.replace(/\n$/, '').split('\n',10_002)
    if (lines.length > 10_001) throw new Error('每批最多导入 10,000 行提交，请拆分后录入。')
    const fields = lines[0].split(',',header.length+1).map(s => s.trim().replace(/^"([^"]*)"$/,'$1'))
    if (![required,header].some(h => h.length === fields.length && h.every((name,i) => fields[i] === name))) {
      throw new Error('请按模板顺序提供六个必填字段，可在最后增加 problem_name。请删除其他列。')
    }
    preview.value = await post<PracticeImport>('/practice-imports/preview',{platform:'luogu',csv:csv.value})
  })
}
function edit() {
  preview.value = undefined
  reason.value = ''
  error.value = ''
}
function clear() {
  csv.value = ''
  reason.value = ''
}
onScopeDispose(clear)

function save() {
  const p = preview.value
  if (!canSave.value || !p) return
  void run(async () => {
    const payload = {platform:'luogu',csv:csv.value,reason:p.updated ? reason.value.trim() : undefined}
    try {
      preview.value = await post<PracticeImport>('/practice-imports/confirm',payload,p.etag)
      confirmed.value = true
      clear()
      emit('confirmed')
    } catch (e) {
      if (e instanceof ApiError && e.status === 412) {
        edit()
        throw new Error('账号绑定或提交记录已发生变化，请重新预览后再确认。')
      }
      throw e
    }
  })
}
</script>

<template>
  <Dialog :key="title" :title="title" wide :busy="busy" @close="emit('close')">
    <form v-if="!preview" class="flow" @submit.prevent="check">
      <p class="notice">只导入校队自有或获准使用的提交数据。每行按已核验的洛谷 UID 匹配队员，可同时包含多人。请勿上传源码、密码或会话信息。</p>
      <div class="row between">
        <button type="button" class="button small" :disabled="busy" @click="picker?.click()"><FileUp />上传 CSV</button>
        <input ref="picker" hidden type="file" accept=".csv,text/csv" aria-label="选择提交文件" @change="chooseFile">
        <button type="button" class="text-button" @click="downloadCsv('洛谷提交模板.csv',[header])"><Download />下载 CSV 模板</button>
      </div>
      <textarea v-model="csv" rows="6" :disabled="busy" :placeholder="'可直接粘贴 CSV，首行表头为\n' + header.join(',')"
        aria-label="洛谷提交 CSV 内容" autocomplete="off" spellcheck="false" @input="error = ''"></textarea>
      <details>
        <summary>填写说明 · UTF-8 编码，最多 10,000 行、2 MiB</summary>
        <dl class="mini">
          <dt>uid</dt><dd>已核验的洛谷数字 UID，最长 12 位</dd>
          <dt>submission_id</dt><dd>原始提交编号，填写正整数</dd>
          <dt>problem_id</dt><dd>洛谷题号，如 P1001</dd>
          <dt>submitted_at</dt><dd>北京时间，如 2026-01-02 15:04:05，或带时区的 RFC 3339 时间</dd>
          <dt>verdict</dt><dd>AC、WA、TLE、MLE、RE、CE、OLE、PE、PARTIAL（或 PC）、PENDING、UKE</dd>
          <dt>mode</dt><dd>practice 练习、contest 正式参赛、virtual 虚拟参赛、unofficial 非正式参赛</dd>
          <dt>problem_name</dt><dd>题目名称，最多 160 字，可省略最后一列</dd>
        </dl>
      </details>
      <p v-if="error || tooLarge" class="notice error" role="alert">{{ tooLarge ? '内容超过 2 MiB，请拆分后导入。' : error }}</p>
      <div class="actions form-actions">
        <button class="button" type="button" :disabled="busy" @click="emit('close')">取消</button>
        <button class="button main" :disabled="busy || !csv.trim() || tooLarge">{{ busy ? '正在核对' : '预览导入' }}<ArrowRight /></button>
      </div>
    </form>

    <form v-else class="flow" @submit.prevent="save">
      <div class="row between">
        <strong>{{ preview.accounts }} 个账号 · {{ preview.rows }} 行提交</strong>
        <div class="row">
          <span class="tag ok">新增 {{ preview.added }}</span>
          <span class="tag" :class="{warn:preview.updated}">更新 {{ preview.updated }}</span>
          <span class="tag">未变 {{ preview.unchanged }}</span>
          <span class="tag">重复 {{ preview.duplicates }}</span>
        </div>
      </div>
      <p v-if="confirmed" class="notice ok" role="status">提交已导入。可打开各账号的训练详情，切换到相应时间段核对。</p>
      <p v-else-if="!hasChanges" class="notice">本次没有新增或变化的提交，无需重复导入。</p>
      <p v-else class="notice warn">请核对账号归属、原始时间和评测结果。确认后，这些记录会用于训练统计。导入部分记录不能证明某天的数据完整。</p>
      <div class="table-scroll">
        <table class="compact responsive">
          <thead><tr><th>队员</th><th>洛谷 UID</th><th>新增</th><th>更新</th><th>未变</th><th v-if="confirmed">核对</th></tr></thead>
          <tbody>
            <tr v-for="m in preview.items" :key="m.accountId">
              <td><strong>{{ m.displayName }}</strong> <span class="mini">{{ m.memberCode }}</span></td>
              <td data-title="洛谷 UID">{{ m.uid }}</td>
              <td data-title="新增">{{ m.added }}</td>
              <td data-title="更新" :class="{amber:m.updated}">{{ m.updated }}</td>
              <td data-title="未变">{{ m.unchanged }}</td>
              <td v-if="confirmed" class="action-cell"><button class="text-button" type="button" @click="emit('open',m.accountId)">训练详情<ArrowRight /></button></td>
            </tr>
          </tbody>
        </table>
      </div>
      <label v-if="!confirmed && preview.updated" class="field">
        <span>更新原因</span><input v-model.trim="reason" required maxlength="300" placeholder="请说明核对依据或重判原因" :disabled="busy">
      </label>
      <p v-if="error" class="notice error" role="alert">{{ error }}</p>
      <div class="actions form-actions">
        <button v-if="!confirmed" class="text-button" type="button" :disabled="busy" @click="edit">返回修改</button>
        <button class="button" type="button" :disabled="busy" @click="emit('close')">关闭</button>
        <button v-if="!confirmed && hasChanges" class="button main" :disabled="busy || !canSave">{{ busy ? '正在写入' : '确认导入' }}</button>
      </div>
    </form>
  </Dialog>
</template>

<style scoped>
textarea { font: 13px/1.6 monospace }
summary { color: var(--green); font-size: 13px; cursor: pointer }
dl { display: grid; grid-template-columns: 105px minmax(0,1fr); gap: 6px }
dd { margin: 0 }
.table-scroll { max-height: 38dvh; border: 1px solid var(--line); border-radius: 10px }
th { position: sticky; top: 0; z-index: 1 }
</style>
