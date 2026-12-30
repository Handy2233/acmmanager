<script setup lang="ts">
import { ChevronDown, Info } from '@lucide/vue'
import { difficultyLevels } from '../contests/types'
const series = ['牛客周赛','牛客小白月赛','牛客练习赛','牛客挑战赛']
const divisions = ['Div. 4','Div. 3','Div. 2 及联合场','Div. 1']
</script>

<template>
  <details class="card guide">
    <summary><Info />计分规则与默认难度<ChevronDown class="arrow" /></summary>
    <div class="guide-content">
      <div class="flow">
        <p><b>基础分</b>　有可信满分的 OI、IOI 比赛按得分率计，其他比赛按已核验题单的赛内通过率计。换算为 0 至 100 分。</p>
        <p><b>累计积分</b>　每场基础分乘以该场难度权重，再求和。用来核对一个周期里参加了多少比赛、完成得怎样。</p>
        <p><b>加权均分</b>　累计积分除以有效场次的权重之和。合计使用两平台的全部有效场次。先汇总原始值，再保留两位小数。</p>
        <p class="mini">只计已定榜个人赛。正式和打星成绩按同一牛客赛时总榜计算。虚拟赛与赛后补题不计入。教练可逐场调整难度，出勤和同场选拔单独核算。</p>
      </div>
      <div class="table-scroll">
        <table class="compact">
          <thead><tr><th>档位</th><th>牛客</th><th>Codeforces</th></tr></thead>
          <tbody>
            <tr v-for="(d,i) in difficultyLevels" :key="d.level">
              <td class="nowrap"><strong>{{ d.name }} ×{{ d.weight.toFixed(1) }}</strong></td>
              <td>{{ series[i] }}</td><td>{{ divisions[i] }}</td>
            </tr>
          </tbody>
        </table>
        <p class="mini">Educational 按标注的 Div 归档。Div. 1 + 2 联合场默认按进阶计。</p>
      </div>
    </div>
  </details>
</template>

<style scoped>
.guide summary { display: flex; align-items: center; cursor: pointer; gap: 9px; font-weight: 600; padding: 15px var(--gutter); list-style: none }
.guide summary::-webkit-details-marker { display: none }
.guide summary > :first-child { color: var(--green) }
.arrow { margin-left: auto; color: var(--muted) }
.guide[open] .arrow { transform: rotate(180deg) }
.guide-content { display: grid; grid-template-columns: 1.4fr 1fr; gap: 22px; padding: 4px var(--gutter) 20px; font-size: 13px; line-height: 1.8; color: var(--secondary) }
.guide-content b { color: var(--text) }
.guide-content .mini { margin-top: 10px; white-space: normal }
@media(max-width:860px){ .guide-content { grid-template-columns: minmax(0,1fr) } }
@media(max-width:460px){ .compact th, .compact td { font-size: 12px; padding: 7px 4px } }
</style>
