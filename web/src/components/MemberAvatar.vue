<script setup lang="ts">
import { computed, ref } from 'vue'
import type { Member } from '../api/types'
import { firstLetter } from '../shared/format'

const props = defineProps<{ member: Member }>()
const failed = ref('')
const src = computed(() => {
  const { id, avatarVersion } = props.member
  return avatarVersion ? `/api/v1/members/${id}/avatar?v=${encodeURIComponent(avatarVersion)}` : ''
})
</script>

<template>
  <span class="avatar" aria-hidden="true">
    <img v-if="src && src !== failed" :key="src" :src="src" loading="lazy" alt=""
      @error="failed = ($event.target as HTMLImageElement).getAttribute('src') ?? ''">
    <template v-else>{{ firstLetter(member.displayName) }}</template>
  </span>
</template>

<style scoped>
.avatar { overflow: hidden }
img { width: 100%; height: 100%; object-fit: cover }
</style>
