import type { Id } from '../../api/types'
import type { Assessment, Growth, Period } from '../evaluation/types'
import type { SelectionResult } from '../selection/types'

export const purposes = {growth:'个人成长',assessment:'训练考核',selection:'选拔试算'}
export type PublishTarget = ({purpose:'growth'|'assessment'; memberId:Id} & Period) | {purpose:'selection'; selectionId:Id}

export interface Report {
  id: Id
  purpose: keyof typeof purposes
  memberId: Id | null
  selectionId: Id | null
  from: string | null
  until: string | null
  revision: number
  asOf: string
  ruleVersion: string
  note: string
  publishedBy: string
}
export type Published = Report & (
  { purpose:'growth'; data: Growth }
  | { purpose:'assessment'; data: Assessment }
  | { purpose:'selection'; data: SelectionResult }
)

export const appealKinds = {contest:'比赛出勤',result:'比赛成绩',task:'训练任务',growth:'成长报告'}
export type AppealKind = keyof typeof appealKinds
export interface Appeal {
  id: Id
  memberId: Id
  kind: AppealKind
  objectId: Id
  reason: string
  createdAt: string
  resolution: string | null
  resolvedAt: string | null
  resolvedBy: string | null
}

export interface AuditRecord {
  id: Id
  recordedAt: string
  actor: string
  action: string
  objectKey: string
}
