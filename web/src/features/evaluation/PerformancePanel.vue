<script setup lang="ts">
import { computed, ref } from 'vue'
import { Download, Trophy } from '@lucide/vue'
import { isCoach } from '../../api/client'
import PlatformBadge from '../../components/PlatformBadge.vue'
import Feedback from '../../components/Feedback.vue'
import { timestamp } from '../../shared/format'
import { downloadCsv } from '../../shared/csv'
import { difficultyText } from '../contests/types'
import { groups, metricNames, scoreText, type CompetitionReport } from './performance'
import ScoringGuide from './ScoringGuide.vue'

const props = defineProps<{ report: CompetitionReport; historical?: boolean }>()
const selected = ref('all')
const rounds = computed(() => props.report.details.filter(d =>
  selected.value === 'all' || (selected.value === 'skipped' ? d.points == null : selected.value === d.platform),
))
function exportRows() {
  if (!isCoach.value || !rounds.value.length) return
  const header = ['比赛','平台','系列','结束时间（北京时间）','平台排名','难度','权重','计分依据','赛内获得','参考满分或题数','基础分','积分','未计入原因','规则版本']
  const rows = rounds.value.map(d => [
    d.title,d.platform,d.series,timestamp(d.endsAt),d.rank,difficultyText(d.level,d.weight),d.weight,metricNames[d.metric],
    d.obtained,d.maximum,d.base,d.points,d.note,props.report.version,
  ])
  downloadCsv('个人竞赛明细.csv',[header,...rows])
}
</script>

<template>
  <section class="card performance">
    <div class="card-head">
      <h2>竞赛表现<span class="badge">{{ report.combined.rounds }} 场有效</span></h2>
      <span class="mini">{{ historical ? '发布时记录' : '按比赛结束时间统计' }} · {{ report.version }}</span>
    </div>
    <div class="summary">
      <div class="bucket" v-for="{code,name} in groups" :key="code">
        <div class="row">
          <span v-if="code === 'combined'" class="trophy"><Trophy /></span>
          <PlatformBadge v-else :platform="code" />
          <strong>{{ name }}</strong>
        </div>
        <div class="average">
          <b v-if="report[code].rounds">{{ scoreText(report[code].average) }}</b><strong v-else>暂无样本</strong>
          <span v-if="report[code].rounds" class="hint">加权均分</span>
        </div>
        <div class="line">
          <span>累计积分 <b>{{ scoreText(report[code].points) }}</b></span>
          <span>{{ report[code].rounds }} 场 · 权重合计 {{ report[code].weight.toFixed(1) }}</span>
        </div>
      </div>
    </div>
    <p class="mini note" v-if="report.combined.rounds > 0 && report.combined.rounds < 3">本期有效场次少于 3 场，建议结合逐场成绩复盘。</p>
  </section>
  <ScoringGuide v-if="!historical" />
  <section class="card">
    <div class="card-head">
      <h2>逐场明细<span class="badge">{{ rounds.length }}</span></h2>
      <div class="row">
        <button v-if="isCoach" class="text-button" type="button" :disabled="!rounds.length" @click="exportRows"><Download />导出明细</button>
        <select v-model="selected" aria-label="筛选计分场次">
          <option value="all">全部比赛</option>
          <option value="nowcoder">牛客</option>
          <option value="codeforces">Codeforces</option>
          <option value="skipped">未计入 · {{ report.skipped }}</option>
        </select>
      </div>
    </div>
    <Feedback v-if="!rounds.length" :empty="selected === 'all' ? '本期没有可核对的系列赛成绩。平台赛程不会自动计为参赛。' : '当前筛选下没有比赛。'" />
    <div v-else class="table-scroll">
      <table class="responsive">
        <thead><tr><th>比赛</th><th>平台排名</th><th>难度权重</th><th>赛内表现</th><th>基础分</th><th>积分</th></tr></thead>
        <tbody>
          <tr v-for="d in rounds" :key="d.contestId">
            <td>
              <div class="event">
                <PlatformBadge :platform="d.platform" />
                <div>
                  <strong v-if="historical">{{ d.title }}</strong>
                  <RouterLink v-else :to="'/contests/'+d.contestId">{{ d.title }}</RouterLink>
                  <p class="mini">{{ timestamp(d.endsAt) }} · {{ d.series }}</p>
                </div>
              </div>
            </td>
            <td data-title="平台排名">{{ d.rank ?? '—' }}</td>
            <td data-title="难度权重"><span>{{ difficultyText(d.level,d.weight) }}<small v-if="d.overridden" class="mini"> · 已调整</small></span></td>
            <td data-title="赛内表现">{{ d.obtained == null ? '—' : metricNames[d.metric]+' '+d.obtained+' / '+d.maximum }}</td>
            <td data-title="基础分">{{ scoreText(d.base) }}</td>
            <td data-title="积分"><b v-if="d.points!=null" class="earned">+{{ scoreText(d.points) }}</b><span v-else class="reason">{{ d.note }}</span></td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>
</template>

<style scoped>
.performance { overflow: hidden }
.summary { display: grid; grid-template-columns: repeat(3,minmax(0,1fr)); border-top: 1px solid var(--faint) }
.bucket { padding: 19px var(--gutter) 21px }
.bucket + .bucket { border-left: 1px solid var(--faint) }
.bucket:first-child { background: var(--hover) }
.trophy { display: grid; place-items: center; width: 29px; height: 29px; border-radius: 8px; color: var(--plum); background: var(--lilac) }
.line,.average,.event { display: flex; align-items: center; gap: 10px }
.average { margin: 13px 0 9px; min-height: 38px; flex-wrap: wrap }
.average b { font-size: 30px; letter-spacing: -.7px; line-height: 1.2 }
.average strong { font-size: 18px; color: var(--muted) }
.line { justify-content: space-between; font-size: 12px; color: var(--muted); flex-wrap: wrap; gap: 5px }
.line b { color: var(--text); font-size: 14px; margin-left: 3px }
.note { padding: 11px var(--gutter); border-top: 1px solid var(--faint) }
.card-head select { width: auto; font-size: 13px; height: 35px }
.event a { color: var(--text); font-weight: 600 }
.event a:hover { color: var(--green); text-decoration: underline }
.event .mini { margin-top: 3px }
.earned { color: var(--green) }
.reason { display: inline-block; color: var(--orange); font-size: 12px; max-width: 185px }
@media(max-width:840px) {
  .summary { grid-template-columns: 1fr }
  .bucket { display: grid; grid-template-columns: 1fr auto; align-items: center; gap: 7px; padding-block: 14px }
  .bucket + .bucket { border-left: 0; border-top: 1px solid var(--faint) }
  .average { margin: 0; gap: 6px; min-height: 28px }
  .average b { font-size: 21px }
  .average strong { font-size: 14px }
  .line { grid-column: 1 / -1 }
}
@media(max-width:370px){.average .hint{display:none}}
</style>
