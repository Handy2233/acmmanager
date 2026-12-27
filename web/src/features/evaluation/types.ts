import type { Id } from '../../api/types'
import { shiftDay, today } from '../../shared/format'

export type Period = { from: string; until: string }

export interface Source {
  source?: string
  platform: string
  channel: 'api'|'file'|'manual'
  status: 'complete'|'partial'|'delayed'|'unavailable'
  coveredFrom?: string
  coveredUntil?: string
  note: string
}

export interface Meta extends Period {
  asOf: string
  ruleVersion: string
  sources: Source[]
}

export interface Rate {
  met: number
  eligible: number
  unknown: number
  excused: number
  pct: number | null
}

export interface Topic {
  topic: string
  band: string | null
  contests: number
  rate: Rate
}

export interface Daily {
  date: string
  firstSolves: number
}

export interface Growth {
  meta: Meta
  activeDays: number | null
  firstSolves: number | null
  contests: number
  daily: Daily[]
  topics: Topic[]
  upsolve: Rate
  nextActions: string[]
  solves: Array<{problemId: Id; name: string; firstOn: string}>
}

export interface Assessment {
  meta: Meta
  attendance: Rate
  tasks: Rate
  upsolve: Rate
  pending: Array<{kind:'contest'|'task'; id: Id; reason:string}>
}

export interface Overview {
  meta?: Meta
  firstSolves: number
  activeMembers: number
  memberCount: number
  contests: number
  unknown: number
  daily: Daily[]
  members: Array<{memberId:Id; firstSolves:number | null; activeDays:number | null; contests:number; attendance:Rate; tasks:Rate}>
  topics: Topic[]
}

export const sourceStatus: Record<Source['status'],string> = {
  complete: '已覆盖', partial: '部分覆盖', delayed: '同步延迟', unavailable: '未获取',
}
export const sourceChannel: Record<Source['channel'],string> = {
  api: '自动同步', file: '成绩导入', manual: '人工核验',
}

export function lastDays(span: number): Period {
  const until = shiftDay(today(),1)
  return {from:shiftDay(until,-span),until}
}
export function daysBetween(p: Period): number {
  return Math.round((Date.parse(p.until) - Date.parse(p.from)) / 86400_000)
}
export function previousPeriod(p: Period): Period {
  return {from:shiftDay(p.from,-daysBetween(p)),until:p.from}
}
export const rangeQuery = (p: Period) => new URLSearchParams({from:p.from,until:p.until}).toString()
export const rangeText = (p: Period) => (p.from + ' – ' + shiftDay(p.until,-1)).replaceAll('-','.')
export const rateText = (r: Rate) => !r.eligible ? '无样本' : r.unknown || r.pct == null ? '待核' : Math.round(r.pct*10)/10 + '%'
