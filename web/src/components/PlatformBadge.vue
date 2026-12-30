<script setup lang="ts">
import { computed } from 'vue'
import codeforces from '../assets/platforms/codeforces.png?inline'
import luogu from '../assets/platforms/luogu.ico?inline'
import nowcoder from '../assets/platforms/nowcoder.ico?inline'

const props = defineProps<{ platform: string }>()
const icons = new Map([['codeforces', codeforces], ['luogu', luogu], ['nowcoder', nowcoder]])
const icon = computed(() => icons.get(props.platform))
const marks = new Map([['vjudge', 'VJ'], ['local', '校']])
const mark = computed(() => marks.get(props.platform) ?? props.platform.slice(0, 2).toUpperCase())
</script>

<template>
  <span class="mark" :class="[platform, { branded: icon }]" aria-hidden="true">
    <img v-if="icon" :src="icon" alt="" draggable="false">
    <template v-else>{{ mark }}</template>
  </span>
</template>

<style scoped>
.mark {
  display: inline-flex; width: 29px; height: 29px; align-items: center; justify-content: center;
  border-radius: 8px; font-size: 12px; line-height: 1; font-weight: 700; letter-spacing: -.2px;
  background: var(--button); color: var(--secondary); flex: none;
}
.branded { background: #fff; outline: 1px solid rgb(20 43 66 / 10%); outline-offset: -1px; overflow: hidden }
.branded img { display: block; width: calc(100% - 3px); height: calc(100% - 3px); object-fit: contain }
.codeforces img { width: calc(100% - 7px); height: calc(100% - 7px) }
.vjudge { background: var(--lilac); color: var(--plum) }
@media(max-width:560px) {
  .mark { width: 25px; height: 25px; font-size: 11px }
}
</style>
