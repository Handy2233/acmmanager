<script setup lang="ts">
import { outcomes, type Cell } from './types'
defineProps<{ cells?: Cell[]; legend?: boolean; limit?: number }>()
</script>

<template>
  <div class="matrix legend" v-if="legend">
    <span v-for="(label, key) in outcomes" :key="key"><i :class="key"></i>{{ label }}</span>
  </div>
  <div class="matrix" v-else-if="cells?.length">
    <span v-for="cell in cells.slice(0,limit)" :key="cell.label" :class="cell.outcome"
      :title="cell.label + ' · ' + outcomes[cell.outcome]" :aria-label="cell.label + ' ' + outcomes[cell.outcome]">{{ cell.label }}</span>
    <span v-if="limit && cells.length > limit">+{{ cells.length - limit }}</span>
  </div>
  <span v-else class="mini">暂无逐题数据</span>
</template>

<style scoped>
.matrix { display: flex; align-items: center; gap: 6px; flex-wrap: wrap }
.matrix span { display: inline-flex; align-items: center; gap: 6px; font-size: 12px }
.matrix:not(.legend) span { font-weight: 600; border-radius: 6px; min-width: 25px; height: 25px; padding: 0 5px; justify-content: center }
.matrix.legend { gap: 14px; color: var(--secondary) }
.legend i { border-radius: 3px; width: 10px; height: 10px; background: currentColor; opacity: .85 }
.solved { background: var(--mint); color: var(--green) }
.attempted { background: var(--peach); color: var(--orange) }
.untried { background: var(--button); color: var(--muted) }
.unknown { color: var(--muted); border: 1px dashed var(--prev) }
.legend .unknown { background: transparent }
.legend .untried { color: var(--prev) }
@media(max-width:985px) {
  .matrix { gap: 4px }
  .matrix:not(.legend) span { min-width: 22px; height: 22px }
}
</style>
