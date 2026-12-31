<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRouter } from 'vue-router'
import { FileUp, Link2, Plus, Search, Users } from '@lucide/vue'
import { isAdmin, isCoach, get, post, patch, put, user } from '../../api/client'
import type { Member, Role } from '../../api/types'
import { notify, useResource, useAction } from '../../shared/state'
import { checkPassword, roles } from '../../shared/format'
import { matchesMember } from '../../shared/members'
import Dialog from '../../components/Dialog.vue'
import MemberAvatar from '../../components/MemberAvatar.vue'
import Feedback from '../../components/Feedback.vue'
import BatchEnrollment from './BatchEnrollment.vue'

const router = useRouter()
const enrolling = ref(false)
const { data, error, loading, reload } = useResource(signal => get<Member[]>('/members', signal))
const { busy, error: saveError, run } = useAction()
const text = ref('')
const filter = ref<'active'|'leaders'|'archived'>('active')
const visible = computed(() => (data.value ?? []).filter(m => isAdmin.value || m.role === 'member'))
const canLead = (m: Member) => m.role === 'member' && !m.archived
const leaders = computed(() => visible.value.filter(m => canLead(m) && m.isLeader))
const people = computed(() => {
  const group = filter.value === 'leaders' ? leaders.value : visible.value.filter(m => m.archived === (filter.value === 'archived'))
  return group.filter(m => matchesMember(m,text.value))
})
const empty = computed(() => {
  if (text.value) return '没有找到匹配的账号'
  if (filter.value === 'archived') return '没有已停用的账号'
  if (filter.value === 'leaders') return isAdmin.value ? '暂无组长。可从「使用中」为多名队员设置组长。' : '管理员尚未指定组长。'
  return '名册为空，请先添加队员。'
})

function enrolled(accounts: boolean) {
  enrolling.value = false
  filter.value = 'active'
  text.value = ''
  if (accounts) void router.push('/accounts')
  else void reload()
}

type Mode = 'create' | 'name' | 'password' | 'archive' | 'leader'
const mode = ref<Mode>()
const person = ref<Member>()
const code = ref('')
const name = ref('')
const password = ref('')
const role = ref<Role>('member')
const title = computed(() => {
  if (mode.value === 'name') return '修改姓名'
  if (mode.value === 'password') return '重置密码'
  if (mode.value === 'leader') return person.value?.isLeader ? '撤销组长' : '设为组长'
  if (mode.value === 'archive') return person.value?.archived ? '恢复账号' : '停用账号'
  return isAdmin.value ? '创建账号' : '添加队员'
})
function open(next: Mode, m?: Member) {
  person.value = m
  mode.value = next
  saveError.value = ''
  role.value = 'member'
  code.value = ''
  name.value = m?.displayName ?? ''
  password.value = ''
}
function close() {
  mode.value = undefined
  password.value = ''
}
function save() {
  void run(async () => {
    const current = person.value
    if (mode.value === 'password' || mode.value === 'create') checkPassword(password.value)
    if (mode.value === 'leader') {
      if (!isAdmin.value || !current || !canLead(current)) throw new Error('仅管理员可以为在队队员调整组长职责。')
      await put<Member>(`/members/${current.id}/leader`, {enabled: !current.isLeader})
    } else if (!current) {
      if (!code.value || !name.value) throw new Error('请填写队内编号和姓名。')
      await post<Member>('/members', {code: code.value, displayName: name.value, password: password.value, role: role.value})
      filter.value = 'active'
      text.value = ''
    } else {
      const body = mode.value === 'name' ? { displayName: name.value }
        : mode.value === 'password' ? { password: password.value } : { archived: !current.archived }
      await patch<Member>(`/members/${current.id}`, body)
    }
    notify(title.value + '成功')
    close()
    await reload()
  })
}
</script>

<template>
  <div class="page-head">
    <h1>{{ isAdmin ? '账号管理' : '队员名册' }}</h1>
    <div class="actions">
      <button v-if="isCoach" class="button" @click="enrolling = true"><FileUp />批量入队</button>
      <button class="button main" @click="open('create')"><Plus />{{ isAdmin ? '创建账号' : '添加队员' }}</button>
    </div>
  </div>
  <section class="card">
    <div class="card-head">
      <div class="tabs">
        <button :aria-pressed="filter === 'active'" @click="filter = 'active'">使用中</button>
        <button :aria-pressed="filter === 'leaders'" @click="filter = 'leaders'">组长 · {{ leaders.length }}</button>
        <button :aria-pressed="filter === 'archived'" @click="filter = 'archived'">已停用</button>
      </div>
      <label class="search"><Search /><input type="search" placeholder="搜索姓名或队内编号" aria-label="搜索姓名或队内编号" v-model="text"></label>
    </div>

    <Feedback v-if="loading || error" :loading="loading" :error="error" @retry="reload" />
    <Feedback v-else-if="!people.length" :empty="empty" />
    <template v-else>
      <div class="table-scroll">
        <table class="responsive">
          <thead><tr><th>姓名</th><th>队内编号</th><th v-if="isAdmin">角色</th><th>账号状态</th><th class="right">操作</th></tr></thead>
          <tbody>
            <tr v-for="m in people" :key="m.id">
              <td>
                <div class="row">
                  <MemberAvatar :member="m" /><strong>{{ m.displayName }}</strong>
                  <span v-if="m.id === user?.id" class="mini">本人</span>
                  <span v-if="canLead(m) && m.isLeader" class="tag info">组长</span>
                </div>
              </td>
              <td data-title="队内编号">{{ m.code }}</td>
              <td v-if="isAdmin" data-title="角色">{{ roles[m.role] }}</td>
              <td data-title="账号状态">
                <span v-if="m.archived" class="tag">已停用</span>
                <span v-else-if="m.mustChangePassword" class="tag warn">待改密</span>
                <span v-else class="tag ok">已启用</span>
              </td>
              <td class="action-cell">
                <div class="actions">
                  <template v-if="m.id === user?.id"><RouterLink class="text-button" to="/settings/password">修改密码</RouterLink></template>
                  <template v-else>
                    <RouterLink v-if="isCoach && !m.archived" :to="{ path:'/evaluation',query:{ member:m.id } }" class="text-button">个人评估</RouterLink>
                    <RouterLink v-if="isCoach && m.archived" :to="{ path:'/reports',query:{ member:m.id } }" class="text-button">历史报告</RouterLink>
                    <RouterLink v-if="isCoach && !m.archived" :to="{ path: '/accounts', query: { member: m.id } }" class="text-button"><Link2 />平台账号</RouterLink>
                    <button v-if="isAdmin && canLead(m)" class="text-button" @click="open('leader',m)">{{ m.isLeader ? '撤销组长' : '设为组长' }}</button>
                    <button v-if="!m.archived" class="text-button" @click="open('name', m)">编辑</button>
                    <button v-if="!m.archived" class="text-button" @click="open('password', m)">重置密码</button>
                    <button class="text-button" :class="{ danger: !m.archived }" @click="open('archive', m)">{{ m.archived ? '恢复' : '停用' }}</button>
                  </template>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <p class="hint row summary"><Users />共 {{ people.length }} 个账号</p>
    </template>
  </section>

  <BatchEnrollment v-if="enrolling && isCoach" @close="enrolling = false" @enrolled="enrolled" />
  <Dialog v-if="mode" :title="title" :caption="person && person.displayName + ' · ' + person.code" :busy="busy" @close="close">
    <form class="flow" @submit.prevent="save">
      <label v-if="mode === 'create'" class="field">
        <span>队内编号</span><input v-model.trim="code" required maxlength="64" autocomplete="off" placeholder="用于登录和成绩匹配">
      </label>
      <label v-if="mode === 'name' || mode === 'create'" class="field">
        <span>姓名</span><input v-model.trim="name" required maxlength="48" autocomplete="off">
      </label>
      <label v-if="isAdmin && mode === 'create'" class="field">
        <span>角色</span><select v-model="role"><option v-for="(label, key) in roles" :key="key" :value="key">{{ label }}</option></select>
      </label>
      <template v-if="mode === 'password' || mode === 'create'">
        <label class="field">
          <span>初始密码</span><input v-model="password" required type="password" autocomplete="new-password" placeholder="10 至 72 字节">
        </label>
        <p class="hint">请安全转交初始密码。此账号下次登录后须先更改密码。</p>
        <p v-if="mode === 'password' && person?.isLeader" class="notice warn">重置密码会撤销这名组长的采集授权。本人修改初始密码后，可重新授权。</p>
      </template>
      <template v-if="mode === 'leader'">
        <p v-if="person?.isLeader" class="notice warn">撤销后，这名队员的所有采集授权都会停用。再次担任组长时需重新授权，其他组长不受影响。</p>
        <p v-else class="notice">校队可同时设置多名组长。组长可以刷新赛程，并自行决定是否授权自己的平台账号用于服务端采集。</p>
        <p class="hint">队员身份和个人训练记录保留，仍只能查看本人的训练详情。刷新工作台即可看到变更。</p>
      </template>
      <p v-if="mode === 'archive'" class="notice" :class="{ warn: !person?.archived }">
        <template v-if="person?.archived">
          恢复后可重新登录，历史数据会保留。
          <template v-if="person.role === 'member'">原有平台绑定不会自动恢复，需要重新绑定并核验。原组长职责和采集授权也不会恢复。</template>
        </template>
        <template v-else>
          停用后该账号的所有登录会话将立即失效，历史数据会保留。
          <template v-if="person?.role === 'member'">所有平台绑定将停用，恢复账号后需要重新绑定并核验。</template>
          <template v-if="person?.isLeader">组长职责和采集授权同时撤销。</template>
        </template>
      </p>
      <div v-if="saveError" role="alert" class="notice error">{{ saveError }}</div>
      <div class="actions form-actions">
        <button class="button" type="button" :disabled="busy" @click="close">取消</button>
        <button class="button" :class="(mode === 'archive' && !person?.archived) || (mode === 'leader' && person?.isLeader) ? 'danger' : 'main'" :disabled="busy">{{ busy ? '正在保存' : title }}</button>
      </div>
    </form>
  </Dialog>
</template>

<style scoped>
.search { width: min(100%, 254px) }
td .actions { gap: 16px }
.summary { border-top: 1px solid var(--faint); padding: 12px var(--gutter) }
.summary svg { width: 16px }
@media (max-width:560px) {
  .search { width: 100% }
  td .actions { gap: 12px }
}
@media (max-width:350px) {
  .page-head .button svg { display: none }
}
</style>
