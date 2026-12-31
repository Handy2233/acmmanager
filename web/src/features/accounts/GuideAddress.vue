<script setup lang="ts">
import { ref } from 'vue'
import { Copy } from '@lucide/vue'
import { notify } from '../../shared/state'

const props = defineProps<{ label: string; address: string }>()
const field = ref<HTMLInputElement>()
const canCopy = typeof navigator.clipboard?.writeText === 'function'

async function copy() {
  if (canCopy) {
    try {
      await navigator.clipboard.writeText(props.address)
      notify('地址已复制')
      return
    } catch { /* Local HTTP and browser policies may disallow clipboard writes. */ }
  }
  field.value?.focus()
  field.value?.select()
  notify('已选中地址，按 Ctrl+C 或 ⌘+C 复制。')
}
</script>

<template>
  <div class="address">
    <input ref="field" readonly :value="address" :aria-label="label"
      @focus="field?.select()" @click="field?.select()">
    <button class="button" :aria-label="(canCopy ? '复制' : '选中') + label" @click="copy">
      <Copy />{{ canCopy ? '复制' : '全选' }}
    </button>
  </div>
</template>

<style scoped>
.address { display: flex; gap: 8px; max-width: 570px }
.address input { background: var(--soft); font-family: ui-monospace, monospace }
</style>
