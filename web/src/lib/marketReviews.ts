import { m } from '../paraglide/messages'
import { withApp } from './route.svelte'
import { dayLabel } from './types'

type Evidence = { id: string; name: string; count: number; total: number; day: string }

export type ReviewOpportunity = {
  app: string
  country: string
  theme: string
  peer: Evidence
  own?: Evidence
}

const topics: Record<string, [() => string, () => string]> = {
  sync: [m.radar_themes_sync, m.radar_themes_try_sync],
  stability: [m.radar_themes_stability, m.radar_themes_try_stability],
  billing: [m.radar_themes_billing, m.radar_themes_try_billing],
  access: [m.radar_themes_access, m.radar_themes_try_access],
  workflow: [m.radar_themes_workflow, m.radar_themes_try_workflow],
  ads: [m.radar_themes_ads, m.radar_themes_try_ads],
}

export function reviewTheme(theme: string): string {
  return topics[theme]?.[0]() ?? theme
}

export function reviewIdea(theme: string): string {
  return topics[theme]?.[1]() ?? ''
}

export function reviewGoal(theme: string): string {
  return theme === 'billing' ? m.radar_themes_goal_refunds() : m.radar_themes_goal_active()
}

export function experimentLink(o: ReviewOpportunity): string {
  const evidence = (r: Evidence) => m.radar_themes_experiment_note({
    country: o.country,
    theme: reviewTheme(o.theme),
    name: r.name,
    count: r.count,
    total: r.total,
    date: dayLabel(r.day, true),
  })
  const params = new URLSearchParams({
    experiment: reviewIdea(o.theme).slice(0, 150),
    note: [reviewGoal(o.theme), evidence(o.peer), o.own && evidence(o.own)].filter(Boolean).join('\n').slice(0, 2000),
    metric: o.theme === 'billing' ? 'refunds' : 'active',
  })
  return withApp('#/plan?' + params.toString(), o.app)
}
