/**
 * Re-shoots every screenshot in this directory against a local demo server.
 *
 * The demo world is generated from a fixed seed, so this is reproducible: the
 * same seed gives the same history, the same chest and the same globe. What is
 * *not* fixed is the wall clock, so the waits below are tuned rather than
 * arbitrary — see the comments at each one.
 *
 *   make build
 *   ./bin/loot serve --demo --demo-reset --listen :8082   # in another terminal
 *
 *   mkdir -p /tmp/loot-shots && cd /tmp/loot-shots        # outside the repo,
 *   npm init -y && npm i -D playwright                    # so no lockfile here
 *   npx playwright install chromium                       # churns
 *   node /path/to/loot/docs/screenshots/capture.mjs
 *
 * Then squeeze the PNGs (both are `brew install`able, both are optional):
 *
 *   pngquant --quality 85-100 --speed 1 --force --ext .png ./*.png
 *   oxipng -o 4 --strip safe ./*.png
 *
 * --demo-reset matters: the chest shots need yesterday's chest still shut, and
 * opening it is a one-way door.
 */
import { createRequire } from 'node:module'
const { chromium } = createRequire(process.cwd() + '/package.json')('playwright')
import { fileURLToPath } from 'node:url'
import { dirname } from 'node:path'

const BASE = process.env.BASE ?? 'http://localhost:8082'
const OUT = process.env.OUT ?? dirname(fileURLToPath(import.meta.url))

// The "click to enable drop sounds" banner is a browser autoplay artefact,
// not part of the product, so it never belongs in a screenshot.
const HIDE_CHROME = `.unlock { display: none !important; }`
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))

const response = await fetch(BASE + '/api/report?include_series=0')
if (!response.ok || (await response.json()).demo !== true) {
  throw new Error('Refusing to capture anything but a Loot demo')
}
const browser = await chromium.launch({executablePath: process.env.CHROMIUM_PATH})
const ctx = await browser.newContext({
  viewport: { width: 1400, height: 900 },
  deviceScaleFactor: 1,
  colorScheme: 'dark',
})
// The vault remembers its range; seed it before any page script runs.
await ctx.addInitScript(() => localStorage.setItem('loot.vault.range', '90d'))
const page = await ctx.newPage()

async function go(hash, settle = 2500) {
  // A hash-only navigation would not restart the page, and the globe's
  // rotation clock has to start from zero for the waits below to mean
  // anything. So every page here is a real document load.
  await page.goto('about:blank')
  await page.goto(BASE + '/' + hash, { waitUntil: 'load' })
  if (hash !== '#/ambient') await page.locator('header .demo').first().waitFor({timeout:10000})
  await page.addStyleTag({ content: HIDE_CHROME })
  await sleep(settle)
}
async function shot(name) {
  await page.screenshot({ path: `${OUT}/${name}.png` })
  console.log('  wrote', name + '.png')
}

// These views use only the isolated demo. A short run refreshes the README.
await page.setViewportSize({width:1400,height:1040})
for(const name of ['overview', 'apps', 'radar', 'plan', 'ask', 'road', 'brand', 'weekly', 'inbox']) {
  await go(name==='overview'?'#/':name==='apps'?'#/apps?app=Lumen+Notes':'#/'+name, 1100)
  if (name==='overview') await page.locator('.hero h2').waitFor()
  if (name==='weekly') await page.locator('main .priority').waitFor()
  if (name==='inbox') await page.getByRole('button',{name:'Review proposal'}).waitFor()
  if (name==='ask') await page.getByRole('button',{name:'I have 30 minutes',exact:true}).click()
  if (name==='road') await page.locator('.decisions .judgment').first().waitFor()
  if (name==='plan') await page.locator('.estimates').waitFor()
  if (name==='radar') {
    await page.setViewportSize({width:1400,height:1110})
    await page.locator('main .candidate').waitFor()
    await page.getByText('Draft experiment').first().waitFor()
  }
  if (name==='apps') await page.locator('.engagement article').first().waitFor()
  await shot(name)
  if (name === 'radar') {
    await page.setViewportSize({width:1400,height:1040})
    await page.locator('main .candidate').click()
    await page.locator('.discovery .reading', {hasText: 'Daybreak Diary'}).waitFor()
    await shot('discovery')
    await page.locator('main nav a', {hasText: 'Listing changes'}).click()
    await page.getByText('Build a daily writing habit.').waitFor()
    await page.getByRole('button', {name:/Details/}).first().click()
    await page.locator('article .copy').waitFor()
    await page.goto(BASE + '/#/radar?app=Lumen+Notes')
    await page.locator('header .trigger', {hasText:'Lumen Notes'}).waitFor()
    const peer = page.locator('article', {hasText:'Sunbeam Journal'})
    await peer.getByRole('button', {name:'Edit', exact:true}).click()
    const related = peer.getByLabel('Related product')
    if (await related.inputValue() !== 'Lumen Notes') throw new Error('Lost the saved product')
    await related.selectOption('Orbit Weather')
    if (new URL(page.url()).hash !== '#/radar?app=Lumen+Notes') {
      throw new Error('Editing a watch changed the dashboard filter')
    }
    await peer.getByRole('button', {name:'Cancel', exact:true}).click()
    await page.locator('main nav a', {hasText: 'Ads'}).click()
    await page.getByText('Make time for two lines').waitFor()
    await page.locator('main nav a', {hasText: 'Review themes'}).click()
    await page.getByText('Draft experiment').first().waitFor()
    await shot('market-reviews')
    await page.getByText('Draft experiment').first().click()
    await page.locator('.log form').waitFor()
    if (!page.url().endsWith('#/plan?app=Lumen+Notes') ||
        await page.locator('.log form select').nth(1).inputValue() !== 'active' ||
        !(await page.locator('.log form textarea').first().inputValue()).includes('Sunbeam Journal')) {
      throw new Error('Review idea lost its product, evidence or success metric')
    }
  }
  if (name === 'overview') {
    // A link can change both page and scope. Test without a reload so a
    // stale all-apps request cannot hide behind a correct initial load.
    await page.locator('.drivers a').filter({hasText:'Orbit Weather'}).click()
    await page.locator('.portfolio > .products h3', {hasText:'Orbit Weather'}).waitFor()
    if (await page.locator('.portfolio > .products article').count() !== 1 ||
        await page.locator('.mast [aria-current="page"]').textContent() !== 'Orbit Weather') {
      throw new Error('The app comparison link lost its scope')
    }
    await page.locator('.mast a[href="#/apps"]').click()
    await page.locator('.products h3 a', {hasText:'Lumen Notes'}).waitFor()
    if (new URL(page.url()).hash !== '#/apps' ||
        await page.evaluate(() => localStorage.getItem('loot.scope')) !== null) {
      throw new Error('The Apps breadcrumb did not clear the app selection')
    }
    await page.goBack()
    await page.locator('.mast [aria-current="page"]', {hasText:'Orbit Weather'}).waitFor()
    if (await page.locator('.portfolio > .products article').count() !== 1) {
      throw new Error('Back did not restore the selected product')
    }
    await page.goBack()
    await page.locator('.drivers a').filter({hasText:'Lumen Notes'}).waitFor()
  }
}
if (process.argv.includes('--brief')) {
  await go('#/vault', 1100)
  await page.locator('.vault article').first().waitFor()
  await shot('vault')
}
await page.setViewportSize({width:1400,height:900})
if (process.argv.includes('--brief')) {
  await browser.close()
  process.exit(0)
}

// -- feed, while the chest badge is still in the header.
await go('#/feed', 4000)
console.log('chest badge present:', await page.locator('.chest-badge').count())
await shot('feed')

// -- the cascade. The lid takes about 1.4 s, then one drop every 600 ms,
// ordered cursed -> legendary, so five and a half seconds in is past the
// commons and onto something worth photographing.
await page.locator('.chest-badge').click()
await sleep(900)
await page.locator('.scrim button.primary').click()
await sleep(5600)
console.log('cascade at:', await page.locator('.scrim .counter').textContent().catch(() => '?'))
await shot('chest')
await sleep(9000)
await shot('chest-haul')
await page.keyboard.press('Escape')
await page.locator('.scrim .close').click().catch(() => {})
await sleep(600)

// -- vault, ninety days
await go('#/vault', 2500)
const range = page.locator('button.range-btn', { hasText: '90d' })
if (await range.count()) await range.first().click()
await sleep(2500)
await shot('vault')

// -- the globe turns once every 90 s. The Hearth starts pointed at the
// capital (the US, in the demo world), so it takes most of a revolution to
// bring the European cluster round; ambient starts over the Atlantic already.
await go('#/hearth', 72000)
await shot('hearth')

// -- hearth drill-in trends: stacked product audience and single-series population
await page.locator('button.app-line', { hasText: 'Tidewatch' }).first().click()
await sleep(800)
await page.locator('.trend-card button.range-btn', { hasText: 'All' }).first().click()
await sleep(1000)
await shot('hearth-trend-audience')

await page.locator('button.fact-btn', { hasText: 'Population' }).first().click()
await sleep(1000)
await shot('hearth-trend-population')

await go('#/ambient', 11000)
await shot('ambient')

// -- quests
await go('#/quests', 3000)
await shot('quests')

// -- brand (X, Instagram, Facebook, YouTube overview + YouTube growth & packaging)
await go('#/brand', 2500)
const brandRange = page.locator('button.range-btn', { hasText: '30d' })
if (await brandRange.count()) await brandRange.first().click()
await sleep(1500)
await shot('brand')

const ytHeading = page.locator('.yt-section')
if (await ytHeading.count()) {
  await page.evaluate(() => {
    const el = document.querySelector('.yt-section')
    const header = document.querySelector('header')
    if (el) {
      const offset = (header?.getBoundingClientRect().height ?? 110) + 16
      const y = el.getBoundingClientRect().top + window.scrollY - offset
      window.scrollTo({ top: Math.max(0, y), behavior: 'instant' })
    }
  })
  await sleep(600)
  await shot('brand-youtube')
}

await browser.close()
console.log('done')
