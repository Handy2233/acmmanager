import type { Id } from '../../api/types'

export type SourceCode = 'nowcoder' | 'codeforces'
export type Metric = {
  rounds: number
  weight: number
  points: number | null
  average: number | null
}
export interface CompetitionSummary {
  combined: Metric
  nowcoder: Metric
  codeforces: Metric
  skipped: number
}
export interface CompetitionReport extends CompetitionSummary {
  version: string
  details: Array<{
    contestId: Id
    title: string
    platform: SourceCode
    series: string
    endsAt: string
    level: number
    weight: number
    overridden: boolean
    rank: number | null
    metric: 'score' | 'solved' | 'none'
    obtained: number | null
    maximum: number | null
    base: number | null
    points: number | null
    note: string
  }>
}

export const groups = [
  {code:'combined',name:'两平台合计'},
  {code:'nowcoder',name:'牛客'},
  {code:'codeforces',name:'Codeforces'},
] as const
export const scoreText = (value: number | null | undefined) => value == null ? '—' : value.toFixed(2)
export const metricNames = { score:'得分', solved:'通过', none:'—' } as const
