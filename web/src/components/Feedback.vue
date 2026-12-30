<script setup lang="ts">
import { Inbox, LoaderCircle, RefreshCw, TriangleAlert } from '@lucide/vue'

defineProps<{ loading?: boolean; error?: string; empty?: string }>()
defineEmits<{ retry: [] }>()
</script>

<template>
  <div v-if="loading" class="feedback" role="status"><LoaderCircle class="spin" />正在加载</div>
  <div v-else-if="error" class="feedback" role="alert">
    <TriangleAlert class="amber" /><span>{{ error }}</span>
    <button class="button small" @click="$emit('retry')"><RefreshCw />重试</button>
  </div>
  <div v-else-if="empty" class="feedback empty"><Inbox /><span>{{ empty }}</span><slot /></div>
</template>

<style scoped>
.feedback { display: flex; padding: 34px var(--gutter); gap: 10px; align-items: center; justify-content: center; font-size: 13px; text-align: center; color: var(--muted); overflow-wrap: anywhere }
.empty { flex-direction: column; gap: 13px }
.empty .lucide { width: 25px; height: 25px }
.spin { animation: rotate 1s linear infinite }
@keyframes rotate { to { transform: rotate(360deg) } }
</style>
