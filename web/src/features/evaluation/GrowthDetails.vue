<script setup lang="ts">
import { rateText, type Growth } from './types'
import TrendChart from './TrendChart.vue'
import TopicTable from './TopicTable.vue'
import Sources from './Sources.vue'

defineProps<{ growth: Growth }>()
</script>

<template>
  <div class="stack">
    <section class="card pad flow">
      <div class="stats">
        <div><span>已记录首解</span><strong>{{ growth.firstSolves ?? '暂无记录' }}</strong></div>
        <div><span>活跃天数</span><strong>{{ growth.activeDays ?? '暂无记录' }}</strong></div>
        <div><span>个人训练赛</span><strong>{{ growth.contests }}</strong></div>
        <div><span>补题按期完成率</span><strong>{{ rateText(growth.upsolve) }}</strong></div>
      </div>
      <div v-if="growth.nextActions.length" class="notice">
        <p v-for="action in growth.nextActions" :key="action">{{ action }}</p>
      </div>
    </section>
    <TrendChart :current="growth.daily" :unavailable="growth.firstSolves == null" />
    <TopicTable :topics="growth.topics" />
    <section class="card" v-if="growth.solves.length">
      <div class="card-head">
        <h2>首解明细<span class="badge">{{ growth.solves.length }}</span></h2>
        <span class="mini">已覆盖历史中的首次通过日期</span>
      </div>
      <div class="table-scroll solves">
        <table>
          <thead><tr><th>题目</th><th>首次记录</th></tr></thead>
          <tbody>
            <tr v-for="s in growth.solves" :key="s.problemId"><td>{{ s.name }}</td><td class="nowrap">{{ s.firstOn }}</td></tr>
          </tbody>
        </table>
      </div>
    </section>
    <Sources :meta="growth.meta" />
  </div>
</template>
<style scoped>
.stats { display: grid; grid-template-columns: repeat(4,minmax(0,1fr)); gap: 16px }
.stats span { color: var(--muted); font-size: 13px }
.stats strong { display: block; font-size: 24px; margin-top: 6px; letter-spacing: -.5px }
.solves { max-height: 350px }
.solves th { position: sticky; top: 0 }
@media(max-width:650px) {
  .stats { grid-template-columns: 1fr 1fr }
  .stats strong { font-size: 20px }
}
</style>
