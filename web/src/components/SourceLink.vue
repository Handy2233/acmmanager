<script setup lang="ts">
import { computed } from 'vue'
import { ExternalLink } from '@lucide/vue'
import { contestUrl, problemUrl } from '../shared/source-links'

const props = defineProps<{
  source: {platform:string; externalKey:string}
  contest?: boolean
}>()
const url = computed(() => props.contest ? contestUrl(props.source) : problemUrl(props.source))
</script>
<template>
  <a v-if="url" :href="url" class="source" target="_blank" rel="noopener noreferrer"
    :title="'在新标签页打开 ' + source.externalKey">
    {{ contest ? '原比赛' : '原题' }}<ExternalLink aria-hidden="true" />
  </a>
</template>
<style scoped>
.source {
  display: inline-flex; align-items: center; gap: 3px; white-space: nowrap;
  padding-block: 3px; font-size: 12px; font-weight: 550; color: var(--green)
}
.source:hover { text-decoration: underline; text-underline-offset: 3px }
.source .lucide { width: 13px; height: 13px }
</style>
