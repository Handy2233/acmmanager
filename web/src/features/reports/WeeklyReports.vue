<script setup lang="ts">
import { computed, ref, shallowRef } from 'vue'
import { ArrowRight, CheckCheck, FileCheck2 } from '@lucide/vue'
import { ApiError, post } from '../../api/client'
import type { Id, Member } from '../../api/types'
import MemberPicker from '../../components/MemberPicker.vue'
import Feedback from '../../components/Feedback.vue'
import { memberName } from '../../shared/members'
import { useAction } from '../../shared/state'
import RangeControls from '../evaluation/RangeControls.vue'
import { lastWeek, rangeText, type Period } from '../evaluation/types'
import { purposes } from './types'

interface Batch extends Period {
  purpose: 'growth' | 'assessment'
  memberIds: Id[]
  note: string
}
interface Preview {
  etag: string
  rows: Array<{ memberId:Id; status:'ready'|'blocked'|'unchanged'; reason:string; revision:number }>
}
interface Receipt {
  items: Array<{ memberId:Id; id:Id; revision:number }>
}

defineProps<{ members: Member[] }>()
const { busy, error, run } = useAction()
const purpose = ref<Batch['purpose']>('growth')
const period = ref(lastWeek())
const selected = ref<Id[]>([])
const note = ref('')
const review = shallowRef<{batch:Batch; preview:Preview}>()
const receipt = shallowRef<Receipt>()
const published = computed(() => new Map(receipt.value?.items.map(item => [item.memberId,item])))
const rows = computed(() => review.value?.preview.rows ?? [])
const ready = computed(() => rows.value.filter(row => row.status === 'ready').length)
const blocked = computed(() => rows.value.filter(row => row.status === 'blocked').length)
const canPreview = computed(() => selected.value.length > 0 && selected.value.length <= 100)
const canPublish = computed(() => !receipt.value && !!review.value?.preview.etag && ready.value > 0)
const labels = { ready:'可发布', blocked:'暂缓', unchanged:'无变化' }

function preview() {
  if (!canPreview.value) return
  void run(async () => {
    const batch = { ...period.value, purpose:purpose.value, memberIds:[...selected.value], note:note.value.trim() }
    const result = await post<Preview>('/reports/batch/preview',batch)
    review.value = { batch, preview:result }
  })
}

function edit() {
  if (receipt.value) {
    selected.value = []
    note.value = ''
  }
  review.value = undefined
  receipt.value = undefined
  error.value = ''
}

function publish() {
  const current = review.value
  if (!current || !canPublish.value) return
  void run(async () => {
    try {
      receipt.value = await post<Receipt>('/reports/batch/confirm',current.batch,current.preview.etag)
    } catch (e) {
      if (e instanceof ApiError && e.status === 412) {
        edit()
        throw new Error('报告范围、证据或版本已变化。请重新预览后再发布。')
      }
      throw e
    }
  })
}
</script>

<template>
  <section class="card">
    <Feedback v-if="!members.length" empty="名册中暂无在队成员，请先添加队员。">
      <RouterLink class="text-button" to="/members">前往队员名册<ArrowRight /></RouterLink>
    </Feedback>
    <div class="pad flow" v-else-if="!review">
      <div>
        <h2>批量生成周报</h2>
        <p class="hint">每名队员单独生成一份报告，仅本人和教练可见。预览后由教练确认发布。</p>
      </div>
      <fieldset :disabled="busy" class="flow">
        <div class="row between subsection">
          <div class="tabs" role="group" aria-label="周报类型">
            <button :aria-pressed="purpose === 'growth'" @click="purpose = 'growth'">个人成长</button>
            <button :aria-pressed="purpose === 'assessment'" @click="purpose = 'assessment'">训练考核</button>
          </div>
          <RangeControls v-model="period" />
        </div>
        <p class="hint mobile-range">{{ rangeText(period) }} · 北京时间</p>
        <p class="notice">
          <template v-if="purpose === 'growth'">汇总已核实的训练、补题与竞赛表现，包括本期的比赛难度和权重。</template>
          <template v-else>汇总出勤与任务完成情况。没有考核样本或仍有待核记录的队员将暂缓发布。</template>
          若有未解决的相关异议，只暂缓该队员的报告。
        </p>
        <MemberPicker v-model="selected" :members="members" :limit="members.length > 100 ? 100 : undefined" title="选择队员" />
        <p v-if="members.length > 100" class="hint">每批最多 100 名队员，可分批发布。</p>
        <label class="field">
          <span>发布备注（修订时必填）</span>
          <textarea v-model="note" :maxlength="1000" rows="3" placeholder="同一批的队员都会看到这段备注，请勿填写其他人的个人信息。"></textarea>
        </label>
      </fieldset>
      <p v-if="error" class="notice error" role="alert">{{ error }}</p>
      <div class="actions form-actions">
        <button class="button main" :disabled="busy || !canPreview" @click="preview">
          <FileCheck2 />{{ busy ? '正在检查' : '预览周报' }}
        </button>
      </div>
    </div>

    <template v-else>
      <div class="card-head">
        <div>
          <h2>{{ receipt ? '周报发布结果' : '周报发布预览' }}</h2>
          <p class="hint">{{ purposes[review.batch.purpose] }} · {{ rangeText(review.batch) }}</p>
        </div>
        <div class="row" aria-live="polite">
          <span class="tag ok">{{ receipt ? '已发布 ' + receipt.items.length : '可发布 ' + ready }}</span>
          <span class="tag" :class="{warn:blocked}">暂缓 {{ blocked }}</span>
          <span class="tag">无变化 {{ rows.length - ready - blocked }}</span>
        </div>
      </div>
      <div class="flow pad-bottom">
        <p v-if="review.batch.note" class="notice preline">本批备注　{{ review.batch.note }}</p>
        <p class="hint" v-if="receipt">仅发布已通过检查的新报告。历史版本保留在「已发布报告」中。</p>
        <p class="hint" v-else-if="canPublish">仅发布标记为「可发布」的报告。内容无变化时保留原版，有变更的修订需说明原因。</p>
        <p class="notice" v-else>本批没有可发布的新报告。请查看各队员的检查结果，按需调整后再预览。</p>
      </div>
      <div class="table-scroll" :key="receipt ? 'published' : 'review'">
        <table class="responsive">
          <thead><tr><th>队员</th><th>状态</th><th>版本</th><th>说明</th><th class="right">详情</th></tr></thead>
          <tbody>
            <tr v-for="row in rows" :key="row.memberId">
              <td><strong>{{ memberName(members,row.memberId) }}</strong></td>
              <td data-title="状态">
                <span class="tag" :class="{ok:row.status==='ready',warn:row.status==='blocked'}">
                  {{ published.has(row.memberId) ? '已发布' : labels[row.status] }}
                </span>
              </td>
              <td data-title="版本">
                <span v-if="published.has(row.memberId)">v{{ published.get(row.memberId)?.revision }}</span>
                <span v-else-if="row.status === 'ready'">将发布 v{{ row.revision }}</span>
                <span v-else>{{ row.revision ? '已有 v' + row.revision : '未发布' }}</span>
              </td>
              <td data-title="说明">{{ row.reason || (row.revision > 1 ? '保留旧版，新增修订版' : '首次发布') }}</td>
              <td class="action-cell">
                <RouterLink v-if="published.has(row.memberId)" class="text-button" :to="'/reports/' + published.get(row.memberId)?.id">查看报告</RouterLink>
                <RouterLink v-else class="text-button" target="_blank" rel="noopener noreferrer" title="在新窗口查看当前评估"
                  :to="{path:'/evaluation',query:{member:row.memberId,tab:review.batch.purpose,from:review.batch.from,until:review.batch.until}}">查看评估</RouterLink>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <div class="pad flow">
        <p v-if="error" class="notice error" role="alert">{{ error }}</p>
        <div class="actions">
          <button class="button" :disabled="busy" @click="edit">{{ receipt ? '开始下一批' : '返回调整' }}</button>
          <RouterLink v-if="receipt" class="button main" to="/reports">已发布报告<ArrowRight /></RouterLink>
          <button v-else class="button main" :disabled="busy || !canPublish" @click="publish">
            <CheckCheck />{{ busy ? '正在发布' : ready ? '确认发布 ' + ready + ' 份' : '暂无可发布报告' }}
          </button>
        </div>
      </div>
    </template>
  </section>
</template>

<style scoped>
fieldset { margin: 0; padding: 0; border: none; min-width: 0 }
h2 + .hint { margin-top: 4px }
textarea { min-height: 78px }
.mobile-range { display: none }
.table-scroll { max-height: 55dvh; border-bottom: 1px solid var(--faint) }
th { position: sticky; top: 0; z-index: 1 }
.action-cell .text-button { justify-content: flex-end }
@media(min-width:821px) {
  td:nth-child(1) { width: 25% }
  td:nth-child(4) { width: 36% }
}
@media(max-width:700px) {
  .mobile-range { display: block }
}
</style>
