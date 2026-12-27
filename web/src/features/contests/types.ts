import type { Id } from '../../api/types'

export const kinds = { training: '校内训练', official: '正式参赛', virtual: '虚拟参赛' }
export const rulesets = { icpc: 'ICPC', cf: 'Codeforces', oi: 'OI', ioi: 'IOI', other: '其他' }
export const phases = { scheduled: '已排期', provisional: '待定榜', final: '已定榜', cancelled: '已取消' }
export const statuses = { unknown: '待核', present: '出席', absent: '缺席', excused: '请假' }
export const outcomes = { solved: '赛内通过', attempted: '尝试未过', untried: '未尝试', unknown: '未知' }

export interface Contest {
  id: Id
  eventKey: string
  title: string
  platform: string
  externalKey: string
  format: 'solo'
  kind: keyof typeof kinds
  ruleset: keyof typeof rulesets
  startsAt: string
  endsAt: string
  phase: keyof typeof phases
  problemListVerified: boolean
  expected: number
  present: number
  pending: number
  resultCount: number
  myResult: Result | null
  myAttendance: keyof typeof statuses | null
}

export interface Problem {
  id: Id
  label: string
  name: string
  topics: string[]
  band: string
  externalKey: string
  platform: string
}
export interface ContestInfo extends Pick<Contest, 'title' | 'platform' | 'externalKey' | 'kind' | 'ruleset' | 'startsAt' | 'endsAt'> {
  finished: boolean
  rankCount: number | null
  limited: boolean
  notice?: string
  problems: Array<Pick<Problem, 'label' | 'name' | 'externalKey' | 'platform'>>
}

export interface Cell {
  label: string
  outcome: keyof typeof outcomes
  score: number | null
  wrongBeforeAc: number | null
  firstAcSeconds: number | null
}
export interface Result {
  memberId: Id
  entryKey: string
  rank: number | null
  teamRank: number | null
  solved: number | null
  score: number | null
  penaltyMinutes: number | null
  cells: Cell[]
}
export interface Attendance {
  memberId: Id
  status: keyof typeof statuses
}
export interface ContestDetail {
  contest: Contest
  problems: Problem[]
  results: Result[]
  attendance: Attendance[]
}

export function displayPhase(c: Contest) {
  if (c.phase === 'scheduled' && Date.parse(c.startsAt) <= Date.now()) {
    return Date.parse(c.endsAt) > Date.now() ? '进行中' : phases.provisional
  }
  return phases[c.phase]
}

export function secondsText(n: number | null | undefined) {
  if (n == null) return '—'
  const h = Math.floor(n / 3600)
  const m = Math.floor(n / 60) % 60
  return [h, m, n % 60].map(v => String(v).padStart(2, '0')).join(':')
}
