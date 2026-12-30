<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ArrowRight, Download, Search } from '@lucide/vue'
import { get, isCoach, user } from '../../api/client'
import { memberList, memberName } from '../../shared/members'
import { downloadCsv } from '../../shared/csv'
import { shiftDay, timestamp } from '../../shared/format'
import { useResource } from '../../shared/state'
import Feedback from '../../components/Feedback.vue'
import { daysBetween, lastDays, rangeQuery, rateText, type Assessment, type Growth, type Overview } from './types'
import TeamPerformance from './TeamPerformance.vue'
import PerformancePanel from './PerformancePanel.vue'
import RangeControls from './RangeControls.vue'
import GrowthDetails from './GrowthDetails.vue'
import AssessmentDetails from './AssessmentDetails.vue'
import TopicTable from './TopicTable.vue'
import Sources from './Sources.vue'
import PublishButton from '../reports/PublishButton.vue'
import AppealButton from '../reports/AppealButton.vue'

const router = useRouter()
const route = useRoute()
const period = ref(lastDays(28))
const query = ref('')
const member = computed(() => isCoach.value ? String(route.query.member ?? '') : user.value!.id)
type EvaluationTab = 'performance'|'growth'|'assessment'
const selectedTab = computed<EvaluationTab>(() => route.query.tab === 'performance' ? 'performance' : route.query.tab === 'assessment' ? 'assessment' : 'growth')
const people = useResource(memberList)
const personName = (id: string) => memberName(people.data.value ?? [], id)

function navigate(id: string, tab: EvaluationTab = 'growth', replace = false) {
  const next = {path:'/evaluation',query:{...period.value,member:isCoach.value && id ? id : undefined,tab}}
  if (replace) void router.replace(next)
  else void router.push(next)
}
watch(() => route.query, (q) => {
  if (typeof q.from !== 'string' || typeof q.until !== 'string') return
  const value = {from:q.from, until:q.until}
  if (![value.from,value.until].every(s => /^\d{4}-\d\d-\d\d$/.test(s) && !Number.isNaN(Date.parse(s)))) return
  const n = daysBetween(value)
  if (n>0 && n<=366 && rangeQuery(value) !== rangeQuery(period.value)) period.value = value
},{immediate:true})
const team = useResource(async signal => {
  if (member.value || !isCoach.value) return null
  return get<Overview>('/overview?' + rangeQuery(period.value),signal)
},[member,period])
const individual = useResource(async signal => {
  if (!member.value || !/^[1-9]\d*$/.test(member.value)) return null
  const base = '/members/' + member.value
  const q = '?' + rangeQuery(period.value)
  const [growth,assessment] = await Promise.all([
    get<Growth>(base+'/growth'+q,signal), get<Assessment>(base+'/assessment'+q,signal),
  ])
  return {growth,assessment}
},[member,period])

const rows = computed(() => (team.data.value?.members ?? []).filter(r =>
  personName(r.memberId).toLowerCase().includes(query.value.trim().toLowerCase()),
))

function exportRows() {
  const report = team.data.value
  if (!report || !isCoach.value || !rows.value.length) return
  const codes = new Map(people.data.value?.map(m => [m.id,m.code]))
  const {from,until,asOf,ruleVersion} = report.meta
  const through = shiftDay(until,-1)
  const header = ['起始日','结束日（含）','统计时间（北京时间）','规则版本','队内编号','日常训练记录','已记录首解','已记录活跃天数','训练赛',
    '出席','应到（扣除请假）','已请假','出勤待核','出勤率','按期完成','到期任务（扣除豁免）','已豁免','任务待核','任务按期完成率']
  const values = rows.value.map(r => {
    const {attendance:a,tasks:t} = r
    return [from,through,timestamp(asOf),ruleVersion,codes.get(r.memberId) ?? '队员 #' + r.memberId,
      r.hasPracticeData ? '有核实依据' : '暂无记录',r.hasPracticeData ? r.firstSolves : null,
      r.hasPracticeData ? r.activeDays : null,r.contests,
      a.met,a.eligible,a.excused,a.unknown,rateText(a),t.met,t.eligible,t.excused,t.unknown,rateText(t)]
  })
  downloadCsv(`训练对账-${from}-${through}.csv`, [header,...values])
}
</script>

<template>
  <div class="page-head">
    <h1>{{ member ? '个人评估' : '队伍评估' }}</h1>
    <RangeControls :model-value="period" @update:model-value="period = $event; navigate(member,selectedTab,true)" />
  </div>
  <div class="stack">
    <div class="controls row between">
      <div class="tabs">
        <button :aria-pressed="selectedTab === 'growth'" @click="navigate(member,'growth',true)">{{ member ? '个人成长' : '专题分析' }}</button>
        <button :aria-pressed="selectedTab === 'performance'" @click="navigate(member,'performance',true)">竞赛表现</button>
        <button :aria-pressed="selectedTab === 'assessment'" @click="navigate(member,'assessment',true)">训练考核</button>
      </div>
      <select v-if="isCoach" class="person-select" aria-label="评估对象" :value="member" @change="navigate(($event.target as HTMLSelectElement).value,selectedTab)">
        <option value="">全队统计</option>
        <option v-for="m in people.data.value?.filter(x => x.role==='member' && !x.archived)" :key="m.id" :value="m.id">{{ personName(m.id) }}</option>
      </select>
    </div>
    <Feedback v-if="people.loading.value || people.error.value" :loading="people.loading.value" :error="people.error.value" @retry="people.reload" />
    <template v-else-if="!member && isCoach">
      <Feedback v-if="team.loading.value || team.error.value" :loading="team.loading.value" :error="team.error.value" @retry="team.reload" />
      <TeamPerformance v-else-if="team.data.value && selectedTab === 'performance'" :report="team.data.value" :members="people.data.value ?? []" @choose="navigate($event,'performance')" />
      <template v-else-if="team.data.value">
        <TopicTable v-if="selectedTab === 'growth'" :topics="team.data.value.topics" />
        <section class="card">
          <div class="card-head">
            <h2>队员明细<span class="badge">{{ rows.length }}</span></h2>
            <div class="row">
              <button class="text-button" type="button" :disabled="!rows.length" @click="exportRows" title="仅导出当前筛选的队员，以队内编号标识"><Download />导出对账表</button>
              <label class="search"><Search /><input v-model="query" aria-label="搜索队员" type="search" placeholder="搜索姓名或队内编号"></label>
            </div>
          </div>
          <Feedback v-if="!rows.length" empty="当前没有符合条件的队员。" />
          <div v-else class="table-scroll">
            <table class="responsive">
              <thead>
                <tr><th>队员</th><th>已记录首解</th><th>已记录活跃天数</th><th>训练赛</th><th>出勤率</th><th>任务按期完成率</th><th>详情</th></tr>
              </thead>
              <tbody>
                <tr v-for="r in rows" :key="r.memberId">
                  <td><strong>{{ personName(r.memberId) }}</strong></td>
                  <td data-title="已记录首解">{{ r.hasPracticeData ? r.firstSolves : '暂无记录' }}</td>
                  <td data-title="已记录活跃天数">{{ r.hasPracticeData ? r.activeDays : '暂无记录' }}</td>
                  <td data-title="训练赛">{{ r.contests }}</td>
                  <td data-title="出勤率">{{ rateText(r.attendance) }}</td>
                  <td data-title="任务按期完成率">{{ rateText(r.tasks) }}</td>
                  <td class="action-cell"><button class="text-button" @click="navigate(r.memberId,selectedTab)">个人评估<ArrowRight /></button></td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>
        <Sources v-if="team.data.value.meta && selectedTab === 'growth'" :meta="team.data.value.meta" />
      </template>
    </template>
    <template v-else>
      <Feedback v-if="individual.loading.value || individual.error.value" :loading="individual.loading.value" :error="individual.error.value" @retry="individual.reload" />
      <template v-else-if="individual.data.value">
        <div class="row between">
          <span class="hint">{{ personName(member) }}</span>
          <PublishButton v-if="isCoach"
            :target="{ purpose:selectedTab === 'assessment' ? 'assessment' : 'growth',memberId:member,...period }" :name="personName(member)"
            :disabled="selectedTab==='assessment' && !!individual.data.value.assessment.pending.length" />
          <AppealButton v-else-if="selectedTab==='assessment'" :period="period" label="申请更正考核记录" />
        </div>
        <p v-if="isCoach && selectedTab==='assessment' && individual.data.value.assessment.pending.length" class="notice warn">请先处理待核记录，再发布考核报告。</p>
        <template v-if="selectedTab === 'performance'">
          <PerformancePanel v-if="individual.data.value.growth.performance" :report="individual.data.value.growth.performance" />
          <Feedback v-else empty="当前没有可用的竞赛统计。" />
        </template>
        <GrowthDetails v-else-if="selectedTab === 'growth'" :growth="individual.data.value.growth" />
        <AssessmentDetails v-else :assessment="individual.data.value.assessment" />
      </template>
      <Feedback v-else empty="无法识别该队员，请重新选择评估对象。" />
    </template>
  </div>
</template>

<style scoped>
.controls .tabs { padding: 4px; border-radius: 10px; background: var(--card); border: 1px solid var(--line) }
.person-select { width: min(100%,230px); font-size: 13px }
@media(max-width:520px) {
  .person-select, .controls .tabs { width: 100% }
  .controls .tabs button { flex: 1; padding-inline: 4px }
}
</style>
