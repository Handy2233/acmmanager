<script setup lang="ts">
import { computed } from 'vue'

const props = defineProps<{ platform: string }>()
const marks: Record<string, string> = { nowcoder: 'N', codeforces: 'CF', vjudge: 'VJ', luogu: '洛', local: '校' }
const mark = computed(() => marks[props.platform] || props.platform.slice(0, 2).toUpperCase())
</script>

<template>
  <span class="mark" :class="platform" aria-hidden="true">{{ mark }}</span>
</template>

<style scoped>
.mark {
  display: inline-flex; width: 29px; height: 29px; align-items: center; justify-content: center;
  border-radius: 8px; font-size: 12px; line-height: 1; font-weight: 700; letter-spacing: -.2px;
  background: var(--button); color: var(--secondary); flex: none;
}
.nowcoder { background: var(--mint); color: var(--green); font-size: 15px; font-style: italic }
.codeforces { background: var(--sky); color: var(--blue) }
.vjudge { background: var(--lilac); color: var(--plum) }
.luogu { background: var(--peach); color: var(--orange) }
@media(max-width:560px) {
  .mark { width: 25px; height: 25px; font-size: 11px }
}
</style>
