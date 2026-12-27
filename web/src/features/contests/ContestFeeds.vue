<script setup lang="ts">
import { onScopeDispose, ref, watch } from 'vue'
import { RefreshCw } from '@lucide/vue'
import { get, postEmpty } from '../../api/client'
import type { Platform } from '../../api/types'
import PlatformBadge from '../../components/PlatformBadge.vue'
import { timestamp } from '../../shared/format'
import { useAction, useResource } from '../../shared/state'
import type { ContestFeed } from './types'

const props = defineProps<{ platforms: Platform[] }>()
const emit = defineEmits<{ updated: [] }>()
const { data, error, loading, reload } = useResource(signal => get<ContestFeed[]>('/contest-feeds',signal))
const { run, busy, error: refreshError } = useAction()
const requesting = ref('')
const name = (code: string) => props.platforms.find(p => p.code === code)?.name ?? code
let timer = 0
let disposed = false
onScopeDispose(() => { disposed = true; window.clearTimeout(timer) })

// Poll only during a server refresh. Keep the last schedule visible even when
// one source fails, and update the table when the worker finishes.
watch(data, (feeds, previous) => {
  window.clearTimeout(timer)
  if (!feeds) return
  if (previous && feeds.some(f => {
    const old = previous.find(p => p.platform === f.platform)
    return !f.refreshing && (old?.refreshing || old?.syncedAt !== f.syncedAt || f.platform === requesting.value)
  })) emit('updated')
  if (feeds.some(f => f.refreshing)) timer = window.setTimeout(reload, 2500)
})

function refresh(code: string) {
  void run(async () => {
    requesting.value = code
    try {
      await postEmpty('/contest-feeds/' + encodeURIComponent(code) + '/refresh')
      if (!disposed) await reload()
    } finally {
      requesting.value = ''
    }
  })
}

function interval(seconds: number) {
  if (seconds % 3600 === 0) return seconds / 3600 + ' 小时'
  if (seconds % 60 === 0) return seconds / 60 + ' 分钟'
  return seconds + ' 秒'
}
</script>

<template>
  <div class="feeds" aria-label="赛程同步状态" aria-live="polite">
    <div v-for="f in data" :key="f.platform" class="feed">
      <PlatformBadge :platform="f.platform" />
      <div class="grow">
        <strong>{{ name(f.platform) }}</strong>
        <span class="mini cadence">{{ f.enabled ? '每 ' + interval(f.intervalSeconds) + ' 同步' : '定时同步已关闭' }}</span>
        <p class="mini" v-if="f.syncedAt">{{ timestamp(f.syncedAt,false) }} 已更新 · {{ f.eventCount }} 场</p>
        <p class="mini" v-else>{{ f.checkedAt ? '最近检查 ' + timestamp(f.checkedAt,false) : '等待首次更新' }}</p>
        <p class="mini amber" v-if="f.error">{{ f.error }}</p>
      </div>
      <button class="text-button" :disabled="busy || loading || f.refreshing"
        :aria-label="(f.error ? '重试' : '刷新') + name(f.platform) + '赛程'" @click="refresh(f.platform)">
        <RefreshCw :class="{spin:f.refreshing || requesting === f.platform}" />
        {{ f.refreshing || requesting === f.platform ? '更新中' : f.error ? '重试' : '刷新' }}
      </button>
    </div>
    <div v-if="error" class="notice error row between" role="alert">
      <span class="grow">赛程同步状态读取失败。{{ error }}</span>
      <button class="text-button" @click="reload">重试</button>
    </div>
    <p v-else-if="!data && loading" class="mini">正在读取同步状态…</p>
    <p v-if="refreshError" class="notice error" role="alert">{{ refreshError }}</p>
  </div>
</template>

<style scoped>
.feeds { display: grid; grid-template-columns: repeat(2,minmax(0,1fr)); gap: 12px 0; margin-top: 16px; padding-top: 15px; border-top: 1px solid var(--faint) }
.feed { display: flex; align-items: center; gap: 12px; padding-right: 26px }
.feed:nth-child(even) { border-left: 1px solid var(--faint); padding: 0 0 0 26px }
.cadence { margin-left: 10px }
.notice { grid-column: 1/-1 }
.spin { animation: turn 1.4s linear infinite }
@keyframes turn { to { transform: rotate(360deg) } }
@media(max-width:820px) {
  .feeds { grid-template-columns: minmax(0,1fr); margin-top: 11px; padding-top: 11px }
  .feed, .feed:nth-child(even) { border: none; padding: 0; gap: 9px }
  .feed strong { font-size: 13px }
}
@media(max-width:380px) {
  .cadence { display: block; margin-left: 0 }
}
</style>
