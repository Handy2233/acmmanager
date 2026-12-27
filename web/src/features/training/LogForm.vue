<script setup lang="ts">
import { computed, ref } from 'vue'
import type { Platform } from '../../api/types'
import { get, post } from '../../api/client'
import Dialog from '../../components/Dialog.vue'
import Feedback from '../../components/Feedback.vue'
import { notify, useAction, useResource } from '../../shared/state'
import { today } from '../../shared/format'
import type { ContestDetail, Problem } from '../contests/types'
import type { Task, TrainingLog } from './types'

const props = defineProps<{ platforms: Platform[]; contestId?: string; origin?: Task | TrainingLog }>()
const emit = defineEmits<{ close: []; saved: [] }>()
const editing = computed(() => props.origin && 'practicedOn' in props.origin ? props.origin : null)
const platform = ref(props.origin?.platform ?? props.platforms.find(p => p.code === 'luogu')?.code ?? props.platforms[0]?.code ?? '')
const key = ref(props.origin?.externalKey ?? '')
const name = ref(props.origin?.name ?? '')
const practicedOn = ref(editing.value?.practicedOn ?? today())
const outcome = ref<TrainingLog['outcome']>(editing.value?.outcome ?? 'solved')
const note = ref(editing.value?.note ?? '')
const { busy, error, run } = useAction()
const { data: contest, loading, error: loadError, reload } = useResource(signal =>
  props.contestId ? get<ContestDetail>('/contests/' + props.contestId, signal) : Promise.resolve(null),
)

function fillProblem(p: Problem) {
  platform.value = p.platform
  key.value = p.externalKey
  name.value = p.name
}
function save() {
  void run(async () => {
    if (!name.value || !key.value) throw new Error('请填写题目名称和题号。')
    await post('/logs',{ name:name.value, platform:platform.value, externalKey:key.value, practicedOn:practicedOn.value, outcome:outcome.value, note:note.value.trim() })
    notify('小结已保存，等待教练复核。')
    emit('saved')
  })
}
</script>

<template>
  <Dialog :title="editing ? '补充小结' : '写训练小结'" :caption="contest?.contest.title" :busy="busy" @close="emit('close')">
    <form class="flow" @submit.prevent="save">
      <Feedback v-if="loading || loadError" :loading="loading" :error="loadError" @retry="reload" />
      <div v-else-if="contest?.problems.length" class="flow">
        <div class="field-label">从本场题单选择</div>
        <div class="tabs">
          <button type="button" v-for="p in contest.problems" :key="p.id" :title="p.name"
            :aria-pressed="platform === p.platform && key === p.externalKey" @click="fillProblem(p)">{{ p.label }}</button>
        </div>
      </div>
      <div class="field-row">
        <label class="field"><span>平台</span>
          <select v-model="platform" required :disabled="!!editing">
            <option v-for="p in platforms" :key="p.code" :value="p.code">{{ p.name }}</option>
          </select>
        </label>
        <label class="field"><span>平台题号</span>
          <input v-model.trim="key" maxlength="160" required :readonly="!!editing" :placeholder="platform === 'codeforces' ? '如 123A' : '请输入原题编号'">
        </label>
      </div>
      <label class="field"><span>题目名称</span><input v-model.trim="name" required maxlength="160" :readonly="!!editing"></label>
      <div class="field-row">
        <label class="field"><span>训练日期</span><input type="date" required v-model="practicedOn" :max="today()" :readonly="!!editing"></label>
        <label class="field"><span>完成情况</span>
          <select v-model="outcome"><option value="solved">已通过</option><option value="attempted">尝试未过</option></select>
        </label>
      </div>
      <label class="field"><span>思路与卡点</span><textarea rows="4" v-model="note" maxlength="2000" placeholder="记录解题思路、错误原因或下次练习计划"></textarea></label>
      <p class="hint">同一题同一天保留一份小结，再次保存会更新待核记录。教练复核后会计入个人训练统计。</p>
      <p v-if="error" class="notice error" role="alert">{{ error }}</p>
      <div class="actions form-actions">
        <button type="button" class="button" :disabled="busy" @click="emit('close')">取消</button>
        <button class="button main" :disabled="busy || loading">保存小结</button>
      </div>
    </form>
  </Dialog>
</template>
