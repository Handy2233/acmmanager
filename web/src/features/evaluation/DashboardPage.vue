<script setup lang="ts">
import { computed, ref } from 'vue'
import { ArrowDown, ArrowRight, ArrowUp, BookOpenCheck, CalendarCheck, ChevronRight, ClipboardList, FileCheck2, Link2, Plus, SquareCode, Target, Trophy, Users } from '@lucide/vue'
import { get, isCoach, user } from '../../api/client'
import type { Account, Platform } from '../../api/types'
import Feedback from '../../components/Feedback.vue'
import Dialog from '../../components/Dialog.vue'
import { useResource } from '../../shared/state'
import { timestamp } from '../../shared/format'
import ContestTable from '../contests/ContestTable.vue'
import { myContest, needsReview, type Contest } from '../contests/types'
import { readyForReview, type Task, type TrainingLog } from '../training/types'
import { comparablePeriods, lastDays, previousPeriod, rangeQuery, rangeText, rateText, type Growth, type Overview } from './types'
import { scoreText } from './performance'
import RangeControls from './RangeControls.vue'
import TrendChart from './TrendChart.vue'

const period = ref(lastDays(28))
const previous = computed(() => previousPeriod(period.value))

function readStats(query: string, signal: AbortSignal) {
  return get<Growth | Overview>(isCoach.value ? '/overview?' + query : `/members/${user.value!.id}/growth?${query}`,signal)
}
const current = useResource(signal => readStats(rangeQuery(period.value),signal), [period])
const prior = useResource(signal => readStats(rangeQuery(previous.value),signal), [period])
const board = useResource(signal => get<Contest[]>('/contests',signal))
const catalog = useResource(signal => get<Platform[]>('/platforms',signal))
const todo = useResource(async signal => {
  const [tasks,logs,accounts] = await Promise.all([
    get<Task[]>('/tasks',signal),get<TrainingLog[]>('/logs',signal),get<Account[]>('/accounts',signal),
  ])
  return {tasks,logs,accounts}
})

const selectedMetric = ref<number>()
const stats = current.data
const old = prior.data
const filters = computed(() => rangeQuery(period.value))
const canCompare = computed(() => !!stats.value && !!old.value && comparablePeriods(stats.value,old.value))
const observed = computed(() => !!stats.value && stats.value.firstSolves != null &&
  (!('memberCount' in stats.value) || stats.value.members.some(m => m.hasPracticeData)))
const metrics = computed(() => {
  const s = stats.value
  if (!s) return []
  const team = 'memberCount' in s
  const last = old.value
  const diff = (a?: number | null,b?: number | null) => canCompare.value && a != null && b != null && (a || b) ? a-b : undefined
  return [
    {
      title: team ? '全队首解人次' : '首解题数',
      val: observed.value ? s.firstSolves : null, unit: team ? '人次' : '题', icon: SquareCode,
      delta: diff(s.firstSolves,last?.firstSolves),
      sub:'以覆盖期内首次确认通过的日期统计。每名队员每题计一次，重复提交不会重复计分。',
      to:'/evaluation?' + filters.value,
    },
    team ? {
      title:'活跃队员', val:observed.value ? s.activeMembers : null, unit:'人', icon:Users,
      delta: diff(s.activeMembers,last && 'activeMembers' in last ? last.activeMembers : null),
      sub:'在所选日期内，有已核验训练记录的不同队员人数。当前队员共 ' + s.memberCount + ' 人。',
      to:'/evaluation?' + filters.value,
    } : {
      title:'活跃天数',val:s.activeDays,unit:'天',icon:CalendarCheck,
      delta:diff(s.activeDays,last && 'activeDays' in last ? last.activeDays : null),
      sub:'按北京时间统计有已终判个人提交或已核验小结的日期。有效尝试也计入训练天数。',
      to:'/training?tab=logs',
    },
    {
      title:team?'训练赛场次':'参加训练赛',val:s.contests,unit:'场',icon:Trophy,delta:diff(s.contests,last?.contests),
      sub:'按场次统计个人训练赛。点击比赛可以查看已确认的成绩和逐题结果。',
      to:'/contests',
    },
    team ? {
      title:'待核记录',val:s.unknown,unit:'条',icon:FileCheck2,
      sub:'已结束场次和到期任务中尚未确认的记录。待核不会直接计为缺勤或未完成。',
      to:'/evaluation?' + filters.value,
    } : {
      title:'补题按期完成率',val:rateText(s.upsolve),unit:'',icon:Target,
      note:s.upsolve.unknown ? s.upsolve.unknown + ' 项' : s.upsolve.eligible ? s.upsolve.met + ' / ' + s.upsolve.eligible + ' 题' : '',
      sub:'按期完成的指定补题数除以已到期的指定补题数。未到期或豁免的任务不在分母中。',
      to:'/evaluation?' + filters.value,
    },
  ]
})
const metric = computed(() => selectedMetric.value === undefined ? null : metrics.value[selectedMetric.value])
const actions = computed(() => {
  const data = todo.data.value
  if (!data) return []
  const events = board.data.value ?? []
  const confirmed = new Set(events.filter(c => c.phase === 'final').map(c => c.id))
  const active = stats.value && 'members' in stats.value ? new Set(stats.value.members.map(m => m.memberId)) : null
  const tasks = data.tasks.filter(t => (!active || active.has(t.memberId)) && (!t.contestId || confirmed.has(t.contestId)))
  const now = Date.now()
  const upcoming = events.filter(c => c.phase === 'scheduled' && Date.parse(c.startsAt) > now &&
    (isCoach.value ? c.expected > 0 : !!c.myAttendance && c.myAttendance !== 'excused'))
  const queue: Array<{title:string; sub:string; note:string; icon:typeof Link2; to:string; date?:number; hot?:boolean}> = []
  if (isCoach.value) {
    const unchecked = events.filter(c => c.pending > 0 && c.phase !== 'cancelled' && Date.parse(c.endsAt) <= now)
    const pending = tasks.filter(readyForReview)
    const logs = data.logs.filter(l => !l.reviewed)
    const requests = data.accounts.filter(a => !a.verified)
    if (unchecked.length) queue.push({
      title:'核对出勤',icon:ClipboardList,note:unchecked.length + ' 场',hot:true,
      sub:unchecked[0].title,to:'/contests/' + unchecked[0].id,
    })
    if (pending.length) queue.push({
      title:'复核训练任务',icon:FileCheck2,note:pending.length + ' 项',hot:true,
      sub:'核对队员说明与完成时间',to:'/training?pending=1',
    })
    if (requests.length) queue.push({
      title:'核验平台账号',icon:Link2,note:requests.length + ' 个',
      sub:'确认账号与队员的归属关系',to:'/accounts',
    })
    if (logs.length) queue.push({
      title:'复核训练小结',icon:BookOpenCheck,note:logs.length + ' 份',
      sub:'记录已核实的训练情况',to:'/training?tab=logs&pending=1',
    })
    const unfinished = events.filter(needsReview)
    if (unfinished.length) queue.push({
      title:'核对比赛成绩',icon:Trophy,note:unfinished.length + ' 场',
      sub:unfinished[0].title,to:'/contests/' + unfinished[0].id,
    })
  } else {
    for (const t of tasks.filter(t => t.decision === 'unknown' && !t.claimedAt)) {
      const date = Date.parse(t.dueAt)
      const source = catalog.data.value?.find(p => p.code === t.platform)?.name ?? t.platform
      const contest = events.find(c => c.id === t.contestId)
      queue.push({title:(t.kind === 'upsolve' ? '补题' : '练习') + ' · ' + t.name,sub:contest?.title ?? source + ' · ' + t.externalKey,
        icon:t.kind === 'upsolve' ? SquareCode : BookOpenCheck, date, hot:date < now + 86400_000,
        note:date < now ? '到期待核' : timestamp(t.dueAt,false),to:'/training?task=' + t.id})
    }
  }
  for (const c of upcoming.sort((a,b) => Date.parse(a.startsAt)-Date.parse(b.startsAt)).slice(0,3)) {
    queue.push({title:c.title,sub:'即将开赛',note:timestamp(c.startsAt,false),date:Date.parse(c.startsAt),icon:Trophy,to:'/contests/' + c.id})
  }
  if (!isCoach.value) queue.sort((a,b) => (a.date ?? 0) - (b.date ?? 0))
  return queue.slice(0,3)
})
const recent = computed(() => (board.data.value ?? []).filter(c => {
  if (isCoach.value ? c.discovered && !c.expected && !c.resultCount && !c.collection?.matched : !myContest(c)) return false
  const date = timestamp(c.endsAt).slice(0,10)
  return c.phase !== 'cancelled' && date >= period.value.from && date < period.value.until && Date.parse(c.endsAt) <= Date.now()
}).sort((a,b) => Date.parse(b.endsAt) - Date.parse(a.endsAt)).slice(0,3))
const competitive = computed(() => {
  const s = stats.value
  if (!s) return
  if ('members' in s) {
    const participants = s.members.filter(m => m.performance?.combined.rounds)
    if (!participants.length) return
    return [
      participants.length + ' 人有有效成绩',
      '牛客 ' + participants.filter(m => m.performance.nowcoder.rounds).length + ' 人',
      'Codeforces ' + participants.filter(m => m.performance.codeforces.rounds).length + ' 人',
    ]
  }
  const score = s.performance?.combined
  if (!score?.rounds) return
  return [score.rounds + ' 场有效', '累计积分 ' + scoreText(score.points), '加权均分 ' + scoreText(score.average)]
})
const noMembers = computed(() => stats.value && 'memberCount' in stats.value && stats.value.memberCount === 0)
</script>

<template>
  <div class="page-head"><h1>{{ isCoach ? '队伍概览' : '训练概览' }}</h1><RangeControls v-model="period" /></div>
  <div class="stack">
    <section v-if="noMembers" class="card pad setup">
      <div class="row between">
        <div><h2>建立校队名册</h2><p class="hint">创建第一个队员账号后，即可安排训练赛和练习任务。</p></div>
        <RouterLink to="/members" class="button main"><Plus />添加队员</RouterLink>
      </div>
      <div class="steps">
        <div><strong>01　登记队员</strong><p class="hint">分配队内编号和初始密码。首次登录时请队员更改密码。</p></div>
        <div><strong>02　核验平台账号</strong><p class="hint">按队内编号核对队员与平台身份，避免成绩错绑。</p></div>
        <div><RouterLink to="/contests" class="green"><strong>03　浏览训练赛程 →</strong></RouterLink><p class="hint">启用后自动同步牛客、洛谷和 Codeforces 赛程。按需设置应到名单，赛后核对成绩。</p></div>
      </div>
    </section>
    <Feedback v-if="current.loading.value || current.error.value" :loading="current.loading.value" :error="current.error.value" @retry="current.reload" />
    <section class="metrics card" v-else-if="stats">
      <button class="metric" v-for="(m,i) in metrics" :key="i" @click="selectedMetric = i">
        <span class="metric-label"><component :is="m.icon" />{{ m.title }}</span>
        <span class="numbers">
          <strong :class="{word:m.val==null || (typeof m.val==='string' && !m.val.endsWith('%'))}">{{ m.val?.toLocaleString('en-US') ?? '暂无记录' }}</strong>
          <small v-if="m.unit && m.val != null">{{ m.unit }}</small>
          <span v-if="m.delta !== undefined" class="delta" :class="{down:m.delta<0}" title="与前一个等长周期比较">
            <ArrowUp v-if="m.delta>0"/><ArrowDown v-if="m.delta<0"/>{{m.delta===0?'持平':Math.abs(m.delta)}}
          </span>
          <span v-else-if="m.note" class="mini">{{ m.note }}</span>
        </span>
      </button>
    </section>

    <RouterLink v-if="competitive" class="card competition-link" :to="'/evaluation?tab=performance&'+filters">
      <strong><Trophy />竞赛表现</strong>
      <div class="row"><span v-for="part in competitive" :key="part">{{ part }}</span></div>
      <span class="text-button">{{ isCoach ? '查看全队' : '逐场查看' }} <ArrowRight /></span>
    </RouterLink>

    <div class="focus" :class="{single:!stats}">
      <TrendChart v-if="stats" :current="stats.daily" :previous="canCompare ? old?.daily : undefined" :team="isCoach" :unavailable="!observed" />
      <section class="card actions-card">
        <div class="row between">
          <h2>{{ isCoach ? '待处理事项' : '近期任务' }}</h2>
          <RouterLink class="text-button" to="/training">日常训练 <ArrowRight /></RouterLink>
        </div>
        <Feedback v-if="todo.loading.value || todo.error.value" :loading="todo.loading.value" :error="todo.error.value" @retry="todo.reload" />
        <Feedback v-else-if="!actions.length" :empty="isCoach ? '当前没有待处理事项。' : '近期没有待办任务。'">
          <RouterLink :to="isCoach ? '/contests' : '/training?tab=logs'" class="text-button">{{ isCoach ? '查看训练赛' : '查看训练小结' }} <ArrowRight /></RouterLink>
        </Feedback>
        <RouterLink v-for="(a,i) in actions" :key="i" :to="a.to" class="task-link">
          <span class="task-icon" :class="'bg'+i"><component :is="a.icon" /></span>
          <span class="task-info"><strong>{{ a.title }}</strong><small>{{ a.sub }}</small></span>
          <span class="mini due" :class="{amber:a.hot}">{{ a.note }}</span>
          <ChevronRight />
        </RouterLink>
      </section>
    </div>

    <section class="card">
      <Feedback v-if="board.loading.value || board.error.value" :loading="board.loading.value" :error="board.error.value" @retry="board.reload" />
      <ContestTable v-else-if="recent.length" compact :items="recent" :platforms="catalog.data.value || []" />
      <div class="card-head" v-else>
        <h2>近期训练赛</h2><p class="hint">所选周期内暂无已结束的训练赛。</p>
        <RouterLink to="/contests" class="text-button">查看全部 <ArrowRight /></RouterLink>
      </div>
    </section>
  </div>
  <Dialog v-if="metric" :caption="'统计口径 · ' + rangeText(period)" :title="metric.title" @close="selectedMetric = undefined">
    <div class="flow">
      <div class="title-metric green">{{ metric.val?.toLocaleString('en-US') ?? '暂无记录' }}{{ metric.val == null ? '' : metric.unit }}</div>
      <p>{{ metric.sub }}</p>
      <p v-if="metric.delta != null" class="hint">上期 {{ rangeText(previous) }}，{{ Number(metric.val) - metric.delta }} {{ metric.unit }}。</p>
      <p v-else-if="!canCompare" class="hint">记录覆盖范围不足或缺少上期数据，暂停显示变化值。</p>
      <RouterLink :to="metric.to" class="text-button">查看明细 <ArrowRight /></RouterLink>
      <RouterLink v-if="selectedMetric === 0" to="/accounts" class="text-button">按平台账号核对提交 <ArrowRight /></RouterLink>
    </div>
  </Dialog>
</template>

<style scoped>
.competition-link { display: grid; grid-template-columns: auto 1fr auto; align-items: center; padding: 15px var(--gutter); gap: 8px 28px }
.competition-link strong { display: flex; align-items: center; gap: 9px }
.competition-link strong svg { color: var(--green) }
.competition-link .row { color: var(--secondary); font-size: 13px; gap: 7px 24px }
.competition-link:hover { border-color: var(--prev) }
@media(max-width:740px) {
  .competition-link { grid-template-columns: 1fr auto }
  .competition-link .row { grid-row: 2; grid-column: 1 / -1; font-size: 12px; gap: 4px 12px }
}
.metrics { display: grid; grid-template-columns: repeat(4,minmax(0,1fr)); overflow: hidden }
.metric { padding: 21px clamp(20px,2.5vw,40px) 23px; position: relative; text-align: left; transition: background .15s }
.metric + .metric::before { content: ''; position: absolute; background: var(--line); width: 1px; left: 0; top: 24px; bottom: 24px }
.metric:hover, .task-link:hover { background: var(--hover) }
.metric:focus-visible { outline-offset: -4px }
.metric-label { display: flex; align-items: center; gap: 9px; color: var(--secondary); font-weight: 500 }
.metric-label .lucide { color: var(--green); width: 17px; height: 17px; stroke-width: 1.95 }
.numbers { display: flex; align-items: baseline; margin-top: 12px; min-height: 34px; line-height: 1; white-space: nowrap; gap: 6px }
.numbers strong { font-size: 34px; font-weight: 650; letter-spacing: -1.3px }
.numbers strong.word { font-size: 23px; line-height: 1.4; letter-spacing: -.5px }
.numbers small { font-size: 14px; color: var(--secondary) }
.numbers .mini { margin-left: 7px }
.delta { display: flex; align-items: center; margin-left: 7px; background: var(--mint); border-radius: 6px; color: var(--green); font: 600 12px/21px Arial,sans-serif; padding: 0 6px; gap: 2px; align-self: center; position: relative; top: 3px }
.delta svg { width: 13px; height: 13px; stroke-width: 2.4 }
.down { background: var(--peach); color: var(--orange) }
.focus { display: grid; grid-template-columns: minmax(0,1.87fr) minmax(370px,1fr); gap: 20px }
.setup { border-color: color-mix(in srgb, var(--green) 27%,var(--line)) }
.steps { display:grid; gap: 16px 32px; grid-template-columns: repeat(3,minmax(0,1fr)); border-top:1px solid var(--faint); margin-top:17px; padding-top:18px }
.steps strong { color: var(--green) }
.steps .hint { margin-top: 4px }
.focus.single { grid-template-columns: minmax(0,1fr) }
.actions-card { display: flex; flex-direction: column; padding: 22px var(--gutter) 3px }
.actions-card :deep(.feedback) { margin: auto }
.task-link { width: 100%; flex: 1; display: flex; align-items: center; gap: 12px; text-align: left; min-height: 78px }
.task-link + .task-link { border-top: 1px solid var(--faint) }
.task-icon { display: grid; place-items: center; width: 38px; height: 38px; border-radius: 11px; flex: none }
.task-icon svg { width: 20px; height: 20px }
.bg0 { color: var(--green); background: var(--mint) }
.bg1 { color: var(--plum); background: var(--lilac) }
.bg2 { color: var(--blue); background: var(--sky) }
.task-info { display: grid; gap: 4px; min-width: 0 }
.task-info strong, .task-info small { overflow: hidden; text-overflow: ellipsis; white-space: nowrap }
.task-info small { font-size: 12px; color: var(--muted) }
.due { margin-left: auto; white-space: nowrap }
.task-link > svg { width: 15px; color: var(--muted); margin-left: -5px }
@media(max-width:1000px) {
  .numbers strong { font-size: 29px }
  .metric { padding-inline: 17px }
  .focus { grid-template-columns: minmax(0,1fr) minmax(340px,.82fr) }
}
@media(max-width:820px) {
  .steps { grid-template-columns: minmax(0,1fr); gap:10px }
  .metrics { grid-template-columns: 1fr 1fr }
  .metric { padding: 15px 17px }
  .metric+.metric:before { top: 16px; bottom: 16px }
  .metric:nth-child(odd):before { display: none }
  .metric:nth-child(n+3) { border-top: 1px solid var(--faint) }
  .numbers { margin-top: 9px; min-height: 26px; flex-wrap: wrap }
  .numbers strong { font-size: 26px }
  .numbers strong.word { font-size: 18px }
  .metric-label { font-size: 13px }
  .focus { grid-template-columns: minmax(0,1fr); gap: 14px }
  .actions-card { padding-top: 16px }
  .task-link { min-height: 68px; font-size: 13px }
  .task-icon { width: 34px; height: 34px }
}
@media(max-width:430px) {
  .metric { padding-inline: 13px }
  .metric-label, .numbers small { font-size: 12px }
  .metric-label { gap: 6px }
  .numbers .mini, .delta { margin-left: 0; font-size: 11px }
  .task-link { gap: 9px }
  .task-info small, .due { font-size: 11px }
}
</style>
