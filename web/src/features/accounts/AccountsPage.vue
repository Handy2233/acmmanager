<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Activity, FileUp, Link2, Plus, Search, ShieldCheck } from '@lucide/vue'
import { get, isCoach, isLeader, post, remove, user } from '../../api/client'
import type { Account, Platform, Resource } from '../../api/types'
import { notify, useAction, useResource } from '../../shared/state'
import { activeMembers, memberList, memberName } from '../../shared/members'
import { timestamp } from '../../shared/format'
import Feedback from '../../components/Feedback.vue'
import Dialog from '../../components/Dialog.vue'
import PlatformBadge from '../../components/PlatformBadge.vue'
import SyncButton from './SyncButton.vue'
import PracticeDetails from './PracticeDetails.vue'
import LuoguDevice from './LuoguDevice.vue'
import PracticeImport from './PracticeImport.vue'
import ExtensionDownload from './ExtensionDownload.vue'
import { defaultServer, luoguExtension } from './extension'

const route = useRoute()
const router = useRouter()
const member = ref('')
const query = ref('')
const onlyPending = ref(false)
watch(() => route.query.member, id => {
  member.value = isCoach.value && typeof id === 'string' ? id : ''
}, { immediate: true })
const { data, error, loading, reload } = useResource(async signal => {
  const [accounts, platforms, people] = await Promise.all([
    get<Account[]>('/accounts', signal), get<Platform[]>('/platforms', signal), memberList(signal),
  ])
  return { accounts, platforms, people }
})
const all = computed(() => data.value?.accounts.filter(a => isCoach.value || a.memberId === user.value?.id) ?? [])
const platforms = computed(() => data.value?.platforms ?? [])
const people = computed(() => activeMembers(data.value?.people ?? []))
const options = computed(() => platforms.value.filter(p => p.bindAccount))
const identity = (id: string) => memberName(data.value?.people ?? [], id)
const platformInfo = (code: string) => platforms.value.find(p => p.code === code)
const platformName = (code: string) => platformInfo(code)?.name ?? code
const pending = computed(() => all.value.filter(a => !a.verified).length)
const importing = ref(false)
const deviceAccount = ref<Account>()
const fromDevice = ref('')
function reviewDevice(csv: string) {
  deviceAccount.value = undefined
  fromDevice.value = csv
  importing.value = true
}
watch(importing, active => { if (!active) fromDevice.value = '' })
const canImport = computed(() => isCoach.value && !!platformInfo('luogu'))
const canAnalyze = (a: Account) => a.verified && (a.platform === 'luogu' || a.platform === 'codeforces')
const detail = computed(() => all.value.find(a => a.id === route.query.practice && canAnalyze(a)))
function viewPractice(id?: string) {
  importing.value = false
  void router.push({path:'/settings/accounts',query:{...route.query,practice:id}})
}
const filtered = computed(() => all.value.filter(a =>
  (!member.value || a.memberId === member.value) &&
  (!onlyPending.value || !a.verified) &&
  [a.externalKey, identity(a.memberId), platformName(a.platform)].some(s => s.toLowerCase().includes(query.value.trim().toLowerCase())),
))

const mode = ref<'bind'|'verify'|'remove'>()
const selected = ref<Account>()
const target = ref('')
const platform = ref('')
const key = ref('')
const { busy, error: saveError, run } = useAction()
const title = computed(() => mode.value === 'bind' ? '绑定平台账号' : mode.value === 'verify' ? '核验账号归属' : '解除绑定')

function open(action: typeof mode.value, account?: Account) {
  mode.value = action
  saveError.value = ''
  selected.value = account
  target.value = isCoach.value ? member.value : user.value?.id ?? ''
  key.value = ''
  platform.value = options.value[0]?.code ?? ''
}

function save() {
  void run(async () => {
    if (mode.value === 'bind') {
      if (!target.value || !key.value || !platform.value) throw new Error('请填写完整的绑定信息。')
      await post<Resource>(`/members/${target.value}/accounts`, {platform: platform.value, externalKey: key.value})
      member.value = ''
      onlyPending.value = false
      query.value = ''
      notify('绑定申请已提交，核验后生效。')
    } else if (selected.value) {
      const url = `/accounts/${selected.value.id}`
      if (mode.value === 'verify') await post<Resource>(url + '/verify')
      else await remove(url)
      notify(mode.value === 'verify' ? '账号已核验' : '已解除绑定')
    }
    mode.value = undefined
    await reload()
  })
}
</script>

<template>
  <template v-if="route.query.practice">
    <Feedback v-if="!data || error" :loading="loading" :error="error" @retry="reload" />
    <PracticeDetails v-else-if="detail" :key="detail.id" :account="detail" :platform="platformInfo(detail.platform)"
      :owner="identity(detail.memberId)" :can-import="canImport" @back="viewPractice()" @synced="reload" @import="importing = true" />
    <Feedback v-else empty="没有可查看的训练记录，请检查账号是否已核验或仍在绑定中。">
      <button class="text-button" @click="viewPractice()">返回平台账号</button>
    </Feedback>
  </template>
  <div v-else class="row between account-heading">
    <h2>{{ isCoach ? '队员平台账号' : '我的平台账号' }}</h2>
    <div class="row">
      <RouterLink v-if="isCoach" class="button" to="/operations"><Activity />采集状态</RouterLink>
      <RouterLink v-if="isLeader" class="button" to="/collectors"><ShieldCheck />采集授权</RouterLink>
      <button v-if="canImport" class="button" @click="importing = true"><FileUp />导入洛谷提交</button>
      <button v-if="options.length && people.length" class="button main" @click="open('bind')"><Plus />绑定账号</button>
    </div>
  </div>
  <div v-if="!route.query.practice" class="stack">
    <section class="card row between extension">
      <div class="extension-info">
        <PlatformBadge platform="luogu" />
        <div>
          <h3 class="row">洛谷训练记录插件 <span class="tag">v{{ luoguExtension.version }}</span></h3>
          <p class="hint">支持电脑端 Chrome 和 Edge，配对后记录本人的提交和评测结果。</p>
          <p v-if="defaultServer" class="mini">默认服务器 <strong>{{ defaultServer.origin }}</strong>，安装后可修改。</p>
          <p v-else class="mini amber">当前地址不受插件支持，将下载通用包。安装后请手动设置校队服务器。</p>
        </div>
      </div>
      <div class="row">
        <RouterLink class="button" :to="{name:'luogu-extension',query:route.query}">侧载教程</RouterLink>
        <ExtensionDownload @started="router.push({name:'luogu-extension',query:route.query})" />
      </div>
    </section>
    <div class="card">
      <div class="card-head">
        <div class="tabs">
          <button :aria-pressed="!onlyPending" @click="onlyPending = false">全部账号</button>
          <button :aria-pressed="onlyPending" @click="onlyPending = true">待核验 {{ pending }}</button>
        </div>
        <div v-if="isCoach" class="row filters">
          <select aria-label="筛选队员" v-model="member">
            <option value="">全部队员</option>
            <option v-for="m in people" :key="m.id" :value="m.id">{{ m.displayName }}（{{ m.code }}）</option>
          </select>
          <label class="search"><Search /><input v-model="query" aria-label="搜索账号或平台" placeholder="搜索账号或平台" type="search"></label>
        </div>
      </div>
      <Feedback v-if="loading || error" :loading="loading" :error="error" @retry="reload" />
      <Feedback v-else-if="!filtered.length" :empty="!people.length ? '请先添加队员。' : all.length ? '没有符合条件的账号' : '尚未绑定平台账号'">
        <RouterLink v-if="isCoach && !people.length" class="text-button" to="/members">前往名册</RouterLink>
      </Feedback>
      <div v-else class="table-scroll">
        <table class="responsive">
          <thead><tr><th v-if="isCoach">队员</th><th>平台</th><th>账号标识</th><th>核验状态</th><th>个人数据</th><th class="right">操作</th></tr></thead>
          <tbody>
            <tr v-for="a in filtered" :key="a.id">
              <td v-if="isCoach"><strong>{{ identity(a.memberId) }}</strong></td>
              <td data-title="平台"><div class="row"><PlatformBadge :platform="a.platform" />{{ platformName(a.platform) }}</div></td>
              <td data-title="账号标识"><strong>{{ a.externalKey }}</strong></td>
              <td data-title="核验状态"><span class="tag" :class="a.verified ? 'ok' : 'warn'">{{ a.verified ? '已核验' : '待核验' }}</span></td>
              <td data-title="个人数据">
                <span v-if="!a.verified" class="mini">核验后生效</span>
                <span v-else-if="a.platform === 'luogu'">{{ a.profileAt ? '主页更新于 ' + timestamp(a.profileAt) : platformInfo(a.platform)?.syncPractice ? '主页未同步' : '提交由教练导入' }}</span>
                <span v-else-if="a.coveredUntil" :title="'已覆盖自 ' + timestamp(a.coveredFrom)">提交覆盖至 {{ timestamp(a.coveredUntil) }}</span>
                <span v-else>{{ platformInfo(a.platform)?.syncSubmissions ? '未同步' : '未接入提交同步' }}</span>
              </td>
              <td class="action-cell">
                <div class="actions">
                  <button v-if="!a.verified && isCoach" class="text-button" @click="open('verify',a)">核验</button>
                  <button v-if="a.verified && a.platform==='luogu'" class="text-button" @click="deviceAccount=a">{{ isCoach ? '设备上报' : '记录插件' }}</button>
                  <button v-if="canAnalyze(a)" class="text-button" @click="viewPractice(a.id)">训练详情</button>
                  <SyncButton v-if="a.verified && (platformInfo(a.platform)?.syncSubmissions || platformInfo(a.platform)?.syncPractice)"
                    :account-id="a.id" :practice="platformInfo(a.platform)?.syncPractice" @synced="reload" />
                  <button class="text-button danger" @click="open('remove',a)">解绑</button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
    <section class="card pad flow">
      <h2 class="row"><Link2 />账号与数据来源</h2>
      <p class="hint">平台账号由教练核验后参与匹配。进入「训练详情」可按提交查看练习和首解记录。</p>
      <p v-if="platformInfo('luogu')" class="notice">洛谷主页统计仅供核对。逐条提交由教练导入校队自有或获准使用的训练数据，主页数量不计入首解和活跃天数。</p>
      <div class="row">
        <span v-for="p in platforms" :key="p.code" class="tag" :class="{ ok: p.syncSubmissions || p.syncPractice || p.syncStandings }">
          {{ p.name }} · {{ [p.syncSubmissions && '提交', p.syncPractice && '主页', p.syncStandings && '榜单'].filter(Boolean).join('和') || '人工核验' }}{{ p.syncSubmissions || p.syncPractice || p.syncStandings ? '同步' : '' }}
        </span>
      </div>
    </section>
  </div>
  <Dialog v-if="mode" :title="title" :busy="busy" @close="mode = undefined">
    <form class="flow" @submit.prevent="save">
      <template v-if="mode === 'bind'">
        <label v-if="isCoach" class="field">
          <span>队员</span>
          <select required v-model="target"><option value="">请选择队员</option><option v-for="m in people" :key="m.id" :value="m.id">{{ m.displayName }}（{{ m.code }}）</option></select>
        </label>
        <label class="field">
          <span>平台</span>
          <select v-model="platform" required><option v-for="p in options" :key="p.code" :value="p.code">{{ p.name }}</option></select>
        </label>
        <label class="field">
          <span>{{ ['nowcoder','luogu'].includes(platform) ? '数字 UID' : '用户名' }}</span>
          <input v-model.trim="key" required maxlength="100" placeholder="输入平台账号标识" autocomplete="off">
        </label>
        <p class="hint">请勿输入平台密码、Cookie 或其他凭证。</p>
      </template>
      <template v-else-if="selected">
        <p>{{ identity(selected.memberId) }} · {{ platformName(selected.platform) }}</p>
        <strong>{{ selected.externalKey }}</strong>
        <p v-if="mode === 'verify'" class="notice warn">请核实该账号确实由此队员使用，避免将成绩归属给其他人。</p>
        <p v-else class="notice warn">
          解绑后停止新的同步。已确认的历史记录将保留。
          <template v-if="(platformInfo(selected.platform)?.collectorStandings || platformInfo(selected.platform)?.collectorPractice) && people.some(m => m.id === selected?.memberId && m.isLeader)">
            此账号的采集授权也会失效，重新绑定后须由组长本人再次授权。
          </template>
        </p>
      </template>
      <div v-if="saveError" class="notice error" role="alert">{{ saveError }}</div>
      <div class="actions form-actions">
        <button type="button" class="button" :disabled="busy" @click="mode = undefined">取消</button>
        <button class="button" :class="mode === 'remove' ? 'danger' : 'main'" :disabled="busy">{{ busy ? '正在保存' : mode === 'bind' ? '提交申请' : mode === 'verify' ? '确认归属' : '确认解绑' }}</button>
      </div>
    </form>
  </Dialog>
  <LuoguDevice v-if="deviceAccount" :account="deviceAccount" @close="deviceAccount=undefined" @review="reviewDevice" />
  <PracticeImport v-if="importing && canImport" :initial-csv="fromDevice" @close="importing = false" @confirmed="reload" @open="viewPractice" />
</template>

<style scoped>
.account-heading { margin-bottom: 14px }
.extension { padding: 16px var(--gutter); gap: 14px }
.extension-info { display: flex; align-items: center; gap: 13px; min-width: 0 }
.extension-info p { margin-top: 3px; overflow-wrap: anywhere }
.extension-info .mark { width: 38px; height: 38px }
.extension-info .tag { padding: 2px 7px; font-weight: 500 }
.filters select, .search { width: 185px; height: 38px; font-size: 13px }
@media(max-width:560px) {
  .extension > .row { width: 100% }
  .extension > .row > :deep(.button) { flex: 1 }
  .filters { width: 100% }
  .filters select, .search { width: 100% }
}
</style>
