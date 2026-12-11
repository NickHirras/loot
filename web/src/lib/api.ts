import type {
  Achievement,
  AppProduct,
  AppsResponse,
  Boss,
  BossBoard,
  BrandRange,
  Casebook,
  ChestSummary,
  CodexBoard,
  Drop,
  FunnelAd,
  FunnelDay,
  FunnelNote,
  FunnelReport,
  Hearth,
  HearthCountry,
  HearthDrop,
  HearthTier,
  HearthTrend,
  HearthTrendTarget,
  HearthVessel,
  Mystery,
  NewQuest,
  Quest,
  QuestBoard,
  Recap,
  RecapPeriod,
  RecapResponse,
  ReviewsRange,
  ReviewsSummary,
  ReviewStarFilter,
  RoadRange,
  SocialAccount,
  SocialDayPoint,
  SocialGoal,
  SocialPostRow,
  SocialReport,
  SourceInfo,
  Stats,
  TrendPoint,
  TrendRange,
  UnmappedApp,
  VaultRange,
  VaultSummary,
} from './types'
import { questErrorLabel } from './labels'
import { currentLocale } from './locale'

/**
 * The app scope, as a plain module variable rather than as reactive state.
 *
 * Every read endpoint takes `?app=<product>`, so rather than thread a scope
 * argument through two dozen call sites, the scope lives here and every
 * request picks it up. It is deliberately *not* `$state`: `scope.svelte.ts`
 * owns the reactive copy the UI renders and pushes it down here, which keeps
 * api.ts free of Svelte imports and — more usefully — keeps a fetch from
 * becoming a reactive dependency of whatever effect happened to trigger it.
 */
let currentScope = ''

/** Sets the product every subsequent request is scoped to. "" is all apps. */
export function setScope(product: string): void {
  currentScope = product
}

/** The product requests are currently scoped to. */
export function getScope(): string {
  return currentScope
}

/** Adds `app=` to a parameter set when a scope is active. */
function withScope(params: URLSearchParams): URLSearchParams {
  if (currentScope) params.set('app', currentScope)
  return params
}

/** Renders a scoped query string, including the leading "?", or "". */
function scopeQuery(): string {
  return currentScope ? `?app=${encodeURIComponent(currentScope)}` : ''
}

/**
 * The one fetch in this file.
 *
 * Everything goes through here so that `Accept-Language` cannot drift: the
 * server is told which language the page is in on every request, including the
 * ones that only write. Nothing reads it back yet — the API still answers in
 * English — but the header is what a later release will translate against, and
 * a header added in one of three places is a header that is wrong in two.
 */
export async function request(path: string, init: RequestInit = {}): Promise<Response> {
  const res = await fetch(path, {
    ...init,
    headers: {
      Accept: 'application/json',
      'Accept-Language': currentLocale(),
      ...init.headers,
    },
  })
  // If a browser session cookie expired while the tab was open, bounce cleanly
  // to the built-in login screen rather than leaving the UI stuck on 401s.
  if (res.status === 401 && typeof window !== 'undefined' && window.location.pathname !== '/login') {
    window.location.assign('/login')
  }
  return res
}

export async function getJSON<T>(path: string): Promise<T> {
  const res = await request(path)
  if (!res.ok) throw new Error(`${path}: ${res.status} ${res.statusText}`)
  return (await res.json()) as T
}

export async function postJSON(path: string, body: unknown): Promise<Response> {
  const res = await request(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
  if (!res.ok) throw new Error(await errorText(res, path))
  return res
}

/**
 * The API answers a rejected request with `{"error": "…"}` and a reason worth
 * showing — "target must be greater than zero" is more use in a form than
 * "400 Bad Request".
 *
 * A refusal that Loot itself raised also carries a stable `code` (and, for the
 * two whose sentence quotes the offending input, a `value`), which is what
 * gets shown: the `error` string is English, and the code is the same refusal
 * in whatever language this dashboard speaks. Anything without a code — a
 * malformed body, a proxy in the way — falls back to the server's own words.
 */
async function errorText(res: Response, path: string): Promise<string> {
  try {
    const body = (await res.json()) as { error?: string; code?: string; value?: string }
    if (body?.error) return questErrorLabel(body.code ?? '', body.error, body.value ?? '')
  } catch {
    // Not JSON, or no body at all: fall back to the status line.
  }
  return `${path}: ${res.status} ${res.statusText}`
}

export async function fetchDrops(limit = 100, before?: string): Promise<{ drops: Drop[]; next_before: string }> {
  const params = withScope(new URLSearchParams({ limit: String(limit) }))
  if (before) params.set('before', before)
  const data = await getJSON<{ drops: Drop[] | null; next_before: string }>(`/api/drops?${params}`)
  return { drops: data.drops ?? [], next_before: data.next_before ?? '' }
}

export function fetchStats(): Promise<Stats> {
  return getJSON<Stats>(`/api/stats${scopeQuery()}`)
}

export async function fetchSources(): Promise<SourceInfo[]> {
  const data = await getJSON<{ sources: SourceInfo[] | null }>('/api/sources')
  return data.sources ?? []
}

/**
 * What apps this Loot knows about: the configured products, anything a source
 * reported that no mapping claimed, and the evidence for both.
 *
 * Deliberately unscoped — it is the list you pick a scope *from*.
 */
export async function fetchApps(): Promise<AppsResponse> {
  const data = await getJSON<{ products: AppProduct[] | null; unmapped: UnmappedApp[] | null }>('/api/apps')
  return { products: data.products ?? [], unmapped: data.unmapped ?? [] }
}

export function fetchVaultSummary(range: VaultRange): Promise<VaultSummary> {
  const params = withScope(new URLSearchParams({ range }))
  return getJSON<VaultSummary>(`/api/vault/summary?${params}`)
}

export async function fetchReviews(
  range: ReviewsRange,
  source = '',
  stars: ReviewStarFilter = 'all',
): Promise<ReviewsSummary> {
  const params = withScope(new URLSearchParams({ range }))
  if (source) params.set('source', source)
  if (stars !== 'all') params.set('stars', stars)
  const data = await getJSON<
    Omit<ReviewsSummary, 'by_app' | 'trend' | 'reviews'> & {
      by_app: ReviewsSummary['by_app'] | null
      trend: ReviewsSummary['trend'] | null
      reviews: ReviewsSummary['reviews'] | null
    }
  >(`/api/reviews?${params}`)
  return {
    ...data,
    by_app: data.by_app ?? [],
    trend: data.trend ?? [],
    reviews: data.reviews ?? [],
  }
}

export async function fetchChests(): Promise<ChestSummary[]> {
  const data = await getJSON<{ chests: ChestSummary[] | null }>('/api/chest')
  return data.chests ?? []
}

/** What POST /api/chest/open answers with. */
export interface ChestOpenResult {
  /** The first (oldest) chest opened, or "" if there was nothing to open. */
  opened: string
  /**
   * Every chest opened, oldest first. One entry for a single open; the whole
   * batch for `{"all":true}`. `drops` is one flat list across all of them,
   * already in the order it should be revealed: chest by chest, and within a
   * chest quietest news first.
   */
  opened_dates: string[]
  count: number
  drops: Drop[]
  /**
   * What is left unopened. `null` means the server said nothing about it —
   * which is not the same as "nothing left", so the caller must refetch rather
   * than believe an empty list it was never given.
   */
  chests: ChestSummary[] | null
}

async function postChestOpen(body: Record<string, unknown>): Promise<ChestOpenResult> {
  const res = await postJSON('/api/chest/open', body)
  const data = (await res.json()) as Partial<ChestOpenResult>
  const drops = data.drops ?? []
  return {
    opened: data.opened ?? '',
    // A server that predates bulk opens answers with `opened` alone; derive
    // the list from it so callers only have to read one field.
    opened_dates: data.opened_dates ?? (data.opened ? [data.opened] : []),
    count: data.count ?? 0,
    drops,
    chests: data.chests ?? null,
  }
}

/** Opens a chest. An empty date opens the oldest one, which is the default. */
export function openChest(date = ''): Promise<ChestOpenResult> {
  return postChestOpen(date ? { date } : {})
}

/** Opens every chest waiting, oldest first, in one request. */
export function openAllChests(): Promise<ChestOpenResult> {
  return postChestOpen({ all: true })
}

/** The body POST /api/dev/fake accepts; every field is optional. */
export interface FakeDropRequest {
  rarity?: string
  kind?: string
  app?: string
  country?: string
  amount?: number
  currency?: string
  quantity?: number
  day?: string
  chest?: boolean
  silent?: boolean
}

/** Fires a synthetic drop. Only mounted when the server runs with dev enabled. */
export async function fireFakeDrop(req: FakeDropRequest): Promise<void> {
  await postJSON('/api/dev/fake', req)
}

/**
 * The websocket URL for this page, honouring https and any base path.
 *
 * The language rides on the query string because a websocket handshake is the
 * one request the app cannot put a header on. Without it a live drop would
 * arrive in the language the *server* was configured with while the feed
 * beside it was fetched in the reader's, which is visible the moment a drop
 * lands: the same sentence, twice, in two languages.
 */
export function websocketURL(): string {
  const proto = location.protocol === 'https:' ? 'wss:' : 'ws:'
  return `${proto}//${location.host}/ws?lang=${encodeURIComponent(currentLocale())}`
}

/**
 * The globe: settlements, era, capital and the recent arrivals ticker.
 *
 * Go marshals an empty slice as `null`, so every list the page iterates is
 * defaulted here rather than guarded at each of its half-dozen call sites.
 */
export async function fetchHearth(): Promise<Hearth> {
  const data = await getJSON<
    Omit<Hearth, 'countries' | 'fleet' | 'tiers' | 'recent'> & {
      countries: HearthCountry[] | null
      fleet: HearthVessel[] | null
      tiers: HearthTier[] | null
      recent: HearthDrop[] | null
    }
  >(`/api/hearth${scopeQuery()}`)
  return {
    ...data,
    countries: data.countries ?? [],
    fleet: data.fleet ?? [],
    tiers: data.tiers ?? [],
    recent: data.recent ?? [],
  }
}

/** Daily time series for one Hearth metric over a selected window. */
export async function fetchHearthTrend(target: HearthTrendTarget, range: TrendRange): Promise<HearthTrend> {
  const params = withScope(new URLSearchParams({ metric: target.metric, range }))
  if (target.product) params.set('product', target.product)
  if (target.source) params.set('source', target.source)
  if (target.format) params.set('format', target.format)
  if (target.country) params.set('country', target.country)
  const data = await getJSON<
    Omit<HearthTrend, 'points' | 'series_names'> & {
      points: TrendPoint[] | null
      series_names?: string[] | null
    }
  >(`/api/hearth/trend?${params}`)
  return {
    ...data,
    points: data.points ?? [],
    series_names: data.series_names ?? [],
  }
}

// ---------------------------------------------------------------- quests

/** The quest board: what is running, and what recently finished or ended. */
export async function fetchQuests(): Promise<QuestBoard> {
  const data = await getJSON<{ active: Quest[] | null; recent: Quest[] | null }>(`/api/quests${scopeQuery()}`)
  return { active: data.active ?? [], recent: data.recent ?? [] }
}

/** Sets a quest of your own. */
export async function createQuest(req: NewQuest): Promise<Quest> {
  const res = await postJSON('/api/quests', req)
  const data = (await res.json()) as { quest: Quest }
  return data.quest
}

/** Removes a custom quest. Generated ones expire on their own instead. */
export async function deleteQuest(id: string): Promise<void> {
  const res = await request(`/api/quests/${encodeURIComponent(id)}`, { method: 'DELETE' })
  if (!res.ok) throw new Error(await errorText(res, '/api/quests'))
}

// -------------------------------------------------------------- mysteries

/** The casebook: what is unexplained, and the notes on what was. */
export async function fetchMysteries(): Promise<Casebook> {
  const data = await getJSON<{ open: Mystery[] | null; resolved: Mystery[] | null }>(`/api/mysteries${scopeQuery()}`)
  return { open: data.open ?? [], resolved: data.resolved ?? [] }
}

/** Writes down what you think happened, which pays a drop. */
export async function solveMystery(id: string, note: string): Promise<Mystery> {
  const res = await postJSON(`/api/mysteries/${encodeURIComponent(id)}/solve`, { note })
  const data = (await res.json()) as { mystery: Mystery }
  return data.mystery
}

/** Closes one quietly: no drop, no XP, no judgement. */
export async function dismissMystery(id: string): Promise<Mystery> {
  const res = await postJSON(`/api/mysteries/${encodeURIComponent(id)}/dismiss`, {})
  const data = (await res.json()) as { mystery: Mystery }
  return data.mystery
}

// ------------------------------------------------------------------ codex

/**
 * The trophy wall: every achievement with its progress, plus the records and
 * lifetime totals, which the server computes on read.
 */
export async function fetchCodex(): Promise<CodexBoard> {
  const data = await getJSON<Omit<CodexBoard, 'achievements'> & { achievements: Achievement[] | null }>(
    `/api/codex${scopeQuery()}`,
  )
  return { ...data, achievements: data.achievements ?? [] }
}

/**
 * One season recap. `period` is a month key ("2026-07") or a year ("2026");
 * omitting it asks for the last complete month, which is the one worth
 * sharing.
 */
export async function fetchRecap(period = ''): Promise<RecapResponse> {
  const params = withScope(new URLSearchParams())
  if (/^\d{4}$/.test(period)) params.set('season', period)
  else if (period) params.set('month', period)
  const query = params.toString()
  const data = await getJSON<{ recap: Recap; periods: RecapPeriod[] | null }>(
    query ? `/api/recap?${query}` : '/api/recap',
  )
  return { recap: data.recap, periods: data.periods ?? [] }
}

// ----------------------------------------------------------------- bosses

/** The boss board: the fights in progress, and the last few that ended. */
export async function fetchBosses(): Promise<BossBoard> {
  const data = await getJSON<{ alive: Boss[] | null; recent: Boss[] | null }>(`/api/bosses${scopeQuery()}`)
  return { alive: data.alive ?? [], recent: data.recent ?? [] }
}

/** Says you fixed it. The epic drop arrives over the socket. */
export async function slayBoss(id: string): Promise<Boss> {
  const res = await postJSON(`/api/bosses/${encodeURIComponent(id)}/slay`, {})
  const data = (await res.json()) as { boss: Boss }
  return data.boss
}

// ----------------------------------------------------------------- funnel

/** A day with every reading missing: what `totals` is when the server sent none. */
const EMPTY_FUNNEL_DAY: FunnelDay = {
  day: '',
  spend: null,
  impressions: null,
  link_clicks: null,
  landing_page_views: null,
  conversions: null,
  link_visits: null,
  site_events: null,
  installs: null,
  purchases: null,
  revenue: null,
}

/**
 * The acquisition funnel over the last `days` days.
 *
 * Lists are defaulted (Go sends an empty slice as null) but pointer fields are
 * left exactly as they came: a null there means "no reading", and turning it
 * into 0 here would be the one mistake the page exists not to make.
 */
export async function fetchFunnel(days: RoadRange): Promise<FunnelReport> {
  const params = withScope(new URLSearchParams({ days: String(days) }))
  const data = await getJSON<
    Omit<FunnelReport, 'days' | 'ads' | 'notes' | 'as_of' | 'totals'> & {
      days: FunnelDay[] | null
      ads: (Omit<FunnelAd, 'series'> & { series: number[] | null })[] | null
      notes: FunnelNote[] | null
      as_of: FunnelReport['as_of'] | null
      totals: FunnelDay | null
    }
  >(`/api/funnel?${params}`)
  return {
    ...data,
    days: data.days ?? [],
    ads: (data.ads ?? []).map((ad) => ({ ...ad, series: ad.series ?? [] })),
    notes: data.notes ?? [],
    as_of: data.as_of ?? {},
    totals: data.totals ?? { ...EMPTY_FUNNEL_DAY },
  }
}

// ----------------------------------------------------------------- social

export async function fetchSocial(days: BrandRange): Promise<SocialReport> {
  const params = withScope(new URLSearchParams({ days: String(days) }))
  const data = await getJSON<
    Omit<SocialReport, 'accounts' | 'days' | 'posts' | 'goals'> & {
      accounts: SocialAccount[] | null
      days: SocialDayPoint[] | null
      posts: SocialPostRow[] | null
      goals: SocialGoal[] | null
    }
  >(`/api/social?${params}`)
  return {
    ...data,
    accounts: data.accounts ?? [],
    days: data.days ?? [],
    posts: data.posts ?? [],
    goals: data.goals ?? [],
  }
}
