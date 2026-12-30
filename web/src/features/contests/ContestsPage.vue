<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRouter } from 'vue-router'
import { CalendarSync, Plus, Search } from '@lucide/vue'
import { get, isCoach } from '../../api/client'
import type { Member, Platform } from '../../api/types'
import { activeMembers } from '../../shared/members'
import { useResource } from '../../shared/state'
import Feedback from '../../components/Feedback.vue'
import { currentPhase, myContest, needsReview, phases, type Contest } from './types'
import CreateContest from './CreateContest.vue'
import ContestTable from './ContestTable.vue'
import ContestFeeds from './ContestFeeds.vue'

const router = useRouter()
const text = ref('')
const platform = ref('')
const phase = ref('')
const focused = ref(false)
const adding = ref(false)
const { data, loading, error, reload } = useResource(async signal => {
  const [contests, platforms] = await Promise.all([
    get<Contest[]>('/contests', signal),
    get<Platform[]>('/platforms', signal),
  ])
  return { contests, platforms }
})
const members = useResource(async signal => isCoach.value ? activeMembers(await get<Member[]>('/members', signal)) : [])
const scope: Record<string,string> = {
  nowcoder:'牛客周赛、小白月赛、练习赛、挑战赛',
  codeforces:'Codeforces Div 系列赛',
  luogu:'洛谷公开个人赛',
}
const sources = computed(() => data.value?.platforms.filter(p => p.discoverContests).map(p => scope[p.code] ?? p.name).join('、'))
const focusList = computed(() => data.value?.contests.filter(isCoach.value ? needsReview : myContest) ?? [])
const visible = computed(() => {
  const contests = focused.value ? focusList.value : data.value?.contests ?? []
  const now = Date.now()
  return contests.filter(c =>
    (!platform.value || c.platform === platform.value) &&
    (!phase.value || phase.value === currentPhase(c)) &&
    [c.title,c.externalKey,c.series].some(s => s?.toLowerCase().includes(text.value.toLowerCase())),
  ).sort((a,b) => {
    // Live and upcoming events first, then the most recently completed ones.
    const next = (c: Contest) => c.phase !== 'cancelled' && Date.parse(c.endsAt) > now
    if (next(a) !== next(b)) return next(a) ? -1 : 1
    return next(a) ? Date.parse(a.startsAt) - Date.parse(b.startsAt) : Date.parse(b.endsAt) - Date.parse(a.endsAt)
  })
})
const empty = computed(() => {
  if (focused.value && !focusList.value.length) return isCoach.value ? '当前没有需要核对的榜单。' : '有应到安排或已发布的个人成绩后，比赛会显示在这里。'
  if (data.value?.contests.length) return '没有找到符合条件的比赛。'
  return sources.value ? '暂无赛程，平台同步后的比赛会自动显示在这里。' : '暂无训练赛。'
})

function created(id: string) {
  adding.value = false
  void router.push('/contests/' + id)
}
</script>

<template>
  <div class="page-head">
    <h1>训练赛</h1>
    <div v-if="isCoach && members.data.value?.length && data" class="row">
      <span class="hint wide-only">VJudge 自办赛、队内赛或补录</span>
      <button class="button" @click="adding = true"><Plus />新建训练赛</button>
    </div>
  </div>
  <Feedback v-if="!data" :loading="loading" :error="error" @retry="reload" />
  <div v-else class="stack">
    <section v-if="sources" class="card pad">
      <div class="row heading"><CalendarSync class="green" /><h2>自动赛程</h2></div>
      <p class="hint">{{ sources }}自动同步。{{ isCoach ? '赛后按已核验账号匹配成绩，可单独设置应到名单。' : '只有教练指定的比赛需要点名，个人成绩在终榜确认后可见。' }}</p>
      <ContestFeeds v-if="isCoach" :platforms="data.platforms" @updated="reload" />
    </section>
    <p v-if="members.error.value" class="notice error row between">
      名册读取失败，暂时无法新建比赛。<button class="text-button" @click="members.reload">重试</button>
    </p>
    <div v-else-if="isCoach && !members.data.value?.length && !members.loading.value" class="notice row between">
      <span>添加队员后可安排校内赛、设置应到名单和核验平台账号。</span>
      <RouterLink class="text-button" to="/members">前往名册</RouterLink>
    </div>
    <section class="card">
      <div class="card-head">
        <div class="tabs">
          <button :aria-pressed="!focused" @click="focused = false">全部赛程</button>
          <button :aria-pressed="focused" @click="focused = true">{{ isCoach ? '待核榜单' : '我的参与' }} · {{ focusList.length }}</button>
        </div>
        <div class="row filters">
          <select v-model="platform" aria-label="比赛平台">
            <option value="">全部平台</option>
            <option v-for="p in data.platforms" :key="p.code" :value="p.code">{{ p.name }}</option>
          </select>
          <select v-model="phase" aria-label="比赛状态">
            <option value="">全部状态</option>
            <option value="live">进行中</option>
            <option v-for="(name,k) in phases" :key="k" :value="k">{{ name }}</option>
          </select>
          <label class="search"><Search /><input v-model.trim="text" type="search" placeholder="搜索名称、系列或编号" aria-label="搜索比赛"></label>
        </div>
      </div>
      <Feedback v-if="error" :error="error" @retry="reload" />
      <ContestTable v-if="visible.length" :items="visible" :platforms="data.platforms" />
      <Feedback v-else :empty="empty" />
    </section>
    <CreateContest v-if="adding && members.data.value" :members="members.data.value" :platforms="data.platforms" @created="created" @close="adding = false" />
  </div>
</template>
<style scoped>
.heading { margin-bottom: 5px }
.filters select { width: auto; max-width: 175px; font-size: 13px; height: 38px }
@media(max-width:680px) {
  .filters { width: 100% }
  .filters select { flex: 1; max-width: none }
  .filters .search { width: 100% }
}
</style>
