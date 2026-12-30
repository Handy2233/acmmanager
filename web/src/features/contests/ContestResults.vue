<script setup lang="ts">
import { computed, ref } from 'vue'
import { ChevronRight, Download, Search } from '@lucide/vue'
import type { Member } from '../../api/types'
import { memberName } from '../../shared/members'
import { downloadCsv } from '../../shared/csv'
import { timestamp } from '../../shared/format'
import Dialog from '../../components/Dialog.vue'
import Feedback from '../../components/Feedback.vue'
import { displayPhase, outcomes, statuses, type ContestDetail, type Result } from './types'
import ResultFacts from './ResultFacts.vue'
import ProblemMatrix from './ProblemMatrix.vue'

const props = defineProps<{ detail: ContestDetail; members: Member[] }>()
const text = ref('')
const missing = ref(false)
const selected = ref<Result>()
const identity = (id: string) => memberName(props.members, id)

const roster = computed(() => {
  const results = new Map(props.detail.results.map(r => [r.memberId,r]))
  const attendance = new Map(props.detail.attendance.map(a => [a.memberId,a.status]))
  const all = new Set([...results.keys(), ...attendance.keys()])
  return [...all].map(id => ({
    id, name: identity(id), result: results.get(id), attendance: attendance.get(id),
  }))
})
const visible = computed(() => roster.value.filter(row =>
  (!missing.value || !row.result) &&
  [row.name, row.result?.entryKey].some(v => v?.toLowerCase().includes(text.value.trim().toLowerCase())),
))

// Export only the displayed rows and identify people by team code. External
// usernames and internal account data do not belong in a reconciliation sheet.
function exportRows() {
  const { contest, problems } = props.detail
  const codes = new Map(props.members.map(m => [m.id,m.code]))
  const header = ['比赛','平台','比赛编号','开赛时间（北京时间）','比赛状态','队内编号','出勤','成绩记录','队内排名','平台排名','通过','得分','罚时（分）',
    ...problems.flatMap(p => [p.label + ' 结果', p.label + ' 得分'])]
  const rows = visible.value.map(({id,result:r,attendance}) => {
    const cells = new Map(r?.cells.map(cell => [cell.label,cell]))
    return [contest.title,contest.platform,contest.externalKey,timestamp(contest.startsAt),displayPhase(contest),
      codes.get(id) ?? '队员 #' + id,attendance ? statuses[attendance] : '不计考勤',r ? '有成绩' : '缺成绩',
      r?.teamRank,r?.rank,r?.solved,r?.score,r?.penaltyMinutes,
      ...problems.flatMap(p => {
        const cell = cells.get(p.label)
        return [cell ? outcomes[cell.outcome] : '未知',cell?.score]
      })]
  })
  downloadCsv(`场次对账-${contest.id}.csv`, [header,...rows])
}
</script>

<template>
  <section class="card">
    <div class="card-head">
      <h2>成绩与出勤<span class="badge">{{ roster.length }}</span></h2>
      <div class="row">
        <button type="button" class="text-button" :disabled="!visible.length" @click="exportRows" title="仅导出当前筛选的队员，以队内编号标识"><Download />导出对账表</button>
        <label class="row hint"><input type="checkbox" v-model="missing">仅看缺成绩</label>
        <label class="search"><Search /><input type="search" v-model="text" placeholder="搜索队员或参赛标识" aria-label="搜索队员或参赛标识"></label>
      </div>
    </div>
    <div v-if="detail.results.some(r => r.cells?.length)" class="pad-bottom">
      <ProblemMatrix legend />
    </div>
    <Feedback v-if="!visible.length" empty="没有符合条件的记录。" />
    <div class="table-scroll" v-else>
      <table class="responsive">
        <thead>
          <tr><th>队内排名</th><th>队员</th><th>出勤</th><th>平台排名</th><th>通过</th><th>得分</th><th>逐题表现</th><th>详情</th></tr>
        </thead>
        <tbody>
          <tr v-for="r in visible" :key="r.id">
            <td class="position" data-title="队内排名"><strong>{{ r.result?.teamRank ?? '—' }}</strong></td>
            <td><div class="wrap"><strong>{{ r.name }}</strong><p v-if="r.result" class="mini">{{ r.result.entryKey }}</p></div></td>
            <td data-title="出勤"><span class="tag" :class="{ok:r.attendance==='present',warn:r.attendance==='unknown'}">{{ r.attendance ? statuses[r.attendance] : '不计考勤' }}</span></td>
            <td data-title="平台排名">{{ r.result?.rank ?? '—' }}</td>
            <td data-title="通过">{{ r.result?.solved ?? '—' }}</td>
            <td data-title="得分">{{ r.result?.score ?? '—' }}</td>
            <td data-title="逐题表现"><ProblemMatrix v-if="r.result" :cells="r.result.cells" :limit="10" /><span class="mini" v-else>缺少成绩</span></td>
            <td class="action-cell">
              <button v-if="r.result" class="text-button" :aria-label="'查看 ' + r.name + ' 的成绩'" @click="selected = r.result">查看<ChevronRight /></button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>
  <Dialog v-if="selected" :caption="detail.contest.title" :title="identity(selected.memberId)" wide @close="selected = undefined">
    <ResultFacts :detail="detail" :result="selected" />
  </Dialog>
</template>

<style scoped>
th:first-child, .position { width: 100px }
@media(max-width:820px) {
  .responsive tr { display: grid; grid-template-columns: minmax(0,1fr) 120px; gap: 1px 14px }
  .position { grid-row: 1; grid-column: 2 }
  .responsive td:nth-child(n+7) { grid-column: 1 / -1 }
}
</style>
