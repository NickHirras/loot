import { untrack } from 'svelte'
import { fetchSocial } from './api'
import { scope } from './scope.svelte'
import type { BrandRange, SocialReport } from './types'
import { BRAND_RANGES } from './types'

const RANGE_KEY = 'loot.brand.range'
const REFRESH_MS = 5 * 60_000

function readRange(): BrandRange {
  try {
    const saved = Number(localStorage.getItem(RANGE_KEY))
    if ((BRAND_RANGES as readonly number[]).includes(saved)) return saved as BrandRange
  } catch {
    // Ignore storage errors in private browsing.
  }
  return 30
}

/**
 * The Brand page's data: personal-brand accounts (X, and future YouTube /
 * TikTok / Instagram sources), daily follower & impression curves, top posts,
 * and platform monetization eligibility gates.
 *
 * Like RoadState, `enabled` starts as null so the tab stays hidden until the
 * server confirms a social source has reported in the active scope.
 */
class BrandState {
  range = $state<BrandRange>(readRange())
  report = $state<SocialReport | null>(null)
  enabled = $state<boolean | null>(null)
  loading = $state(false)
  error = $state('')

  #again = false
  #loading = false
  #timer: ReturnType<typeof setInterval> | null = null
  #watching = false

  watch(): () => void {
    return untrack(() => {
      if (this.#watching) return () => {}
      this.#watching = true
      void this.load()
      const unscope = scope.onChange(() => void this.load())
      return () => {
        this.#watching = false
        unscope()
      }
    })
  }

  activate(): () => void {
    return untrack(() => {
      void this.load()
      this.#timer = setInterval(() => void this.load(), REFRESH_MS)
      return () => {
        if (this.#timer) clearInterval(this.#timer)
        this.#timer = null
      }
    })
  }

  setRange(range: BrandRange): void {
    if (range === this.range) return
    this.range = range
    try {
      localStorage.setItem(RANGE_KEY, String(range))
    } catch {
      // Non-fatal.
    }
    void this.load()
  }

  async load(): Promise<void> {
    if (this.#loading) {
      this.#again = true
      return
    }
    this.#loading = true
    this.loading = true
    const wanted = untrack(() => this.range)
    try {
      const report = await fetchSocial(wanted)
      if (wanted !== this.range) return
      this.report = report
      this.enabled = report.enabled
      this.error = ''
    } catch (err) {
      if (this.enabled === null) this.enabled = false
      this.error = err instanceof Error ? err.message : String(err)
    } finally {
      this.loading = false
      this.#loading = false
      if (this.#again) {
        this.#again = false
        void this.load()
      }
    }
  }
}

export const brand = new BrandState()
