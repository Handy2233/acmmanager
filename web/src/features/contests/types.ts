import type { Id } from '../../api/types'

export const kinds = { training: '校内训练', official: '平台赛事', virtual: '虚拟参赛' }
export const rulesets = { icpc: 'ICPC', cf: 'Codeforces', oi: 'OI', ioi: 'IOI', other: '其他' }
export const phases = { scheduled: '已排期', provisional: '待定榜', final: '已定榜', cancelled: '已取消' }
export const statuses = { unknown: '待核', present: '出席', absent: '缺席', excused: '请假' }
export const outcomes = { solved: '赛内通过', attempted: '尝试未过', untried: '未尝试', unknown: '未知' }
export const difficultyLevels = [
  {level:1, name:'基础', weight:1},
  {level:2, name:'提高', weight:1.5},
  {level:3, name:'进阶', weight:2},
  {level:4, name:'挑战', weight:2.5},
]

export function difficultyText(level: number, weight = difficultyLevels[level - 1]?.weight) {
  const name = difficultyLevels[level - 1]?.name
  return name && weight ? name + ' ×' + weight.toFixed(1) : '难度待定'
}

export interface ContestScoring {
  series: string
  level: number
  defaultLevel: number
  weight: number
  fullScore: number | null
  suggestedFullScore: number | null
  excluded: boolean
  overridden: boolean
  reason?: string
  revision: number
}

export interface ContestFeed {
  platform: string
  enabled: boolean
  intervalSeconds: number
  checkedAt: string | null
  syncedAt: string | null
  eventCount: number
  error: string
  refreshing: boolean
}

interface Collection {
  attemptedAt: string | null
  fetchedAt: string | null
  matched: number
  limited: boolean
  notice: string
  error: string
}

export interface Contest {
  id: Id
  eventKey: string
  title: string
  platform: string
  externalKey: string
  discovered: boolean
  series: string
  collection?: Collection
  scoring?: ContestScoring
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

export function currentPhase(c: Contest) {
  if (c.phase === 'scheduled' && Date.parse(c.startsAt) <= Date.now()) {
    return Date.parse(c.endsAt) > Date.now() ? 'live' : 'provisional'
  }
  return c.phase
}

export function displayPhase(c: Contest) {
  const phase = currentPhase(c)
  return phase === 'live' ? '进行中' : phases[phase]
}

export function myContest(c: Contest) {
  return !!c.myAttendance || (c.phase === 'final' && !!c.myResult)
}

export function collected(c: Contest) {
  const s = c.collection
  return !!s?.fetchedAt && !s.error && (!s.attemptedAt || Date.parse(s.attemptedAt) <= Date.parse(s.fetchedAt))
}

export function needsReview(c: Contest) {
  return currentPhase(c) === 'provisional' && Date.parse(c.endsAt) <= Date.now() &&
    (!c.discovered || c.expected > 0 || c.resultCount > 0 || (collected(c) && !!c.collection?.matched))
}

// A participant may have a verified result without being on the attendance list.
export function participantIds(detail: ContestDetail) {
  return new Set([...detail.attendance, ...detail.results].map(row => row.memberId))
}

export function secondsText(n: number | null | undefined) {
  if (n == null) return '—'
  const h = Math.floor(n / 3600)
  const m = Math.floor(n / 60) % 60
  return [h, m, n % 60].map(v => String(v).padStart(2, '0')).join(':')
}
