<script setup lang="ts">
import { computed } from 'vue'
import SourceLink from '../../components/SourceLink.vue'
import { outcomes, secondsText, type ContestDetail, type Result } from './types'

const props = defineProps<{ detail: ContestDetail; result?: Result }>()
const facts = computed(() => {
  const { result } = props
  if (!result) return []
  return [
    ['队内排名',result.teamRank],
    ['平台排名',result.rank],
    ['赛内通过',result.solved == null ? undefined : result.solved + ' 题'],
    ['得分',result.score],
    ['罚时',result.penaltyMinutes == null ? undefined : result.penaltyMinutes + ' 分钟'],
  ].filter(([,value]) => value != null)
})
const items = computed(() => {
  const labels = new Set(props.detail.problems.map(p => p.label))
  for (const cell of props.result?.cells ?? []) labels.add(cell.label)
  return [...labels].map(label => ({
    label, problem: props.detail.problems.find(p => p.label === label),
    cell: props.result?.cells?.find(c => c.label === label),
  }))
})
</script>

<template>
  <div class="flow">
    <div class="facts" v-if="facts.length">
      <div v-for="[label,value] in facts" :key="label!"><span>{{ label }}</span><strong>{{ value }}</strong></div>
    </div>
    <p v-if="!result?.cells?.length" class="notice">缺少逐题成绩，无法判断每道题的赛内表现。</p>
    <div class="table-scroll" v-if="items.length">
      <table class="responsive compact">
        <thead><tr><th>题目</th><th>赛内结果</th><th>得分</th><th>通过前错误</th><th>首次通过用时</th></tr></thead>
        <tbody>
          <tr v-for="item in items" :key="item.label">
            <td>
              <div class="wrap">
                <div class="row">
                  <strong>{{ item.label }}{{ item.problem && item.problem.name !== item.label ? ' · ' + item.problem.name : '' }}</strong>
                  <SourceLink v-if="item.problem" :source="item.problem" />
                </div>
                <p v-if="item.problem?.topics?.length" class="hint">{{ item.problem.topics.join(' / ') }}</p>
              </div>
            </td>
            <td data-title="赛内结果">
              <span :class="['tag',{ok:item.cell?.outcome==='solved',warn:item.cell?.outcome==='attempted'}]">
                {{ outcomes[item.cell?.outcome || 'unknown'] }}
              </span>
            </td>
            <td data-title="得分">{{ item.cell?.score ?? '—' }}</td>
            <td data-title="通过前错误">{{ item.cell?.wrongBeforeAc ?? '—' }}</td>
            <td data-title="首次通过用时">{{ secondsText(item.cell?.firstAcSeconds) }}</td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>

<style scoped>
.facts { display: flex; flex-wrap: wrap; gap: 17px 32px; padding: 3px 0 10px }
.facts span { font-size: 13px; color: var(--muted) }
.facts strong { display: block; margin-top: 2px; font-size: 21px; letter-spacing: -.25px }
@media(max-width:560px) {
  .facts { gap: 10px 20px }
  .facts strong { font-size: 18px }
}
</style>
