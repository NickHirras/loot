// A storefront mismatch is knowable on day one. Never use observations or
// their dates here — those determine when a matched pair can be compared.
type Watch = {
  id: string
  app: string
  kind: 'apple' | 'googleplay' | 'manual'
  role: 'own' | 'competitor' | 'inspiration'
  country: string
}

function countries(watches: Watch[]) {
  const counts = new Map<string, number>()
  for (const { country } of watches) counts.set(country, (counts.get(country) ?? 0) + 1)
  return [...counts].map(([country, count]) => ({ country, count }))
    .sort((a, b) => b.count - a.count || a.country.localeCompare(b.country))
}

export function storefrontGaps<T extends Watch>(targets: T[]) {
  const groups = new Map<string, { own: T[]; competitor: T[] }>()
  for (const t of targets) {
    if (!t.app || !t.country || t.kind === 'manual' || t.role === 'inspiration') continue
    const key = t.kind + ':' + t.app
    const group = groups.get(key) ?? { own: [], competitor: [] }
    group[t.role].push(t)
    groups.set(key, group)
  }
  return [...groups.values()].flatMap(({ own, competitor }) => {
    if (!own.length) return []
    const covered = new Set(own.map((o) => o.country))
    const missing = competitor.filter((c) => !covered.has(c.country))
    if (!missing.length) return []
    const markets = countries(missing)
    // Don't recommend moving an existing match or break a tie arbitrarily.
    const suggest = own.length === 1 && missing.length === competitor.length &&
      markets[0].count > (markets[1]?.count ?? 0) ? markets[0] : undefined
    return [{ own, covered: [...covered].sort(), missing, markets, suggest }]
  })
}

// Preview the override and URL defaults used by radarInput.target. The server
// still validates the URL and verifies the new listing before any write.
export function storefrontHint(targets: Watch[], draft: Pick<Watch, 'id' | 'app' | 'role' | 'country'> & { url: string }) {
  if (!draft.app || draft.role === 'inspiration' || !URL.canParse(draft.url)) return
  const url = new URL(draft.url)
  if (url.protocol !== 'https:' || url.username || url.password) return
  let kind: Watch['kind']
  let region: string | undefined
  if (url.host === 'apps.apple.com') {
    const match = url.pathname.match(/^\/(?:([a-z]{2})\/)?app\/(?:[^/]+\/)?id[1-9]\d{0,17}\/?$/i)
    if (!match) return
    kind = 'apple'
    region = match[1]
  } else if (url.host === 'play.google.com' && /^\/store\/apps\/details(?:\/|$)/.test(url.pathname) && url.searchParams.get('id')) {
    kind = 'googleplay'
    region = url.searchParams.get('gl') ?? ''
  } else return
  const country = (draft.country || region || 'US').toUpperCase()
  if (!/^[A-Z]{2}$/.test(country)) return
  const others = targets.filter((t) => t.id !== draft.id && t.app === draft.app && t.kind === kind)
  const opposite = draft.role === 'own' ? 'competitor' : 'own'
  const matches = countries(others.filter((t) => t.role === opposite))
  if (!matches.length || matches.some((m) => m.country === country)) return
  const options = matches.filter((m) => draft.role !== 'own' ||
    !others.some((o) => o.role === 'own' && o.country === m.country))
  if (options.length) return { country, options }
}

export const countryPattern = '[a-zA-Z]{2}'
type Listing = Watch & {
  url: string
  name: string
  metric: string
  signal: string
  error: string
  weekly: number | null
  history: { value: number | null }[]
}

export function watchList<T extends Listing>(targets: T[], search: string, filter: string, order: string, unmatched: Set<string>) {
  const query = search.trim().toLocaleLowerCase()
  const names = new Intl.Collator(undefined, { sensitivity: 'base', numeric: true })
  const score = (t: T) => {
    if (t.metric !== 'ratings') return -Infinity
    return (order === 'weekly' ? t.weekly : t.history.findLast((p) => p.value !== null)?.value) ?? -Infinity
  }
  return targets.filter((t) => {
    if (query && ![t.name, t.app, t.country, t.url].some((s) => s.toLocaleLowerCase().includes(query))) return false
    switch (filter) {
      case 'unassigned': return !t.app
      case 'mismatch': return unmatched.has(t.id)
      case 'failed': return !!t.error
      case 'accelerating': return t.signal === filter
      default: return !filter || filter === t.role || filter === t.kind
    }
  }).sort((a, b) => {
    const byApp = Number(!a.app) - Number(!b.app) || names.compare(a.app, b.app)
    const byName = names.compare(a.name, b.name) || byApp || names.compare(a.country, b.country) || a.id.localeCompare(b.id)
    if (order === 'product') return byApp || Number(b.role === 'own') - Number(a.role === 'own') || byName
    if (order === 'weekly' || order === 'ratings') return score(b) - score(a) || byName
    return byName
  })
}
