<script setup lang="ts">
import { computed, ref } from 'vue'
import { RotateCcw, SlidersHorizontal } from '@lucide/vue'
import { ApiError, put } from '../../api/client'
import Dialog from '../../components/Dialog.vue'
import { notify, useAction } from '../../shared/state'
import { difficultyLevels, difficultyText, type Contest, type ContestScoring } from './types'

const props = defineProps<{ contest: Contest; score: ContestScoring; editable: boolean; disabled: boolean }>()
const emit = defineEmits<{ updated: [] }>()
const { busy, error, run } = useAction()
const editing = ref(false)
const stale = ref(false)
const level = ref(0)
const full = ref<number | ''>('')
const excluded = ref(false)
const reason = ref('')
const points = computed(() => ['oi','ioi'].includes(props.contest.ruleset))
const manualFull = computed(() => props.score.fullScore !== props.score.suggestedFullScore)
const valid = computed(() => full.value === '' || (Number.isFinite(full.value) && full.value > 0 && full.value <= 1e9))
const changed = computed(() => (level.value || props.score.defaultLevel) !== props.score.level ||
  excluded.value !== props.score.excluded ||
  (points.value && (full.value === '' ? props.score.suggestedFullScore : full.value) !== props.score.fullScore))
const canSave = computed(() => !stale.value && valid.value && changed.value && !!reason.value.trim())

function edit() {
  level.value = props.score.level === props.score.defaultLevel ? 0 : props.score.level
  full.value = points.value && manualFull.value ? props.score.fullScore ?? '' : ''
  excluded.value = props.score.excluded
  reason.value = ''
  error.value = ''
  stale.value = false
  editing.value = true
}

function restore() {
  level.value = 0
  full.value = ''
  excluded.value = false
}

function save() {
  if (!canSave.value) return
  void run(async () => {
    try {
      await put('/contests/' + props.contest.id + '/scoring', {
        level:level.value, fullScore:points.value && full.value !== '' ? full.value : null,
        excluded:excluded.value, reason:reason.value.trim(), revision:props.score.revision,
      })
    } catch (e) {
      stale.value = e instanceof ApiError && e.status === 409
      throw e
    }
    notify('比赛计分已更新')
    emit('updated')
  })
}
</script>

<template>
  <div class="subsection row between">
    <div class="description">
      <div class="row">
        <h3>难度加权</h3>
        <span class="tag info">{{ difficultyText(score.level,score.weight) }}</span>
        <span v-if="score.excluded" class="tag warn">不计加权</span>
        <span v-else class="mini">{{ score.overridden ? '教练调整' : score.series + ' 默认' }}</span>
      </div>
      <p class="hint" v-if="score.excluded">本场不计入加权竞技表现，参赛、出勤和选拔记录保留。</p>
      <p class="hint" v-else>
        <template v-if="points && score.fullScore != null">
          赛内得分 ÷ {{ manualFull ? '教练核实' : '平台' }}满分 {{ score.fullScore }}，缺少原始得分时待核。
        </template>
        <template v-else>
          {{ points ? '暂无可信满分，按赛内通过率计分。' : '' }}赛内通过题数 ÷ 本场题数。{{ contest.problemListVerified ? '题单已核验。' : '需先核验题单。' }}
        </template>
        <template v-if="contest.phase !== 'final'">{{ contest.phase === 'cancelled' ? '本场已取消。' : '赛后定榜才计入。' }}</template>
      </p>
      <p v-if="editable && score.reason && score.overridden" class="mini">调整原因　{{ score.reason }}</p>
    </div>
    <button v-if="editable" class="button" :disabled="disabled" @click="edit"><SlidersHorizontal />调整计分</button>
  </div>

  <Dialog v-if="editing" title="调整比赛计分" :caption="contest.title" :busy="busy" @close="editing = false">
    <form class="flow" @submit.prevent="save">
      <div class="row between">
        <span class="hint">{{ score.series }} · 默认{{ difficultyText(score.defaultLevel) }}</span>
        <button type="button" class="text-button" :disabled="busy || stale || (!level && full === '' && !excluded)" @click="restore"><RotateCcw />恢复默认</button>
      </div>
      <label class="field">
        <span>比赛难度</span>
        <select v-model.number="level" :disabled="busy || stale" aria-label="比赛难度">
          <option :value="0">系列默认 · {{ difficultyText(score.defaultLevel) }}</option>
          <option v-for="d in difficultyLevels.filter(d => d.level !== score.defaultLevel)" :key="d.level" :value="d.level">
            {{ difficultyText(d.level) }}
          </option>
        </select>
      </label>
      <div class="field" v-if="points">
        <label class="field">
          <span>核实满分 <small class="muted">选填</small></span>
          <input v-model.number="full" type="number" inputmode="decimal" step="any" min="0" max="1000000000" :disabled="busy || stale"
            aria-label="核实满分" :placeholder="score.suggestedFullScore == null ? '留空按赛内通过率计分' : '留空使用平台满分 ' + score.suggestedFullScore">
        </label>
        <p v-if="!valid" class="mini error" role="alert">满分应大于 0，且不超过 10 亿。</p>
        <p v-else class="mini">有可信满分时按原始得分占比计分。原始得分缺失时保留待核。</p>
      </div>
      <label class="row"><input type="checkbox" v-model="excluded" :disabled="busy || stale">排除本场加权计分</label>
      <p class="notice">调整仅影响本场的加权竞技表现，不改变原始赛果、参赛、出勤和选拔记录。</p>
      <label class="field">
        <span>调整原因</span>
        <input v-model.trim="reason" required maxlength="240" :disabled="busy || stale" placeholder="简要说明本次调整或恢复的依据">
      </label>
      <p v-if="error" class="notice error" role="alert">{{ error }}</p>
      <div class="actions form-actions">
        <button class="button" type="button" :disabled="busy" @click="editing = false">取消</button>
        <button v-if="stale" class="button main" type="button" @click="emit('updated')">重新读取</button>
        <button v-else class="button main" :disabled="busy || !canSave">{{ busy ? '保存中' : '保存计分' }}</button>
      </div>
    </form>
  </Dialog>
</template>

<style scoped>
.description { flex: 1 1 320px; min-width: 0 }
.description p { margin-top: 4px }
</style>
