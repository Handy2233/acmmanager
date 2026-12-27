<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, useId } from 'vue'
import { X } from '@lucide/vue'

const props = defineProps<{ title: string; caption?: string; busy?: boolean; wide?: boolean }>()
const emit = defineEmits<{ close: [] }>()
const dialog = ref<HTMLDialogElement>()
const heading = useId()
function close() {
  if (!props.busy) emit('close')
}
onMounted(() => dialog.value?.showModal())
onBeforeUnmount(() => dialog.value?.close())
</script>

<template>
  <dialog ref="dialog" :class="{ wide }" :aria-labelledby="heading" @cancel.prevent="close">
    <div class="dialog-head">
      <div>
        <p v-if="caption" class="hint">{{ caption }}</p>
        <h2 :id="heading">{{ title }}</h2>
      </div>
      <button type="button" class="icon-button" :disabled="busy" aria-label="关闭" @click="close"><X /></button>
    </div>
    <div class="dialog-content"><slot /></div>
  </dialog>
</template>

<style scoped>
:global(body:has(dialog[open])) { overflow: hidden }
dialog {
  width: min(480px, calc(100% - 28px)); max-width: none;
  max-height: calc(100dvh - 36px); padding: 0; border: 1px solid var(--line);
  border-radius: 17px; background: var(--card); color: var(--text);
  box-shadow: 0 20px 100px rgb(0 22 18 / 20%); overscroll-behavior: contain;
}
dialog.wide { width: min(780px, calc(100% - 28px)) }
dialog::backdrop { background: #05192459; backdrop-filter: blur(2px) }
.dialog-head {
  position: sticky; top: 0; z-index: 1; background: var(--card);
  padding: 19px var(--gutter) 15px; display: flex;
  align-items: center; justify-content: space-between; gap: 15px;
}
.dialog-head h2 { font-size: 19px }
.dialog-head .icon-button { margin-right: -6px }
.dialog-content { padding: 4px var(--gutter) 22px }
.dialog-content :deep(.form-actions) {
  position: sticky; bottom: 0; z-index: 1; padding: 13px 0;
  background: var(--card); margin-bottom: -10px
}
</style>
