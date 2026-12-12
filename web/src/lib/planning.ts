import type { Change } from './market'
import type { Business } from './brief'

export type Kind = 'context' | 'goal' | 'expense' | 'experiment' | 'release' | 'note'
export type Metric = 'revenue' | 'refunds' | 'units' | 'active'
export interface Entry {
  metric?: Metric
  id: number
  app: string
  day: string
  kind: Kind
  title: string
  note: string
  outcome: string
  amount: number
  currency: string
  done: boolean
}
export interface Usage {
  app: string
  day: string
  active: number
  activated: number
  cohort: number
  retained: number
  currency: string
  mrr?: number | null
}
export interface Plan {
  checks: Record<number, { metric: Metric; before: number; after: number }>
  reviews: Record<number, {
    status: 'pending' | 'incomplete' | 'improved' | 'declined' | 'flat'
    available: string
    overlap: boolean
    covered: number
  }>
  items: Entry[]
  usage: Usage[]
}
export interface Watch {
  id: string
  app: string
  country: string
  kind: string
  changes?: Change[]
  name: string
  metric: string
  signal: string
  role: string
  weekly: number | null
  prior_weekly: number | null
  as_of: string
  error: string
}

export function newEntry(kind: Kind, app: string): Entry {
  return {
    id: 0,
    app,
    kind,
    title: '',
    note: '',
    outcome: '',
    amount: 0,
    currency: '',
    done: false,
    day: new Date().toISOString().slice(0, 10),
  }
}

export function projection(b: Business, days: number, change: number, assumeZero = false) {
  if ((!assumeZero && b.pace_30 == null) || !b.recorded_days || !Number.isFinite(change)) return null
  return (b.revenue / 28) * days * (1 + change / 100)
}
