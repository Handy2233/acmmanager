<script setup lang="ts">
import { computed } from 'vue'
import { ArrowRight, ChevronRight } from '@lucide/vue'
import type { Platform } from '../../api/types'
import { isCoach } from '../../api/client'
import { timestamp } from '../../shared/format'
import PlatformBadge from '../../components/PlatformBadge.vue'
import ProblemMatrix from './ProblemMatrix.vue'
import { collected, currentPhase, difficultyText, displayPhase, type Contest } from './types'

const props = defineProps<{ items: Contest[]; platforms: Platform[]; compact?: boolean }>()
const rows = computed(() => props.items.map(c => ({
  c,
  result: !isCoach.value && c.phase === 'final' ? c.myResult : null,
  progress: progress(c),
})))
const showLegend = computed(() => rows.value.some(row => row.result?.cells?.length))

function progress(c: Contest) {
  const phase = currentPhase(c)
  if (phase === 'final') return { label:'已发布', tone:'ok' }
  if (phase !== 'provisional') return { label:phase === 'scheduled' ? '未开始' : displayPhase(c) }
  if (c.resultCount) return { label:'待定榜', tone:'warn' }
  if (c.collection?.error) return { label:'采集失败', tone:'bad' }
  if (collected(c) && c.collection?.matched) return { label:'待核榜单', tone:'warn' }
  if (collected(c)) return { label:c.collection?.limited ? '范围有限' : '暂无匹配' }
  return { label:c.discovered ? '待采集' : '待录入' }
}
</script>

<template>
  <div class="card-head" v-if="compact || showLegend" :class="{legend: !compact}">
    <h2 v-if="compact">近期训练赛</h2>
    <ProblemMatrix v-if="showLegend" class="cell-col" legend />
    <RouterLink to="/contests" v-if="compact" class="text-button all">查看全部<ArrowRight /></RouterLink>
  </div>
  <div class="match labels" :class="{coach: isCoach}">
    <span>比赛名称</span>
    <span class="date-col">开赛时间</span>
    <span>{{ isCoach ? '实到 / 应到' : '赛内成绩' }}</span>
    <span class="cell-col">{{ isCoach ? '成绩记录' : '逐题结果' }}</span>
    <span>{{ isCoach ? '榜单进度' : '队内排名' }}</span><span></span>
  </div>
  <RouterLink v-for="{ c, result, progress } in rows" :key="c.id" :to="'/contests/' + c.id" class="match body" :class="{ coach: isCoach }">
    <div class="match-name">
      <PlatformBadge :platform="c.platform" />
      <span class="wrap">
        <strong>{{ c.title }}</strong>
        <span class="mini match-sub">
          <span v-if="c.discovered" class="auto">自动</span>
          <span class="series">{{ c.series || platforms.find(p => p.code === c.platform)?.name || c.platform }} · </span>{{ displayPhase(c) }}
          <span v-if="c.scoring" class="weight" :class="{amber:c.scoring.excluded}">
            {{ c.scoring.excluded ? '不计加权' : difficultyText(c.scoring.level,c.scoring.weight) }}
          </span>
          <span class="green" v-if="!isCoach && c.myAttendance === 'unknown'"> · 已安排</span>
          <span class="date-inline">{{ timestamp(c.startsAt,false) }}</span>
        </span>
      </span>
    </div>
    <span class="date-col">{{ timestamp(c.startsAt, false) }}</span>
    <template v-if="isCoach">
      <span v-if="c.expected" class="nowrap"><b>{{ c.present }}</b> / {{ c.expected }}
        <span class="mini amber pending" v-if="c.pending && c.phase !== 'cancelled' && Date.parse(c.startsAt) <= Date.now()">{{ c.pending }} 待核</span>
      </span>
      <span v-else class="mini">无应到</span>
      <span class="cell-col">{{ c.resultCount ? c.resultCount + ' 条' : collected(c) && c.collection?.matched ? '匹配 ' + c.collection.matched + ' 人' : '—' }}</span>
      <span><span class="tag" :class="progress.tone">{{ progress.label }}</span></span>
    </template>
    <template v-else>
      <span>
        <template v-if="result?.solved != null"><b>{{ result.solved }}</b> 题</template>
        <template v-else-if="result?.score != null"><b>{{ result.score }}</b> 分</template>
        <span class="mini" v-else>{{ c.phase === 'final' && c.myAttendance && !result ? '缺记录' : '—' }}</span>
      </span>
      <div class="cell-col"><ProblemMatrix v-if="result" :cells="result.cells" :limit="9" /><span class="mini" v-else>—</span></div>
      <span class="nowrap"><b>{{ result?.teamRank == null ? '—' : '第 ' + result.teamRank + ' 名' }}</b></span>
    </template>
    <ChevronRight />
  </RouterLink>
</template>

<style scoped>
.card-head { justify-content: flex-start }
.card-head.legend { padding-top: 0; min-height: 0 }
.all { margin-left: auto }
.match { width: 100%; display: grid; grid-template-columns: 28fr 15fr 12fr 33fr 10fr 2fr; align-items: center; gap: 8px; padding-inline: var(--gutter) }
.match.coach { grid-template-columns: 34fr 20fr 16fr 13fr 15fr 2fr }
.labels { height: 37px; color: var(--muted); font-size: 12px; font-weight: 500; border-block: 1px solid var(--faint); background: var(--soft) }
.body { color: var(--secondary); min-height: 65px; padding-block: 12px; transition: background .15s }
.body + .body { border-top: 1px solid var(--faint) }
.body:hover { background: var(--hover) }
.body:last-child { border-radius: 0 0 14px 14px }
.body .lucide { justify-self: end; color: var(--muted); width: 15px }
.body b, .match-name strong { color: var(--text); font-weight: 580 }
.match-name { display: flex; align-items: center; gap: 11px; min-width: 0 }
.match-sub { display: block; margin-top: 2px }
.auto { display: inline-block; font-size: 11px; padding: 0 5px; color: var(--teal); background: var(--mint); border-radius: 4px; margin-right: 4px }
.weight { display: inline-block; margin-left: 6px; font-weight: 550 }
.pending { display: block }
.date-inline { display: none }
@media(max-width:820px) {
  .cell-col, .date-col { display: none }
  .date-inline { display: block }
  .card-head:has(.cell-col):not(:has(h2)) { display: none }
  .match, .match.coach { grid-template-columns: minmax(0, 1fr) minmax(55px, 17%) minmax(58px, 19%) 12px; gap: 5px }
  .match-name { gap: 8px }
  .body { font-size: 13px }
  .body .tag { font-size: 11px; padding: 4px 6px }
  .match-sub { font-size: 11px }
}
@media(max-width:460px) {
  .series { display: none }
  .body { font-size: 12px }
  .labels { font-size: 11px }
}
</style>
