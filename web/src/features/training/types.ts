import type { Id } from '../../api/types'

export const taskKinds = { practice: '日常练习', upsolve: '赛后补题' }
export const decisions = { unknown: '待核', on_time: '按期完成', late: '迟交', missed: '未交', excused: '已豁免' }

export interface TrainingItem {
  id: Id
  memberId: Id
  problemId: Id
  name: string
  platform: string
  externalKey: string
}

export interface Task extends TrainingItem {
  topics: string[]
  band: string
  kind: keyof typeof taskKinds
  contestId: Id | null
  opensAt: string
  dueAt: string
  decision: keyof typeof decisions
  evidence: string
  claim: string
  claimedAt: string | null
  verifiedACAt: string | null
}

export interface TrainingLog extends TrainingItem {
  etag: string
  practicedOn: string
  outcome: 'solved' | 'attempted'
  note: string
  reviewed: boolean
}

export function taskLabel(task: Task) {
  if (task.decision !== 'unknown') return decisions[task.decision]
  if (task.claimedAt || task.verifiedACAt) return '待复核'
  if (Date.parse(task.opensAt) > Date.now()) return '未开始'
  return Date.parse(task.dueAt) <= Date.now() ? '到期待核' : '进行中'
}

export function taskStyle(task: Task) {
  switch (task.decision) {
    case 'on_time': return 'ok'
    case 'late': return 'warn'
    case 'missed': return 'bad'
    case 'excused': return ''
  }
  if (Date.parse(task.opensAt) > Date.now()) return ''
  return task.claimedAt || task.verifiedACAt || Date.parse(task.dueAt) <= Date.now() ? 'warn' : 'info'
}
export function readyForReview(task: Task) {
  return task.decision === 'unknown' && (!!task.claimedAt || !!task.verifiedACAt || Date.parse(task.dueAt) <= Date.now())
}
