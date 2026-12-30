<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Plus } from '@lucide/vue'
import { get } from '../../api/client'
import { activeMembers, memberList } from '../../shared/members'
import { useResource } from '../../shared/state'
import Feedback from '../../components/Feedback.vue'
import type { Contest } from '../contests/types'
import CreateSelection from './CreateSelection.vue'
import SelectionTable from './SelectionTable.vue'
import LineupCard from './LineupCard.vue'
import PublishButton from '../reports/PublishButton.vue'
import type { Selection, SelectionResult } from './types'

const route = useRoute()
const router = useRouter()
const newBatch = ref(false)
const selected = ref<string[]>([])
const {data,loading,error,reload} = useResource(async signal => {
  const [selections,contests,members] = await Promise.all([
    get<Selection[]>('/selections',signal),get<Contest[]>('/contests',signal),memberList(signal),
  ])
  return {selections,contests,members:activeMembers(members)}
})
const active = computed(() => {
  const list = data.value?.selections ?? []
  return list.find(s => s.id===route.query.id) ?? list[0]
})
const current = useResource(async signal => {
  if (!active.value) return null
  return get<SelectionResult>('/selections/'+active.value.id,signal)
},[active])
const summary = current.data
watch(active,() => { selected.value = [] })

function choose(id: string) {
  void router.replace({path:'/selections',query:{id}})
}
async function created(id: string) {
  newBatch.value = false
  choose(id)
  await reload()
}
</script>
<template>
  <div class="page-head">
    <h1>选拔组队</h1>
    <button v-if="data && data.members.length >= 2" class="button main" @click="newBatch=true"><Plus />创建选拔批次</button>
  </div>
  <Feedback v-if="loading || error" :loading="loading" :error="error" @retry="reload" />
  <div v-else-if="data" class="stack">
    <section v-if="!active" class="card">
      <Feedback :empty="data.members.length<2 ? '请先在名册中添加至少两名队员。' : '暂无选拔批次，请先指定候选人和共同的个人赛。'">
        <RouterLink v-if="data.members.length<2" class="text-button" to="/members">前往名册</RouterLink>
      </Feedback>
    </section>
    <template v-else>
      <div class="row between">
        <select aria-label="选择批次" :value="active.id" @change="choose(($event.target as HTMLSelectElement).value)">
          <option v-for="s in data.selections" :key="s.id" :value="s.id">{{ s.title }} · #{{ s.id }}</option>
        </select>
        <PublishButton v-if="summary" :target="{purpose:'selection',selectionId:summary.id}" :name="summary.title" :disabled="summary.provisional" />
      </div>
      <Feedback v-if="current.loading.value || current.error.value" :loading="current.loading.value" :error="current.error.value" @retry="current.reload" />
      <template v-else-if="summary">
        <SelectionTable :summary="summary" :contests="data.contests" v-model="selected" />
        <LineupCard v-if="selected.length === 3" :selected="selected" :summary="summary" :contests="data.contests" />
      </template>
    </template>
    <CreateSelection v-if="newBatch" :members="data.members" :contests="data.contests" @created="created" @close="newBatch=false" />
  </div>
</template>
<style scoped>
select { width: min(100%,360px) }
</style>
