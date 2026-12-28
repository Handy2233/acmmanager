<script setup lang="ts">
import { computed, ref } from 'vue'
import { ArrowLeft, ExternalLink, FileUp, Search } from '@lucide/vue'
import { get } from '../../api/client'
import type { Account, Platform } from '../../api/types'
import { timestamp } from '../../shared/format'
import { profileUrl } from '../../shared/source-links'
import { useResource } from '../../shared/state'
import Feedback from '../../components/Feedback.vue'
import PlatformBadge from '../../components/PlatformBadge.vue'
import SourceLink from '../../components/SourceLink.vue'
import { methods, modes, type Practice } from './practice'
import PracticeTrend from './PracticeTrend.vue'
import SyncButton from './SyncButton.vue'

const props = defineProps<{ account: Account; platform?: Platform; owner: string; canImport: boolean }>()
const emit = defineEmits<{ back: []; import: []; synced: [] }>()
const days = ref(30)
const text = ref('')
const result = ref('')
const luogu = computed(() => props.account.platform === 'luogu')
const homepage = computed(() => profileUrl(props.account))
const { data, error, loading, reload } = useResource(async signal => {
  const account = props.account
  const report = await get<Practice>('/accounts/' + account.id + '/practice?days=' + days.value,signal)
  if (report.accountId !== account.id || report.platform !== account.platform || report.days !== days.value) {
    throw new Error('账号或周期发生变化，请重新读取训练详情。')
  }
  return report
},[days,() => props.account])
const metrics = computed(() => {
  const stats = data.value?.stats
  return stats ? [
    ['提交次数',stats.submissions], ['提交题数',stats.problems],
    ['通过次数',stats.accepted], ['通过题数',stats.solved],
    ['首解题数',stats.firstSolved], ['活跃天数',stats.activeDays],
  ] : []
})
const visible = computed(() => (data.value?.problems ?? []).filter(p =>
  (!result.value || (result.value === 'first' ? p.firstSolved : result.value === 'solved' ? p.accepted > 0 : !p.accepted)) &&
  [p.problemKey,p.problemName].some(v => v?.toLowerCase().includes(text.value.trim().toLowerCase())),
))
const profile = computed(() => data.value?.profile)
const disclosed = computed(() => data.value?.daily.filter(d => d.profilePassed != null || d.maxDifficulty != null).reverse() ?? [])
</script>

<template>
  <div class="page-head">
    <button class="text-button" @click="emit('back')"><ArrowLeft />返回平台账号</button>
    <div class="actions">
      <SyncButton v-if="platform?.syncSubmissions || platform?.syncPractice" :account-id="account.id" :practice="platform.syncPractice" @synced="emit('synced')" />
      <button v-if="luogu && canImport" class="button" @click="emit('import')"><FileUp />导入洛谷提交</button>
    </div>
  </div>
  <div class="stack">
    <section class="card">
      <div class="card-head">
        <div class="account">
          <PlatformBadge :platform="account.platform" />
          <div class="wrap">
            <h1>{{ platform?.name ?? account.platform }}训练详情</h1>
            <div class="row mini">
              <span class="wrap">{{ owner }} · {{ account.externalKey }}</span>
              <a v-if="homepage" :href="homepage" class="text-button" target="_blank" rel="noopener noreferrer">平台主页<ExternalLink /></a>
            </div>
          </div>
        </div>
        <div class="tabs windows" role="group" aria-label="训练统计周期">
          <button v-for="n in [7,30,90,180]" :key="n" :aria-pressed="days === n" @click="days = n">近 {{ n }} 天</button>
        </div>
      </div>
      <Feedback v-if="loading || error" :loading="loading" :error="error" @retry="reload" />
      <template v-else-if="data">
        <div class="row between scope">
          <strong>按已收录提交统计</strong>
          <span class="mini">{{ data.from }} 至 {{ data.through }} · 截至 {{ timestamp(data.asOf) }}</span>
        </div>
        <dl class="metrics">
          <div v-for="[name,value] in metrics" :key="name"><dt>{{ name }}</dt><dd>{{ luogu && !data.stats.submissions ? '—' : value.toLocaleString() }}</dd></div>
        </dl>
        <div class="pad-bottom flow">
          <div class="row">
            <span v-if="data.stats.pending" class="tag warn">{{ data.stats.pending }} 条待判</span>
            <span class="hint">首解按本账号首次已知通过的日期统计。同题多次通过只算一道通过题。</span>
          </div>
          <p v-if="luogu" class="notice">统计依据为教练核对并导入的逐条训练数据，仅代表已收录的部分。洛谷主页统计单独展示，不计入上方指标。</p>
          <p v-else class="notice">{{ account.coveredFrom && account.coveredUntil ? '已同步提交范围　' + timestamp(account.coveredFrom) + ' 至 ' + timestamp(account.coveredUntil) : '暂无完整的个人提交覆盖范围，统计仅依据已收录的提交。' }}</p>
        </div>
      </template>
    </section>

    <template v-if="data && !error && !loading">
      <div class="insights" :class="{dual:luogu}">
        <div class="card pad">
          <PracticeTrend v-if="data.daily.length && (data.stats.submissions || disclosed.length)" :days="data.daily" />
          <Feedback v-else empty="本期暂无已收录的提交，无法据此判断是否训练。" />
        </div>
        <section class="card pad flow profile" v-if="luogu">
          <div class="row between">
            <h3>洛谷主页统计</h3><span class="tag info">仅供核对</span>
          </div>
          <template v-if="profile">
            <dl class="totals">
              <div><dt>累计提交题数</dt><dd>{{ profile.submittedProblems ?? '未公开' }}</dd></div>
              <div><dt>累计通过题数</dt><dd>{{ profile.passedProblems ?? '未公开' }}</dd></div>
            </dl>
            <p class="mini">{{ timestamp(profile.observedAt) }} 更新 · {{ profile.origin === 'leader' ? '组长授权' : '常规来源' }}<br>
              {{ methods[profile.method] }} · 可用来源 {{ profile.usable }} / {{ profile.sources }}
            </p>
            <details v-if="disclosed.length">
              <summary>查看本期主页日历 · {{ disclosed.length }} 天有记录</summary>
              <div class="table-scroll">
                <table class="compact">
                  <thead><tr><th>日期</th><th>通过题数</th><th>最高难度</th></tr></thead>
                  <tbody><tr v-for="d in disclosed" :key="d.date">
                    <td>{{ d.date }}</td><td>{{ d.profilePassed ?? '未公开' }}</td><td>{{ d.maxDifficulty ?? '未公开' }}</td>
                  </tr></tbody>
                </table>
              </div>
            </details>
            <p v-else class="mini">本期没有可见的主页日历记录。</p>
            <p class="mini">主页累计值与所选周期无关。未公开的日期不按零处理。</p>
          </template>
          <p v-else class="hint">{{ platform?.syncPractice ? '暂无主页统计。同步主页只读取公开或获授权可见的练习数量。' : '暂无已保存的主页统计。' }}</p>
        </section>
      </div>

      <section class="card">
        <div class="card-head">
          <h2>逐题明细<span class="badge">{{ visible.length }}</span></h2>
          <div class="row filters">
            <select v-model="result" aria-label="筛选通过情况">
              <option value="">全部题目</option><option value="first">本期首解</option>
              <option value="solved">本期已通过</option><option value="unconfirmed">本期未见通过</option>
            </select>
            <label class="search"><Search /><input type="search" aria-label="搜索训练题目" placeholder="搜索题号或题名" v-model="text"></label>
          </div>
        </div>
        <p class="pad-bottom hint">按最近提交展示最多 100 道题。首次通过时间来自本账号的历史记录，可能早于所选周期。</p>
        <Feedback v-if="!visible.length" :empty="data.problems.length ? '没有符合筛选条件的题目。' : '暂无可核对的逐题记录。'" />
        <div v-else class="table-scroll">
          <table class="responsive">
            <thead><tr><th>题目</th><th>提交次数</th><th>通过次数</th><th>最近结果</th><th>最近提交</th><th>首次通过</th></tr></thead>
            <tbody>
              <tr v-for="p in visible" :key="p.problemKey">
                <td><div class="wrap">
                  <strong>{{ p.problemName || p.problemKey }}</strong>
                  <div class="row mini">
                    <span v-if="p.problemName && p.problemName !== p.problemKey">{{ p.problemKey }}</span>
                    <SourceLink :source="{platform:account.platform,externalKey:p.problemKey}" />
                  </div>
                </div></td>
                <td data-title="提交次数">{{ p.attempts }}</td>
                <td data-title="通过次数">{{ p.accepted }}</td>
                <td data-title="最近结果">
                  <div class="row">
                    <span class="verdict tag" :class="{ok:p.verdict==='AC',warn:['PENDING','UKE'].includes(p.verdict)}">{{ p.verdict }}</span>
                    <span class="mini">{{ modes[p.mode] ?? p.mode }}</span>
                  </div>
                </td>
                <td data-title="最近提交">{{ timestamp(p.lastAt) }}</td>
                <td data-title="首次通过"><div class="row">{{ timestamp(p.firstACAt) }}<span v-if="p.firstSolved" class="tag ok">本期首解</span></div></td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>
    </template>
  </div>
</template>

<style scoped>
.account { display: flex; align-items: center; gap: 12px; min-width: 0 }
h1 { font-size: 22px }
.account .text-button { font-size: 12px }
.account svg { width: 13px; height: 13px }
.scope { border-top: 1px solid var(--faint); padding: 16px var(--gutter) 0 }
dl { margin: 0 }
.metrics, .totals { display: grid; grid-template-columns: repeat(6,minmax(0,1fr)); padding-block: 17px 20px }
.metrics div { padding-inline: var(--gutter) }
.metrics div + div { border-left: 1px solid var(--line) }
dt { color: var(--muted); font-size: 13px }
dd { font-size: clamp(21px,2vw,27px); font-weight: 650; margin: 3px 0 0; line-height: 1.25; overflow-wrap: anywhere }
.insights { display: grid; grid-template-columns: minmax(0,1fr); gap: 20px }
.insights.dual { grid-template-columns: minmax(0,1.7fr) minmax(335px,1fr) }
.profile { align-content: start }
.totals { grid-template-columns: repeat(2,minmax(0,1fr)); padding: 0 }
.totals dd { font-size: 22px }
summary { color: var(--green); cursor: pointer; font-size: 13px }
details .table-scroll { max-height: 192px; margin-top: 8px }
details th { position: sticky; top: 0 }
.verdict { white-space: normal; overflow-wrap: anywhere }
.filters select { width: auto; font-size: 13px; height: 38px }
@media(max-width:820px) {
  .insights.dual { grid-template-columns: minmax(0,1fr); gap: 14px }
  .metrics { grid-template-columns: repeat(3,minmax(0,1fr)); gap: 16px 0 }
  .metrics div:nth-child(4) { border-left: none }
}
@media(max-width:620px) {
  h1 { font-size: 19px }
  .windows { display: grid; grid-template-columns: repeat(4,minmax(0,1fr)); width: 100% }
  .windows button { font-size: 12px; padding: 7px 0 }
  .metrics div { padding-inline: 10px }
  dt { font-size: 12px }
  .filters, .filters select, .filters .search { width: 100% }
}
</style>
