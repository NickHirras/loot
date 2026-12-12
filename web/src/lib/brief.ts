/** GET /api/brief. Periods are inclusive and end before today UTC. */
export interface Brief {
  app: string
  display_currency: string
  from: string
  to: string
  previous_from: string
  previous_to: string
  headline: string
  summary: string
  alerts: Alert[]
  diagnostics: (Omit<Alert, 'tab'> & { tab: Alert['tab'] | '' })[]
  warnings: string[]
  total: Business
  apps: Business[]
  social: Social | null
  ads: Ads | null
}

export interface Business {
  app: string
  has_ledger: boolean
  recorded_days: number
  previous_recorded_days: number
  reported_days: number
  revenue: number
  previous_revenue: number
  units: number
  paid_units: number
  free_units: number
  previous_units: number
  refunds: number
  previous_refunds: number
  /** Eight consecutive seven-day revenue totals, oldest first. */
  weeks: number[]
  sources: { source: string; revenue: number; previous_revenue: number }[]
  comparable: boolean
  pace_30: number | null
  forecast?: { days: number; low: number; expected: number; high: number }[]
  active: number | null
  previous_active: number | null
  active_as_of: string | null
  /** RevenueCat event counts, not unique subscribers. */
  renewals: number | null
  cancellations: number | null
  expirations: number | null
  new_purchases: number | null
  rating: number | null
  ratings: number
  low_reviews: number
  downloads: number | null
  previous_downloads: number | null
  activity?: {
    source: string
    basis: 'active_users' | 'active_devices' | 'weekly_devices'
    count: number
    window_days?: number
    as_of: string
  }[]
  mrr_source?: string
  mrr: number | null
  previous_mrr: number | null
  mrr_as_of: string | null
  usage: Usage | null
}

export interface Usage {
  first_payers: number | null
  payer_days: number
  days: number
  active: number
  activated: number
  cohort: number
  retained: number
  as_of: string
  /** Percent of the seven-day cohort returning, weighted by cohort size. */
  retention: number | null
  previous_retention: number | null
}

export interface Alert {
  kind: 'attention' | 'opportunity' | 'watch'
  app: string
  title: string
  evidence: string
  action: string
  tab: 'vault' | 'brand' | 'road' | 'reviews' | 'quests' | 'feed' | 'apps'
}

export interface Social {
  followers: number
  net_followers: number
  previous_net_followers: number
  impressions: number
  previous_impressions: number
  as_of: string
  comparable: boolean
  accounts: { source: string; net_followers: number; impressions: number }[]
}

export interface Ads {
  spend: number | null
  conversions: number | null
  conversion_label: string
  as_of: string
}
