// Only the public provider token from an existing App Store Connect campaign
// belongs here. The marketing URL never needs an API key.
export function appleCampaign(id: string, provider: string, campaign: string): string {
  if (!/^[1-9]\d*$/.test(id) || !/^[1-9]\d*$/.test(provider)) return ''
  if (!campaign || campaign.trim() !== campaign || [...campaign].length > 30) return ''
  if (!/^[\p{L}\p{N} \[\]\/\\~+=<>:;,._‘“'"*&$%#@?!|{}()-]+$/u.test(campaign)) return ''
  const url = new URL('https://apps.apple.com/app/apple-store/id' + id)
  url.search = new URLSearchParams({ pt: provider, ct: campaign, mt: '8' }).toString()
  return url.href
}

export function playCampaign(id: string, source: string, medium: string, campaign: string): string {
  if (!/^[a-zA-Z]\w*(?:\.[a-zA-Z]\w*)+$/.test(id) || !source.trim() || !campaign.trim()) return ''
  const url = new URL('https://play.google.com/store/apps/details')
  url.searchParams.set('id', id)
  // Keep the Play Console listing dimensions on the destination URL.
  // The separate Install Referrer parameter contains a nested query string.
  const tags = new URLSearchParams({ utm_source: source.trim(), utm_campaign: campaign.trim() })
  if (medium.trim()) tags.set('utm_medium', medium.trim())
  tags.forEach((value, key) => url.searchParams.set(key, value))
  url.searchParams.set('referrer', tags.toString())
  return url.href
}
