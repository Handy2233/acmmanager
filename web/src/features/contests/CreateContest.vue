<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { CloudDownload, Plus, Trash2 } from '@lucide/vue'
import { get, post } from '../../api/client'
import type { Member, Platform, Resource } from '../../api/types'
import { asTimestamp, shanghaiInput, splitTags } from '../../shared/format'
import { contestKey } from '../../shared/source-links'
import { notify, useAction } from '../../shared/state'
import Dialog from '../../components/Dialog.vue'
import MemberPicker from '../../components/MemberPicker.vue'
import { kinds, rulesets, type ContestInfo } from './types'

const props = defineProps<{ platforms: Platform[]; members: Member[] }>()
const emit = defineEmits<{ close: []; created: [id: string] }>()
const { busy, error, run } = useAction()
const { busy: reading, error: readError, run: read } = useAction()
const title = ref('')
const platform = ref(props.platforms.find(p => p.code === 'vjudge')?.code ?? props.platforms[0]?.code ?? '')
const externalKey = ref('')
const key = computed(() => contestKey(platform.value, externalKey.value))
const start = ref(shanghaiInput())
const end = ref(shanghaiInput(Date.now() + 3 * 3600_000))
const kind = ref<keyof typeof kinds>('training')
const ruleset = ref<keyof typeof rulesets>('icpc')
const selected = computed(() => props.platforms.find(p => p.code === platform.value))
const pending = computed(() => busy.value || reading.value)
const people = ref<string[]>(props.members.map(m => m.id))
const problems = ref<Array<{ label: string; name: string; platform: string; externalKey: string; topics: string; band: string }>>([])
const remote = ref<ContestInfo>()
const replacePrompt = ref(false)
const count = ref(1)
const remoteReady = computed(() => selected.value?.syncStandings && !!externalKey.value)
watch([platform,key], () => { remote.value = undefined; readError.value = ''; replacePrompt.value = false })

function normalizeLink() {
  if (key.value !== undefined) externalKey.value = key.value
}

function fetchInfo() {
  if (!remoteReady.value) return
  normalizeLink()
  if (!/^[1-9]\d{0,11}$/.test(externalKey.value)) {
    readError.value = '请填写数字比赛编号，或粘贴所选平台的比赛主页链接。'
    return
  }
  if (!replacePrompt.value && (title.value || problems.value.length)) {
    replacePrompt.value = true
    return
  }
  replacePrompt.value = false
  void read(async () => {
    const url = `/platforms/${platform.value}/contests/${encodeURIComponent(externalKey.value)}`
    const record = await get<ContestInfo>(url)
    remote.value = record
    title.value = record.title
    kind.value = record.kind
    ruleset.value = record.ruleset
    start.value = shanghaiInput(Date.parse(record.startsAt))
    end.value = shanghaiInput(Date.parse(record.endsAt))
    problems.value = record.problems.map(p => ({ ...p, topics: '', band: '' }))
  })
}
function addProblems() {
  const oldCount = problems.value.length
  const labels = new Set(problems.value.map(p => p.label.toUpperCase()))
  let suffix = 0
  while (problems.value.length < oldCount + count.value && problems.value.length < 200) {
    const label = suffix < 26 ? String.fromCharCode(65 + suffix) : 'P' + (suffix + 1)
    suffix++
    if (labels.has(label)) continue
    problems.value.push({ label, name: '', platform: platform.value, externalKey: '', topics: '', band: '' })
  }
  count.value = 1
}

function submit() {
  void run(async () => {
    if (key.value === undefined) throw new Error('比赛链接与所选平台不符，请核对平台和比赛主页地址。')
    if (key.value.length > 100) throw new Error('平台比赛编号不能超过 100 个字符。')
    if (!title.value) throw new Error('请填写比赛名称。')
    if (end.value <= start.value) throw new Error('结束时间应晚于开始时间。')
    if (!people.value.length) throw new Error('请至少选择一名队员。')
    const items = problems.value.map(p => ({ ...p, label: p.label.toUpperCase(), topics: splitTags(p.topics) }))
    if (new Set(items.map(p => p.label)).size !== items.length) throw new Error('请检查重复的场内题号。')
    const created = await post<Resource>('/contests', {
      title: title.value, platform: platform.value, externalKey: key.value,
      startsAt: asTimestamp(start.value), endsAt: asTimestamp(end.value),
      kind: kind.value, ruleset: ruleset.value, problems: items, memberIds: people.value,
    })
    notify('训练赛已创建')
    emit('created', created.id)
  })
}
</script>

<template>
  <Dialog title="新建训练赛" caption="手动安排 · 个人赛" wide :busy="pending" @close="emit('close')">
    <form class="flow" @submit.prevent="submit">
      <p class="hint">适用于 VJudge 自办赛、队内训练、虚拟参赛和特殊场次补录。自动赛程中已有的比赛，直接打开即可设置应到名单。</p>
      <div class="field-row">
        <label class="field">
          <span>比赛平台</span>
          <select v-model="platform" required :disabled="pending">
            <option v-for="p in platforms" :key="p.code" :value="p.code">{{ p.name }}</option>
          </select>
        </label>
        <div class="field">
          <span>平台比赛编号{{ selected?.syncStandings ? '或链接' : '' }}</span>
          <div class="lookup">
            <input v-model.trim="externalKey" @change="normalizeLink" :disabled="pending" maxlength="2048" aria-label="平台比赛编号或链接" :placeholder="selected?.syncStandings ? '编号或比赛主页链接' : '选填'">
            <button v-if="selected?.syncStandings" type="button" :disabled="pending || !remoteReady" class="button" @click="fetchInfo">
              <CloudDownload />{{ reading ? '正在读取' : '读取比赛信息' }}
            </button>
          </div>
        </div>
      </div>
      <p v-if="platform === 'nowcoder' && kind !== 'virtual'" class="hint">以赛时总榜统计正式参赛和打星成绩，不含赛后练习。请核对队员的牛客 UID。</p>
      <p v-if="platform === 'codeforces' && kind !== 'virtual'" class="hint">成绩同步使用正式公开榜，不含赛后练习。</p>
      <p v-if="platform === 'luogu' && kind !== 'virtual'" class="hint">洛谷支持公开个人赛。按已核验的数字 UID 匹配已开放的榜单，未匹配到成绩需另行核实。</p>
      <div v-if="replacePrompt" class="notice warn row between">
        读取后将替换当前的比赛信息和题单，保留应到名单。
        <div class="actions">
          <button type="button" class="text-button" @click="replacePrompt = false">取消</button>
          <button type="button" class="button small" @click="fetchInfo">确认替换</button>
        </div>
      </div>
      <p v-if="readError" role="alert" class="notice error">{{ readError }}</p>
      <p v-if="remote" class="notice" :class="remote.limited ? 'warn' : 'ok'">
        已读取 {{ remote.problems.length }} 道题{{ remote.rankCount != null ? '、' + remote.rankCount + ' 条榜单记录' : '' }}。
        {{ remote.notice || (remote.limited ? '平台公开范围有限，缺失成绩需单独核对。' : remote.finished ? '赛果可在建赛后同步并核对。' : '比赛尚未结束或未完成终测。') }}
        <template v-if="remote.limited">未出现在榜单中的队员仍需独立核实出勤。</template>
      </p>

      <label class="field">
        <span>比赛名称</span><input v-model.trim="title" :disabled="pending" required maxlength="160" placeholder="如 VJudge 阶段考核、校内个人赛">
      </label>
      <div class="field-row">
        <label class="field">
          <span>比赛类型</span>
          <select v-model="kind" :disabled="pending"><option v-for="(v,k) in kinds" :key="k" :value="k">{{ v }}</option></select>
        </label>
        <label class="field">
          <span>计分规则</span>
          <select v-model="ruleset" :disabled="pending"><option v-for="(v,k) in rulesets" :key="k" :value="k">{{ v }}</option></select>
        </label>
      </div>
      <div class="field-row">
        <label class="field"><span>开始时间（北京时间）</span><input type="datetime-local" required :disabled="pending" v-model="start"></label>
        <label class="field"><span>结束时间（北京时间）</span><input type="datetime-local" required :disabled="pending" v-model="end"></label>
      </div>

      <MemberPicker v-model="people" :members="members" title="应到队员" class="subsection" />

      <div class="subsection flow">
        <div class="row between">
          <h3>比赛题单 <span class="badge">{{ problems.length }}</span></h3>
          <div class="add-row">
            <input type="number" v-model.number="count" min="1" max="200" aria-label="添加题目数量" :disabled="pending || problems.length === 200">
            <button type="button" class="button small" @click="addProblems" :disabled="pending || !Number.isInteger(count) || count < 1 || count + problems.length > 200"><Plus />添加题目</button>
          </div>
        </div>
        <p class="hint">仅录入总榜时可不填题单。逐题成绩和补题需要场内题号。填写原题平台与编号可关联同一题，Codeforces 题号形如 123A。</p>
        <div v-for="(p,i) in problems" :key="i" class="problem">
          <div class="problem-title">
            <label class="field"><span>场内题号</span>
              <input required v-model.trim="p.label" maxlength="20" pattern="[A-Za-z0-9][A-Za-z0-9_.\-]{0,19}">
            </label>
            <label class="field"><span>标题</span><input v-model.trim="p.name" maxlength="160" placeholder="选填"></label>
            <button class="icon-button" type="button" :aria-label="'移除题目 ' + p.label" @click="problems.splice(i,1)"><Trash2 /></button>
          </div>
          <div class="problem-meta">
            <label class="field"><span>原题平台</span><select v-model="p.platform"><option v-for="opt in platforms" :value="opt.code" :key="opt.code">{{ opt.name }}</option></select></label>
            <label class="field"><span>原题编号</span><input v-model.trim="p.externalKey" maxlength="100" placeholder="空值作队内题"></label>
            <label class="field"><span>专题</span><input v-model.trim="p.topics" placeholder="用逗号分隔"></label>
            <label class="field"><span>训练分层</span><input v-model.trim="p.band" maxlength="32" placeholder="如 提高"></label>
          </div>
        </div>
      </div>

      <div class="notice">创建后将锁定本场的应到名单和题单。确认终榜前，队员只能查看安排与本人的出勤。</div>
      <div v-if="error" class="notice error" role="alert">{{ error }}</div>
      <div class="actions form-actions">
        <button type="button" class="button" :disabled="pending" @click="emit('close')">取消</button>
        <button class="button main" :disabled="pending">{{ busy ? '正在创建' : '创建训练赛' }}</button>
      </div>
    </form>
  </Dialog>
</template>

<style scoped>
.lookup, .add-row { display: flex; align-items: center; gap: 8px }
.lookup button { height: 40px; padding-inline: 11px }
.add-row input { width: 64px; padding: 5px 8px }
.problem { background: var(--soft); border-radius: 12px; padding: 13px; display: grid; gap: 10px }
.problem-title, .problem-meta { display: grid; grid-template-columns: 86px minmax(0, 1fr) 34px; gap: 10px; align-items: end }
.problem-title button { margin-bottom: 3px }
.problem-meta { grid-template-columns: 1fr 1fr 1.4fr .9fr }
@media(max-width:680px) {
  .problem-meta { grid-template-columns: repeat(2,minmax(0,1fr)) }
  .problem-title { grid-template-columns: 72px minmax(0,1fr) 29px }
}
</style>
