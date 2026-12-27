<script setup lang="ts">
import { computed, ref } from 'vue'
import { ArrowRight, Download, Search } from '@lucide/vue'
import type { Member } from '../../api/types'
import { memberName } from '../../shared/members'
import { shiftDay, timestamp } from '../../shared/format'
import { downloadCsv } from '../../shared/csv'
import Feedback from '../../components/Feedback.vue'
import ScoringGuide from './ScoringGuide.vue'
import type { Overview } from './types'
import { groups, scoreText } from './performance'

const props = defineProps<{ report: Overview; members: Member[] }>()
const emit = defineEmits<{ choose:[id:string] }>()
const query = ref('')
const sort = ref<'points'|'average'|'rounds'|'code'>('points')
const name = (id: string) => memberName(props.members,id)
const samples = computed(() => props.report.members.filter(m => m.performance?.combined.rounds).length)
const visible = computed(() => {
  const key = sort.value
  const search = query.value.trim().toLowerCase()
  const rows = props.report.members.filter(m => name(m.memberId).toLowerCase().includes(search))
  if (key === 'code') return rows
  return rows.sort((a,b) => (b.performance?.combined[key] ?? -1) - (a.performance?.combined[key] ?? -1))
})

function exportTeam() {
  if (!visible.value.length) return
  const {from,until,asOf} = props.report.meta
  const end = shiftDay(until,-1)
  const codes = new Map(props.members.map(m => [m.id,m.code]))
  const columns = ['起始日','结束日（含）','统计时间（北京时间）','队内编号',
    ...groups.flatMap(g => ['有效场次','权重合计','累计积分','加权均分'].map(k => g.name + k)), '未计入场次']
  const rows = visible.value.map(m => [
    from,end,timestamp(asOf),codes.get(m.memberId) ?? '队员 #' + m.memberId,
    ...groups.flatMap(g => {
      const r = m.performance?.[g.code]
      return [r?.rounds,r?.weight,r?.points,r?.average]
    }),
    m.performance?.skipped,
  ])
  downloadCsv(`竞赛表现-${from}-${end}.csv`,[columns,...rows])
}
</script>

<template>
  <section class="card">
    <div class="card-head">
      <div>
        <h2>全队竞赛表现</h2>
        <p class="hint">{{ samples }} / {{ report.memberCount }} 人有有效成绩。平台列依次显示积分和有效场次。</p>
      </div>
      <div class="row">
        <button class="text-button" type="button" :disabled="!visible.length" @click="exportTeam"><Download />导出竞赛对账表</button>
        <select v-model="sort" aria-label="竞赛排序">
          <option value="points">按累计积分</option>
          <option value="average">按加权均分</option>
          <option value="rounds">按有效场次</option>
          <option value="code">按队内编号</option>
        </select>
        <label class="search"><Search /><input v-model="query" type="search" placeholder="搜索姓名或队内编号" aria-label="搜索参赛队员"></label>
      </div>
    </div>
    <Feedback v-if="!visible.length" empty="没有符合条件的队员。" />
    <div v-else class="table-scroll">
      <table class="responsive">
        <thead><tr><th>队员</th><th>牛客</th><th>Codeforces</th><th>有效场次</th><th>累计积分</th><th>加权均分</th><th>明细</th></tr></thead>
        <tbody>
          <tr v-for="row in visible" :key="row.memberId">
            <td><strong>{{ name(row.memberId) }}</strong></td>
            <td data-title="牛客">
              <span v-if="row.performance?.nowcoder.rounds">{{ scoreText(row.performance.nowcoder.points) }} <small class="mini"> · {{ row.performance.nowcoder.rounds }} 场</small></span>
              <span class="mini" v-else>暂无样本</span>
            </td>
            <td data-title="Codeforces">
              <span v-if="row.performance?.codeforces.rounds">{{ scoreText(row.performance.codeforces.points) }} <small class="mini"> · {{ row.performance.codeforces.rounds }} 场</small></span>
              <span class="mini" v-else>暂无样本</span>
            </td>
            <td data-title="有效场次">
              <span>{{ row.performance?.combined.rounds ?? '—' }}<small v-if="row.performance?.skipped" class="mini"> · {{ row.performance.skipped }} 场未计入</small></span>
            </td>
            <td data-title="累计积分"><b>{{ scoreText(row.performance?.combined.points) }}</b></td>
            <td data-title="加权均分"><strong>{{ scoreText(row.performance?.combined.average) }}</strong></td>
            <td class="action-cell"><button class="text-button" @click="emit('choose',row.memberId)">逐场查看<ArrowRight /></button></td>
          </tr>
        </tbody>
      </table>
    </div>
    <p class="mini caveat">只统计有依据的赛时成绩。积分会随有效场次增加，均分应结合参赛难度与样本量解读。正式选拔请使用共同场次的选拔试算。</p>
  </section>
  <ScoringGuide />
</template>

<style scoped>
.hint { margin-top: 5px }
select { width: auto; font-size: 13px; height: 38px }
tbody b { color: var(--green) }
.caveat { border-top: 1px solid var(--faint); padding: 14px var(--gutter) }
@media(max-width:620px) { .card-head .row, .search { width: 100% } select { margin-left: auto } }
</style>
