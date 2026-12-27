<script setup lang="ts">
import { computed, ref } from 'vue'
import { CheckCheck, Search, Undo2 } from '@lucide/vue'
import type { Member } from '../../api/types'
import { put } from '../../api/client'
import { memberName } from '../../shared/members'
import { notify, useAction } from '../../shared/state'
import Dialog from '../../components/Dialog.vue'
import { statuses, type Attendance, type ContestDetail } from './types'

const props = defineProps<{ detail: ContestDetail; members: Member[] }>()
const emit = defineEmits<{ close: []; saved: [] }>()
const { busy, error, run } = useAction()
const changes = ref<Record<string, Attendance['status']>>({})
const text = ref('')
const entries = computed(() => props.detail.attendance.map(a => ({
  memberId: a.memberId, name: memberName(props.members, a.memberId),
  original: a.status, status: changes.value[a.memberId] ?? a.status,
})))
const visible = computed(() => entries.value.filter(e => e.name.toLowerCase().includes(text.value.trim().toLowerCase())))
const dirty = computed(() => entries.value.filter(e => e.original !== e.status))
const save = () => run(async () => {
  const payload = dirty.value.map(({memberId,status}) => ({memberId,status}))
  if (!payload.length) return
  await put(`/contests/${props.detail.contest.id}/attendance`, {entries: payload})
  notify(`已更新 ${payload.length} 条出勤记录`)
  emit('saved')
})

function markPresent() {
  for (const e of visible.value) {
    if (e.status === 'unknown') changes.value[e.memberId] = 'present'
  }
}
</script>

<template>
  <Dialog title="训练赛点名" :caption="detail.contest.title" wide :busy="busy" @close="emit('close')">
    <form class="flow" @submit.prevent="save">
      <p class="hint">请按实际到场情况点名。已批准的请假从应到人数扣除，待核记录不自动算作缺席。</p>
      <div class="row between">
        <label class="search"><Search /><input v-model="text" aria-label="搜索点名队员" type="search" placeholder="姓名或队内编号"></label>
        <div class="row">
          <button type="button" class="button small" :disabled="busy || !visible.some(e => e.status === 'unknown')" @click="markPresent">
            <CheckCheck />{{ text ? '当前筛选' : '全部' }}待核项设为出席
          </button>
          <button type="button" class="button small" :disabled="busy || !dirty.length" @click="changes = {}"><Undo2 />还原</button>
        </div>
      </div>
      <div class="people">
        <p v-if="!visible.length" class="hint">未找到匹配的队员</p>
        <div v-for="a in visible" :key="a.memberId" class="person">
          <strong>{{ a.name }}</strong>
          <div class="options" :aria-label="a.name" role="group">
            <button v-for="(label,key) in statuses" :key="key" type="button" :class="key" :disabled="busy"
              :aria-pressed="a.status === key" @click="changes[a.memberId] = key">{{ label }}</button>
          </div>
        </div>
      </div>
      <p v-if="error" class="notice error" role="alert">{{ error }}</p>
      <div class="row between form-actions">
        <span class="hint">本次变更 {{ dirty.length }} 人，剩余待核 {{ entries.filter(e => e.status === 'unknown').length }} 人</span>
        <div class="actions">
          <button type="button" class="button" :disabled="busy" @click="emit('close')">取消</button>
          <button class="button main" :disabled="busy || !dirty.length">{{ busy ? '保存中' : '保存点名' }}</button>
        </div>
      </div>
    </form>
  </Dialog>
</template>

<style scoped>
.people { max-height: 47dvh; overflow-y: auto; padding: 3px }
.person { display: flex; align-items: center; justify-content: space-between; gap: 8px; padding: 10px 0 }
.person + .person { border-top: 1px solid var(--faint) }
.options { display: flex; gap: 3px; padding: 3px; border: 1px solid var(--line); border-radius: 9px }
.options button { padding: 6px 16px; font-size: 13px; white-space: nowrap; border-radius: 6px; color: var(--secondary) }
.options button:hover { background: var(--soft) }
.options .present[aria-pressed=true] { background: var(--mint); color: var(--green) }
.options .absent[aria-pressed=true] { background: var(--rose); color: var(--red) }
.options .excused[aria-pressed=true] { background: var(--sky); color: var(--blue) }
.options .unknown[aria-pressed=true] { background: var(--peach); color: var(--orange) }
@media(max-width:610px) {
  .person { display: grid }
  .options { width: fit-content }
  .options button { padding: 6px 13px }
}
</style>
