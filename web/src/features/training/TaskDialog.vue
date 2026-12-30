<script setup lang="ts">
import { computed, ref } from 'vue'
import { isCoach, post, put } from '../../api/client'
import { timestamp } from '../../shared/format'
import { notify, useAction } from '../../shared/state'
import Dialog from '../../components/Dialog.vue'
import SourceLink from '../../components/SourceLink.vue'
import AppealButton from '../reports/AppealButton.vue'
import { decisions, taskKinds, taskLabel, taskStyle, type Task } from './types'

const props = defineProps<{ task: Task; member: string; source: string; contest?: string; blocked: string }>()
const emit = defineEmits<{ close: []; saved: []; record: [] }>()
const { busy, error, run } = useAction()
const decision = ref<keyof typeof decisions>('on_time')
const claim = ref(props.task.claim || '')
const evidence = ref('')
const pending = computed(() => props.task.decision === 'unknown')
const opened = computed(() => Date.parse(props.task.opensAt) <= Date.now())
const due = computed(() => Date.parse(props.task.dueAt) <= Date.now())
const canClaim = computed(() => pending.value && opened.value && !isCoach.value)

function save() {
  void run(async () => {
    if (isCoach.value) {
      if (!evidence.value.trim()) throw new Error('请填写核验依据。')
      await put(`/tasks/${props.task.id}/decision`, {
        decision:pending.value ? decision.value : 'unknown', evidence:evidence.value.trim(),
      })
      notify(pending.value ? '已保存核验结论' : '已重新打开该任务')
    } else {
      if (!claim.value.trim()) throw new Error('请填写完成说明。')
      await post(`/tasks/${props.task.id}/claim`,{claim:claim.value.trim()})
      notify('完成说明已提交，等待教练复核。')
    }
    emit('saved')
  })
}
</script>

<template>
  <Dialog :title="task.name" :caption="member + ' · ' + taskKinds[task.kind]" :busy="busy" @close="emit('close')">
    <form class="flow" @submit.prevent="save">
      <div class="row">
        <span class="tag" :class="taskStyle(task)">{{ taskLabel(task) }}</span>
        <span class="hint wrap">{{ source }} · {{ contest && task.platform === 'local' ? '任务 #' + task.id : task.externalKey }}</span>
        <SourceLink :source="task" />
      </div>
      <p v-if="task.topics.length || task.band" class="hint">{{ [task.band,...task.topics].filter(Boolean).join(' / ') }}</p>
      <p v-if="contest" class="hint">原比赛　{{ contest }}</p>
      <div class="hint">开始　{{ timestamp(task.opensAt) }}<br>截止　{{ timestamp(task.dueAt) }}</div>
      <div v-if="task.verifiedACAt" class="notice ok">已核验的窗口内首次 AC　{{ timestamp(task.verifiedACAt) }}</div>
      <div v-if="task.claimedAt" class="notice"><span class="mini">登记于 {{ timestamp(task.claimedAt) }}</span><p class="preline">{{ task.claim }}</p></div>
      <div v-if="task.evidence" class="notice"><span class="mini">教练核验依据</span><p class="preline">{{ task.evidence }}</p></div>
      <p v-if="blocked" class="notice warn">{{ blocked }}，暂时不能提交或核验此任务。</p>
      <template v-else-if="isCoach">
        <label v-if="pending" class="field">
          <span>核验结论</span>
          <select v-model="decision" required>
            <option value="on_time" :disabled="!opened">按期完成</option>
            <option value="late" :disabled="!due">迟交</option>
            <option value="missed" :disabled="!due">未交</option>
            <option value="excused">豁免</option>
          </select>
        </label>
        <p v-else class="notice warn">需要更正时，请先填写原因并重新打开。原结论将退回待核。</p>
        <label class="field"><span>{{ pending ? '核验依据' : '重新打开的原因' }}</span>
          <textarea rows="3" required v-model="evidence" maxlength="500" placeholder="请说明如何核实完成时间和结果"></textarea>
        </label>
        <p class="hint">登记时间不代表实际完成时间。无法确认时可直接关闭，保留原状态。</p>
      </template>
      <label class="field" v-else-if="canClaim">
        <span>完成说明</span>
        <textarea rows="4" v-model="claim" required maxlength="1000" placeholder="填写完成情况、思路及可复核的凭证"></textarea>
      </label>
      <p v-if="error" class="notice error" role="alert">{{ error }}</p>
      <AppealButton :targets="[{kind:'task',id:task.id,name:task.name}]" label="申请更正任务" />
      <div class="actions form-actions">
        <button type="button" class="button" :disabled="busy" @click="emit('close')">关闭</button>
        <button type="button" class="button" v-if="!isCoach && !blocked && opened" :disabled="busy" @click="emit('record')">写小结</button>
        <button v-if="(canClaim || isCoach) && !blocked" class="button main"
          :disabled="busy || (pending && isCoach && decision === 'on_time' && !opened)">
          {{ busy ? '正在保存' : isCoach ? (pending ? '保存核验' : '重新打开') : '提交说明' }}
        </button>
      </div>
    </form>
  </Dialog>
</template>
