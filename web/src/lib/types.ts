import { m } from '../paraglide/messages'
import { currentLocale } from './locale'

/** Rarity ladder, mirroring internal/core. */
export const RARITIES = ['common', 'uncommon', 'rare', 'epic', 'legendary', 'cursed'] as const

export type Rarity = (typeof RARITIES)[number]

/** How noteworthy a rarity is; `cursed` sits above the ladder as "bad news". */
export const RARITY_RANK: Record<Rarity, number> = {
  common: 0,
  uncommon: 1,
  rare: 2,
  epic: 3,
  legendary: 4,
  cursed: 5,
}

/** Anything at or above `rare` gets a glow, particles and a terminal bell. */
export function isFlashy(rarity: Rarity): boolean {
  return rarity === 'cursed' || RARITY_RANK[rarity] >= RARITY_RANK.rare
}

/** A drop joined with the event fields the feed renders. */
export interface Drop {
  id: string
  event_id: string
  rarity: Rarity
  title: string
  subtitle: string
  xp: number
  created_at: string
  /** The day whose chest held this drop, or absent for an immediate drop. */
  chest_date?: string
  /** When the chest holding this drop was opened; absent while it waits. */
  revealed_at?: string | null
  /**
   * Which rules-file entry wrote `title` and `subtitle` — `"fallback"` when
   * the fallback did, absent for a drop minted before Loot recorded it.
   * The server uses it to re-render the sentence in the reader's language;
   * the dashboard only ever reads the text it is given.
   */
  rule?: string
  /** The floor rule that relabelled the drop, if one did. */
  floor_rule?: string
  /** The language `title` and `subtitle` are written in. */
  lang?: string
  /**
   * Where this drop's event lives, derived by the server on the way out and
   * absent whenever it could not work one out. Either an absolute `http(s)`
   * URL to the GitHub issue, store page or Sentry issue the event came from —
   * opened in a new tab — or one of Loot's own hash routes (`#/quests`) for
   * its own news. Demo mode omits the external ones: its repos are fictional.
   */
  link?: string

  source: string
  kind: string
  app: string
  /**
   * The canonical app this drop belongs to, or "" for a realm-wide one (an
   * achievement, a global quest). The scope filter reads this.
   */
  product?: string
  country: string
  amount: number
  /** `amount` converted into the dashboard's display currency at ingest. */
  amount_base?: number
  currency: string
  quantity: number
  /** Business day (YYYY-MM-DD) the event belongs to. */
  day?: string
  occurred_at: string
}

/** One unopened daily chest, as returned by GET /api/chest. */
export interface ChestSummary {
  date: string
  count: number
  xp: number
  by_rarity: Record<string, number>
}

export interface Stats {
  total_drops: number
  total_events: number
  total_xp: number
  by_rarity: Record<Rarity, number>
  by_source: Record<string, number>
  countries: string[]
  countries_count: number
  /** How many drops are waiting inside unopened chests. */
  unrevealed_count: number
  /** The days those chests are for, oldest first. */
  chest_dates: string[]
  /** How many mysteries are still unexplained; drives the Quests tab badge. */
  open_mysteries: number
  /** How many quests are running. */
  active_quests: number
  /** How many bosses are still standing; drives the red Quests tab badge. */
  bosses_alive: number
  display_currency: string
  /**
   * The BCP-47 tag this Loot was configured with, or "" when the reader's own
   * browser decides. The dashboard resolves its own locale (see locale.ts) and
   * does not need this yet; it is here so a later release can.
   */
  language: string
  /** Every product this Loot can be scoped to, configured ones first. */
  apps: string[]
  /** The product this response was scoped to; "" for all apps. */
  app: string
  dev: boolean
  /** True when this Loot is running on synthetic demo data. */
  demo: boolean
  /** True when built-in website login (session cookie auth) is enabled. */
  auth?: boolean
  /** Server build version string (e.g. "v0.4.0" or "edge-25b4f62"). */
  version?: string
  listeners: number
}

/** One product, as GET /api/apps reports it. */
export interface AppProduct {
  name: string
  /** Source id -> the raw app names that source used for this product. */
  sources: Record<string, string[]>
  /** False for a product Loot inferred because no `apps:` entry claimed it. */
  configured: boolean
  events: number
  first_seen: string
}

/** One (source, app) pair no configured product claimed. */
export interface UnmappedApp {
  source: string
  app: string
  product: string
  events: number
  first_seen: string
}

/** The whole of GET /api/apps. */
export interface AppsResponse {
  products: AppProduct[]
  unmapped: UnmappedApp[]
}

export interface SourceInfo {
  name: string
  mode: 'poll' | 'webhook'
  poll_interval?: string
  last_poll_at: string | null
  last_error: string
  token_warning?: string
  token_expires_at?: string
  events: number
}

/**
 * Websocket envelope from GET /ws.
 *
 *   {"type":"hello"}                      on connect
 *   {"type":"drop","drop":…,"event":…}    a drop landed
 *   {"type":"drop","chest":true,…}        a drop revealed by opening a chest
 *   {"type":"chest","chests":[…]}         the set of unopened chests changed
 *   {"type":"quests"}                     the quest board changed — refetch
 *   {"type":"mysteries"}                  the casebook changed — refetch
 *   {"type":"codex"}                      an achievement unlocked — refetch
 *   {"type":"bosses"}                     a boss spawned, drained or died — refetch
 */
export interface WSMessage {
  type: 'hello' | 'drop' | 'chest' | 'quests' | 'mysteries' | 'codex' | 'bosses'
  drop?: Pick<
    Drop,
    'id' | 'event_id' | 'rarity' | 'title' | 'subtitle' | 'xp' | 'created_at' | 'chest_date' | 'revealed_at'
  >
  event?: Record<string, unknown>
  /** True when this drop arrived because a chest was opened. */
  chest?: boolean
  /** Present on `chest` messages: the chests still waiting. */
  chests?: ChestSummary[]
}

/** Turns an ISO 3166-1 alpha-2 code into its flag emoji. */
export function flagEmoji(iso2: string): string {
  if (!/^[A-Za-z]{2}$/.test(iso2)) return ''
  return String.fromCodePoint(
    ...iso2
      .toUpperCase()
      .split('')
      .map((c) => 0x1f1e6 + c.charCodeAt(0) - 65),
  )
}

/**
 * Compact relative time, e.g. "just now", "4m", "3h", "2d".
 *
 * Deliberately *not* `Intl.RelativeTimeFormat`: even its narrow style says
 * "4 min. ago" where this has to fit in the corner of a feed card, in a
 * one-line ticker and at the end of a notebook entry. So the unit suffixes are
 * messages instead — a translator can make them "4分" or "4 мин" and give each
 * one plural variants, and the English stays two characters wide.
 */
export function timeAgo(iso: string, now = Date.now()): string {
  const then = new Date(iso).getTime()
  if (Number.isNaN(then)) return ''

  const seconds = Math.floor((now - then) / 1000)
  if (seconds < 10) return m.time_just_now()
  if (seconds < 60) return m.time_seconds({ count: seconds })
  const minutes = Math.floor(seconds / 60)
  if (minutes < 60) return m.time_minutes({ count: minutes })
  const hours = Math.floor(minutes / 60)
  if (hours < 24) return m.time_hours({ count: hours })
  return m.time_days({ count: Math.floor(hours / 24) })
}

/** Formats an amount with its currency, or "" when there is no money involved. */
export function money(amount: number, currency: string): string {
  if (!amount) return ''
  try {
    return new Intl.NumberFormat(currentLocale(), {
      style: 'currency',
      currency: currency || 'USD',
      maximumFractionDigits: 2,
    }).format(amount)
  } catch {
    return `${amount.toFixed(2)} ${currency}`.trim()
  }
}

// --------------------------------------------------------------- vault types

/** The ranges GET /api/vault/summary accepts, and the labels the picker shows. */
export const VAULT_RANGES = ['7d', '30d', '90d', '365d'] as const

export type VaultRange = (typeof VAULT_RANGES)[number]

export interface VaultWindow {
  from: string
  to: string
  days: number
}

export interface VaultTotals {
  revenue_base: number
  units: number
  refunds: number
  drops: number
  events: number
  countries: number
}

/** One day of the (zero-filled) series; `by_source` maps source to revenue. */
export interface VaultPoint {
  day: string
  revenue_base: number
  units: number
  by_source: Record<string, number>
}

/** The shared body of every breakdown row. `share` is a fraction of revenue. */
export interface VaultSlice {
  revenue_base: number
  units: number
  share: number
}

export type SourceSlice = VaultSlice & { source: string }
export type AppSlice = VaultSlice & { app: string }
export type CountrySlice = VaultSlice & { country: string }

export interface VaultSubscriptions {
  active: number | null
  as_of: string | null
}

/** Sighted-but-not-banked numbers: RevenueCat's realtime view of today. */
export interface VaultRealtime {
  revenuecat_purchases_today: number
  revenuecat_amount_base_today: number
}

/** All-time per-app business summary, mirroring store.AppScorecard. */
export interface AppScorecard {
  product: string
  /** Always "all_time". */
  window?: string
  active: number
  downloads: number
  purchases: number
  /** The part of purchases with no charge (promo codes, free trials). */
  free_purchases?: number
  refunds: number
  revenue_base: number
}

/** The whole of GET /api/vault/summary. */
export interface VaultSummary {
  display_currency: string
  range: VaultWindow
  totals: VaultTotals
  prev_totals: VaultTotals
  series: VaultPoint[]
  by_source: SourceSlice[]
  by_app: AppSlice[]
  by_country: CountrySlice[]
  subscriptions: VaultSubscriptions
  realtime: VaultRealtime
  scorecards?: AppScorecard[]
}

// ----------------------------------------------------------------- formatting
//
// Every formatter below is built lazily and cached against the active locale.
// Lazily, because a module-level `new Intl.NumberFormat` would be constructed
// while this file is being imported — which is before main.ts has decided what
// language the page is in, and would pin every number on the page to English.

/** Currency formatter, cached per locale and currency: Intl is not cheap. */
const currencyFormatters = new Map<string, Intl.NumberFormat>()

function currencyFormatter(currency: string, fractionDigits: number): Intl.NumberFormat {
  const locale = currentLocale()
  const key = `${locale}/${currency}/${fractionDigits}`
  let fmt = currencyFormatters.get(key)
  if (!fmt) {
    try {
      fmt = new Intl.NumberFormat(locale, {
        style: 'currency',
        currency: currency || 'USD',
        minimumFractionDigits: fractionDigits,
        maximumFractionDigits: fractionDigits,
      })
    } catch {
      fmt = new Intl.NumberFormat(locale, {
        minimumFractionDigits: fractionDigits,
        maximumFractionDigits: fractionDigits,
      })
    }
    currencyFormatters.set(key, fmt)
  }
  return fmt
}

/** Formats an amount in the display currency, always (unlike `money`). */
export function currency(amount: number, code: string, fractionDigits = 2): string {
  return currencyFormatter(code, fractionDigits).format(amount ?? 0)
}

/** Whole-unit currency, for axis ticks and stat tiles that would look noisy. */
export function currencyCompact(amount: number, code: string): string {
  return currency(amount, code, Math.abs(amount) >= 1000 ? 0 : 2)
}

const integerFormats = new Map<string, Intl.NumberFormat>()

function integerFormat(): Intl.NumberFormat {
  const locale = currentLocale()
  let fmt = integerFormats.get(locale)
  if (!fmt) {
    fmt = new Intl.NumberFormat(locale, { maximumFractionDigits: 0 })
    integerFormats.set(locale, fmt)
  }
  return fmt
}

export function integer(value: number): string {
  return integerFormat().format(value ?? 0)
}

const compactFormats = new Map<string, Intl.NumberFormat>()

function compactFormat(): Intl.NumberFormat {
  const locale = currentLocale()
  let fmt = compactFormats.get(locale)
  if (!fmt) {
    fmt = new Intl.NumberFormat(locale, { notation: 'compact', maximumFractionDigits: 1 })
    compactFormats.set(locale, fmt)
  }
  return fmt
}

/** Compact whole number for chart y-axis ticks (e.g. "58.7K", "201"). */
export function integerCompact(value: number): string {
  if (Math.abs(value ?? 0) < 1000) return integer(value ?? 0)
  return compactFormat().format(value ?? 0)
}

const percentFormats = new Map<string, Intl.NumberFormat>()

function percentFormat(): Intl.NumberFormat {
  const locale = currentLocale()
  let fmt = percentFormats.get(locale)
  if (!fmt) {
    fmt = new Intl.NumberFormat(locale, { style: 'percent', maximumFractionDigits: 1 })
    percentFormats.set(locale, fmt)
  }
  return fmt
}

/** Formats a 0..1 share as a percentage. */
export function percent(share: number): string {
  return percentFormat().format(share ?? 0)
}

/** The direction of a period-over-period change; `flat` covers 0 and "no basis". */
export type Direction = 'up' | 'down' | 'flat'

export interface Delta {
  direction: Direction
  /** Formatted percentage, or "" when the previous period was empty. */
  label: string
}

/**
 * Percentage change against the previous period. With nothing to compare
 * against, the delta is deliberately neutral rather than "+100%".
 */
export function delta(current: number, previous: number): Delta {
  if (!previous) {
    if (!current) return { direction: 'flat', label: '' }
    return { direction: 'flat', label: m.delta_new() }
  }
  const change = (current - previous) / Math.abs(previous)
  if (Math.abs(change) < 0.0005) return { direction: 'flat', label: percentFormat().format(0) }
  return {
    direction: change > 0 ? 'up' : 'down',
    label: `${change > 0 ? '+' : ''}${percentFormat().format(change)}`,
  }
}

/** "Aug 18" style day label for chart axes and tooltips. */
export function dayLabel(day: string, withYear = false): string {
  const parsed = new Date(`${day}T00:00:00Z`)
  if (Number.isNaN(parsed.getTime())) return day
  return parsed.toLocaleDateString(currentLocale(), {
    month: 'short',
    day: 'numeric',
    year: withYear ? 'numeric' : undefined,
    timeZone: 'UTC',
  })
}

/** One row of a vault breakdown panel (by source, app or country). */
export interface BreakdownRow {
  /** Stable identity, used as the key and for the bar color. */
  key: string
  label: string
  /** Rendered before the label; the country panel puts a flag here. */
  prefix?: string
  revenue_base: number
  units: number
  share: number
}

// -------------------------------------------------------------- hearth types

/** One rung of the settlement ladder, mirroring internal/core/hearth.go. */
export interface HearthTier {
  name: string
  index: number
  /** Inclusive lower bound on population / largest country's population. */
  min_share: number
}

/** Where the account stands on the era ladder. */
export interface HearthEra {
  name: string
  index: number
  /** Total XP at which this era began. */
  min_xp: number
  /** XP earned inside this era. */
  xp: number
  /** The era after this one, or "" at the top of the ladder. */
  next_name: string
  /** Total XP the next era starts at; 0 at the top. */
  next_xp: number
  /** XP still owed to the next era; 0 at the top. */
  to_next: number
  /** 0..1 through the current era. */
  progress: number
}

/** One settlement: a country, its people and its money. */
export interface HearthCountry {
  country: string
  population: number
  revenue_base: number
  /** Business days: the first and latest event from this country. */
  first_seen: string
  last_seen: string
  drops: number
  tier: HearthTier
  /** Population as a fraction of the largest country's. */
  share: number
}

/** The whole fleet added up — every event with no country at all. */
export interface HearthUnknown {
  population: number
  revenue_base: number
}

/**
 * One vessel: everybody a single source counted but never located. Flathub
 * reports installs but not where, so its people sail rather than settle. A
 * vessel is never a country and is never counted as one.
 */
export interface HearthVessel {
  /** The source id ("flathub"), which picks the ship's name and anchorage. */
  source: string
  population: number
  revenue_base: number
  /** Business days: the first and latest countryless event from this source. */
  first_seen: string
  last_seen: string
  /** How big the vessel reads, against the largest settlement. */
  tier: HearthTier
}

/** One row of the arrivals ticker. */
export interface HearthDrop {
  id: string
  rarity: Rarity
  country: string
  title: string
  subtitle: string
  kind: string
  created_at: string
}

/**
 * What an audience figure measures. Three of these are a level — how many are
 * there now — and one is a running total that can only grow; the UI never adds
 * the two kinds together.
 */
export type AudienceBasis = 'weekly_devices' | 'active_devices' | 'active_users' | 'arrivals'

/** One store's reading of one product's audience. */
export interface AudienceSource {
  source: string
  count: number
  basis: AudienceBasis
  /** Lifetime installs for an active-basis store that also reports installs (Google Play). */
  all_time?: number
  /** True when a cross-platform active source (RevenueCat or unfiltered GA4) already includes this store's users. */
  superseded?: boolean
  /** The business day the snapshot describes; absent for `arrivals`. */
  as_of?: string
}

/** How often one kind of release file has been downloaded. */
export interface AssetDownloads {
  format: string
  count: number
}

/** All-time business summary for one product, mirroring store.ProductScorecard. */
export interface ProductScorecard {
  downloads: number
  purchases: number
  refunds: number
  revenue_base: number
}

/** Who has one product now, store by store, mirroring store.ProductAudience. */
export interface ProductAudience {
  product: string
  /** The sum of the sources that report a current installed base. */
  current: number
  /** The sum of the sources that only report arrivals. Never added to `current`. */
  arrivals: number
  sources: AudienceSource[]
  downloads: AssetDownloads[]
  scorecard?: ProductScorecard
}

/** The whole of GET /api/hearth. */
export interface Hearth {
  /** ISO2 of the capital: home_country, or the biggest settlement. */
  capital: string
  display_currency: string
  era: HearthEra
  total_xp: number
  /** Totals across every country; the unknown bucket is counted apart. */
  population: number
  revenue_base: number
  unknown: HearthUnknown
  /** The countryless population, one vessel per source; `unknown` is its sum. */
  fleet: HearthVessel[]
  countries: HearthCountry[]
  /** Who has each product now. Absent from servers older than the audience. */
  audience?: ProductAudience[]
  tiers: HearthTier[]
  recent: HearthDrop[]
}

/** The ranges GET /api/hearth/trend accepts, matching week/month/quarter/YTD/year/all. */
export const TREND_RANGES = ['7d', '30d', '90d', 'ytd', '1y', 'all'] as const

export type TrendRange = (typeof TREND_RANGES)[number]

export type TrendKind = 'level' | 'cumulative'

export type TrendMetric =
  | 'audience'
  | 'population'
  | 'settlements'
  | 'revenue'
  | 'fleet'
  | 'downloads'
  | 'country'
  | 'xp'

/** Identifies one Hearth metric to drill into. */
export interface HearthTrendTarget {
  metric: TrendMetric
  product?: string
  source?: string
  format?: string
  country?: string
}

/** Stable string key for comparing two HearthTrendTarget selections. */
export function trendTargetKey(t: HearthTrendTarget | null): string {
  if (!t) return ''
  return [t.metric, t.product ?? '', t.source ?? '', t.format ?? '', t.country ?? ''].join('|')
}

/** One business day of a Hearth trend series. */
export interface TrendPoint {
  day: string
  /** Level or running cumulative total, or null before/after a level store reported. */
  value: number | null
  /** Daily additions (cumulative) or day-over-day delta (level). */
  daily: number
  /** Optional breakdown of `value` across stores or package formats. */
  by_series?: Record<string, number>
}

/** The ranges GET /api/reviews accepts. */
export const REVIEWS_RANGES = ['30d', '90d', '1y', 'all'] as const

export type ReviewsRange = (typeof REVIEWS_RANGES)[number]

export type ReviewStarFilter = 'all' | '5' | '4' | '3' | 'low'

export interface ReviewItem {
  id: string
  source: string
  product: string
  country?: string
  rating: number
  title?: string
  body?: string
  author?: string
  app_version?: string
  device?: string
  language?: string
  reply_text?: string
  reply_date?: string
  url?: string
  day: string
  occurred_at: string
}

export interface StoreRatingSummary {
  source: string
  average_rating: number
  rating_count: number
  review_count: number
  as_of?: string
}

export interface AppRatingSummary {
  product: string
  average_rating: number
  rating_count: number
  review_count: number
  distribution: [number, number, number, number, number]
  stores: StoreRatingSummary[]
}

export interface RatingTrendPoint {
  day: string
  average_rating: number | null
  review_count: number
  rating_count: number
}

export interface ReviewsSummary {
  range: string
  from: string
  to: string
  average_rating: number
  total_ratings: number
  total_reviews: number
  low_reviews: number
  five_star_share: number
  distribution: [number, number, number, number, number]
  by_app: AppRatingSummary[]
  trend: RatingTrendPoint[]
  reviews: ReviewItem[]
}

/** The whole of GET /api/hearth/trend. */
export interface HearthTrend {
  metric: TrendMetric
  range: TrendRange
  from: string
  to: string
  days: number
  kind: TrendKind
  unit: 'count' | 'money' | 'xp'
  basis?: AudienceBasis
  display_currency?: string
  current: number
  start: number
  change: number
  peak: number
  peak_day?: string
  first_day?: string
  last_day?: string
  series_names?: string[]
  points: TrendPoint[]
}

// --------------------------------------------------------------- quest types

/**
 * What a quest counts, mirroring internal/core. Each one is a SQL aggregate
 * over events and drops inside the quest's window.
 */
export const METRICS = [
  'revenue',
  'units',
  'installs',
  'subscribers',
  'drops',
  'settlements',
  'stars',
  'xp',
] as const

export type Metric = (typeof METRICS)[number]

/**
 * The glyph that stands for a metric. How it *reads* is `metricLabel()` in
 * labels.ts, because that half is a sentence and this half is not.
 */
export const METRIC_ICON: Record<Metric, string> = {
  revenue: '◈',
  units: '▦',
  installs: '⤓',
  subscribers: '☗',
  drops: '◆',
  settlements: '⚑',
  stars: '★',
  xp: '✦',
}

/** A quest is only ever running, finished, or quietly over. Never "failed". */
export type QuestStatus = 'active' | 'completed' | 'expired'

/** One goal over one window of days, as GET /api/quests returns it. */
export interface Quest {
  id: string
  /** `auto` was generated from your history, `custom` you set yourself. */
  kind: 'auto' | 'custom'
  metric: Metric
  target: number
  app: string
  source: string
  /** Inclusive days (YYYY-MM-DD). */
  window_start: string
  window_end: string
  title: string
  status: QuestStatus
  /** Progress, and 0..1 of the target it represents. */
  value: number
  pct: number
  /** Today counts; 0 once the window has ended. */
  days_left: number
  /** What the completion drop paid. */
  xp: number
  created_at: string
  completed_at?: string | null
  updated_at?: string | null
}

/** The whole of GET /api/quests. */
export interface QuestBoard {
  active: Quest[]
  recent: Quest[]
}

/** The body of POST /api/quests. */
export interface NewQuest {
  metric: Metric
  target: number
  app?: string
  source?: string
  window: 'week' | 'month' | { start: string; end: string }
  title?: string
}

// ------------------------------------------------------------- mystery types

export type MysteryKind = 'spike' | 'dip' | 'refund_spike' | 'record' | 'new_country_cluster' | 'silence'

export type MysteryStatus = 'open' | 'solved' | 'dismissed'

/** One day of a mystery's sparkline. */
export interface MysteryPoint {
  day: string
  value: number
}

/** The context a mystery carries so its card can be drawn and understood. */
export interface MysteryDetail {
  series: MysteryPoint[]
  /** The robust centre (median) and spread (MAD) the day was measured against. */
  baseline: number
  deviation: number
  /** observed / expected, 0 when there was nothing to divide by. */
  ratio: number
  /** `money` formats in the display currency, `count` as a plain number. */
  unit: 'money' | 'count'
  /**
   * One line on what tripped the detector, in English, written when the
   * mystery was raised. The card writes its own from the facts below and
   * prints this only when it cannot — see prose.ts.
   */
  why?: string

  /** How many trailing days the baseline was measured over (a record's why). */
  baseline_days?: number
  /** A silent source: days missed, days reported in the seven before that. */
  missing_days?: number
  reported_days?: number
  /** That store's own settlement lag, already allowed for in `missing_days`. */
  lag_days?: number
  /** How many countries were founded on the flagged day (a cluster). */
  countries?: number
}

/** One flagged day: something the numbers did that the days before it do not
 * explain. */
export interface Mystery {
  id: string
  kind: MysteryKind
  source: string
  app: string
  metric: string
  day: string
  observed: number
  expected: number
  /** Modified z-score of the flagged day, signed. */
  z: number
  title: string
  detail?: MysteryDetail
  status: MysteryStatus
  /** Your own explanation, written when solving it. */
  note: string
  created_at: string
  resolved_at?: string | null
}

/** The whole of GET /api/mysteries. */
export interface Casebook {
  open: Mystery[]
  resolved: Mystery[]
}

// --------------------------------------------------------------- codex types

/**
 * How grand a trophy is, mirroring internal/core. A tier decides the rarity of
 * the drop an unlock pays, which is why the wall can say "rare" next to
 * "silver" without a second table.
 */
export const TIERS = ['bronze', 'silver', 'gold', 'legendary'] as const

export type Tier = (typeof TIERS)[number]

/** The drop rarity each tier pays out at; mirrors internal/rules/default.yaml. */
export const TIER_RARITY: Record<Tier, Rarity> = {
  bronze: 'uncommon',
  silver: 'rare',
  gold: 'epic',
  legendary: 'legendary',
}

/** What an unlock at each tier is worth. */
export const TIER_XP: Record<Tier, number> = {
  bronze: 50,
  silver: 150,
  gold: 400,
  legendary: 1000,
}

/** Small facts about an unlock; `backfilled` means it was already earned when
 * Loot first looked. */
export interface AchievementMeta {
  backfilled?: boolean
  earned_day?: string
}

/** One trophy: locked with a progress bar, or unlocked with the day it was won. */
export interface Achievement {
  id: string
  key: string
  tier: Tier
  title: string
  description: string
  /** Null while locked; when it was *earned*, which may predate Loot noticing. */
  unlocked_at: string | null
  progress_value: number
  progress_target: number
  /** The noun the progress line reads in: "countries", "chests". */
  unit: string
  /** True when the progress pair is money in the display currency. */
  money: boolean
  meta?: AchievementMeta
  /** progress_value / progress_target, clamped to 0..1. */
  pct: number
}

/** A "best ever" day. */
export interface DayRecord {
  day: string
  value: number
}

export interface SourceDayRecord extends DayRecord {
  source: string
}

/** The longest unbroken run of days that earned money, and when it ended. */
export interface RunRecord {
  days: number
  ended_on: string
}

/** The biggest single drop Loot has ever minted. */
export interface BiggestDrop {
  id: string
  title: string
  subtitle: string
  rarity: Rarity
  xp: number
  day: string
  source: string
}

/** Every "best ever" the Codex knows. Computed on read, so records only rise. */
export interface CodexRecords {
  best_revenue_day: DayRecord
  best_revenue_day_by_source: SourceDayRecord[]
  best_units_day: DayRecord
  best_install_day: DayRecord
  most_drops_day: DayRecord
  most_xp_day: DayRecord
  most_countries_day: DayRecord
  longest_revenue_run: RunRecord
  biggest_drop: BiggestDrop | null
  first_event_day: string
  days_since_first_event: number
}

/** The lifetime column: everything that has ever happened, counted. */
export interface CodexTotals {
  revenue_base: number
  units: number
  refunds: number
  installs: number
  drops: number
  xp: number
  era: HearthEra
  chests_opened: number
  countries: number
  continents: number
  currencies: number
  quests_completed: number
  mysteries_solved: number
  stars: number
  record_days: number
}

/** The whole of GET /api/codex. */
export interface CodexBoard {
  display_currency: string
  achievements: Achievement[]
  unlocked: number
  total: number
  records: CodexRecords
  totals: CodexTotals
}

// ---------------------------------------------------------------- recap types

/** The window a recap covers: one month, or one calendar year. */
export interface RecapPeriod {
  kind: 'month' | 'season'
  /** What the API accepts to ask for it again: "2026-07" or "2026". */
  key: string
  label: string
  from: string
  to: string
  days: number
  /** True while the window is still running. */
  partial: boolean
}

/** A period-over-period change, stated neutrally — never as a verdict. */
export interface RecapDelta {
  previous: number
  change: number
  /** Fractional change (0.12 for +12%); 0 without a basis. */
  pct: number
  direction: Direction
  /** False when the previous period was empty, so a percentage would be noise. */
  has_basis: boolean
}

/** One "the biggest of these" answer. */
export interface RecapTop {
  key: string
  revenue_base: number
  units: number
}

/** A country founded inside the window. */
export interface RecapCountry {
  country: string
  day: string
}

/**
 * One line of the poster's caption, as facts rather than as a sentence.
 *
 * `kind` says which line it is and `args` carries what it is made of: days as
 * YYYY-MM-DD, money as a raw number in the recap's display currency. The card
 * writes the sentence — see `highlightLine` in prose.ts — and skips a kind it
 * does not know, so a newer server can add one without breaking an older tab.
 */
export interface RecapHighlight {
  kind: string
  args?: Record<string, unknown>
}

/** One day of the recap sparkline. */
export interface RecapPoint {
  day: string
  value: number
}

/** The whole of GET /api/recap. */
export interface Recap {
  period: RecapPeriod
  display_currency: string
  /** True when nothing at all happened, so the card says so kindly. */
  empty: boolean

  revenue_base: number
  revenue_delta: RecapDelta
  units: number
  units_delta: RecapDelta
  refunds: number
  installs: number

  new_countries: RecapCountry[]
  best_day: DayRecord
  top_app: RecapTop
  top_country: RecapTop
  top_source: RecapTop

  drops: number
  drops_by_rarity: Record<string, number>
  /** The rarest rarity that actually dropped; the poster's gradient. */
  top_rarity: string
  xp: number

  level_start: number
  level_end: number
  era_start: string
  era_end: string

  chests_opened: number
  quests_completed: number
  mysteries_solved: number
  achievements_unlocked: Achievement[]

  /** Short, ordered lines: the caption of the poster. */
  highlights: RecapHighlight[]
  series: RecapPoint[]
}

/** What GET /api/recap answers with: the recap, and the picker's options. */
export interface RecapResponse {
  recap: Recap
  periods: RecapPeriod[]
}

/**
 * "Aug 2026"-style month label for the recap picker.
 *
 * `period.label` is the server's own English rendering and is deliberately not
 * used: the picker reads the same window in the reader's language. The key
 * ("2026-08") is the fallback for a window whose days will not parse.
 */
export function monthLabel(period: RecapPeriod): string {
  if (period.kind === 'season') return period.key
  const parsed = new Date(`${period.from}T00:00:00Z`)
  if (Number.isNaN(parsed.getTime())) return period.key
  return parsed.toLocaleDateString(currentLocale(), { month: 'short', year: 'numeric', timeZone: 'UTC' })
}

// ---------------------------------------------------------------- boss types

/**
 * A boss is a crash cluster with a name and a health bar, mirroring
 * internal/core. It is only ever `alive`, `slain` or `faded` — there is no
 * "failed" and no "overdue", because a dashboard that spends a fortnight
 * scolding you has already spent the feeling the kill was supposed to give.
 */
export type BossStatus = 'alive' | 'slain' | 'faded'

/** Crashes and ANRs are told apart because the fix is usually a different one. */
export type BossKind = 'crash' | 'anr'

/** One day of a boss's sparkline. */
export interface BossPoint {
  day: string
  value: number
}

/** One fight, as GET /api/bosses returns it. */
export interface Boss {
  id: string
  /** `<source>:<app>:<version>|<issue>` — one fight per key, ever. */
  key: string
  source: string
  app: string
  /** The generated monster name, deterministic from `key`. */
  name: string
  /** The human line under it: the crash's own title, or "Crashes in v2.3.1". */
  title: string
  /**
   * The crash reporter's own title, or "" when Loot generated one. A generated
   * title is a sentence the card writes itself; see `bossTitle` in prose.ts.
   * Absent from a server older than this field.
   */
  issue_title?: string
  version: string
  /** `version` as a title says it: "v2.3.1", "build 412", or "" for none. */
  version_label?: string
  issue_id: string
  /** Opening strength, and what the most recent completed day says. */
  hp_max: number
  hp: number
  users_affected: number
  spawned_at: string
  spawned_day: string
  last_hit_at?: string | null
  status: BossStatus
  slain_at?: string | null
  peak_day: string
  /** What the kill paid; 0 while the fight is still on. */
  xp_awarded: number

  /** hp / hp_max, clamped to 0..1: how full the bar is. */
  pct: number
  /** How far it has fallen from hp_max, 0..1 — the "−63%" line. */
  down_pct: number
  /** The spawn day counts as day one. */
  days_alive: number
  /** True when the fight got worse before it got better. Said once, quietly. */
  enraged: boolean
  /** What HP counts: "crashes" or "users". */
  unit: string
  url?: string
  kind?: BossKind
  /** The trailing fortnight, oldest first. */
  series: BossPoint[]
}

/** The whole of GET /api/bosses. */
export interface BossBoard {
  alive: Boss[]
  recent: Boss[]
}

// ----------------------------------------------------------------- funnel types
//
// Mirrors core.FunnelReport (internal/core/funnel.go) field for field. Every
// `number | null` is a Go pointer: null means Loot has no reading for it,
// which is not the same as zero and must never be drawn as zero.

/** The day ranges the Road page offers; sent as `?days=`. */
export const ROAD_RANGES = [7, 14, 30] as const

export type RoadRange = (typeof ROAD_RANGES)[number]

/** One day of the funnel, top to bottom. `totals` reuses it with day "". */
export interface FunnelDay {
  day: string
  spend: number | null
  impressions: number | null
  link_clicks: number | null
  landing_page_views: number | null
  /** The ones the ad platform attributed to an ad. */
  conversions: number | null
  /** Counted by the operator's own redirector. */
  link_visits: number | null
  /** The operator's own per-link event counts, by event name. */
  link_events?: Record<string, number>
  /** The configured website event across all visitors, paid or not. */
  site_events: number | null
  /** From the stores, for every customer, not only the ones an ad sent. */
  installs: number | null
  purchases: number | null
  free_purchases?: number | null
  revenue: number | null
}

/** One ad's totals over the report's days. */
export interface FunnelAd {
  app?: string
  source: string
  ad_id: string
  ad: string
  adset: string
  campaign: string
  /** The platform's own delivery word ("ACTIVE", "PAUSED", ...), verbatim. */
  status: string
  spend: number
  impressions: number
  link_clicks: number
  landing_page_views: number
  conversions: number
  /** False when the platform never reported the chosen conversion for it. */
  tracked: boolean
  /** null when no tracked link could be tied to this ad. */
  link_visits: number | null
  /** The operator's own event counts for the link tied to this ad. */
  link_events?: Record<string, number>
  /** Landing page views per day, aligned with FunnelReport.days. */
  series: number[]
}

/**
 * One thing worth a look, as a code plus the numbers its sentence needs. The
 * page owns the sentence (see noteText in RoadPage.svelte); the server owns
 * when to say it. The params each code reads:
 *
 *   untracked             ads (count; unused by the sentence)
 *   spend_no_conversions  spend (money); names an ad
 *   concentrated          pct (0..100, share of spend); names an ad
 *   cost_rising           day, cost (money), previous (money)
 *   store_lag             installs_as_of (day), days (count; unused)
 *   budget_check          spend (money), rate (conversions per 100 page views)
 *
 * These are the names internal/funnel/notes.go emits.
 *
 * Money params are in FunnelReport.currency. A note missing a param its
 * sentence needs is skipped rather than said with a hole in it.
 */
export interface FunnelNote {
  code: string
  ad_id?: string
  ad?: string
  params?: Record<string, unknown>
}

/** The stages `as_of` is keyed by. */
export type FunnelStageSource = 'ads' | 'links' | 'site_events' | 'installs' | 'sales'

/** The whole of GET /api/funnel. */
export interface FunnelReport {
  /** False when no funnel source has ever reported anything in scope. */
  enabled: boolean
  product: string
  from: string
  to: string
  currency: string
  /** The operator's name for the chosen conversion, or "" for the generic word. */
  conversion_label: string
  /** The website event counted in site_events, or "" when none is configured. */
  site_event: string
  days: FunnelDay[]
  ads: FunnelAd[]
  totals: FunnelDay
  notes: FunnelNote[]
  /** Newest day each stage has any reading for; a stage never heard from is absent. */
  as_of: Partial<Record<FunnelStageSource, string>>
}

// ---------------------------------------------------------------- brand types

export const BRAND_RANGES = [7, 14, 30, 90] as const

export type BrandRange = (typeof BRAND_RANGES)[number]

export interface SocialTotals {
  followers: number
  following: number
  follower_ratio: number
  listed: number
  lifetime_posts: number
  net_followers: number
  net_followers_prev: number
  posts_in_range: number
  impressions: number
  impressions_prev: number
  impressions_30d?: number
  impressions_90d: number
  engagements: number
  engagement_rate: number
  likes: number
  replies: number
  reposts: number
  quotes: number
  bookmarks: number
  breakout_posts: number
  watch_hours: number
  watch_hours_prev: number
  has_watch_hours: boolean
  revenue_base: number
  revenue_base_prev: number
  rpm: number
  has_revenue: boolean
}

export interface SocialAccount {
  source: string
  source_name: string
  account: string
  display_name?: string
  url?: string
  followers: number
  following: number
  follower_ratio: number
  listed: number
  lifetime_posts: number
  lifetime_views?: number
  net_followers: number
  posts_in_range: number
  impressions: number
  impressions_30d?: number
  impressions_90d: number
  engagements: number
  bookmarks: number
  engagement_rate: number
  watch_hours?: number
  watch_hours_365d?: number
  shorts_views_90d?: number
  revenue_base?: number
  rpm?: number
  monetized?: boolean
  last_day?: string
}

export interface SocialDayPoint {
  day: string
  followers: number | null
  followers_by_source?: Record<string, number>
  net_followers: number
  net_followers_by_source?: Record<string, number>
  following: number | null
  posts: number
  impressions: number
  impressions_by_source?: Record<string, number>
  engagements: number
  bookmarks: number
  likes: number
  replies: number
  reposts: number
  engagement_rate: number
  watch_hours: number
  watch_hours_by_source?: Record<string, number>
  revenue_base: number
  revenue_base_by_source?: Record<string, number>
  thumbnail_impressions?: number
  thumbnail_ctr?: number
}

export interface SocialTrafficPoint {
  source: string
  views: number
  watch_hours?: number
  share?: number
}

export interface SocialYouTubeVideo {
  post_id: string
  account: string
  title: string
  url?: string
  day: string
  published_at: string
  views: number
  watch_hours: number
  duration_seconds?: number
  avg_view_duration_sec: number
  avg_view_percentage: number
  likes: number
  comments: number
  shares: number
  subscribers_gained: number
  subscriber_rate: number
  thumbnail_impressions?: number
  thumbnail_ctr?: number
  breakout: boolean
  gateway: boolean
}

export interface SocialYouTubeInsights {
  avg_view_duration_sec: number
  avg_view_duration_prev: number
  avg_view_percentage: number
  avg_view_percentage_prev: number
  has_retention: boolean
  thumbnail_impressions: number
  thumbnail_impressions_prev: number
  thumbnail_ctr: number
  thumbnail_ctr_prev: number
  has_reach: boolean
  subscriber_views: number
  non_subscriber_views: number
  subscriber_watch_hours: number
  non_subscriber_watch_hours: number
  has_audience_split: boolean
  traffic_sources: SocialTrafficPoint[]
  videos: SocialYouTubeVideo[]
}

export interface SocialPostRow {
  source: string
  source_name: string
  post_id: string
  account: string
  text?: string
  url?: string
  day: string
  published_at: string
  impressions: number
  likes: number
  replies: number
  reposts: number
  quotes: number
  bookmarks: number
  engagements: number
  engagement_rate: number
  duration_seconds?: number
  watch_hours?: number
  breakout: boolean
}

export interface SocialGoal {
  source: string
  source_name: string
  account: string
  program: string
  metric: string
  current: number
  target: number
  progress: number
  met: boolean
}

/** The whole of GET /api/social. */
export interface SocialReport {
  enabled: boolean
  product?: string
  display_currency?: string
  from: string
  to: string
  totals: SocialTotals
  accounts: SocialAccount[]
  days: SocialDayPoint[]
  posts: SocialPostRow[]
  goals: SocialGoal[]
  youtube?: SocialYouTubeInsights
}
