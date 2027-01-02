import { test } from 'node:test'
import assert from 'node:assert/strict'
import { appleCampaign, playCampaign } from '../src/lib/campaign.ts'

test('Apple campaign names survive punctuation without adding URL parameters', () => {
  const link = new URL(appleCampaign('123', '765', 'spring & summer#1'))
  assert.equal(link.origin + link.pathname, 'https://apps.apple.com/app/apple-store/id123')
  assert.deepEqual(Object.fromEntries(link.searchParams), { pt: '765', ct: 'spring & summer#1', mt: '8' })
  for (const bad of ['', ' leading', 'trailing ', 'a'.repeat(31), 'invalid\nname']) {
    assert.equal(appleCampaign('123', '765', bad), '')
  }
  assert.equal(appleCampaign('123', '', 'launch'), '')
  assert.equal(appleCampaign('123?pt=1', '765', 'launch'), '')
})

test('Play tags round-trip for both listing analytics and install referrer', () => {
  const link = new URL(playCampaign('com.example.app', 'news+ads', 'email', 'a & b=é#2'))
  assert.equal(link.origin + link.pathname, 'https://play.google.com/store/apps/details')
  assert.equal(link.searchParams.get('id'), 'com.example.app')
  const tags = { utm_source: 'news+ads', utm_medium: 'email', utm_campaign: 'a & b=é#2' }
  assert.deepEqual(Object.fromEntries(new URLSearchParams(link.searchParams.get('referrer'))), tags)
  for (const [key, value] of Object.entries(tags)) assert.equal(link.searchParams.get(key), value)
  assert.equal(playCampaign('com.example&bad', 'ad', '', 'launch'), '')
  assert.equal(playCampaign('com.example', ' ', '', 'launch'), '')
})
