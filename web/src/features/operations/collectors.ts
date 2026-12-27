import type { Id } from '../../api/types'

export const sourceStatus = {
  pending: {label:'待核验',tone:'warn',hint:'先由教练核验平台账号。'},
  off: {label:'未授权',tone:'',hint:'仅组长本人可以授权。'},
  unconfigured: {label:'待配置',tone:'warn',hint:'请部署人员按授权编号配置专用文件。'},
  ready: {label:'已就绪',tone:'info',hint:'等待下一次采集。'},
  ok: {label:'采集正常',tone:'ok',hint:''},
  expired: {label:'授权已失效',tone:'bad',hint:'请联系部署人员更新授权文件。'},
  mismatch: {label:'账号不匹配',tone:'bad',hint:'请核对绑定账号与授权文件的归属。'},
  error: {label:'采集异常',tone:'bad',hint:'请核对服务配置与平台可用性。'},
  limited: {label:'覆盖有限',tone:'warn',hint:'平台仅返回部分榜单。'},
}

export const methods = {
  single:'单一来源',latest:'采用最新版本',consensus:'多数一致',unanimous:'全部一致',
  complementary:'互补合并',conflict:'来源冲突',none:'未采纳',
}
export const outcomes = {
  success:{label:'成功',tone:'ok'},
  partial:{label:'部分可用',tone:'warn'},
  conflict:{label:'存在冲突',tone:'bad'},
  failed:{label:'失败',tone:'bad'},
  stale:{label:'版本过旧',tone:'warn'},
  reduced:{label:'范围受限，保留原榜',tone:'warn'},
}

export interface Collector {
  accountId: Id
  memberId: Id
  memberCode: string
  displayName: string
  platform: string
  externalKey?: string
  verified: boolean
  grantId: Id | null
  enabled: boolean
  ready: boolean
  status: keyof typeof sourceStatus
  checkedAt: string | null
  succeededAt: string | null
}

export interface Observation {
  contestId: Id
  title: string
  platform: string
  observedAt: string
  updatedAt: string | null
  origin: 'unknown' | 'leader' | 'standard'
  total: number
  success: number
  failed: number
  conflicts: number
  duplicates: number
  method: keyof typeof methods
  status: keyof typeof outcomes
}

export interface Collectors {
  configured: boolean
  platforms: string[]
  sources: Collector[]
  recent: Observation[]
}
