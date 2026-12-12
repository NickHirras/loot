export type Change = {
  field: 'title' | 'positioning' | 'price' | 'version' | 'genre'
  previous_day: string
  day: string
  before: string
  after: string
}

type ListingWatch = {
  id: string
  app: string
  name: string
  country: string
  kind: string
  role: string
  metric: string
  error: string
  changes?: Change[]
  signal: string
  weekly: number | null
  prior_weekly: number | null
  as_of: string
}

// Select a peer with comparable, recent weeks. A small listing can have
// an enormous percentage change, so break ties by actual rating gains.
export function risingPeer<T extends ListingWatch>(targets: T[]) {
  return targets.filter((t) =>
    t.role === 'competitor' && t.metric === 'ratings' && t.kind !== 'manual' &&
    !t.error && t.signal === 'accelerating' && t.weekly !== null && t.prior_weekly !== null,
  ).sort((a, b) => b.weekly! - a.weekly! || a.name.localeCompare(b.name))[0]
}

export function sameMarket<T extends ListingWatch>(target: T, targets: T[]) {
  if (!target.app || target.role === 'own' || target.kind === 'manual' || target.weekly === null) return []
  return targets.filter((o) =>
    o.kind === target.kind && o.role === 'own' && o.app.toLowerCase() === target.app.toLowerCase() &&
    o.country === target.country && o.as_of === target.as_of && o.weekly !== null && !o.error,
  )
}

export function changesFor<T extends ListingWatch>(targets: T[], field = '', search = '') {
  const q = search.toLocaleLowerCase().trim()
  return targets.flatMap((t) => (t.changes ?? [])
    .filter((c) => (!field || field === c.field) &&
      (!q || [t.name, t.app, t.country, c.before, c.after].some((v) => v.toLocaleLowerCase().includes(q))))
    .map((change) => ({ target: t, change })))
    .sort((a, b) => b.change.day.localeCompare(a.change.day) || a.target.name.localeCompare(b.target.name))
}

type Rank = { name: string; url?: string; rank: number; prior: number }
export type Series = {
  label: string
  chart: boolean
  day: string
  prior_day: string
  failed: boolean
  count: number
  watched: Rank[]
  candidates: Rank[]
}
export type Market = { app: string; country: string; name: string; series: Series[] }

// Category neighbors may be unrelated. Reserve the proactive suggestion
// for search results observed in both samples of the same keyword.
export function risingCandidate(markets: Market[]) {
  const matches = markets.flatMap((market, product) => market.series.flatMap((s, tab) => {
    const candidate = s.candidates[0]
    if (s.chart || s.failed || !s.prior_day || !candidate?.rank || !candidate.prior) return []
    const gain = candidate.prior - candidate.rank
    if (gain < 5) return []
    return [{ market, product, tab, candidate, gain, term: s.label }]
  }))
  return matches.sort((a, b) => b.gain - a.gain)[0]
}
