import type { CompetitionReport, CompetitionSummary } from './performance'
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
  performance?: CompetitionReport // older published snapshots have no contest scores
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
  meta: Meta
  firstSolves: number
  activeMembers: number
  memberCount: number
  contests: number
  unknown: number
  daily: Daily[]
  members: Array<{memberId:Id; performance:CompetitionSummary; hasPracticeData:boolean; firstSolves:number | null; activeDays:number | null; contests:number; attendance:Rate; tasks:Rate}>
  topics: Topic[]
}

// A missing source or changed roster can alter a comparison even when both
// periods contain nonzero observations. Only compare like-for-like samples.
export function comparablePeriods(current: Growth|Overview, previous: Growth|Overview): boolean {
  function sources(report: Growth|Overview) {
    const list = report.meta?.sources
    if (!list?.length || list.some(s => s.status !== 'complete')) return
    return list.map(s => s.platform + '/' + s.channel).sort().join(',')
  }
  const currentSources = sources(current)
  if (!currentSources || currentSources !== sources(previous)) return false
  if ('members' in current) {
    if (!('members' in previous) || !current.members.length || current.members.length !== previous.members.length) return false
    const previousIds = new Set(previous.members.filter(m => m.hasPracticeData).map(m => m.memberId))
    return current.members.every(m => m.hasPracticeData && previousIds.has(m.memberId))
  }
  return !('members' in previous) && current.activeDays != null && previous.activeDays != null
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

export function lastWeek(): Period {
  const day = today()
  const weekday = new Date(day + 'T00:00:00Z').getUTCDay() || 7
  const until = shiftDay(day,1-weekday)
  return { from: shiftDay(until,-7), until }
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
