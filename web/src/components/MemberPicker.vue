<script setup lang="ts">
import { computed, ref } from 'vue'
import { Search } from '@lucide/vue'
import type { Id, Member } from '../api/types'
import { matchesMember } from '../shared/members'

const selected = defineModel<Id[]>({ required: true })
const props = defineProps<{ members: Member[]; title?: string; limit?: number }>()
const query = ref('')
const filtered = computed(() => props.members.filter(m => matchesMember(m, query.value)))
const ids = computed(() => new Set(selected.value))
const all = computed(() => filtered.value.length && filtered.value.every(m => ids.value.has(m.id)))

function toggleAll() {
  const next = new Set(ids.value)
  for (const m of filtered.value) {
    if (all.value) next.delete(m.id)
    else next.add(m.id)
  }
  selected.value = [...next]
}
</script>

<template>
  <div class="picker flow">
    <div class="row between">
      <span class="field-label">{{ title || '选择队员' }}　{{ selected.length }} / {{ limit ?? members.length }}</span>
      <button v-if="members.length && !limit" type="button" class="text-button" :disabled="!filtered.length" @click="toggleAll">
        {{ all ? '取消选择' : '全选' }}{{ query.trim() ? '搜索结果' : '' }}
      </button>
      <button v-else-if="selected.length" type="button" class="text-button" @click="selected = []">清空选择</button>
    </div>
    <label v-if="members.length > 8" class="search"><Search /><input type="search" placeholder="按姓名或队内编号搜索" v-model="query" aria-label="搜索可选队员"></label>
    <div v-if="filtered.length" class="options">
      <label class="person" v-for="m in filtered" :key="m.id" :class="{checked: ids.has(m.id)}">
        <input type="checkbox" :value="m.id" v-model="selected" :disabled="!!limit && !ids.has(m.id) && ids.size >= limit">
        <span>{{ m.displayName }} <small class="muted">{{ m.code }}</small></span>
      </label>
    </div>
    <p class="hint" v-else>{{ members.length ? '未找到匹配的队员' : '没有可选队员' }}</p>
  </div>
</template>

<style scoped>
.picker { gap: 9px }
.options { display: grid; grid-template-columns: repeat(auto-fill,minmax(min(165px,100%),1fr)); gap: 7px; max-height: 220px; padding: 2px; overflow: auto }
.person { display: flex; gap: 9px; align-items: center; overflow-wrap: anywhere; border: 1px solid var(--line); border-radius: 8px; min-height: 38px; padding: 7px 10px; font-size: 13px }
.person.checked { border-color: var(--chart); background: var(--hover) }
@media(max-width:560px) {
  .options { grid-template-columns: repeat(2,minmax(0,1fr)) }
}
</style>
