<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ArrowLeft, CalendarDays, Check, ClipboardCheck, CloudDownload, FileUp, Settings2, Users } from '@lucide/vue'
import { get, isCoach, patch, postEmpty } from '../../api/client'
import type { Account, ImportKind, ImportPreview, Platform } from '../../api/types'
import { activeMembers, memberList } from '../../shared/members'
import { timestamp } from '../../shared/format'
import { notify, useAction, useResource } from '../../shared/state'
import { useJob } from '../../shared/sync'
import Feedback from '../../components/Feedback.vue'
import Dialog from '../../components/Dialog.vue'
import PlatformBadge from '../../components/PlatformBadge.vue'
import SourceLink from '../../components/SourceLink.vue'
import ImportDialog from '../../components/ImportDialog.vue'
import AppealButton from '../reports/AppealButton.vue'
import type { AppealKind } from '../reports/types'
import { collected, kinds, myContest, phases, displayPhase, rulesets, statuses, type ContestDetail } from './types'
import ContestResults from './ContestResults.vue'
import ScoringPanel from './ScoringPanel.vue'
import AttendanceDialog from './AttendanceDialog.vue'
import RosterDialog from './RosterDialog.vue'
import ResultFacts from './ResultFacts.vue'

const id = String(useRoute().params.id)
const { data, loading, error, reload } = useResource(async signal => {
  const [detail, platforms, members, accounts] = await Promise.all([
    get<ContestDetail>('/contests/' + id, signal),
    get<Platform[]>('/platforms', signal),
    memberList(signal),
    isCoach.value ? get<Account[]>('/accounts', signal) : [],
  ])
  return { ...detail, platform: platforms.find(p => p.code === detail.contest.platform), members, accounts }
})
const c = computed(() => data.value?.contest)
const active = computed(() => activeMembers(data.value?.members ?? []))
const editable = computed(() => isCoach.value && c.value?.phase !== 'cancelled')
const importKinds = computed(() => data.value?.platform?.importKinds.filter(k => k === 'results' || (k === 'cells' && data.value?.problems.length && data.value?.results.length)) ?? [])
const ended = computed(() => c.value && Date.parse(c.value.endsAt) <= Date.now())
const appeals = computed(() => {
  const choices: Array<{kind:AppealKind; id:string; name:string}> = []
  if (c.value?.phase === 'final' && myContest(c.value)) choices.push({kind:'result', id, name:c.value.title})
  if (c.value?.myAttendance && c.value.phase !== 'cancelled' && ended.value) choices.push({kind:'contest', id, name:c.value.title})
  return choices
})
const canSync = computed(() => data.value?.platform?.syncStandings && c.value?.kind !== 'virtual' && ended.value && !!c.value?.externalKey)
const mode = ref<'attendance' | 'roster' | 'import' | 'phase'>()
const remote = ref<ImportPreview>()
const nextPhase = ref<keyof typeof phases>('provisional')
const verified = ref(false)
const { busy, error: saveError, run } = useAction()
const preview = useAction()
const sync = useJob(job => {
  if (!job.preview) {
    sync.error.value = '同步结束，未收到可确认的成绩预览。请刷新比赛记录后重试。'
    return
  }
  remote.value = job.preview
  mode.value = 'import'
})
const collecting = computed(() => sync.busy.value || preview.busy.value)
const canPreview = computed(() => !!data.value?.platform && c.value && collected(c.value) && !!c.value.collection?.matched)

function openCollected() {
  void preview.run(async () => {
    remote.value = await postEmpty<ImportPreview>('/contests/' + id + '/collected-preview')
    mode.value = 'import'
  })
}

const templates = computed(() => {
  const records = data.value
  if (!records) return {}
  const results: string[][] = []
  const cells: string[][] = []
  const assigned = new Set(records.attendance.map(a => a.memberId))
  for (const m of active.value) {
    if (!records.contest.discovered && !assigned.has(m.id)) continue
    const current = records.results.find(r => r.memberId === m.id)
    const bound = records.accounts.find(entry => entry.memberId === m.id && entry.platform === records.contest.platform && entry.verified)
    const key = current?.entryKey ?? bound?.externalKey ?? m.code
    const value = (n?: number | null) => n == null ? '' : String(n)
    results.push([key,m.code,value(current?.rank),value(current?.solved),value(current?.score),value(current?.penaltyMinutes)])
    if (!current) continue
    for (const problem of records.problems) {
      const row = current.cells.find(cell => cell.label === problem.label)
      cells.push([key,problem.label,row?.outcome || 'unknown',value(row?.score),value(row?.wrongBeforeAc),value(row?.firstAcSeconds)])
    }
  }
  return { results, cells: cells.length > 20_000 ? [] : cells }
})
const kindsToImport = computed<ImportKind[]>(() => remote.value ? ['results'] : importKinds.value)

function close() {
  mode.value = undefined
  remote.value = undefined
}
async function changed() {
  close()
  preview.error.value = ''
  sync.error.value = ''
  await reload()
}

function settings() {
  if (!c.value) return
  nextPhase.value = c.value.phase
  verified.value = c.value.problemListVerified
  saveError.value = ''
  mode.value = 'phase'
}
async function save() {
  await run(async () => {
    await patch('/contests/' + id, {phase: nextPhase.value, problemListVerified:verified.value})
    notify('比赛状态已更新')
    await changed()
  })
}
</script>

<template>
  <div class="page-head">
    <RouterLink to="/contests" class="text-button"><ArrowLeft />返回训练赛</RouterLink>
    <div class="actions" v-if="editable && data && !loading && !error">
      <RouterLink v-if="c?.phase === 'final' && data.problems.length" class="button" :to="{path:'/training',query:{upsolve:id}}">布置补题</RouterLink>
      <button v-if="data.attendance.length" class="button" :disabled="collecting" @click="mode = 'attendance'"><ClipboardCheck />点名</button>
      <button class="button" :disabled="collecting" @click="settings"><Settings2 />比赛状态</button>
      <button v-if="data.platform && active.length && importKinds.length && ended" class="button" :disabled="collecting" @click="mode = 'import'"><FileUp />导入成绩</button>
      <button v-if="canSync && active.length" class="button" :class="{main:!canPreview && !data.results.length}" :disabled="collecting" @click="sync.start('/contests/' + id + '/sync')">
        <CloudDownload />{{ sync.busy.value ? sync.message.value : sync.paused.value ? '查询进度' : '同步榜单' }}
      </button>
    </div>
  </div>
  <Feedback v-if="loading || error" :loading="loading" :error="error" @retry="reload" />
  <div class="stack" v-else-if="data && c">
    <section class="card pad flow">
      <div class="row between">
        <div class="row title">
          <PlatformBadge :platform="c.platform" />
          <h1>{{ c.title }}</h1>
        </div>
        <span class="tag" :class="{ ok: c.phase === 'final', warn: c.phase === 'provisional' }">{{ displayPhase(c) }}</span>
      </div>
      <div class="summary row">
        <span class="row"><CalendarDays />{{ timestamp(c.startsAt) }} 至 {{ timestamp(c.endsAt) }}</span>
        <span class="row">{{ data.platform?.name ?? c.platform }}{{ c.externalKey ? ' #' + c.externalKey : '' }}<SourceLink :source="c" contest /></span>
        <span>{{ kinds[c.kind] }} · {{ rulesets[c.ruleset] }}</span>
        <span v-if="c.discovered" class="tag ok">自动收录{{ c.series ? ' · ' + c.series : '' }}</span>
        <span class="row" v-if="isCoach && data.attendance.length"><Users />出席 {{ c.present }} / 应到 {{ c.expected }}，待核 {{ c.pending }}</span>
        <span v-if="!isCoach">我的出勤 · {{ c.myAttendance ? statuses[c.myAttendance] : '不计考勤' }}</span>
      </div>
      <p class="hint" v-if="c.platform === 'nowcoder' && c.kind !== 'virtual'">按赛时总榜计算，正式参赛和打星成绩均计入，不含赛后练习。</p>
      <p class="hint" v-else-if="c.platform === 'codeforces' && c.kind !== 'virtual'">按官方公开榜计算，不含赛后练习。</p>
      <p class="hint" v-else-if="c.platform === 'luogu' && c.kind !== 'virtual'">洛谷个人赛按已核验的数字 UID 匹配开放榜单。未匹配到的成绩需单独核对，本场不参加牛客和 Codeforces 的难度加权。</p>
      <ScoringPanel v-if="c.scoring" :contest="c" :score="c.scoring" :editable="editable" :disabled="collecting" @updated="changed" />
      <div v-if="editable && c.discovered && c.phase !== 'final'" class="row between subsection">
        <div>
          <h3>应到名单 · {{ data.attendance.length }} 人</h3>
          <p class="hint">{{ data.attendance.length ? '只对名单内的队员点名，其他队员仍可匹配成绩。' : '本场暂不考勤，赛后成绩独立匹配。' }}</p>
        </div>
        <button v-if="active.length || data.attendance.length" class="button" :disabled="collecting" @click="mode = 'roster'"><Users />设置应到名单</button>
        <RouterLink v-else class="text-button" to="/members">添加队员</RouterLink>
      </div>
      <div v-if="editable && c.discovered && ended && (c.phase !== 'final' || c.collection?.fetchedAt || c.collection?.error)" class="subsection flow">
        <div class="row between">
          <div>
            <h3>自动采集榜单</h3>
            <p class="hint" v-if="c.collection?.error">{{ timestamp(c.collection.attemptedAt) }} 采集失败，可重新同步榜单。</p>
            <p class="hint" v-else-if="collected(c)">{{ timestamp(c.collection?.fetchedAt) }} 已采集 · 匹配 {{ c.collection?.matched }} 名队员</p>
            <p class="hint" v-else>等待后台采集终榜。核对并确认导入后，才能发布成绩。</p>
          </div>
          <button v-if="canPreview" class="button" :class="{main: !data.results.length}" :disabled="collecting" @click="openCollected">
            <ClipboardCheck />{{ preview.busy.value ? '生成预览中' : '预览已采集榜单' }}
          </button>
          <RouterLink v-else-if="active.length && collected(c)" class="text-button" to="/accounts">核对平台账号</RouterLink>
        </div>
        <p v-if="c.collection?.error" class="notice error">{{ c.collection.error }}</p>
        <p v-else-if="collected(c) && (c.collection?.notice || c.collection?.limited || !c.collection?.matched)" class="notice warn">
          {{ c.collection?.notice || (c.collection?.limited ? '平台公开榜单范围有限。' : '暂无已核验账号匹配到成绩。') }}
          未匹配到成绩不代表缺席。
        </p>
        <p v-if="preview.error.value" class="notice error" role="alert">{{ preview.error.value }}</p>
      </div>
      <p v-if="sync.error.value" class="notice error" role="alert">
        {{ sync.error.value }}
        <span v-if="importKinds.length" class="fallback">可使用当前比赛的 CSV 模板补录已核实的成绩。</span>
      </p>
      <AppealButton v-if="appeals.length" :targets="appeals" />
      <p v-if="sync.paused.value" class="notice">{{ sync.message.value }}</p>
      <p v-if="editable && c.phase !== 'final'" class="notice">
        <template v-if="!active.length">添加队员并核验平台账号后，即可核对比赛成绩。</template>
        <template v-else-if="!ended">比赛结束后核对并发布终榜。</template>
        <template v-else-if="data.results.length">已有 {{ data.results.length }} 条成绩。请核对后，在比赛状态中确认终榜。</template>
        <template v-else-if="canPreview">请预览榜单，核对并确认导入后，在比赛状态中确认终榜。</template>
        <template v-else-if="canSync">同步榜单或导入已核实的成绩后，在比赛状态中确认终榜。</template>
        <template v-else-if="importKinds.length">本场没有可用的远程榜单。请通过「导入成绩」下载 CSV 模板，核对并补录赛果。</template>
        <template v-else>本场暂未开放同步或成绩导入，请联系管理员检查平台配置。</template>
        队员仅可查看自己的已发布成绩。
      </p>
    </section>

    <ContestResults v-if="isCoach && (data.attendance.length || data.results.length)" :detail="data" :members="data.members" />
    <section class="card" v-if="!isCoach">
      <div class="card-head">
        <h2>个人赛果</h2>
        <RouterLink v-if="c.phase === 'final' && myContest(c)" :to="{path:'/training',query:{record:id}}" class="text-button">写训练小结</RouterLink>
      </div>
      <div v-if="c.phase === 'final' && myContest(c)" class="pad-bottom">
        <p class="notice warn" v-if="!c.myResult">尚未匹配到你的成绩，请联系教练核对账号和榜单。</p>
        <ResultFacts :detail="data" :result="c.myResult ?? undefined" />
      </div>
      <Feedback v-else :empty="c.phase === 'cancelled' ? '本场比赛已取消' : c.phase === 'final' ? '本场暂无你的参赛记录。若已参赛，请联系教练核对账号。' : '教练确认终榜后即可查看本人的参赛成绩与逐题结果。'" />
    </section>

    <section v-if="isCoach || (c.phase === 'final' && !myContest(c) && data.problems.length)" class="card">
      <div class="card-head">
        <h2>比赛题单 <span class="badge">{{ data.problems.length }}</span></h2>
        <span v-if="data.problems.length" class="tag" :class="c.problemListVerified ? 'ok' : 'warn'">{{ c.problemListVerified ? '已核验' : '待核验' }}</span>
      </div>
      <Feedback v-if="!data.problems.length" :empty="c.discovered && c.phase !== 'final' && c.phase !== 'cancelled' && !collected(c) ? '赛后采集榜单时将一并读取可用的题单。' : '未设置比赛题单，本场仅使用总榜成绩。'" />
      <div v-else class="table-scroll">
        <table class="responsive">
          <thead><tr><th>场内题号</th><th>题目</th><th>来源</th><th>专题</th><th>训练分层</th></tr></thead>
          <tbody>
            <tr v-for="p in data.problems" :key="p.id">
              <td data-title="场内题号"><strong>{{ p.label }}</strong></td>
              <td><div class="row">{{ p.name }}<SourceLink :source="p" /></div></td>
              <td data-title="来源">{{ p.platform === 'local' ? '队内题' : [p.platform,p.externalKey].filter(Boolean).join(' / ') || '—' }}</td>
              <td data-title="专题">{{ p.topics?.join(' / ') || '—' }}</td>
              <td data-title="训练分层">{{ p.band || '未分层' }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <AttendanceDialog v-if="mode === 'attendance'" :detail="data" :members="data.members" @close="close" @saved="changed" />
    <RosterDialog v-if="mode === 'roster'" :detail="data" :members="data.members" @close="close" @saved="changed" />
    <ImportDialog v-if="mode === 'import' && data.platform" :platform="data.platform" :kinds="kindsToImport" :templates="templates"
      :scope-key="id" :caption="c.title" :initial="remote" @close="close" @confirmed="changed" />
    <Dialog v-if="mode === 'phase'" title="比赛状态" :caption="c.title" :busy="busy" @close="close">
      <form class="flow" @submit.prevent="save">
        <label class="field"><span>比赛阶段</span>
          <select v-model="nextPhase">
            <option v-for="(label,k) in phases" :key="k" :value="k" :disabled="
              (k === 'final' && (!ended || !c.resultCount)) ||
              (k === 'scheduled' && c.phase !== 'scheduled' && (ended || c.resultCount > 0))">{{ label }}</option>
          </select>
        </label>
        <p class="hint" v-if="!ended || !c.resultCount">结束并导入成绩后可以确认终榜。</p>
        <p class="notice warn" v-if="nextPhase === 'cancelled'">取消后本场比赛将退出考核且无法恢复。请先确认场次。</p>
        <p class="notice warn" v-else-if="nextPhase === 'final'">请确认榜单已解封、终测已完成，并逐项核对队员和成绩。确认后队员可查看自己的赛果。</p>
        <p class="notice warn" v-else-if="c.phase === 'final'">撤回后队员暂时无法查看成绩。已核定的补题将退回待核，重新定榜后需复核。豁免和原始凭证会保留。</p>
        <label class="row" v-if="data.problems.length && nextPhase !== 'cancelled'">
          <input type="checkbox" v-model="verified">
          已核对全部题号及映射，可用于专题统计
        </label>
        <p v-if="saveError" class="notice error" role="alert">{{ saveError }}</p>
        <div class="actions form-actions">
          <button type="button" class="button" :disabled="busy" @click="close">返回</button>
          <button class="button" :class="nextPhase === 'cancelled' ? 'danger' : 'main'" :disabled="busy || (nextPhase === c.phase && verified === c.problemListVerified)">
            <Check />{{ nextPhase === 'cancelled' ? '确认取消比赛' : nextPhase === 'final' ? '确认终榜' : '保存状态' }}
          </button>
        </div>
      </form>
    </Dialog>
  </div>
</template>

<style scoped>
.title { flex-wrap: nowrap; min-width: 0 }
.title h1 { font-size: 23px }
.fallback { display: block; margin-top: 4px }
.summary { display: flex; gap: 9px 22px; color: var(--secondary); font-size: 13px; overflow-wrap: anywhere }
.summary .lucide { width: 16px }
@media(max-width:560px) {
  .actions { justify-content: flex-start }
  .actions .button { font-size: 12px }
  .title h1 { font-size: 20px }
  .summary { font-size: 12px }
}
</style>
