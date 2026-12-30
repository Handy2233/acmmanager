<script setup lang="ts">
import { computed } from 'vue'
import { rateText, type Assessment } from './types'
import Sources from './Sources.vue'

const props = defineProps<{ assessment: Assessment; historical?: boolean }>()
const rows = computed(() => [
  { name:'出勤率', rate:props.assessment.attendance },
  { name:'任务按期完成率', rate:props.assessment.tasks },
  { name:'其中，赛后补题', rate:props.assessment.upsolve },
])
</script>

<template>
  <div class="stack">
    <section class="card">
      <div class="card-head">
        <h2>训练考核</h2>
        <span class="hint">按场次结束或任务到期时间归属</span>
      </div>
      <div class="table-scroll">
        <table class="responsive">
          <thead><tr><th>考核项目</th><th>已达成 / 应完成</th><th>已豁免</th><th>待核</th><th>比例</th></tr></thead>
          <tbody>
            <tr v-for="r in rows" :key="r.name">
              <td><strong>{{ r.name }}</strong></td>
              <td data-title="已达成 / 应完成">{{ r.rate.met }} / {{ r.rate.eligible }}</td>
              <td data-title="已豁免">{{ r.rate.excused }}</td>
              <td data-title="待核">{{ r.rate.unknown }}</td>
              <td data-title="比例"><b :class="{ amber: r.rate.unknown }">{{ rateText(r.rate) }}</b></td>
            </tr>
          </tbody>
        </table>
      </div>
      <div class="pad">
        <p class="hint">已批准的请假或豁免不计入分母。存在待核记录时暂不计算比例。补题已包含在任务统计内。</p>
        <div v-if="!historical" class="row shortcuts">
          <RouterLink to="/contests" class="text-button">查看场次与出勤</RouterLink>
          <RouterLink to="/training" class="text-button">查看任务详情</RouterLink>
        </div>
      </div>
    </section>
    <section v-if="assessment.pending.length" class="card">
      <div class="card-head"><h2>待核事项<span class="badge">{{ assessment.pending.length }}</span></h2></div>
      <div class="pending" v-for="p in assessment.pending" :key="p.kind + p.id">
        <div>
          <strong>{{ p.kind === 'contest' ? '训练赛' : '任务' }} #{{ p.id }}</strong>
          <p class="hint">{{ p.reason }}</p>
        </div>
        <RouterLink v-if="!historical" :to="p.kind === 'contest' ? '/contests/' + p.id : '/training?task=' + p.id" class="text-button">查看</RouterLink>
      </div>
    </section>
    <Sources :meta="assessment.meta" />
  </div>
</template>
<style scoped>
.pending { border-top: 1px solid var(--faint); padding: 14px var(--gutter); display: flex; align-items: center; gap: 12px; justify-content: space-between }
.shortcuts { margin-top: 12px; gap: 20px }
</style>
