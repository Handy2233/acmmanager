<script setup lang="ts">
import { ArrowRight, ChevronRight } from '@lucide/vue'
import type { Platform } from '../../api/types'
import { isCoach } from '../../api/client'
import { timestamp } from '../../shared/format'
import PlatformBadge from '../../components/PlatformBadge.vue'
import ProblemMatrix from './ProblemMatrix.vue'
import { displayPhase, type Contest } from './types'

defineProps<{ items: Contest[]; platforms: Platform[]; compact?: boolean }>()
</script>

<template>
  <div class="card-head" v-if="compact || !isCoach">
    <h2 v-if="compact">近期训练赛</h2>
    <ProblemMatrix v-if="!isCoach" class="cell-col" legend />
    <RouterLink to="/contests" v-if="compact" class="text-button all">查看全部<ArrowRight /></RouterLink>
  </div>
  <div class="match labels" :class="{coach: isCoach}">
    <span>比赛名称</span>
    <span class="date-col">开赛时间</span>
    <span>{{ isCoach ? '实到 / 应到' : '赛内成绩' }}</span>
    <span class="cell-col">{{ isCoach ? '成绩记录' : '逐题结果' }}</span>
    <span>{{ isCoach ? '出勤核验' : '队内排名' }}</span><span></span>
  </div>
  <RouterLink v-for="c in items" :key="c.id" :to="'/contests/' + c.id" class="match body" :class="{ coach: isCoach }">
    <div class="match-name">
      <PlatformBadge :platform="c.platform" />
      <span class="wrap">
        <strong>{{ c.title }}</strong>
        <span class="mini match-sub">{{ platforms.find(p => p.code === c.platform)?.name ?? c.platform }} · {{ displayPhase(c) }}<span class="date-inline">{{ timestamp(c.startsAt,false) }}</span></span>
      </span>
    </div>
    <span class="date-col">{{ timestamp(c.startsAt, false) }}</span>
    <template v-if="isCoach">
      <span class="nowrap"><b>{{ c.present }}</b> / {{ c.expected }}</span>
      <span class="cell-col">{{ c.resultCount }} 条</span>
      <span>
        <span v-if="c.phase === 'cancelled'" class="tag">已取消</span>
        <span v-else-if="Date.parse(c.startsAt) > Date.now()" class="tag">未开始</span>
        <span v-else class="tag" :class="c.pending ? 'warn' : 'ok'">{{ c.pending ? c.pending + ' 条待核' : '已核对' }}</span>
      </span>
    </template>
    <template v-else>
      <span>
        <template v-if="c.myResult?.solved != null"><b>{{ c.myResult.solved }}</b> 题</template>
        <template v-else-if="c.myResult?.score != null"><b>{{ c.myResult.score }}</b> 分</template>
        <span class="mini" v-else>{{ c.phase === 'final' ? '缺记录' : '—' }}</span>
      </span>
      <div class="cell-col"><ProblemMatrix :cells="c.myResult?.cells" :limit="9" /></div>
      <span class="nowrap"><b>{{ c.myResult?.teamRank == null ? '—' : '第 ' + c.myResult.teamRank + ' 名' }}</b></span>
    </template>
    <ChevronRight />
  </RouterLink>
</template>

<style scoped>
.card-head { justify-content: flex-start }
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
.date-inline { display: none }
@media(max-width:820px) {
  .cell-col, .date-col { display: none }
  .date-inline { display: block }
  .card-head:has(.cell-col):not(:has(h2)) { display: none }
  .match, .match.coach { grid-template-columns: minmax(0, 1fr) 18% 20% 12px; gap: 5px }
  .match-name { gap: 8px }
  .body { font-size: 13px }
  .body .tag { font-size: 11px; padding: 4px 6px }
  .match-sub { font-size: 11px }
}
@media(max-width:460px) {
  .body { font-size: 12px }
  .labels { font-size: 11px }
}
</style>
