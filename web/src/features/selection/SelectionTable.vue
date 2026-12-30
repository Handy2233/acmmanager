<script setup lang="ts">
import { ref } from 'vue'
import Dialog from '../../components/Dialog.vue'
import { percentage } from '../../shared/format'
import type { Contest } from '../contests/types'
import { candidateStates, type Candidate, type SelectionResult } from './types'

const props = defineProps<{ summary: SelectionResult; contests?: Contest[]; historical?: boolean }>()
const selected = defineModel<string[]>({default:() => []})
const detail = ref<Candidate>()
const title = (id: string) => props.contests?.find(c => c.id === id)?.title || '场次 #' + id
</script>

<template>
  <section class="card">
    <div class="card-head">
      <h2>{{ summary.title }}<span class="tag" :class="summary.provisional ? 'warn' : 'ok'">{{ historical ? '已发布' : summary.provisional ? '试算中' : '可复核' }}</span></h2>
      <span class="hint">指定 {{ summary.contestIds.length }} 场 · 可比 {{ summary.cohortSize }} / {{ summary.memberIds.length }} 人</span>
    </div>
    <div class="pad-bottom flow">
      <div v-if="summary.warning" class="notice warn">{{ summary.warning }}</div>
      <p class="hint">逐场比较共同参赛者的名次，胜者计 1，并列各计 0.5。击败比例的中位数反映本批次表现，缺失名次不按零分计算。</p>
      <p v-if="!historical" class="hint">勾选三名候选人可查看共同覆盖的题目。当前已选 {{ selected.length }} / 3 人。</p>
    </div>
    <div class="table-scroll">
      <table class="responsive">
        <thead><tr><th>候选人</th><th>有效场次</th><th>中位数</th><th>下四分位数</th><th>状态</th><th>逐场明细</th></tr></thead>
        <tbody>
          <tr v-for="c in summary.candidates" :key="c.memberId">
            <td>
              <label class="row">
                <input type="checkbox" v-if="!historical" :value="c.memberId" v-model="selected"
                  :disabled="selected.length >= 3 && !selected.includes(c.memberId)">
                <strong>{{ c.displayName }}</strong>
                <span class="mini wrap">{{ c.code }}</span>
              </label>
            </td>
            <td data-title="有效场次">{{ c.validRounds }} / {{ summary.contestIds.length }}</td>
            <td data-title="中位数"><strong>{{ percentage(c.medianPct) }}</strong></td>
            <td data-title="下四分位数">{{ percentage(c.q1Pct) }}</td>
            <td data-title="状态"><span class="tag" :class="c.status === 'comparable' ? 'ok' : 'warn'">{{ candidateStates[c.status] }}</span></td>
            <td class="action-cell"><button class="text-button" @click="detail=c">逐场明细</button></td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>

  <Dialog v-if="detail" :caption="summary.title" :title="detail.displayName + ' · ' + detail.code" wide @close="detail=undefined">
    <div class="table-scroll">
      <table class="responsive compact">
        <thead><tr><th>比赛</th><th>原榜名次</th><th>击败比例</th><th>证据</th></tr></thead>
        <tbody>
          <tr v-for="r in detail.rounds" :key="r.contestId">
            <td><strong v-if="historical">{{ title(r.contestId) }}</strong><RouterLink v-else class="green" :to="'/contests/' + r.contestId">{{ title(r.contestId) }}</RouterLink></td>
            <td data-title="原榜名次">{{ r.rank ?? '—' }}</td>
            <td data-title="击败比例">{{ percentage(r.pct) }}</td>
            <td data-title="证据">{{ r.reason || (r.batchId ? '批次 #' + r.batchId : '—') }}</td>
          </tr>
        </tbody>
      </table>
    </div>
  </Dialog>
</template>
