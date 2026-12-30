<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { FileUp, NotebookPen, Plus, Search } from '@lucide/vue'
import { ApiError, get, isCoach, post } from '../../api/client'
import type { Platform } from '../../api/types'
import Dialog from '../../components/Dialog.vue'
import Feedback from '../../components/Feedback.vue'
import ImportDialog from '../../components/ImportDialog.vue'
import SourceLink from '../../components/SourceLink.vue'
import { notify, useAction, useResource } from '../../shared/state'
import { timestamp } from '../../shared/format'
import { activeMembers, memberList, memberName } from '../../shared/members'
import type { Contest } from '../contests/types'
import { readyForReview, taskKinds, taskLabel, taskStyle, type Task, type TrainingLog } from './types'
import CreateTask from './CreateTask.vue'
import TaskDialog from './TaskDialog.vue'
import LogForm from './LogForm.vue'

const route = useRoute()
const router = useRouter()
const { data, loading, error, reload } = useResource(async signal => {
  const [tasks,logs,members,contests,platforms] = await Promise.all([
    get<Task[]>('/tasks', signal), get<TrainingLog[]>('/logs', signal), memberList(signal),
    get<Contest[]>('/contests', signal), get<Platform[]>('/platforms', signal),
  ])
  return {tasks,logs,members,contests,platforms}
})

const text = ref('')
const pending = ref(false)
const person = ref('')
const inLogs = computed(() => route.query.tab === 'logs')
const names = computed(() => new Map(data.value?.members.map(m => [m.id,memberName([m],m.id)])))
const identity = (id: string) => names.value.get(id) ?? '队员 #' + id
const source = (key: string) => data.value?.platforms.find(p => p.code === key)?.name ?? key
const contestById = computed(() => new Map(data.value?.contests.map(c => [c.id,c])))
const archivedIds = computed(() => new Set(data.value?.members.filter(m => m.archived).map(m => m.id)))
const contestOf = (t: Task) => t.contestId ? contestById.value.get(t.contestId) : undefined
function blocked(t: Task) {
  if (archivedIds.value.has(t.memberId)) return '账号已停用'
  if (!t.contestId) return ''
  const phase = contestOf(t)?.phase
  if (phase === 'cancelled') return '比赛已取消'
  return phase === 'final' ? '' : '等待比赛定榜'
}
const importPlatform = computed(() => data.value?.platforms.find(p => p.code === 'local' && p.importKinds.includes('tasks')))
const taskCSV = computed(() => {
  const tasks = data.value?.tasks ?? []
  const codes = new Map(data.value?.members.filter(m => !m.archived).map(m => [m.id,m.code]))
  return tasks.filter(t => !blocked(t) && t.decision === 'unknown' && codes.has(t.memberId))
    .map(t => [t.id,codes.get(t.memberId)!, '', ''])
})
function matches(item: Task | TrainingLog) {
  if (person.value && item.memberId !== person.value) return false
  return [item.name,item.externalKey,identity(item.memberId),source(item.platform)]
    .some(s => s.toLowerCase().includes(text.value.trim().toLowerCase()))
}
const visibleTasks = computed(() => (data.value?.tasks ?? []).filter(t =>
  matches(t) && (!pending.value || (!blocked(t) && (isCoach.value ? readyForReview(t) : t.decision === 'unknown'))),
))
const visibleLogs = computed(() => (data.value?.logs ?? []).filter(l => matches(l) && (!pending.value || !l.reviewed)))
const mode = ref<'new'|'import'|'task'|'log'|'edit'>()
const task = ref<Task>()
const log = ref<TrainingLog>()
const contestId = ref('')
const { busy, error: saveError, run } = useAction()

function openTask(t: Task) { task.value = t; mode.value = 'task' }
function openLog(l: TrainingLog) { log.value = l; saveError.value = ''; mode.value = 'log' }
function close() {
  mode.value = undefined
  task.value = undefined
  log.value = undefined
  contestId.value = ''
  if (route.query.task || route.query.log || route.query.upsolve || route.query.record) {
    void router.replace({path:'/training',query:inLogs.value ? {tab:'logs'} : {}})
  }
}
async function saved(showLogs = false) {
  close()
  if (showLogs && !inLogs.value) await router.replace({path:'/training',query:{tab:'logs'}})
  await reload()
}
function review() {
  const current = log.value
  if (!current) return
  void run(async () => {
    try {
      await post('/logs/' + current.id + '/review', {}, current.etag)
    } catch (e) {
      if (!(e instanceof ApiError) || e.status !== 412) throw e
      close()
      await reload()
      notify(error.value ? '未核验小结，刷新失败，请重试' : '小结已变更，列表已刷新，请重新核对')
      return
    }
    notify('训练小结已核验')
    await saved()
  })
}
watch([data, () => route.query], ([records,q]) => {
  if (!records) return
  if (typeof q.member === 'string' && isCoach.value) person.value = q.member
  if (q.pending === '1') pending.value = true
  if (typeof q.task === 'string') {
    const found = records.tasks.find(t => t.id === q.task)
    if (found) openTask(found)
    else notify('该任务当前不可用')
  }
  if (typeof q.log === 'string') {
    const found = records.logs.find(l => l.id === q.log)
    if (found) openLog(found)
    else notify('该小结当前不可用')
  }
  const event = records.contests.find(c => c.id === (q.upsolve ?? q.record) && c.phase === 'final')
  if (event && (isCoach.value ? q.upsolve : q.record)) {
    contestId.value = event.id
    mode.value = isCoach.value ? 'new' : 'edit'
  }
})
</script>

<template>
  <div class="page-head">
    <h1>日常训练</h1>
    <div class="actions" v-if="data && !loading && !error">
      <template v-if="isCoach">
        <button class="button" v-if="importPlatform" @click="mode = 'import'"><FileUp />导入凭证</button>
        <button class="button main" v-if="activeMembers(data.members).length" @click="mode = 'new'"><Plus />布置任务</button>
        <RouterLink class="button main" v-else to="/members">添加队员</RouterLink>
      </template>
      <button v-else class="button main" @click="mode = 'edit'"><NotebookPen />写训练小结</button>
    </div>
  </div>

  <Feedback v-if="loading || error" :loading="loading" :error="error" @retry="reload" />
  <section v-else-if="data" class="card">
    <div class="card-head">
      <div class="tabs">
        <RouterLink to="/training" :class="{active:!inLogs}">训练任务 {{ visibleTasks.length }}</RouterLink>
        <RouterLink to="/training?tab=logs" :class="{active:inLogs}">训练小结 {{ visibleLogs.length }}</RouterLink>
      </div>
      <div class="row filters">
        <label class="row hint"><input type="checkbox" v-model="pending">{{ isCoach ? '仅看待处理' : '仅看未核定' }}</label>
        <select v-if="isCoach" v-model="person" aria-label="按队员筛选">
          <option value="">全部队员</option>
          <option v-for="m in data.members.filter(m => m.role === 'member')" :key="m.id" :value="m.id">{{ identity(m.id) }}</option>
        </select>
        <label class="search"><Search /><input v-model="text" type="search" placeholder="搜索题目、平台或队员" aria-label="搜索训练"></label>
      </div>
    </div>

    <template v-if="!inLogs">
      <Feedback v-if="!visibleTasks.length" empty="当前没有符合条件的训练任务。" />
      <div v-else class="table-scroll">
        <table class="responsive">
          <thead><tr><th>题目</th><th v-if="isCoach">队员</th><th>任务类型</th><th>截止时间</th><th>状态</th><th class="right">操作</th></tr></thead>
          <tbody>
            <tr v-for="t in visibleTasks" :key="t.id">
              <td>
                <div class="wrap">
                  <div class="row"><strong>{{ t.name }}</strong><SourceLink :source="t" /></div>
                  <p class="mini">{{ contestOf(t)?.title ?? (source(t.platform) + ' · ' + t.externalKey) }} · 任务 #{{ t.id }}</p>
                </div>
              </td>
              <td data-title="队员" v-if="isCoach">{{ identity(t.memberId) }}</td>
              <td data-title="任务类型">
                <RouterLink v-if="t.contestId" :to="'/contests/' + t.contestId" class="text-button">{{ taskKinds[t.kind] }}</RouterLink>
                <span v-else>{{ taskKinds[t.kind] }}</span>
              </td>
              <td data-title="截止时间" class="nowrap">{{ timestamp(t.dueAt) }}</td>
              <td data-title="状态"><span class="tag" :class="blocked(t) ? '' : taskStyle(t)">{{ blocked(t) || taskLabel(t) }}</span></td>
              <td class="action-cell"><button class="text-button" @click="openTask(t)">{{ !blocked(t) && t.decision === 'unknown' ? (isCoach ? '核验任务' : '查看 / 提交') : '查看任务' }}</button></td>
            </tr>
          </tbody>
        </table>
      </div>
    </template>
    <template v-else>
      <Feedback v-if="!visibleLogs.length" empty="当前没有符合条件的训练小结。" />
      <div v-else class="table-scroll">
        <table class="responsive">
          <thead><tr><th>题目</th><th v-if="isCoach">队员</th><th>训练日期</th><th>完成情况</th><th>复核状态</th><th class="right">操作</th></tr></thead>
          <tbody>
            <tr v-for="l in visibleLogs" :key="l.id">
              <td>
                <div class="wrap">
                  <div class="row"><strong>{{ l.name }}</strong><SourceLink :source="l" /></div>
                  <p class="mini">{{ source(l.platform) }} · {{ l.externalKey }}</p>
                </div>
              </td>
              <td data-title="队员" v-if="isCoach">{{ identity(l.memberId) }}</td>
              <td data-title="训练日期">{{ l.practicedOn }}</td>
              <td data-title="完成情况">{{ l.outcome === 'solved' ? '已通过' : '尝试未过' }}</td>
              <td data-title="复核状态"><span class="tag" :class="l.reviewed ? 'ok' : 'warn'">{{ l.reviewed ? '已核验' : '待核验' }}</span></td>
              <td class="action-cell"><button class="text-button" @click="openLog(l)">{{ !l.reviewed && isCoach ? '复核小结' : '查看小结' }}</button></td>
            </tr>
          </tbody>
        </table>
      </div>
    </template>

    <CreateTask v-if="mode === 'new' && isCoach" :platforms="data.platforms" :members="activeMembers(data.members)"
      :tasks="data.tasks" :contests="data.contests" :contest-id="contestId" @close="close" @saved="saved()" />
    <TaskDialog v-if="mode === 'task' && task" :task="task" :member="identity(task.memberId)" :source="source(task.platform)"
      :contest="contestOf(task)?.title" :blocked="blocked(task)" @close="close" @saved="saved()" @record="mode = 'edit'" />
    <LogForm v-if="mode === 'edit' && !isCoach" :platforms="data.platforms" :origin="log || task" :contest-id="contestId" @saved="saved(true)" @close="close" />
    <Dialog v-if="mode === 'log' && log" :title="log.name" :caption="identity(log.memberId) + ' · ' + log.practicedOn" :busy="busy" @close="close">
      <div class="flow">
        <div class="row hint wrap">
          {{ source(log.platform) }} · {{ log.externalKey }} · {{ log.outcome === 'solved' ? '已通过' : '尝试未过' }}
          <SourceLink :source="log" />
        </div>
        <p class="preline">{{ log.note || '未附加文字小结。' }}</p>
        <p v-if="!log.reviewed && isCoach" class="notice">复核后会纳入该队员训练记录，队员将无法直接修改。</p>
        <p v-if="saveError" class="notice error" role="alert">{{ saveError }}</p>
        <div class="actions form-actions">
          <button class="button" :disabled="busy" @click="close">关闭</button>
          <button v-if="!log.reviewed && isCoach" class="button main" :disabled="busy" @click="review">确认核验</button>
          <button v-if="!log.reviewed && !isCoach" class="button main" @click="mode = 'edit'">补充小结</button>
        </div>
      </div>
    </Dialog>
    <ImportDialog v-if="mode === 'import' && importPlatform" :platform="importPlatform" :kinds="['tasks']" caption="队内任务凭证"
      scope-key="tasks" :templates="{tasks:taskCSV}" @close="close" @confirmed="saved()" />
  </section>
</template>

<style scoped>
.filters select { width: 175px; height: 38px; font-size: 13px }
.filters .search { width: 210px }
.action-cell button { margin-left: auto }
@media (max-width:560px) {
  .filters { width: 100% }
  .filters select { flex: 1 }
  .filters .search { width: 100% }
}
</style>
