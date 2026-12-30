import type { Id } from '../../api/types'

export interface Selection {
  id: Id
  title: string
  minRounds: number
  memberIds: Id[]
  contestIds: Id[]
  lockedAt: string | null
}

export const candidateStates = {
  comparable: '可比较',
  missing_results: '缺少成绩',
  insufficient_rounds: '场次不足',
  insufficient_peers: '人数不足',
}
export interface Candidate {
  memberId: Id
  code: string
  displayName: string
  status: keyof typeof candidateStates
  validRounds: number
  medianPct: number | null
  q1Pct: number | null
  rounds: Array<{contestId: Id; rank: number | null; pct: number | null; reason?: string | null; batchId?: Id | null}>
}
export interface SelectionResult extends Selection {
  asOf: string
  ruleVersion: string
  provisional: boolean
  warning?: string
  cohortSize: number
  candidates: Candidate[]
}

export const categories = {
  unique: '仅一人通过',
  shared: '多人通过',
  covered_unconfirmed: '已覆盖，仍有缺证',
  uncovered: '三人均未过',
  unknown: '覆盖情况未知',
}
export interface Coverage {
  covered: number
  total: number
  unknown: number
  excludedContestIds: Id[]
  problems: Array<{
    problemId: Id
    name: string
    topics: string[]
    solvedBy: Id[]
    unknownFor: Id[]
    category: keyof typeof categories
  }>
}
