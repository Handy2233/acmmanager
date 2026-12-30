<script setup lang="ts">
import { computed, ref } from 'vue'
import { get } from '../../api/client'
import Feedback from '../../components/Feedback.vue'
import { useResource } from '../../shared/state'
import type { Contest } from '../contests/types'
import { categories, type Coverage, type SelectionResult } from './types'

const props = defineProps<{selected:string[]; summary:SelectionResult; contests:Contest[]}>()
const filter = ref('')
const { data, loading, error, reload } = useResource(signal =>
  get<Coverage>(`/selections/${props.summary.id}/lineup?memberIds=${props.selected.join(',')}`,signal),
  [() => props.selected.join(','), () => props.summary.id],
)
const items = computed(() => data.value?.problems.filter(p => !filter.value || p.category === filter.value) || [])
const names = computed(() => new Map(props.summary.candidates.map(c => [c.memberId, c.displayName + ' (' + c.code + ')'])))
const members = (ids: string[]) => ids.map(id => names.value.get(id) ?? '#' + id).join('、') || '—'
const excluded = computed(() => data.value?.excludedContestIds.map(id => props.contests.find(c => c.id === id)?.title ?? '#' + id))
</script>
<template>
  <section class="card">
    <div class="card-head">
      <h2>三人覆盖分析</h2>
      <span class="hint wrap">{{ members(selected) }}</span>
    </div>
    <Feedback v-if="loading || error" :loading="loading" :error="error" @retry="reload" />
    <template v-else-if="data">
      <div class="pad-bottom flow">
        <div class="notice warn" v-if="excluded?.length">因题单未核验、场次未定榜或三人成绩不全，已排除 {{ excluded.join('、') }}。</div>
        <p class="hint">按三名队员在共同个人赛中已通过题目的并集计算。只有三人的逐题证据完整时，才会判定为仅一人通过或三人均未过。</p>
        <div class="row between" v-if="data.total">
          <h3>覆盖 {{ data.covered }} / {{ data.total }} 题，{{ data.unknown }} 题未知</h3>
          <select v-model="filter" aria-label="按覆盖情况筛选">
            <option value="">全部题目</option><option v-for="(s,k) in categories" :key="k" :value="k">{{ s }}</option>
          </select>
        </div>
      </div>
      <Feedback v-if="!items.length" :empty="!data.total ? '本组合暂无可比较的共同题目。' : '没有符合条件的题目。'" />
      <div class="table-scroll" v-else>
        <table class="responsive">
          <thead><tr><th>题目</th><th>专题</th><th>赛内通过</th><th>记录缺失</th><th>覆盖情况</th></tr></thead>
          <tbody>
            <tr v-for="p in items" :key="p.problemId">
              <td><strong>{{ p.name }}</strong></td>
              <td data-title="专题">{{ p.topics.join(' / ') || '—' }}</td>
              <td data-title="赛内通过">{{ members(p.solvedBy) }}</td>
              <td data-title="记录缺失">{{ members(p.unknownFor) }}</td>
              <td data-title="覆盖情况">
                <span class="tag" :class="{ok: p.category === 'shared', info:p.category === 'unique', warn:p.category === 'unknown' || p.category === 'covered_unconfirmed'}">
                  {{ categories[p.category] }}
                </span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </template>
  </section>
</template>
<style scoped>
select { width: auto; font-size: 13px }
</style>
