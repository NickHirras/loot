import { test } from 'node:test'
import assert from 'node:assert/strict'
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
