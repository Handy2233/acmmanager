<script setup lang="ts">
import { computed, ref } from 'vue'
import { put } from '../../api/client'
import type { Member } from '../../api/types'
import Dialog from '../../components/Dialog.vue'
import MemberPicker from '../../components/MemberPicker.vue'
import { memberName } from '../../shared/members'
import { notify, useAction } from '../../shared/state'
import type { ContestDetail } from './types'

const props = defineProps<{ detail: ContestDetail; members: Member[] }>()
const emit = defineEmits<{ close: []; saved: [] }>()
const { busy, error, run } = useAction()
const existing = new Set(props.detail.attendance.map(a => a.memberId))
const results = new Set(props.detail.results.map(r => r.memberId))
const fixed = new Set(props.detail.attendance
  .filter(a => a.status !== 'unknown' || results.has(a.memberId)).map(a => a.memberId))
const available = props.members.filter(m => !fixed.has(m.id) && (existing.has(m.id) || (m.role === 'member' && !m.archived)))
const selected = ref([...existing].filter(id => !fixed.has(id)))
const ids = computed(() => [...fixed,...selected.value])
const dirty = computed(() => ids.value.length !== existing.size || ids.value.some(id => !existing.has(id)))

function save() {
  void run(async () => {
    await put('/contests/' + props.detail.contest.id + '/roster', {memberIds:ids.value})
    notify('应到名单已更新')
    emit('saved')
  })
}
</script>

<template>
  <Dialog title="设置应到名单" :caption="detail.contest.title" :busy="busy" wide @close="emit('close')">
    <form class="flow" @submit.prevent="save">
      <p class="hint">只给需要考勤的队员点名。未列入名单的队员仍可匹配成绩。定榜后不能调整名单。</p>
      <p v-if="fixed.size" class="notice">已有点名或成绩，保留在原名单中　{{ [...fixed].map(id => memberName(members,id)).join('、') }}</p>
      <MemberPicker v-if="available.length" v-model="selected" :members="available" title="可调整队员" />
      <p v-if="dirty && !ids.length" class="notice warn">保存后将清空本场的应到名单，不再要求点名。</p>
      <p v-if="error" class="notice error" role="alert">{{ error }}</p>
      <div class="row between form-actions">
        <span class="hint">名单共 {{ ids.length }} 人</span>
        <div class="actions">
          <button type="button" class="button" :disabled="busy" @click="emit('close')">取消</button>
          <button class="button main" :disabled="busy || !dirty">{{ busy ? '保存中' : '保存名单' }}</button>
        </div>
      </div>
    </form>
  </Dialog>
</template>
