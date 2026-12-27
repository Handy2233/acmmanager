import type { Role } from '../api/types'

export const roles: Record<Role, string> = { member: '队员', coach: '教练', admin: '管理员' }

// The team calendar is Asia/Shanghai, independent of the browser's timezone.
const offset = 8 * 3600_000
export const shanghaiInput = (ms = Date.now()) => new Date(ms + offset).toISOString().slice(0, 16)
export const asTimestamp = (local: string) => new Date(local + ':00+08:00').toISOString()
export const today = () => shanghaiInput().slice(0, 10)
export const shiftDay = (date: string, n: number) =>
  new Date(Date.parse(date + 'T00:00:00Z') + n * 86400_000).toISOString().slice(0, 10)
export function timestamp(value?: string | null, showYear = true) {
  if (!value) return '—'
  return shanghaiInput(Date.parse(value)).replace('T', ' ').slice(showYear ? 0 : 5)
}
export function percentage(pct: number | null) {
  return pct == null ? '—' : Math.round(pct * 10) / 10 + '%'
}
export const splitTags = (value: string) => [...new Set(value.split(/[,，、]/).map(x => x.trim()).filter(Boolean))]
export function checkPassword(password: string) {
  const len = new TextEncoder().encode(password).length
  if (len < 10 || len > 72) throw new Error('密码长度应为 10 至 72 字节，中文字符通常占 3 字节。')
}
export function firstLetter(text: string) {
  return Array.from(text.trim())[0] ?? '?'
}
