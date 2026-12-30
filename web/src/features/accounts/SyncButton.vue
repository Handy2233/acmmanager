<script setup lang="ts">
import { RefreshCw } from '@lucide/vue'
import { useJob } from '../../shared/sync'
import { notify } from '../../shared/state'

const props = defineProps<{ accountId: string; practice?: boolean }>()
const emit = defineEmits<{ synced: [] }>()
const {busy, error, paused, message, start} = useJob(() => {
  notify(props.practice ? '主页练习统计已同步' : '提交记录已同步')
  emit('synced')
})
</script>

<template>
  <div class="sync">
    <button class="text-button" :disabled="busy" @click="start('/accounts/' + props.accountId + '/sync')">
      <RefreshCw />{{ busy ? message : paused ? '查询进度' : practice ? '同步主页' : '同步' }}
    </button>
    <p v-if="error" class="mini error" role="alert">{{ error }}</p>
    <p v-if="paused" class="mini">{{ message }}</p>
  </div>
</template>

<style scoped>
.sync { max-width: 180px; overflow-wrap: anywhere }
.sync .mini.error { color: var(--red) }
</style>
