import { test } from 'node:test'
import assert from 'node:assert/strict'
import { changesFor, risingCandidate, risingPeer, sameMarket } from '../src/lib/market.ts'
import { countryPattern, storefrontGaps, storefrontHint, watchList } from '../src/lib/radarStorefronts.ts'

const own = { id: '1', url: 'https://apps.apple.com/gb/app/id123', name: 'Journal', app: 'Journal',
  role: 'own', country: 'GB', kind: 'apple', metric: 'ratings', signal: 'pending', weekly: null, history: [] }
const peer = { ...own, id: '2', role: 'competitor', name: 'Notes', country: 'US', weekly: 0, history: [{ value: 5 }] }
const other = { ...peer, id: '3', name: 'Alpha', country: 'IT', weekly: -1, history: [{ value: 9 }, { value: null }] }

test('country accepts two letters, then links and overrides agree with store defaults', () => {
  const valid = new RegExp('^' + countryPattern + '$', 'v')
  for (const code of ['US', 'gb', 'Ca']) assert(valid.test(code))
  for (const code of ['U2', '7', 'USA', 'U']) assert(!valid.test(code))
  const draft = { ...peer, url: 'https://apps.apple.com/us/app/test/id23', country: '' }
  assert.equal(storefrontHint([own], draft).country, 'US')
  assert.equal(storefrontHint([own], { ...draft, country: 'gb' }), undefined)
  const play = { ...draft, url: 'https://play.google.com/store/apps/details?id=com.test&gl=de' }
  assert.equal(storefrontHint([own], play), undefined)
  assert.equal(storefrontHint([{ ...own, kind: 'googleplay' }], play).country, 'DE')
})

test('identify outliers before a first reading without sacrificing an existing match', () => {
  for (const change of [{ role: 'inspiration' }, { kind: 'manual' }, { app: '' }, { app: 'Other' }, { kind: 'googleplay' }]) {
    assert.deepEqual(storefrontGaps([own, { ...peer, ...change }]), [])
  }
  assert.equal(storefrontGaps([own, peer, other])[0].suggest, undefined)
  const gap = storefrontGaps([own, peer, other, { ...peer, id: '4' }])[0]
  assert.deepEqual(gap.suggest, { country: 'US', count: 2 })
  const partial = storefrontGaps([{ ...own, country: 'US' }, peer, other])[0]
  assert.deepEqual(partial.missing, [other])
  assert.equal(partial.suggest, undefined)
  assert.deepEqual(storefrontGaps([own, { ...own, id: '5', country: 'US' }, peer]), [])
})

test('sort by name globally, with stable ties, unavailable data last and filters independent', () => {
  const targets = [peer, own, other, { ...peer, id: '4', app: '' }]
  const list = (order = '', filter = '', search = '') =>
    watchList(targets, search, filter, order, new Set(['2', '3'])).map((t) => t.id)
  assert.deepEqual(list(), ['3', '1', '2', '4'])
  assert.deepEqual(list('product'), ['1', '3', '2', '4'])
  assert.deepEqual(list('weekly'), ['2', '4', '3', '1'])
  assert.deepEqual(list('ratings'), ['3', '2', '4', '1'])
  assert.deepEqual(list('', '', ' notES '), ['2', '4'])
  assert.deepEqual(list('', 'unassigned'), ['4'])
  assert.deepEqual(list('', 'mismatch'), ['3', '2'])
  assert.equal(targets[0], peer)
})

test('only compare current ratings in the same store, product, country and week', () => {
  const rising = { ...peer, weekly: 24, prior_weekly: 6, signal: 'accelerating', as_of: '2026-08-01' }
  const match = { ...own, country: 'US', weekly: 0, as_of: rising.as_of }
  const unrelated = [{ kind: 'googleplay' }, { app: '' }, { as_of: '2026-08-02' }, { weekly: null }, { error: 'failed' }]
    .map((v) => ({ ...match, ...v }))
  assert.deepEqual(sameMarket(rising, [own, rising, ...unrelated, match]), [match])
  const invalid = [{ error: 'failed' }, { kind: 'manual' }, { role: 'own' }, { role: 'inspiration' }, { prior_weekly: null }]
    .map((v) => ({ ...rising, ...v, weekly: 300 }))
  assert.equal(risingPeer(invalid), undefined)
  assert.equal(risingPeer([...invalid, { ...rising, weekly: 10 }, rising]), rising)
})

test('listing changes are newest first and searchable by old or new copy', () => {
  const a = { field: 'title', day: '2026-06-01', before: 'Alpha', after: 'Beta' }
  const b = { field: 'price', day: '2026-06-02', before: 'Free', after: '$3' }
  const items = [peer, { ...other, changes: [b] }, { ...own, changes: [a] }]
  assert.deepEqual(changesFor(items).map((v) => v.change), [b, a])
  assert.equal(changesFor(items, 'title', 'beta')[0].change, a)
  assert.equal(changesFor(items, 'price', 'free')[0].change, b)
  assert.deepEqual(changesFor(items, 'title', 'free'), [])
})

test('only promote search candidates present in both successful snapshots', () => {
  const series = (rank, prior) => ({ candidates: [{ rank, prior }], prior_day: '2026-08-01' })
  const ignore = [{ ...series(1, 20), chart: true }, series(0, 19), series(1, 0),
    { ...series(1, 12), failed: true }, series(2, 6)]
  assert.equal(risingCandidate([{ series: ignore }]), undefined)
  const top = risingCandidate([{ series: [series(1, 6)] }, { series: [...ignore, series(2, 9)] }])
  assert.deepEqual([top.product, top.tab, top.gain], [1, 5, 7])
})
