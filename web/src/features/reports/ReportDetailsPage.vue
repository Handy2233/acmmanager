<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import { ArrowLeft, ArrowRight } from '@lucide/vue'
import { get, isCoach } from '../../api/client'
import Feedback from '../../components/Feedback.vue'
import { memberList, memberName } from '../../shared/members'
import { timestamp } from '../../shared/format'
import { useResource } from '../../shared/state'
import { rangeText } from '../evaluation/types'
import PerformancePanel from '../evaluation/PerformancePanel.vue'
import GrowthDetails from '../evaluation/GrowthDetails.vue'
import AssessmentDetails from '../evaluation/AssessmentDetails.vue'
import SelectionTable from '../selection/SelectionTable.vue'
import AppealButton from './AppealButton.vue'
import { purposes, type Published } from './types'

const id = String(useRoute().params.id)
const { data, error, loading, reload } = useResource(signal => get<Published>('/reports/'+id,signal))
const people = useResource(memberList)
const who = computed(() => data.value?.memberId ? memberName(people.data.value ?? [], data.value.memberId) : data.value?.data && data.value.purpose === 'selection' ? data.value.data.title : '')
const period = computed(() => data.value?.from && data.value.until ? {from:data.value.from, until:data.value.until} : undefined)
const live = computed(() => {
  const r=data.value
  if (!r) return
  if (r.purpose === 'selection') return {path:'/selections',query:{id:r.selectionId}}
  if (isCoach.value && !people.data.value?.some(m => m.id === r.memberId && !m.archived)) return
  return {path:'/evaluation',query:{...period.value,tab:r.purpose,member:isCoach.value?r.memberId:undefined}}
})
</script>
<template>
  <div class="page-head">
    <RouterLink class="text-button" to="/reports"><ArrowLeft />返回档案</RouterLink>
    <RouterLink v-if="live" :to="live" class="text-button">查看当前数据<ArrowRight /></RouterLink>
  </div>
  <Feedback v-if="loading || error" :loading="loading" :error="error" @retry="reload" />
  <div v-else-if="data" class="stack">
    <section class="card pad flow">
      <div class="row between">
        <h1>{{ purposes[data.purpose] }}报告 #{{ data.id }}</h1>
        <span class="tag ok">第 {{ data.revision }} 版</span>
      </div>
      <div class="row">
        <strong>{{ who }}</strong>
        <span v-if="period">{{ rangeText(period) }}</span>
      </div>
      <p class="hint">由 {{ data.publishedBy }} 发布于 {{ timestamp(data.asOf) }}。保留发布时的数值，后续更正单独生成新版本。</p>
      <p class="notice preline" v-if="data.note">{{ data.note }}</p>
      <AppealButton v-if="data.purpose === 'growth'" :targets="[{kind:'growth',id:data.id,name:'成长报告 #' + data.id}]" />
      <AppealButton v-if="data.purpose === 'assessment' && period" :period="period" label="申请更正考核记录" />
    </section>
    <template v-if="data.purpose === 'growth'">
      <PerformancePanel v-if="data.data.performance" :report="data.data.performance" historical />
      <GrowthDetails :growth="data.data" />
    </template>
    <AssessmentDetails v-else-if="data.purpose === 'assessment'" :assessment="data.data" historical />
    <SelectionTable v-else :summary="data.data" historical />
  </div>
</template>
