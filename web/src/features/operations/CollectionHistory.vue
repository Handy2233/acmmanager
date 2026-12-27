<script setup lang="ts">
import { computed, ref } from 'vue'
import { ArrowRight } from '@lucide/vue'
import { isCoach } from '../../api/client'
import Feedback from '../../components/Feedback.vue'
import PlatformBadge from '../../components/PlatformBadge.vue'
import { timestamp } from '../../shared/format'
import { methods, outcomes, type Observation } from './collectors'

const props = defineProps<{ recent: Observation[] }>()
const attention = ref(false)
const rows = computed(() => props.recent.filter(r => !attention.value || r.status !== 'success' || r.method === 'consensus' || r.conflicts || r.failed))
</script>

<template>
  <section class="card">
    <div class="card-head">
      <h2>多来源榜单记录<span class="badge">{{ rows.length }}</span></h2>
      <label v-if="recent.length" class="row hint"><input type="checkbox" v-model="attention">只看异常</label>
    </div>
    <p class="pad-bottom hint">平台版本时间来自榜单本身，系统采集时间记录服务端读取榜单的时刻。均为北京时间。冲突数只统计未能解决的分歧，多数一致的记录也会列入异常供复核。</p>
    <Feedback v-if="!rows.length" :empty="attention ? '近期没有异常记录。' : '尚无多来源榜单采集记录。'" />
    <div v-else class="table-scroll">
      <table class="responsive">
        <thead><tr>
          <th>比赛</th><th>采集结果</th><th>来源</th><th>冲突与重复</th>
          <th>平台版本时间</th><th>系统采集时间</th><th v-if="isCoach" class="right">复核</th>
        </tr></thead>
        <tbody>
          <tr v-for="(r,i) in rows" :key="r.contestId + '/' + r.observedAt + '/' + i">
            <td><div class="event"><PlatformBadge :platform="r.platform" /><strong>{{ r.title }}</strong></div></td>
            <td data-title="采集结果">
              <div class="state"><span class="tag" :class="outcomes[r.status]?.tone">{{ outcomes[r.status]?.label ?? '待核' }}</span>
                <p class="mini">{{ methods[r.method] ?? '待核' }}</p>
              </div>
            </td>
            <td data-title="来源"><div class="state">
              <span class="mini">{{ r.origin === 'leader' ? '组长授权' : r.origin === 'standard' ? '常规采集' : '来源未记录' }}</span>
              <span>成功 {{ r.success }} / {{ r.total }}</span>
              <p class="mini" :class="{error:r.failed}">失败 {{ r.failed }}</p>
            </div></td>
            <td data-title="冲突与重复"><div class="state">
              <span :class="{amber:r.conflicts}">冲突 {{ r.conflicts }}</span>
              <p class="mini">重复 {{ r.duplicates }}</p>
            </div></td>
            <td data-title="平台版本时间">{{ r.updatedAt ? timestamp(r.updatedAt) : '平台未提供' }}</td>
            <td data-title="系统采集时间">{{ timestamp(r.observedAt) }}</td>
            <td v-if="isCoach" class="action-cell">
              <RouterLink class="text-button" :to="'/contests/' + r.contestId">复核<ArrowRight /></RouterLink>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>
</template>

<style scoped>
.event { display: flex; align-items: center; gap: 10px; min-width: 0 }
.state { display: grid; justify-items: start; gap: 3px; white-space: nowrap }
.text-button { justify-content: flex-end }
@media(min-width:821px) {
  td:first-child { width: 27% }
  td { font-size: 13px }
}
@media(max-width:820px) {
  .state { display: flex; align-items: center; gap: 10px }
  .responsive td { font-size: 13px }
}
</style>
