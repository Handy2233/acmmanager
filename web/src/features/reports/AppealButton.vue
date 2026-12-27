<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRouter } from 'vue-router'
import { post, get, isMember } from '../../api/client'
import Dialog from '../../components/Dialog.vue'
import { notify, useAction } from '../../shared/state'
import { timestamp } from '../../shared/format'
import type { Period } from '../evaluation/types'
import type { Contest } from '../contests/types'
import type { Task } from '../training/types'
import { appealKinds, type AppealKind } from './types'

interface Target { kind:AppealKind; id:string; name:string }
const props = defineProps<{ targets?: Target[]; period?: Period; label?: string }>()
const router = useRouter()
const { busy, error, run } = useAction()
const open = ref(false)
const reason = ref('')
const options = ref<Target[]>([])
const choice = ref(0)
const target = computed(() => options.value[choice.value])

function start() {
  open.value = true
  reason.value = ''
  choice.value = 0
  options.value = props.targets ?? []
  void run(async () => {
    const range = props.period
    if (!range) return
    const [contests,tasks] = await Promise.all([get<Contest[]>('/contests'),get<Task[]>('/tasks')])
    const inPeriod = (s:string) => {
      const day = timestamp(s).slice(0,10)
      return Date.parse(s) <= Date.now() && day >= range.from && day < range.until
    }
    const cancelled = new Set(contests.filter(c => c.phase==='cancelled').map(c=>c.id))
    for (const c of contests) {
      if (c.phase !== 'cancelled' && c.myAttendance && inPeriod(c.endsAt)) {
        options.value.push({kind:'contest',id:c.id,name:c.title})
      }
    }
    for (const t of tasks) {
      if (inPeriod(t.dueAt) && (!t.contestId || !cancelled.has(t.contestId))) {
        options.value.push({kind:'task',id:t.id,name:t.name + ' · ' + timestamp(t.dueAt)})
      }
    }
  })
}

function submit() {
  void run(async () => {
    const current = target.value
    if (!current || !reason.value.trim()) throw new Error('请选择记录并填写理由。')
    await post('/appeals',{kind:current.kind,objectId:current.id,reason:reason.value.trim()})
    open.value = false
    notify('申请已提交，请在档案中查看进度。')
    await router.push('/reports?tab=appeals')
  })
}
</script>
<template>
  <button v-if="isMember" type="button" class="text-button" @click="start">{{ label || '申请更正' }}</button>
  <Teleport to="body">
    <Dialog v-if="open" title="申请更正" :busy="busy" @close="open=false">
      <form class="flow" @submit.prevent="submit">
        <label v-if="options.length" class="field">
          <span>更正对象</span>
          <select v-model="choice" :disabled="busy">
            <option v-for="(t,i) in options" :key="t.kind+t.id" :value="i">{{ appealKinds[t.kind] }} · {{ t.name }}</option>
          </select>
        </label>
        <p v-else class="hint">{{ busy ? '正在读取本期记录' : '没有可更正的记录。' }}</p>
        <template v-if="target">
          <label class="field">
            <span>更正理由</span>
            <textarea v-model="reason" maxlength="1000" required rows="4" placeholder="描述有误的记录、实际情况及可核实的依据"></textarea>
          </label>
          <p class="hint">申请提交后由教练复核。已发布报告将保留原版本。</p>
        </template>
        <p v-if="error" class="notice error" role="alert">{{ error }}</p>
        <div class="actions form-actions">
          <button type="button" class="button" :disabled="busy" @click="open=false">取消</button>
          <button class="button main" :disabled="busy || !target || !reason.trim()">提交申请</button>
        </div>
      </form>
    </Dialog>
  </Teleport>
</template>
