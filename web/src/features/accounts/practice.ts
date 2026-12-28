import type { Id } from '../../api/types'

export interface PracticeDay {
  date: string
  submissions: number
  solved: number
  firstSolved: number
  profilePassed: number | null
  maxDifficulty: number | null
}

export const methods = {single:'单一来源',unanimous:'来源一致',complementary:'互补合并',consensus:'多数一致'}
export const modes = {practice:'日常练习',contest:'正式参赛',virtual:'虚拟参赛',unofficial:'非正式参赛'}

export interface Practice {
  accountId: Id
  platform: string
  asOf: string
  from: string
  through: string
  days: number
  profile: {
    observedAt: string
    origin: 'standard'|'leader'
    method: keyof typeof methods
    sources: number
    usable: number
    passedProblems: number | null
    submittedProblems: number | null
  } | null
  stats: {
    submissions: number
    problems: number
    accepted: number
    solved: number
    firstSolved: number
    activeDays: number
    pending: number
  }
  daily: PracticeDay[]
  problems: Array<{
    problemKey: string
    problemName: string
    attempts: number
    accepted: number
    firstACAt: string | null
    lastAt: string
    verdict: string
    mode: keyof typeof modes
    firstSolved: boolean
  }>
}

interface Changes {
  added: number
  updated: number
  unchanged: number
}
export interface PracticeImport extends Changes {
  etag: string
  rows: number
  duplicates: number
  accounts: number
  items: Array<Changes & {
    memberId: Id
    memberCode: string
    displayName: string
    accountId: Id
    uid: string
  }>
}
