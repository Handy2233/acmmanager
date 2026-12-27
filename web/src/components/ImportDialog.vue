<script setup lang="ts">
import { computed, ref } from 'vue'
import { Download, FileCheck2, FileSpreadsheet } from '@lucide/vue'
import { post } from '../api/client'
import type { ImportKind, ImportPreview, Platform, Resource } from '../api/types'
import { notify, useAction } from '../shared/state'
import Dialog from './Dialog.vue'

const props = defineProps<{
  platform: Platform
  scopeKey: string
  caption: string
  kinds: ImportKind[]
  initial?: ImportPreview
  templates?: Partial<Record<ImportKind,string[][]>>
}>()
const emit = defineEmits<{ close: []; confirmed: [] }>()
const kindsLabel: Record<ImportKind, string> = { results: '个人总榜', cells: '逐题成绩', tasks: '任务凭证' }
const fields: Record<ImportKind,string[]> = {
  results: ['entry_key','member_code','rank_no','solved','score','penalty_minutes'],
  cells: ['entry_key','label','outcome','score','wrong_before_ac','first_ac_seconds'],
  tasks: ['task_id','member_code','decision','evidence_ref'],
}
const labels: Record<string,string> = {
  entry_key:'参赛标识',member_code:'队内编号',rank_no:'原榜名次',solved:'通过数',score:'得分',penalty_minutes:'罚时（分）',
  label:'场内题号',outcome:'结果',wrong_before_ac:'通过前错误数',first_ac_seconds:'首次通过（秒）',
  task_id:'任务 ID',decision:'核验结论',evidence_ref:'凭证说明',
}
const kind = ref<ImportKind>(props.kinds[0])
const file = ref<File>()
const pasted = ref('')
const inputMode = ref<'file'|'paste'>('file')
const preview = ref<ImportPreview | undefined>(props.initial)
const reason = ref('')
const { busy, error, run } = useAction()
const canSave = computed(() => preview.value?.phase === 'preview' && preview.value.issues.length === 0 &&
  (!preview.value.changed || !!reason.value.trim()))

const sets = computed(() => {
  const p = preview.value
  if (!p) return []
  return [
    { title: kindsLabel[kind.value], headers: p.headers ?? [], rows: p.rows ?? [] },
    { title: kindsLabel.cells, headers: p.cellHeaders ?? [], rows: p.cellRows ?? [] },
  ].filter(s => s.rows.length && s.headers.length)
})

function download() {
  const csvField = (v: string) => {
    const text = /^[=+\-@\t\r\n]/.test(v) ? "'" + v : v
    return /[",\r\n]/.test(text) ? '"' + text.replaceAll('"','""') + '"' : text
  }
  const rows = [fields[kind.value], ...(props.templates?.[kind.value] ?? [])]
  const body = rows.map(row => row.map(csvField).join(',')).join('\r\n') + '\r\n'
  const url = URL.createObjectURL(new Blob(['\uFEFF',body], { type: 'text/csv;charset=utf-8' }))
  const link = document.createElement('a')
  link.href = url
  link.download = `${props.platform.code}-${props.scopeKey}-${kind.value}.csv`
  link.click()
  window.setTimeout(() => URL.revokeObjectURL(url), 2000)
}

function selectFile(event: Event) {
  file.value = (event.target as HTMLInputElement).files?.[0]
  error.value = ''
}

function check() {
  void run(async () => {
    const source = inputMode.value === 'file' ? file.value :
      new File([pasted.value], 'standings.csv', { type: 'text/csv' })
    if (!source?.size) throw new Error('请选择 CSV 文件或粘贴包含表头的成绩内容。')
    if (source.size > 5 * 1024 * 1024) throw new Error('CSV 文件超过 5 MiB。')
    const data = new FormData()
    data.append('platform',props.platform.code)
    data.append('kind',kind.value)
    data.append('scopeKey',props.scopeKey)
    data.append('file',source)
    preview.value = await post<ImportPreview>('/imports/preview',data)
    reason.value = ''
  })
}

function confirm() {
  const staged = preview.value
  if (!staged || !canSave.value) return
  void run(async () => {
    await post<Resource>(`/imports/${staged.batchId}/confirm`, reason.value.trim() ? {reason:reason.value.trim()} : {}, staged.etag)
    notify('已确认导入，原有记录不会被重复计入。')
    emit('confirmed')
  })
}

function reset() {
  preview.value = undefined
  file.value = undefined
  error.value = ''
}
</script>

<template>
  <Dialog :caption="caption" :title="preview ? '核对导入结果' : '导入数据'" wide :busy="busy" @close="emit('close')">
    <form v-if="!preview" class="flow" @submit.prevent="check">
      <div class="row between">
        <div class="tabs">
          <button type="button" v-for="k in kinds" :key="k" :aria-pressed="kind === k" :disabled="busy" @click="kind = k; reset(); pasted = ''">{{ kindsLabel[k] }}</button>
        </div>
        <button type="button" class="text-button" @click="download"><Download />下载 CSV 模板</button>
      </div>
      <div class="notice">
        <template v-if="kind === 'results'">每位参赛者一行。参赛标识请填已核验的平台账号，未绑定时可使用队内编号。名次、通过数、得分至少填一项。整行缺少成绩时请删除该行。</template>
        <template v-else-if="kind === 'cells'">先导入个人总榜，再按相同参赛标识关联题目。结果取值为 solved（通过）、attempted（尝试未过）、untried（未尝试）或 unknown（未知）。</template>
        <template v-else>按任务 ID 和队内编号核对。结论取值为 on_time（按期）、late（迟交）、missed（未交）或 excused（豁免），每行填写凭证。</template>
      </div>
      <details>
        <summary class="hint">列顺序与字段含义</summary>
        <dl><template v-for="field in fields[kind]" :key="field"><dt>{{ field }}</dt><dd>{{ labels[field] }}</dd></template></dl>
      </details>
      <div class="tabs">
        <button type="button" :disabled="busy" :aria-pressed="inputMode === 'file'" @click="inputMode = 'file'">上传文件</button>
        <button type="button" :disabled="busy" :aria-pressed="inputMode === 'paste'" @click="inputMode = 'paste'; file = undefined">粘贴 CSV</button>
      </div>
      <label v-if="inputMode === 'file'" class="file-picker">
        <FileSpreadsheet />
        <span>{{ file ? file.name : '选择 CSV 文件' }}</span>
        <span class="hint">UTF-8 编码，最多 5 MiB</span>
        <input type="file" accept=".csv,text/csv" aria-label="选择 CSV 文件" :disabled="busy" :key="kind" @change="selectFile">
      </label>
      <textarea v-else v-model="pasted" :readonly="busy" rows="7" :placeholder="fields[kind].join(',')" aria-label="粘贴 CSV 内容" required></textarea>
      <p v-if="error" role="alert" class="notice error">{{ error }}</p>
      <div class="actions form-actions">
        <button class="button" type="button" :disabled="busy" @click="emit('close')">取消</button>
        <button class="button main" :disabled="busy"><FileCheck2 />{{ busy ? '校验中' : '预览导入' }}</button>
      </div>
    </form>
    <form v-else class="flow" @submit.prevent="confirm">
      <div v-if="preview.notice" class="notice warn">{{ preview.notice }}</div>
      <p class="notice ok" v-if="preview.phase === 'committed'">此批次已确认，无须重复导入。</p>
      <p class="notice error" v-else-if="preview.phase === 'rejected' || preview.issues.length">校验未通过。请按提示修正源数据后再预览。</p>
      <div class="row">
        <span class="tag ok">新增 {{ preview.added }}</span>
        <span class="tag warn">修改 {{ preview.changed }}</span>
        <span class="tag">未变 {{ preview.unchanged }}</span>
        <span class="mini">批次 #{{ preview.batchId }}</span>
      </div>
      <div v-if="preview.issues.length" class="table-scroll">
        <table class="compact"><thead><tr><th>行号</th><th>字段</th><th>问题</th></tr></thead>
          <tbody><tr v-for="(i,n) in preview.issues" :key="n"><td>{{ i.row }}</td><td>{{ labels[i.field] ?? i.field }}</td><td class="error">{{ i.reason }}</td></tr></tbody>
        </table>
      </div>
      <div v-if="preview.changes.length" class="table-scroll">
        <table class="compact"><thead><tr><th>行号</th><th>字段</th><th>原值</th><th>新值</th></tr></thead>
          <tbody><tr v-for="(c,n) in preview.changes" :key="n"><td>{{ c.row }}</td><td>{{ labels[c.field] ?? c.field }}</td><td>{{ c.before ?? '—' }}</td><td><strong>{{ c.after ?? '—' }}</strong></td></tr></tbody>
        </table>
      </div>
      <div v-for="s in sets" :key="s.title" class="flow">
        <h3>{{ s.title }} <span class="mini">预览 {{ s.rows.length }} 行</span></h3>
        <div class="table-scroll">
          <table class="compact"><thead><tr><th>行号</th><th v-for="h in s.headers" :key="h">{{ labels[h] ?? h }}</th></tr></thead>
            <tbody><tr v-for="(r,n) in s.rows" :key="n"><td>{{ r.row }}</td><td v-for="(val,i) in r.values" :key="i">{{ val || '—' }}</td></tr></tbody>
          </table>
        </div>
      </div>
      <label v-if="preview.changed && preview.phase === 'preview'" class="field">
        <span>修改已有数据的原因</span>
        <input required v-model.trim="reason" maxlength="500" placeholder="请说明更正依据">
      </label>
      <p v-if="error" class="notice error" role="alert">{{ error }}</p>
      <div class="actions form-actions">
        <button v-if="!initial && preview.phase !== 'committed'" class="text-button" type="button" :disabled="busy" @click="reset">重新选择</button>
        <button class="button" type="button" :disabled="busy" @click="emit('close')">关闭</button>
        <button v-if="preview.phase === 'preview'" class="button main" :disabled="busy || !canSave">{{ busy ? '正在写入' : '确认导入' }}</button>
      </div>
    </form>
  </Dialog>
</template>

<style scoped>
summary { cursor: pointer }
dl { display: grid; grid-template-columns: minmax(120px, 1fr) 2fr; gap: 6px; font-size: 13px }
dd { margin: 0 }
.file-picker { display: grid; place-items: center; gap: 6px; padding: 23px; text-align: center; position: relative; border: 1px dashed var(--control-line); border-radius: 11px; background: var(--soft); cursor: pointer; overflow-wrap: anywhere }
.file-picker:hover, .file-picker:focus-within { border-color: var(--green); background: var(--hover) }
.file-picker .lucide { color: var(--green); width: 28px; height: 28px }
.file-picker input { cursor: pointer; width: 100%; height: 100%; position: absolute; inset: 0; opacity: 0 }
textarea { font: 13px/1.5 monospace }
.table-scroll { max-height: 245px; border: 1px solid var(--line); border-radius: 10px }
table td { min-width: 68px; max-width: 300px }
table th { position: sticky; top: 0; z-index: 1 }
.form-actions .text-button { margin-right: auto }
</style>
