<script setup lang="ts">
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import { FileCheck2 } from '@lucide/vue'
import { post } from '../../api/client'
import type { Resource } from '../../api/types'
import Dialog from '../../components/Dialog.vue'
import { notify, useAction } from '../../shared/state'
import { rangeText } from '../evaluation/types'
import { purposes, type PublishTarget } from './types'

const props = defineProps<{ target: PublishTarget; name:string; disabled?: boolean }>()
const router = useRouter()
const open = ref(false)
const note = ref('')
const { busy, error, run } = useAction()

function start() {
  note.value = ''
  error.value = ''
  open.value = true
}

function publish() {
  void run(async () => {
    const report = await post<Resource>('/reports',{...props.target,note:note.value.trim()})
    open.value = false
    notify('报告已发布至档案')
    await router.push('/reports/' + report.id)
  })
}
</script>
<template>
  <button class="button main" :disabled="disabled" type="button" @click="start"><FileCheck2 />发布报告</button>
  <Dialog v-if="open" :title="'发布' + purposes[target.purpose] + '报告'" :caption="name" :busy="busy" @close="open = false">
    <form class="flow" @submit.prevent="publish">
      <p v-if="target.purpose === 'selection'" class="hint">选拔批次 #{{ target.selectionId }} · 仅教练可见</p>
      <p v-else class="hint">{{ rangeText(target) }} · 本人和教练可见</p>
      <p v-if="target.purpose === 'growth'" class="hint">个人成长报告同时保存本期竞赛表现、难度权重和逐场明细。</p>
      <p class="notice">发布时按最新数据计算并保留当时的结果。重复发布会生成新版本，原报告将继续保留。</p>
      <label class="field"><span>发布备注（修订时必填）</span>
        <textarea v-model="note" rows="4" maxlength="1000" placeholder="说明发布依据或本次修订原因"></textarea>
      </label>
      <p v-if="error" class="notice error" role="alert">{{ error }}</p>
      <div class="actions form-actions">
        <button type="button" class="button" :disabled="busy" @click="open = false">取消</button>
        <button class="button main" :disabled="busy">{{ busy?'正在发布':'确认发布' }}</button>
      </div>
    </form>
  </Dialog>
</template>
