<script setup lang="ts">
import { computed, onScopeDispose, ref } from 'vue'
import { ArrowRight, KeyRound, RefreshCw } from '@lucide/vue'
import { get, isAdmin, isCoach, isLeader, put, user } from '../../api/client'
import type { Platform } from '../../api/types'
import Dialog from '../../components/Dialog.vue'
import Feedback from '../../components/Feedback.vue'
import PlatformBadge from '../../components/PlatformBadge.vue'
import { timestamp } from '../../shared/format'
import { notify, useAction, useResource } from '../../shared/state'
import ContestFeeds from '../contests/ContestFeeds.vue'
import CollectionHistory from './CollectionHistory.vue'
import { sourceStatus, type Collector, type Collectors } from './collectors'

// A catalog outage must not prevent revoking an existing grant.
const {data,error,loading,reload} = useResource(signal => get<Collectors>('/collectors',signal))
const catalog = useResource(signal => get<Platform[]>('/platforms',signal))
const platforms = computed(() => catalog.data.value ?? [])
const platformName = (code: string) => platforms.value.find(p => p.code === code)?.name ?? code
function scope(code: string) {
  const p = platforms.value.find(item => item.code === code)
  if (!p && code === 'luogu') return '比赛榜单和可见的练习主页统计'
  if (p?.collectorPractice) return p.collectorStandings ? '比赛榜单和可见的练习主页统计' : '可见的练习主页统计'
  return '比赛榜单'
}
const own = (source: Collector) => isLeader.value && user.value?.id === source.memberId
const sources = computed(() => data.value?.sources.filter(s => own(s) || isAdmin.value || isCoach.value) ?? [])
const enabled = computed(() => sources.value.filter(s => s.enabled).length)
const ready = computed(() => sources.value.filter(s => s.enabled && s.ready).length)
const canRefresh = computed(() => (isCoach.value || isLeader.value) && platforms.value.some(p => p.discoverContests))
const selected = ref<Collector>()
const {busy,error:saveError,run} = useAction()

function canChange(source: Collector) {
  if (source.enabled) return isAdmin.value || own(source)
  return own(source) && source.verified && data.value?.platforms.includes(source.platform)
}

function refresh() {
  void reload()
  void catalog.reload()
}

// Read local receipts only. Do not trigger an OJ refresh or interrupt a grant dialog.
function refreshIfVisible() {
  if (!document.hidden && !loading.value && !busy.value && !selected.value) void reload()
}
const timer = window.setInterval(refreshIfVisible, 30_000)
document.addEventListener('visibilitychange', refreshIfVisible)
onScopeDispose(() => {
  window.clearInterval(timer)
  document.removeEventListener('visibilitychange', refreshIfVisible)
})

function open(source: Collector) {
  saveError.value = ''
  selected.value = source
}
function change() {
  const source = selected.value
  if (!source || !canChange(source)) return
  void run(async () => {
    await put('/collectors/' + source.accountId,{enabled:!source.enabled})
    selected.value = undefined
    notify(source.enabled ? '已撤销采集授权' : '已登记授权，请按授权编号完成服务端配置')
    await reload()
  })
}
</script>

<template>
  <div class="page-head">
    <h1>采集授权</h1>
    <button class="button" :disabled="loading || busy" @click="refresh"><RefreshCw />{{ loading ? '刷新中' : '刷新状态' }}</button>
  </div>
  <Feedback v-if="error || (!data && loading)" :error="error" :loading="loading" @retry="reload" />
  <div v-else-if="data" class="stack">
    <section class="card">
      <div class="card-head">
        <h2><KeyRound class="green" />{{ isLeader ? '我的采集授权' : '组长采集授权' }}</h2>
        <div class="row">
          <span class="mini">已授权 {{ enabled }} 个 · 已就绪 {{ ready }} 个</span>
          <RouterLink v-if="isLeader" to="/accounts" class="text-button">管理平台账号<ArrowRight /></RouterLink>
          <RouterLink v-else-if="isAdmin" to="/members" class="text-button">管理组长<ArrowRight /></RouterLink>
        </div>
      </div>
      <div class="flow pad-bottom">
        <p class="hint">
          仅组长本人可以授权已核验的账号。部署人员按授权编号在服务器配置专用文件后，校队服务可按以下范围采集。
          <template v-if="isAdmin">管理员可以撤销授权。</template>
          <template v-else-if="isCoach">教练可以查看状态和复核榜单。</template>
          <template v-else>可随时撤销授权。</template>
        </p>
        <div class="row" v-if="data.platforms.length">
          <span class="mini" v-for="code in data.platforms" :key="code"><strong>{{ platformName(code) }}</strong> · {{ scope(code) }}</span>
        </div>
        <p v-if="!data.configured && data.platforms.length" class="notice warn">服务端尚未完成授权配置。可以先登记授权，待部署人员完成配置后再采集。</p>
        <div v-if="catalog.error.value" class="notice warn row between">
          <span>暂时无法读取平台目录，授权管理仍可使用。</span>
          <button class="text-button" @click="catalog.reload">重试</button>
        </div>
      </div>
      <Feedback v-if="!sources.length" :empty="!data.platforms.length ? '当前没有支持授权采集的平台。' : isLeader ? '请先绑定支持采集的平台账号，并由教练核验归属。' : '暂无组长绑定支持采集的平台账号。'" />
      <div v-else class="table-scroll">
        <table class="responsive">
          <thead><tr>
            <th>{{ isLeader ? '本人平台账号' : '组长 / 平台' }}</th><th>授权编号</th><th>采集状态</th>
            <th>最近检查</th><th>最近成功</th><th v-if="!isCoach" class="right">操作</th>
          </tr></thead>
          <tbody>
            <tr v-for="s in sources" :key="s.accountId">
              <td>
                <div class="source">
                  <PlatformBadge :platform="s.platform" />
                  <div class="wrap" v-if="own(s)"><strong>{{ platformName(s.platform) }}</strong><p class="mini">{{ s.externalKey }}</p></div>
                  <div class="wrap" v-else><strong>{{ s.displayName }}</strong><p class="mini">{{ s.memberCode }} · {{ platformName(s.platform) }}</p></div>
                </div>
              </td>
              <td data-title="授权编号"><strong v-if="s.enabled && s.grantId">#{{ s.grantId }}</strong><span v-else>—</span></td>
              <td data-title="采集状态">
                <div class="wrap">
                  <span class="tag" :class="sourceStatus[s.status]?.tone">{{ sourceStatus[s.status]?.label ?? '状态未知' }}</span>
                  <p class="mini hint-text" v-if="s.status === 'limited' && s.platform === 'luogu'">部分榜单或练习统计不可见。</p>
                  <p class="mini hint-text" v-else-if="sourceStatus[s.status]?.hint">{{ sourceStatus[s.status].hint }}</p>
                </div>
              </td>
              <td data-title="最近检查">{{ timestamp(s.checkedAt) }}</td>
              <td data-title="最近成功">{{ timestamp(s.succeededAt) }}</td>
              <td v-if="!isCoach" class="action-cell">
                <button v-if="canChange(s)" class="button small" :class="s.enabled ? 'danger' : 'main'" :disabled="loading || busy" @click="open(s)">
                  {{ s.enabled ? '撤销授权' : '开启授权' }}
                </button>
                <span v-else class="mini">{{ !s.verified ? '待教练核验' : '由组长授权' }}</span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <section v-if="canRefresh" class="card pad">
      <h2>赛程刷新</h2>
      <p class="hint">每个平台每分钟可请求刷新一次。Codeforces 公开赛程与榜单无需账号授权。</p>
      <ContestFeeds v-if="!catalog.loading.value" :platforms="platforms" @updated="reload" />
    </section>

    <CollectionHistory :recent="data.recent" />
    <Dialog v-if="selected" :busy="busy" :title="selected.enabled ? '撤销采集授权' : '开启采集授权'"
      :caption="selected.displayName + ' · ' + platformName(selected.platform)" @close="selected = undefined">
      <div class="flow">
        <template v-if="selected.enabled">
          <p>撤销后，校队服务会停止使用此账号采集{{ scope(selected.platform) }}。平台账号绑定和历史记录保留。</p>
          <p class="notice warn">原授权编号及文件将失效。再次开启时，须按新的授权编号重新配置。</p>
        </template>
        <template v-else>
          <p>授权校队服务使用你的{{ platformName(selected.platform) }}账号 <strong>{{ selected.externalKey }}</strong> 读取{{ scope(selected.platform) }}，用于核对校队训练记录。</p>
          <p v-if="selected.platform === 'luogu'" class="hint">授权不包含逐条提交记录。主页统计仅供核对。</p>
          <p class="notice">确认后会生成授权编号。请交由部署人员在服务器上配置专用授权文件。可随时在此撤销。</p>
        </template>
        <p v-if="saveError" role="alert" class="notice error">{{ saveError }}</p>
        <div class="actions form-actions">
          <button class="button" :disabled="busy" @click="selected = undefined">取消</button>
          <button class="button" :class="selected.enabled ? 'danger' : 'main'" :disabled="busy" @click="change">
            {{ busy ? '正在保存' : selected.enabled ? '确认撤销' : '确认授权' }}
          </button>
        </div>
      </div>
    </Dialog>
  </div>
</template>

<style scoped>
.source { display: flex; align-items: center; gap: 10px; min-width: 0 }
.hint-text, h2 + .hint { margin-top: 4px }
.action-cell .button { margin-left: auto }
@media(min-width:821px) {
  td:first-child { width: 20% }
  td:nth-child(3) { width: 25% }
  td { font-size: 13px }
}
@media(max-width:820px) {
  .responsive td { font-size: 13px }
  .responsive td:nth-child(3) .wrap { text-align: right; max-width: 70% }
}
</style>
