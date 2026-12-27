<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { get, post } from '../../api/client'
import type { Id, Member, Resource } from '../../api/types'
import Dialog from '../../components/Dialog.vue'
import Feedback from '../../components/Feedback.vue'
import MemberPicker from '../../components/MemberPicker.vue'
import { timestamp } from '../../shared/format'
import { notify, useAction, useResource } from '../../shared/state'
import { displayPhase, type Contest, type ContestDetail } from '../contests/types'

const props = defineProps<{ contests: Contest[]; members: Member[] }>()
const emit = defineEmits<{ close: []; created: [id: Id] }>()
const { busy, error, run } = useAction()
const title = ref('')
const minRounds = ref(3)
const rounds = ref<string[]>([])
const selected = ref<string[]>([])
const events = computed(() => props.contests.filter(c => c.kind !== 'virtual' && c.phase !== 'cancelled' && c.format === 'solo'))
const rosterCache = new Map<Id, Set<Id>>()
const { data, error: scopeError, loading, reload } = useResource(async signal => {
  if (!rounds.value.length) return []
  const ids = [...rounds.value]
  for (const id of ids) {
    if (rosterCache.has(id)) continue
    const { attendance } = await get<ContestDetail>('/contests/' + id, signal)
    rosterCache.set(id, new Set(attendance.map(a => a.memberId)))
  }
  return props.members.filter(m => ids.every(id => rosterCache.get(id)?.has(m.id)))
},[rounds])
watch(data, roster => {
  if (roster) selected.value = selected.value.filter(id => roster.some(m => m.id === id))
})

function create() {
  void run(async () => {
    if (rounds.value.length < minRounds.value) throw new Error('选择的场次未达到最低要求。')
    if (selected.value.length < 2) throw new Error('请至少选择两名候选人。')
    const result = await post<Resource>('/selections',{
      title:title.value,minRounds:minRounds.value,contestIds:rounds.value,memberIds:selected.value,
    })
    notify('选拔范围已锁定')
    emit('created',result.id)
  })
}
</script>

<template>
  <Dialog title="创建选拔批次" wide :busy="busy" @close="emit('close')">
    <form class="flow" @submit.prevent="create">
      <div class="field-row">
        <label class="field"><span>选拔名称</span><input v-model.trim="title" required maxlength="160" placeholder="如 秋季校队选拔"></label>
        <label class="field"><span>最少比赛场数</span><input v-model.number="minRounds" required type="number" min="1" max="100"></label>
      </div>
      <p class="hint">默认至少 3 场。须由同一组候选人参加所有指定个人赛，缺场成员会单列待核。</p>

      <div class="field-label">指定场次　已选 {{ rounds.length }} 场</div>
      <div v-if="events.length" class="events">
        <label v-for="event in events" :key="event.id" class="event">
          <input type="checkbox" :value="event.id" v-model="rounds">
          <span class="grow wrap">{{ event.title }}<small class="muted">{{ timestamp(event.startsAt) }}</small></span>
          <span class="tag">{{ displayPhase(event) }}</span>
        </label>
      </div>
      <p v-else class="notice">请先创建非虚拟的个人训练赛。</p>
      <template v-if="rounds.length">
        <Feedback v-if="loading || scopeError" :loading="loading" :error="scopeError" @retry="reload" />
        <MemberPicker v-else-if="data?.length" v-model="selected" :members="data" title="各场共同应到的候选人" />
        <p v-else class="notice warn">所有指定场次之间没有共同的在队成员，请重新选择场次。</p>
      </template>
      <p v-if="rounds.length && rounds.length < minRounds" class="notice warn">还需选择 {{ minRounds - rounds.length }} 场个人赛。</p>
      <p class="notice">创建后将锁定候选人和场次。正式发布前请核对名单、题单和终榜。</p>
      <p v-if="error" class="notice error" role="alert">{{ error }}</p>
      <div class="actions form-actions">
        <button type="button" class="button" :disabled="busy" @click="emit('close')">取消</button>
        <button class="button main" :disabled="busy || loading || !data || selected.length < 2 || rounds.length < minRounds">锁定并试算</button>
      </div>
    </form>
  </Dialog>
</template>

<style scoped>
.events { max-height: 218px; overflow-y: auto; padding-right: 5px }
.event { display: flex; gap: 11px; padding: 8px 6px; align-items: center; border-bottom: 1px solid var(--faint) }
.event small { margin-left: 14px }
.event:hover { background: var(--hover) }
@media(max-width:560px) { .event small { display: block; margin: 3px 0 0 } }
</style>
