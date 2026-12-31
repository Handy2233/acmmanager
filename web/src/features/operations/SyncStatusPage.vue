<script setup lang="ts">
import { computed } from 'vue'
import { Activity, AlertCircle, ArrowRight, CalendarDays, CheckCircle2, ListChecks, RefreshCw, ShieldCheck, Users } from '@lucide/vue'
import { get, isCoach } from '../../api/client'
import { timestamp } from '../../shared/format'
import { useResource } from '../../shared/state'
import Feedback from '../../components/Feedback.vue'
import PlatformBadge from '../../components/PlatformBadge.vue'

interface PlatformStatus {
  platform: string
  name: string
  canDiscover: boolean
  canSyncAccounts: boolean
  canSyncStandings: boolean
  accountIntervalSeconds: number
  contestIntervalSeconds: number
  verifiedAccounts: number
  pendingAccounts: number
  coveredAccounts: number
  delayedAccounts: number
  lastAccountSuccess: string | null
  lastCalendarSuccess: string | null
  calendarError: string
  calendarEvents: number
  boardsReady: number
  boardsFailed: number
  queued: number
  running: number
  failed24h: number
  lastFailure: string
  lastFailureAt: string | null
}

type Report = {asOf: string; platforms: PlatformStatus[]}

const {data,loading,error,reload} = useResource(signal => get<Report>('/operations/sync',signal))
const platforms = computed(() => (data.value?.platforms ?? [])
  .filter(p => p.platform !== 'local')
  .sort((a,b) => Number(b.canDiscover) - Number(a.canDiscover) || Number(b.canSyncStandings) - Number(a.canSyncStandings)))
const total = (select: (p: PlatformStatus) => number) => platforms.value.reduce((n,p) => n + select(p),0)
const queue = computed(() => total(p => p.running + p.queued))
function calendarDelayed(p: PlatformStatus) {
  return data.value && p.contestIntervalSeconds > 0 && p.lastCalendarSuccess &&
    Date.parse(data.value.asOf) - Date.parse(p.lastCalendarSuccess) > p.contestIntervalSeconds * 2000
}
const warnings = computed(() => platforms.value.filter(p =>
  p.calendarError || calendarDelayed(p) || p.boardsFailed || p.delayedAccounts || p.failed24h,
))
const interval = (seconds: number) => {
  if (!seconds) return '仅手动'
  if (seconds % 3600 === 0) return '每 ' + seconds/3600 + ' 小时'
  if (seconds % 60 === 0) return '每 ' + seconds/60 + ' 分钟'
  return '每 ' + seconds + ' 秒'
}
function state(p: PlatformStatus) {
  if (warnings.value.includes(p)) return '需核对'
  if (!p.canDiscover && !p.canSyncAccounts && !p.canSyncStandings) return '人工核验'
  if (p.running) return '采集中'
  if (!p.accountIntervalSeconds && !p.contestIntervalSeconds) return '手动触发'
  if (p.contestIntervalSeconds > 0 && !p.lastCalendarSuccess) return '等待首次刷新'
  return '定时采集'
}
function actionHint(p: PlatformStatus) {
  if (p.calendarError) return '赛历刷新失败，已保留上次成功的数据。请检查平台可见范围或稍后重试。'
  if (calendarDelayed(p)) return '上次赛历同步成功已超过两个刷新周期，请检查服务状态或到训练赛重新刷新。'
  if (p.boardsFailed) return '有终榜未能采集，请查看训练赛中的具体提示，核对解封时间或使用授权成绩表。'
  if (p.delayedAccounts) return '有账号超过同步周期。请核对绑定状态及平台可用性，必要时单独重试。'
  if (p.failed24h) return '近 24 小时有任务用尽重试次数，请检查近期同步结果。'
  return ''
}
</script>

<template>
  <div class="page-head">
    <h1>采集状态</h1>
    <div class="row">
      <span class="hint" v-if="data">截至 {{ timestamp(data.asOf) }}</span>
      <RouterLink class="button" to="/collectors"><ShieldCheck />采集授权</RouterLink>
      <button class="button" :disabled="loading" @click="reload()"><RefreshCw />{{ loading ? '刷新中' : '刷新状态' }}</button>
    </div>
  </div>
  <div class="stack">
    <Feedback v-if="error || (!data && loading)" :error="error" :loading="loading" @retry="reload" />
    <template v-if="data">
      <section class="card totals" aria-label="采集概览">
        <div>
          <span><CalendarDays />已收录赛程</span>
          <strong>{{ total(p => p.canDiscover ? p.calendarEvents : 0) }}</strong><small>场</small>
          <p class="mini">各平台最近一次成功刷新</p>
        </div>
        <div>
          <span><Users />已核验账号</span>
          <strong>{{ total(p => p.verifiedAccounts) }}</strong><small>个</small>
          <p class="mini">另有 {{ total(p => p.pendingAccounts) }} 个待核验</p>
        </div>
        <div>
          <span><ListChecks />同步任务</span>
          <strong>{{ queue }}</strong><small>项</small>
          <p class="mini">{{ total(p => p.running) }} 项执行中 · {{ total(p => p.queued) }} 项排队</p>
        </div>
        <div>
          <span><Activity />近 24 小时失败</span>
          <strong :class="{attention:total(p => p.failed24h)>0}">{{ total(p => p.failed24h) }}</strong><small>项</small>
          <p class="mini">账号和手动榜单任务</p>
        </div>
      </section>
      <section class="platforms" aria-label="各平台同步状态">
        <article class="card" v-for="p in platforms" :key="p.platform">
          <div class="card-head">
            <h2><PlatformBadge :platform="p.platform" />{{ p.name }}</h2>
            <span class="tag" :class="warnings.includes(p) ? 'warn' : p.canDiscover || p.canSyncAccounts ? 'ok' : ''">
              <AlertCircle v-if="warnings.includes(p)" />
              <CheckCircle2 v-else-if="state(p)==='定时采集'" />{{ state(p) }}
            </span>
          </div>
          <dl>
            <div>
              <dt>队员账号</dt>
              <dd>已核验 {{ p.verifiedAccounts }} · 待核验 {{ p.pendingAccounts }}</dd>
            </div>
            <template v-if="p.canDiscover">
              <div><dt>赛程刷新</dt><dd>{{ interval(p.contestIntervalSeconds) }} · {{ p.calendarEvents }} 场</dd></div>
              <div><dt>赛历最近成功</dt><dd>{{ timestamp(p.lastCalendarSuccess) }}</dd></div>
            </template>
            <div v-if="p.canSyncStandings && p.canDiscover">
              <dt>近期终榜</dt>
              <dd :class="{attention:p.boardsFailed}">已缓存 {{ p.boardsReady }} · 失败 {{ p.boardsFailed }}</dd>
            </div>
            <template v-if="p.canSyncAccounts">
              <div><dt>{{ p.platform === 'luogu' ? '练习主页' : '个人提交' }}</dt><dd>{{ interval(p.accountIntervalSeconds) }} · {{ p.platform === 'luogu' ? '已读取' : '已覆盖' }} {{ p.coveredAccounts }} 个账号</dd></div>
              <div><dt>{{ p.platform === 'luogu' ? '主页最近成功' : '个人最近成功' }}</dt><dd>{{ timestamp(p.lastAccountSuccess) }}</dd></div>
              <div><dt>超过同步周期</dt><dd :class="{attention:p.delayedAccounts}">{{ p.accountIntervalSeconds ? p.delayedAccounts+' 个账号' : '未开启定时同步' }}</dd></div>
            </template>
            <div v-if="p.canSyncAccounts || p.canSyncStandings">
              <dt>任务队列</dt><dd>执行中 {{ p.running }} · 排队 {{ p.queued }} · 近 24 小时失败 {{ p.failed24h }}</dd>
            </div>
            <div v-if="p.lastFailureAt"><dt>最近失败</dt><dd>{{ timestamp(p.lastFailureAt) }} · {{ p.lastFailure }}</dd></div>
            <div v-if="!p.canDiscover && !p.canSyncAccounts && !p.canSyncStandings">
              <dt>采集方式</dt><dd>平台标识与队内凭证核验</dd>
            </div>
          </dl>
          <div class="pad-bottom" v-if="actionHint(p)"><p class="notice warn">{{ actionHint(p) }}</p></div>
        </article>
      </section>
      <section class="card pad flow">
        <h2>统计说明</h2>
        <p class="hint">近期终榜统计过去 28 天内开赛、已结束且尚未定榜的自动场次。缓存可能只覆盖部分选手，成绩仍需教练核对。任务队列包含等待重试的作业，自动赛程和终榜采集单独统计。</p>
        <p class="hint">只有核验过的在队账号才会匹配成绩。个人账号的“最近成功”展示最新一条成功记录，详细覆盖范围由教练在平台账号中核对。</p>
        <p class="hint" v-if="platforms.some(p => p.platform === 'luogu')">洛谷主页成功同步表示已读取可见的练习统计。逐条提交由教练在「平台账号」中导入，主页统计不代表提交记录覆盖范围。</p>
        <div v-if="isCoach" class="row">
          <RouterLink class="text-button" to="/accounts">核对平台账号<ArrowRight /></RouterLink>
          <RouterLink class="text-button" to="/contests">查看训练赛<ArrowRight /></RouterLink>
        </div>
      </section>
    </template>
  </div>
</template>

<style scoped>
.totals,.platforms {display:grid; grid-template-columns:repeat(4,minmax(0,1fr))}
.totals > div {padding: 21px var(--gutter)}
.totals > div + div {border-left:1px solid var(--faint)}
.totals span {display:flex; align-items:center; gap:8px; color:var(--secondary); font-size:13px}
.totals span svg {color:var(--green)}
.totals strong {display:inline-block; margin:7px 5px 2px 0; font-size:29px; line-height:1.35}
.totals small {color:var(--muted)}
.platforms {grid-template-columns:repeat(2,minmax(0,1fr)); gap:18px}
.tag svg {width:14px; height:14px}
dl {margin:0; padding:0 var(--gutter) 15px}
dl > div {display:flex; justify-content:space-between; flex-wrap:wrap; gap:6px 12px; padding:10px 0; border-top:1px solid var(--faint)}
dt {color:var(--muted)}
dd {margin:0; text-align:right; overflow-wrap:anywhere}
.attention {color:var(--orange)}
@media(max-width:860px) {
  .totals {grid-template-columns:repeat(2,minmax(0,1fr))}
  .totals > div:nth-child(odd) {border-left:none}
  .totals > div:nth-child(n+3) {border-top:1px solid var(--faint)}
  .totals > div {padding:14px var(--gutter)}
  .totals strong {font-size:24px}
  .platforms {grid-template-columns:1fr}
}
@media(max-width:440px) {
  dd {text-align:left}
  dl > div,.totals span {font-size:12px}
  .totals > div {padding:13px 12px}
}
</style>
