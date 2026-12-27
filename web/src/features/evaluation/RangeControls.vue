<script setup lang="ts">
import { computed, ref } from 'vue'
import { CalendarDays } from '@lucide/vue'
import Dialog from '../../components/Dialog.vue'
import { shiftDay, today } from '../../shared/format'
import { daysBetween, lastDays, rangeText, type Period } from './types'

const period = defineModel<Period>({required:true})
const custom = ref(false)
const from = ref('')
const through = ref('')
const error = ref('')
const options = [7,28,90]
function lastWeek() {
  const day = today()
  const weekday = new Date(day + 'T00:00:00Z').getUTCDay() || 7
  const until = shiftDay(day,1-weekday)
  return { from: shiftDay(until,-7), until }
}
const current = computed(() => {
  const week = lastWeek()
  if (period.value.from === week.from && period.value.until === week.until) return 'last-week'
  const n = daysBetween(period.value)
  return options.includes(n) && period.value.until === lastDays(n).until ? String(n) : 'custom'
})
function choose(e: Event) {
  const input = e.target as HTMLSelectElement
  if (input.value === 'custom') {
    open()
    input.value = current.value
  } else {
    period.value = input.value === 'last-week' ? lastWeek() : lastDays(Number(input.value))
  }
}
function open() {
  from.value = period.value.from
  through.value = shiftDay(period.value.until,-1)
  error.value = ''
  custom.value = true
}
function apply() {
  const next = {from: from.value, until:shiftDay(through.value,1)}
  const span = daysBetween(next)
  if (span < 1 || span > 366) {
    error.value = '请选择 1 至 366 天的有效统计范围。'
    return
  }
  period.value = next
  custom.value = false
}
</script>

<template>
  <div class="row range">
    <button class="dates" title="设置统计范围" @click="open">{{ rangeText(period) }}</button>
    <div class="control">
      <button class="calendar" aria-label="设置统计日期" @click="open"><CalendarDays /></button>
      <select aria-label="统计周期" :value="current" @change="choose">
        <option v-for="d in options" :key="d" :value="d">近 {{ d }} 天</option>
        <option value="last-week">上周</option>
        <option value="custom">自定义</option>
      </select>
    </div>
    <Dialog v-if="custom" title="统计范围" @close="custom = false">
      <form class="flow" @submit.prevent="apply">
        <div class="field-row">
          <label class="field"><span>起始日</span><input v-model="from" type="date" required :max="today()"></label>
          <label class="field"><span>结束日</span><input v-model="through" type="date" required :max="today()"></label>
        </div>
        <span class="hint">包含起始日和结束日，按北京时间统计，最长 366 天。</span>
        <p v-if="error" class="notice error" role="alert">{{ error }}</p>
        <div class="actions form-actions">
          <button type="button" class="button" @click="custom = false">取消</button>
          <button class="button main">应用</button>
        </div>
      </form>
    </Dialog>
  </div>
</template>

<style scoped>
.range { gap: 16px }
.dates { font-size: 13px; color: var(--muted) }
.dates:hover { color: var(--green) }
.control { display: flex; align-items: center; border-radius: 9px; border: 1px solid var(--line); background: var(--card); box-shadow: var(--shadow) }
.control:hover { border-color: var(--prev) }
.control select { width: auto; border: none; padding: 8px 4px; font-size: 13px; line-height: 20px; font-weight: 520 }
.calendar { display: grid; align-items: center; padding: 8px 4px 8px 12px; color: var(--secondary) }
.calendar .lucide { width: 16px; height: 16px }
@media(max-width:700px) { .dates { display: none } }
</style>
