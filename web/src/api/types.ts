// The API transmits bigint IDs as strings. Do not cast them to JavaScript numbers.
export type Id = string
export type Role = 'member' | 'coach' | 'admin'
export interface Member {
  id: Id
  code: string
  displayName: string
  role: Role
  isLeader: boolean
  archived: boolean
  mustChangePassword: boolean
  avatarVersion?: string
}
export interface Session {
  user: Member
  csrfToken: string
}
export type ImportKind = 'results' | 'cells' | 'tasks'
export interface Platform {
  code: string
  name: string
  bindAccount: boolean
  syncSubmissions: boolean
  syncPractice: boolean
  collectorPractice: boolean
  syncStandings: boolean
  discoverContests: boolean
  collectorStandings?: boolean
  importKinds: ImportKind[]
}
export interface Account {
  id: Id
  memberId: Id
  platform: string
  externalKey: string
  verified: boolean
  coveredFrom: string | null
  coveredUntil: string | null
  profileAt?: string | null
}
export interface Resource {
  id: Id
}
export interface ImportPreview {
  notice?: string
  cellRows?: Array<{ row: number; values: string[] }>
  cellHeaders?: string[]
  batchId: Id
  etag: string
  phase: 'preview' | 'rejected' | 'committed'
  added: number
  changed: number
  unchanged: number
  changes: Array<{ row: number; field: string; before: string | null; after: string | null }>
  issues: Array<{ row: number; field: string; reason: string }>
  headers: string[]
  rows: Array<{ row: number; values: string[] }>
}
export interface Job {
  status: 'queued' | 'running' | 'done' | 'failed'
  attempts: number
  message?: string
  preview?: ImportPreview
}
