<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRouter } from 'vue-router'
import { Plus, Search } from '@lucide/vue'
import { get, isCoach } from '../../api/client'
import type { Member, Platform } from '../../api/types'
import { activeMembers } from '../../shared/members'
import { useResource } from '../../shared/state'
import Feedback from '../../components/Feedback.vue'
import { phases, type Contest } from './types'
import CreateContest from './CreateContest.vue'
import ContestTable from './ContestTable.vue'

const router = useRouter()
const text = ref('')
const platform = ref('')
const phase = ref('')
const adding = ref(false)
const { data, loading, error, reload } = useResource(async signal => {
  const [contests, platforms, members] = await Promise.all([
    get<Contest[]>('/contests', signal),
    get<Platform[]>('/platforms', signal),
    isCoach.value ? get<Member[]>('/members', signal) : [],
  ])
  return { contests, platforms, members: activeMembers(members) }
})
const visible = computed(() => (data.value?.contests ?? []).filter(c =>
  (!platform.value || c.platform === platform.value) &&
  (!phase.value || phase.value === c.phase) &&
  [c.title,c.externalKey].some(s => s.toLowerCase().includes(text.value.toLowerCase())),
))

function created(id: string) {
  adding.value = false
  void router.push('/contests/' + id)
}
</script>

<template>
  <div class="page-head">
    <h1>训练赛</h1>
    <button v-if="isCoach && data?.members.length" class="button main" @click="adding = true"><Plus />新建训练赛</button>
  </div>
  <Feedback v-if="loading || error" :loading="loading" :error="error" @retry="reload" />
  <div v-else-if="data" class="stack">
    <section v-if="isCoach && !data.members.length" class="card pad row between">
      <p>创建比赛前，请先添加应到队员。</p><RouterLink class="button main" to="/members">前往名册</RouterLink>
    </section>
    <section class="card">
      <div class="card-head">
        <h2>比赛记录<span class="badge">{{ visible.length }}</span></h2>
        <div class="row filters">
          <select v-model="platform" aria-label="比赛平台">
            <option value="">全部平台</option>
            <option v-for="p in data.platforms" :key="p.code" :value="p.code">{{ p.name }}</option>
          </select>
          <select v-model="phase" aria-label="比赛状态">
            <option value="">全部状态</option>
            <option v-for="(name,k) in phases" :key="k" :value="k">{{ name }}</option>
          </select>
          <label class="search"><Search /><input v-model.trim="text" type="search" placeholder="搜索比赛名称或编号" aria-label="搜索比赛"></label>
        </div>
      </div>
      <ContestTable v-if="visible.length" :items="visible" :platforms="data.platforms" />
      <Feedback v-else :empty="data.contests.length ? '没有找到符合条件的比赛。' : isCoach ? '暂无训练赛，可以先创建一场个人赛。' : '你还没有训练赛安排。'" />
    </section>
    <CreateContest v-if="adding" :members="data.members" :platforms="data.platforms" @created="created" @close="adding = false" />
  </div>
</template>
<style scoped>
.filters select { width: auto; max-width: 175px; font-size: 13px; height: 38px }
@media(max-width:680px) {
  .filters { width: 100% }
  .filters select { flex: 1; max-width: none }
  .filters .search { width: 100% }
}
</style>
