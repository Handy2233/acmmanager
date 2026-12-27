<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { get, post } from '../../api/client'
import type { Member, Platform } from '../../api/types'
import { notify, useAction, useResource } from '../../shared/state'
import { asTimestamp, shanghaiInput, splitTags } from '../../shared/format'
import MemberPicker from '../../components/MemberPicker.vue'
import Feedback from '../../components/Feedback.vue'
import Dialog from '../../components/Dialog.vue'
import type { Contest, ContestDetail } from '../contests/types'
import { taskKinds, type Task } from './types'

const props = defineProps<{
  platforms: Platform[]
  members: Member[]
  tasks: Task[]
  contests: Contest[]
  contestId?: string
}>()
const emit = defineEmits<{ close: []; saved: [] }>()
const { busy, error, run } = useAction()
const kind = ref<keyof typeof taskKinds>(props.contestId ? 'upsolve' : 'practice')
const available = computed(() => props.contests.filter(c => c.phase === 'final' && Date.parse(c.endsAt) <= Date.now()))
const contestId = ref(props.contestId || available.value[0]?.id || '')
const problemId = ref('')
const name = ref('')
const key = ref('')
const topics = ref('')
const band = ref('')
const selected = ref<string[]>([])
const platform = ref(props.platforms.find(p => p.code === 'luogu')?.code ?? props.platforms[0]?.code ?? '')
const opensAt = ref('')
const dueAt = ref('')
const week = 7 * 86400_000

const { data: detail, error: readError, loading, reload } = useResource(async signal => {
  if (kind.value !== 'upsolve' || !contestId.value) return null
  return get<ContestDetail>('/contests/' + contestId.value,signal)
}, [contestId,kind])
const problem = computed(() => detail.value?.problems.find(p => p.id === problemId.value))
const roster = computed(() => {
  if (kind.value === 'practice') return props.members
  const label = problem.value?.label
  if (!detail.value || !label) return []
  const ids = new Set(detail.value.attendance.map(a => a.memberId))
  for (const r of detail.value.results) {
    if (r.cells.some(c => c.label === label && c.outcome === 'solved')) ids.delete(r.memberId)
  }
  for (const t of props.tasks) {
    if (t.contestId === contestId.value && t.problemId === problemId.value) ids.delete(t.memberId)
  }
  return props.members.filter(m => ids.has(m.id))
})

watch([kind,contestId], () => {
  const contest = available.value.find(c => c.id === contestId.value)
  const start = kind.value === 'upsolve' && contest ? Math.ceil(Date.parse(contest.endsAt) / 60_000) * 60_000 : Date.now()
  opensAt.value = shanghaiInput(start)
  dueAt.value = shanghaiInput(start + week)
  problemId.value = ''
  error.value = ''
}, {immediate:true})
watch(roster, () => {selected.value = []})

function save() {
  void run(async () => {
    if (!selected.value.length) throw new Error('请至少选择一名队员。')
    if (dueAt.value <= opensAt.value) throw new Error('截止时间应晚于开始时间。')
    const base = {memberIds:selected.value,kind:kind.value,opensAt:asTimestamp(opensAt.value),dueAt:asTimestamp(dueAt.value)}
    if (kind.value === 'upsolve') {
      await post('/tasks',{...base,contestId:contestId.value,problemId:problemId.value})
    } else {
      if (!name.value || !key.value) throw new Error('请输入题目名称与平台题号。')
      await post('/tasks',{...base,name:name.value,platform:platform.value,externalKey:key.value,topics:splitTags(topics.value),band:band.value})
    }
    notify(`已向 ${selected.value.length} 名队员布置任务`)
    emit('saved')
  })
}
</script>

<template>
  <Dialog title="布置任务" wide :busy="busy" @close="emit('close')">
    <form class="flow" @submit.prevent="save">
      <div class="tabs">
        <button type="button" v-for="(v,k) in taskKinds" :key="k" :aria-pressed="kind === k" @click="kind = k">{{ v }}</button>
      </div>
      <template v-if="kind === 'practice'">
        <div class="field-row">
          <label class="field"><span>题目平台</span>
            <select v-model="platform" required><option v-for="p in platforms" :key="p.code" :value="p.code">{{ p.name }}</option></select>
          </label>
          <label class="field"><span>平台题号</span>
            <input v-model.trim="key" maxlength="100" required :placeholder="platform === 'codeforces' ? '如 123A' : platform === 'luogu' ? '如 P1001' : '输入题库编号'">
          </label>
        </div>
        <label class="field"><span>题目名称</span><input v-model.trim="name" maxlength="160" required></label>
        <div class="field-row">
          <label class="field"><span>专题</span><input v-model="topics" placeholder="用逗号分隔，可选填"></label>
          <label class="field"><span>训练分层</span><input v-model.trim="band" maxlength="32" placeholder="如 基础、提高，可选填"></label>
        </div>
      </template>
      <template v-else>
        <label v-if="available.length" class="field"><span>已定榜的训练赛</span>
          <select v-model="contestId" required><option v-for="c in available" :key="c.id" :value="c.id">{{ c.title }}</option></select>
        </label>
        <p v-else class="notice">暂无可选比赛。请先录入赛果并确认终榜。</p>
        <Feedback v-if="loading || readError" :loading="loading" :error="readError" @retry="reload" />
        <template v-else-if="detail">
          <label v-if="detail.problems.length" class="field"><span>指定补题</span>
            <select required v-model="problemId">
              <option value="">请选择场内题目</option>
              <option v-for="p in detail.problems" :key="p.id" :value="p.id">{{ p.label }} · {{ p.name }}</option>
            </select>
          </label>
          <p v-else class="notice">本场没有题单，请改为布置日常练习。</p>
        </template>
        <p class="hint">默认从比赛结束起开放 7 天。已排除已知赛内通过和已布置此题的队员，缺少逐题成绩时请先核对名单。</p>
      </template>
      <div class="field-row">
        <label class="field"><span>开始时间（北京时间）</span><input type="datetime-local" v-model="opensAt" required></label>
        <label class="field"><span>截止时间（北京时间）</span><input type="datetime-local" v-model="dueAt" required></label>
      </div>
      <p v-if="dueAt && asTimestamp(dueAt) < new Date().toISOString()" class="notice warn">此任务截止时间已过，将按历史任务录入并等待复核。</p>
      <MemberPicker v-model="selected" :members="roster" />
      <p v-if="error" role="alert" class="notice error">{{ error }}</p>
      <div class="actions form-actions">
        <button class="button" type="button" :disabled="busy" @click="emit('close')">取消</button>
        <button class="button main" :disabled="busy || !selected.length">{{ busy ? '正在布置' : '确认布置' }}</button>
      </div>
    </form>
  </Dialog>
</template>
