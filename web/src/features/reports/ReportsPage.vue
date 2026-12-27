<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { get, isCoach } from '../../api/client'
import Feedback from '../../components/Feedback.vue'
import { activeMembers, memberList, memberName } from '../../shared/members'
import { timestamp } from '../../shared/format'
import { useResource } from '../../shared/state'
import { rangeText } from '../evaluation/types'
import { purposes, type Report } from './types'
import AppealsList from './AppealsList.vue'
import AuditList from './AuditList.vue'
import WeeklyReports from './WeeklyReports.vue'

const route = useRoute()
const tab = computed(() => {
  const value = route.query.tab
  if (isCoach.value && (value === 'audit' || value === 'weekly')) return value
  return value === 'appeals' ? value : 'reports'
})
const purpose = ref('')
const member = ref('')
watch(() => route.query.member, id => {
  member.value = isCoach.value && typeof id === 'string' ? id : ''
}, { immediate: true })
const people = useResource(memberList)
const team = computed(() => activeMembers(people.data.value ?? []))
const { data, loading, error, reload } = useResource(signal =>
  tab.value === 'reports' ? get<Report[]>('/reports',signal) : Promise.resolve([]),
  [tab],
)
const visible = computed(() => (data.value ?? []).filter(r =>
  (!purpose.value || r.purpose === purpose.value) && (!member.value || r.memberId === member.value),
))
</script>
<template>
  <div class="page-head">
    <h1>训练档案</h1>
    <div class="tabs">
      <RouterLink to="/reports" :class="{active:tab==='reports'}">已发布报告</RouterLink>
      <RouterLink v-if="isCoach" to="/reports?tab=weekly" :class="{active:tab==='weekly'}">团队周报</RouterLink>
      <RouterLink to="/reports?tab=appeals" :class="{active:tab==='appeals'}">更正申请</RouterLink>
      <RouterLink to="/reports?tab=audit" :class="{active:tab==='audit'}" v-if="isCoach">操作记录</RouterLink>
    </div>
  </div>
  <AuditList v-if="tab === 'audit' && isCoach" />
  <Feedback v-else-if="people.loading.value || people.error.value" :loading="people.loading.value" :error="people.error.value" @retry="people.reload" />
  <AppealsList v-else-if="tab === 'appeals'" :people="people.data.value ?? []" />
  <WeeklyReports v-else-if="tab === 'weekly' && isCoach" :members="team" />
  <section class="card" v-else>
    <div class="card-head">
      <h2>历史报告<span class="badge">{{ visible.length }}</span></h2>
      <div class="row">
        <select v-if="isCoach" v-model="member" aria-label="队员报告">
          <option value="">全部对象</option>
          <option v-for="m in people.data.value" :key="m.id" :value="m.id">{{ m.displayName }} · {{ m.code }}</option>
        </select>
        <select aria-label="报告类型" v-model="purpose">
          <option value="">全部报告</option>
          <option value="growth">个人成长</option><option value="assessment">训练考核</option><option v-if="isCoach" value="selection">选拔试算</option>
        </select>
      </div>
    </div>
    <Feedback v-if="loading || error" :loading="loading" :error="error" @retry="reload" />
    <Feedback v-else-if="!visible.length" :empty="isCoach ? '暂无匹配报告。可从个人评估或选拔批次发布。' : '暂无匹配报告。教练发布后可在这里查看。'" />
    <div class="table-scroll" v-else>
      <table class="responsive">
        <thead><tr><th>报告</th><th>对象</th><th>统计范围</th><th>版本</th><th>发布时间</th><th>发布人</th><th>详情</th></tr></thead>
        <tbody>
          <tr v-for="r in visible" :key="r.id">
            <td><strong>{{ purposes[r.purpose] }} #{{ r.id }}</strong></td>
            <td data-title="对象">{{ r.memberId ? memberName(people.data.value ?? [],r.memberId) : '选拔批次 #' + r.selectionId }}</td>
            <td data-title="统计范围">{{ r.from && r.until ? rangeText({from:r.from,until:r.until}) : '指定场次' }}</td>
            <td data-title="版本">v{{ r.revision }}</td>
            <td data-title="发布时间">{{ timestamp(r.asOf) }}</td>
            <td data-title="发布人">{{ r.publishedBy }}</td>
            <td class="action-cell"><RouterLink :to="'/reports/' + r.id" class="text-button">查看报告</RouterLink></td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>
</template>
<style scoped>
select { width: auto; max-width: 192px; font-size: 13px }
.tabs { background: var(--card); border: 1px solid var(--line); border-radius: 10px; padding: 4px }
@media(max-width:420px) {
  .tabs:has(a:nth-child(4)) { width: 100%; display: grid; grid-template-columns: repeat(2,minmax(0,1fr)); text-align: center }
}
</style>
