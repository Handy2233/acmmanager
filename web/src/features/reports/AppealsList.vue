<script setup lang="ts">
import { ref } from 'vue'
import { get, isCoach, post } from '../../api/client'
import type { Member } from '../../api/types'
import Dialog from '../../components/Dialog.vue'
import Feedback from '../../components/Feedback.vue'
import { timestamp } from '../../shared/format'
import { memberName } from '../../shared/members'
import { notify, useAction, useResource } from '../../shared/state'
import { appealKinds, type Appeal } from './types'

defineProps<{ people: Member[] }>()
const { data, loading, error, reload } = useResource(signal => get<Appeal[]>('/appeals',signal))
const { busy, error: saveError, run } = useAction()
const current = ref<Appeal>()
const resolution = ref('')
function target(item: Appeal) {
  if (item.kind === 'task') return '/training?task=' + item.objectId
  if (item.kind === 'growth') return '/reports/' + item.objectId
  return '/contests/' + item.objectId
}
function begin(a: Appeal) {
  resolution.value = ''
  saveError.value = ''
  current.value = a
}
function save() {
  void run(async () => {
    if (!current.value || !resolution.value.trim()) throw new Error('请填写处理结论。')
    await post('/appeals/' + current.value.id + '/resolve', {resolution:resolution.value.trim()})
    notify('已向队员回复处理结论')
    current.value = undefined
    await reload()
  })
}
</script>
<template>
  <section class="card">
    <div class="card-head"><h2>更正申请<span v-if="data?.length" class="badge">{{ data.length }}</span></h2>
      <span class="mini" v-if="data?.length">{{ data.filter(a => !a.resolvedAt).length }} 条待处理</span>
    </div>
    <Feedback v-if="loading || error" :loading="loading" :error="error" @retry="reload" />
    <Feedback v-else-if="!data?.length" :empty="isCoach ? '还没有收到更正申请。' : '暂无申请。可以从比赛、任务、成长报告或训练考核提交更正。'" />
    <article v-for="a in data" v-else :key="a.id" class="pad flow subsection">
      <div class="row between">
        <div class="row">
          <strong v-if="isCoach">{{ memberName(people,a.memberId) }}</strong>
          <span class="tag" :class="a.resolvedAt ? 'ok' : 'warn'">{{ a.resolvedAt ? '已处理' : '待处理' }}</span>
          <span class="mini">{{ timestamp(a.createdAt) }}</span>
        </div>
        <RouterLink :to="target(a)" class="text-button">{{ appealKinds[a.kind] }} #{{ a.objectId }}</RouterLink>
      </div>
      <p class="preline">{{ a.reason }}</p>
      <div class="notice" v-if="a.resolvedAt"><span class="mini">{{ a.resolvedBy }} · {{ timestamp(a.resolvedAt) }}</span><p class="preline">{{ a.resolution }}</p></div>
      <div v-else-if="isCoach" class="actions"><button class="button small" @click="begin(a)">填写处理结论</button></div>
    </article>
  </section>
  <Dialog v-if="current" title="回复更正申请" :caption="memberName(people,current.memberId)" :busy="busy" @close="current=undefined">
    <form class="flow" @submit.prevent="save">
      <p class="preline">{{ current.reason }}</p>
      <div class="notice warn">回复只会关闭申请。若需改动，请先修改原始记录，再重新发布受影响的报告。</div>
      <RouterLink :to="target(current)" class="text-button">核对{{ appealKinds[current.kind] }}</RouterLink>
      <label class="field"><span>处理结论</span><textarea rows="4" maxlength="1000" required v-model="resolution"></textarea></label>
      <p v-if="saveError" class="notice error" role="alert">{{ saveError }}</p>
      <div class="actions form-actions">
        <button type="button" class="button" :disabled="busy" @click="current=undefined">返回</button>
        <button class="button main" :disabled="busy || !resolution.trim()">回复并关闭</button>
      </div>
    </form>
  </Dialog>
</template>
