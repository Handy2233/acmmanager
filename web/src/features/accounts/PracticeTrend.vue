<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ChevronLeft, ChevronRight } from '@lucide/vue'
import type { PracticeDay } from './practice'

const props = defineProps<{ days: PracticeDay[] }>()
const index = ref(0)
const day = computed(() => props.days[index.value])
const hasProfile = computed(() => props.days.some(d => d.profilePassed != null))
const hasRecords = computed(() => props.days.some(d => d.submissions > 0))
const useProfile = ref(false)
const profile = computed(() => hasProfile.value && (useProfile.value || !hasRecords.value))
const amount = (d: PracticeDay) => profile.value ? d.profilePassed : d.submissions
const peak = computed(() => Math.max(1,...props.days.map(d => amount(d) ?? 0)))
watch([() => props.days,profile], ([days]) => {
  index.value = Math.max(0,days.length - 1)
  while (index.value && (profile.value ? days[index.value].profilePassed == null : !days[index.value].submissions)) index.value--
},{immediate:true})

function select(n: number) {
  index.value = Math.max(0, Math.min(n,props.days.length - 1))
}
function point(event: PointerEvent) {
  const box = (event.currentTarget as HTMLElement).getBoundingClientRect()
  select(Math.floor((event.clientX - box.left) * props.days.length / box.width))
}
</script>

<template>
  <div class="daily flow" v-if="day">
    <div class="row between">
      <h3>{{ profile ? '主页每日通过题数' : '每日提交次数' }}</h3>
      <div class="row controls">
        <button class="icon-button" aria-label="前一天" :disabled="index === 0" @click="select(index-1)"><ChevronLeft /></button>
        <strong>{{ day.date }}</strong>
        <button class="icon-button" aria-label="后一天" :disabled="index === days.length-1" @click="select(index+1)"><ChevronRight /></button>
      </div>
    </div>
    <div class="tabs" v-if="hasProfile && hasRecords" role="group" aria-label="趋势数据来源">
      <button :aria-pressed="!profile" @click="useProfile=false">已收录提交</button>
      <button :aria-pressed="profile" @click="useProfile=true">主页通过题数</button>
    </div>
    <div class="graph">
      <div class="axis mini"><span>{{ peak }}</span><span>0</span></div>
      <div class="bars" :class="{dense:days.length>30}" tabindex="0" role="slider" :aria-label="profile ? '查看主页每日通过题数' : '查看每日提交'"
        :aria-valuemin="1" :aria-valuemax="days.length" :aria-valuenow="index+1"
        :aria-valuetext="day.date + (profile ? (day.profilePassed == null ? ' 未披露' : ' 通过 ' + day.profilePassed + ' 题') : ' 提交 ' + day.submissions + ' 次')"
        @keydown.left.prevent="select(index-1)" @keydown.right.prevent="select(index+1)"
        @keydown.home.prevent="select(0)" @keydown.end.prevent="select(days.length-1)"
        @pointerdown="point" @pointermove="point">
        <span v-for="(d,i) in days" :key="d.date" :class="{selected:index===i,missing:amount(d)==null}">
          <i v-if="amount(d)" :style="{height:100*(amount(d) ?? 0)/peak+'%'}"></i>
        </span>
      </div>
      <div class="row between mini labels"><span>{{ days[0].date }}</span><span>{{ days[days.length-1].date }}</span></div>
    </div>
    <div v-if="profile" class="reading row">
      <span v-if="day.profilePassed==null">当天数据未披露</span>
      <template v-else>
        <span>通过 <strong>{{ day.profilePassed }}</strong> 题</span>
        <span>最高难度 <strong>{{ day.maxDifficulty ?? '未评定' }}</strong></span>
      </template>
      <span>斜线表示未披露</span>
    </div>
    <div v-else class="reading row">
      <span>提交 <strong>{{ day.submissions }}</strong> 次</span>
      <span>通过 <strong>{{ day.solved }}</strong> 题</span>
      <span>首解 <strong>{{ day.firstSolved }}</strong> 题</span>
    </div>
  </div>
</template>

<style scoped>
.daily { min-width: 0 }
.controls { gap: 5px; font-size: 13px }
.controls .icon-button { width: 28px; height: 28px }
.graph { display: grid; grid-template-columns: max-content minmax(0,1fr); gap: 6px 10px; padding-top: 7px }
.axis { display: flex; justify-content: space-between; flex-direction: column; text-align: right; line-height: 1; margin-block: -5px }
.bars { height: 135px; display: flex; cursor: crosshair; touch-action: pan-y; border-bottom: 1px solid var(--line); background: linear-gradient(var(--faint) 1px,transparent 1px) 0 0 / 100% 50% }
.bars span { display: flex; justify-content: center; align-items: flex-end; flex: 1; min-width: 0 }
.bars i { display: block; min-height: 2px; max-width: 34px; width: 70%; border-radius: 3px 3px 0 0; background: var(--chart); opacity: .73 }
.bars.dense i { width: 86%; border-radius: 1px }
.bars .selected { background: var(--mint); box-shadow: 0 0 0 1px var(--mint) }
.bars .selected i { background: var(--green); opacity: 1 }
.bars .missing { background-image: repeating-linear-gradient(135deg, transparent 0 4px, var(--line) 4px 5px) }
.labels { grid-column: 2 }
.reading { color: var(--secondary); font-size: 13px; gap: 5px 17px; background: var(--soft); border-radius: 9px; padding: 9px 14px }
.reading strong { color: var(--text) }
@media(max-width:500px) {
  .bars { height: 105px }
  .reading { font-size: 12px; column-gap: 11px; padding: 8px 10px }
}
</style>
