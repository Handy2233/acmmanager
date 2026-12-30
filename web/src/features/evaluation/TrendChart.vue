<script setup lang="ts">
import { computed, ref, useId, onMounted, onUnmounted } from 'vue'
import Feedback from '../../components/Feedback.vue'
import type { Daily } from './types'

const props = defineProps<{ current: Daily[]; previous?: Daily[]; team?: boolean; unavailable?: boolean }>()
const id = useId()
const hover = ref(-1)
const query = window.matchMedia('(max-width:985px)')
const small = ref(query.matches)
function resize() { small.value = query.matches }
onMounted(() => query.addEventListener('change', resize))
onUnmounted(() => query.removeEventListener('change',resize))

const max = computed(() => {
  const highest = Math.max(1,...props.current.map(d => d.firstSolves),...(props.previous ?? []).map(d => d.firstSolves))
  return Math.ceil(highest / 4) * 4
})
const n = computed(() => props.current.length)
const ticks = computed(() => {
  const count = Math.min(n.value,small.value ? 5 : 8)
  return Array.from({length:count},(_,i) => count === 1 ? 0 : Math.round((n.value - 1) * i / (count-1)))
})
const marker = computed(() => hover.value >= 0 && hover.value < n.value ? hover.value : n.value-1)
const date = (i: number) => props.current[i].date.slice(5).replace('-', '.')
const x = (i: number) => n.value <= 1 ? 350 : i * 700 / (n.value-1)
const y = (v: number) => 180 - v*180/max.value
const line = (data: Daily[]) => data.map((d,i) => (i === 0 ? 'M' : 'L') + x(i) + ' ' + y(d.firstSolves)).join(' ')

function pointer(event: PointerEvent) {
  const box = (event.currentTarget as HTMLElement).getBoundingClientRect()
  hover.value = Math.round(Math.max(0,Math.min(1,(event.clientX - box.left)/box.width)) * (n.value-1))
}
</script>

<template>
  <section class="trend card">
    <div class="row between">
      <h2>{{ team ? '全队每日首解' : '每日首解' }}<span>（{{ team ? '人次' : '题' }}）</span></h2>
      <div v-if="!unavailable && current.length" class="legend row">
        <span><i></i>本期</span><span v-if="previous?.length"><i class="dash"></i>上期</span>
      </div>
    </div>
    <Feedback v-if="unavailable || !current.length" empty="当前周期没有已核验的首解数据。" />
    <div class="plot" v-else>
      <div class="gridline" v-for="v in [0,1,2,3,4]" :key="v" :style="{top:25*v+'%'}"><span>{{ max-v*max/4 }}</span></div>
      <svg class="curve" viewBox="0 0 700 180" preserveAspectRatio="none" aria-hidden="true">
        <defs><linearGradient :id="id" x1="0" x2="0" y1="0" y2="1"><stop offset="0" stop-color="var(--chart)" stop-opacity=".26" /><stop offset="1" stop-color="var(--chart)" stop-opacity=".015" /></linearGradient></defs>
        <path v-if="n > 1" :d="line(current)+' L700 180 L0 180 Z'" :fill="'url(#'+id+')'" />
        <path v-if="previous?.length === n" :d="line(previous)" fill="none" stroke="var(--prev)" stroke-width="1.8" stroke-dasharray="5 5" vector-effect="non-scaling-stroke" />
        <path :d="line(current)" fill="none" stroke="var(--chart)" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round" vector-effect="non-scaling-stroke" />
      </svg>
      <div class="labels"><span v-for="v in ticks" :key="v" :style="{left:x(v)/7+'%'}">{{ date(v) }}</span></div>
      <div class="hitarea" role="slider" aria-label="查看每日首解记录" :aria-valuetext="date(marker)+' 首解 '+current[marker].firstSolves" :aria-valuemin="0" :aria-valuemax="n-1" :aria-valuenow="marker" tabindex="0"
        @pointermove="pointer" @pointerdown="pointer" @pointerleave="hover=-1" @blur="hover=-1" @focus="hover<0 && (hover=0)"
        @keydown.left.prevent="hover=Math.max(0,marker-1)" @keydown.right.prevent="hover=Math.min(n-1,marker+1)">
        <div v-if="hover >= 0" class="guide" :style="{left:x(marker)/7+'%'}"></div>
        <i class="dot" :style="{left:x(marker)/7+'%',top:y(current[marker].firstSolves)/1.8+'%'}"></i>
        <div v-if="hover >= 0" class="tip" :style="{left:'clamp(80px,'+x(marker)/7+'%,100% - 80px)'}">
          <span>本期 {{ current[marker].date }}<strong>{{ current[marker].firstSolves }}</strong></span>
          <span v-if="previous?.[marker]">上期 {{ previous[marker].date }}<strong>{{ previous[marker].firstSolves }}</strong></span>
        </div>
      </div>
    </div>
    <p class="mini">按已核验的记录统计，采集范围可能不完整。</p>
  </section>
</template>

<style scoped>
.trend { padding: 22px var(--gutter) 15px; display: flex; flex-direction: column; justify-content: space-between; min-height: 313px }
.trend h2 span { font-size: 13px; color: var(--muted); font-weight: 400 }
.legend { gap: 18px; font-size: 12px; color: var(--secondary); line-height: 20px }
.legend span { display: flex; align-items: center; gap: 7px }
.legend i { width: 19px; border-top: 3px solid var(--chart); border-radius: 2px }
.legend .dash { border-top: 2px dashed var(--prev); border-radius: 0 }
.plot { position: relative; flex: 1; min-height: 145px; margin: 24px 13px 38px 29px }
.gridline { position: absolute; border-top: 1px dashed var(--line); left: 0; right: 0; height: 1px }
.gridline:nth-child(5) { border-top-style: solid }
.gridline span, .labels span { font: 12px/1.2 Arial,sans-serif; color: var(--muted) }
.gridline span { position: absolute; right: calc(100% + 13px); top: -8px }
.curve, .hitarea { position: absolute; width: 100%; height: 100%; overflow: visible; top: 0; left: 0 }
.curve { pointer-events: none }
.labels span { position: absolute; top: calc(100% + 14px); transform: translateX(-50%) }
.hitarea { cursor: crosshair; touch-action: pan-y }
.dot { position: absolute; width: 10px; height: 10px; border-radius: 50%; border: 2px solid var(--card); background: var(--chart); transform: translate(-50%,-50%); box-shadow: 0 0 0 4px color-mix(in srgb,var(--chart) 14%,transparent) }
.guide { position: absolute; inset-block: 0; border-left: 1px dashed var(--chart) }
.tip { display: grid; position: absolute; top: -15px; transform: translateX(-50%); background: #192d35f2; border-radius: 10px; color: #fff; padding: 10px 15px; box-shadow: 0 4px 16px #19364018; width: 175px; gap: 4px; font-size: 12px; pointer-events: none }
.tip span { display: flex; justify-content: space-between; gap: 12px }
@media(max-width:560px) {
  .trend { min-height: 258px; padding-top: 17px }
  .trend h2 { font-size: 16px }
  .trend h2 span { font-size: 11px }
  .plot { margin: 21px 10px 34px 22px }
  .legend { gap: 10px; font-size: 11px }
  .legend i { width: 14px }
  .legend span { gap: 5px }
  .gridline span, .labels span { font-size: 11px }
  .gridline span { right: calc(100% + 9px) }
}
</style>
