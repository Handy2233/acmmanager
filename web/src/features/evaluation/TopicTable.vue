<script setup lang="ts">
import { computed, ref } from 'vue'
import Feedback from '../../components/Feedback.vue'
import { rateText, type Topic } from './types'

const props = defineProps<{ topics: Topic[] }>()
const band = ref('')
const bands = computed(() => [...new Set(props.topics.map(t => t.band || '未分层'))])
const rows = computed(() => !band.value ? props.topics : props.topics.filter(t => (t.band || '未分层') === band.value))
</script>

<template>
  <section class="card">
    <div class="card-head">
      <h2>专题表现</h2>
      <select class="band" v-if="bands.length > 1" v-model="band" aria-label="筛选训练分层">
        <option value="">全部分层</option>
        <option v-for="name in bands" :key="name">{{ name }}</option>
      </select>
    </div>
    <Feedback v-if="!rows.length" empty="暂无可分析的专题。请核对终榜、题单和专题标签。" />
    <template v-else>
      <div class="table-scroll">
        <table class="responsive">
          <thead><tr><th>专题</th><th>训练分层</th><th>覆盖场次</th><th>赛内通过 / 题数</th><th>赛内通过率</th></tr></thead>
          <tbody>
            <tr v-for="t in rows" :key="JSON.stringify([t.topic,t.band])">
              <td><strong>{{ t.topic }}</strong></td>
              <td data-title="训练分层">{{ t.band ?? '未分层' }}</td>
              <td data-title="覆盖场次">{{ t.contests }} 场</td>
              <td data-title="赛内通过 / 题数">
                <span>{{ t.rate.met }} / {{ t.rate.eligible }} <small class="amber" v-if="t.rate.unknown">{{ t.rate.unknown }} 道缺证</small></span>
              </td>
              <td data-title="赛内通过率" class="col">
                <div class="rate">
                  <span class="track" v-if="t.rate.pct != null"><i :style="{width:t.rate.pct+'%'}"></i></span>
                  <b>{{ rateText(t.rate) }}</b>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <p class="hint foot">只看题单已核验的个人终榜。未尝试计入分母，逐题结果缺失时暂不显示比率。同题可归入多个专题。</p>
    </template>
  </section>
</template>

<style scoped>
.band { width: auto; max-width: 190px; font-size: 13px; padding-block: 6px }
.col { width: 32% }
.rate { display: flex; align-items: center; justify-content: flex-end; gap: 12px }
.rate b { min-width: 57px; text-align: right }
.track { display: block; flex: 1; background: var(--button); border-radius: 10px; height: 9px }
.track i { display: block; border-radius: inherit; height: 100%; background: var(--chart) }
.foot { padding: 15px var(--gutter); border-top: 1px solid var(--faint) }
@media(max-width:820px) { .rate { width: min(65%,230px) } }
</style>
