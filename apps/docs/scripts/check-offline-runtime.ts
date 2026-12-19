// Loads every generated page in a headless browser and fails if any page
// requests another host. Static scanning cannot tell a library's unused
// default URL from a real request; this sees what the pages actually do.
// Usage: bun scripts/check-offline-runtime.ts <output dir>
// HALYARD_CHROMIUM=/path/to/chrome uses an installed browser instead of
// Playwright's own (`bunx playwright install chromium-headless-shell`).
import { readdirSync, statSync } from 'node:fs'
import { join, relative } from 'node:path'
import { chromium } from 'playwright'

const dir = process.argv[2]
if (!dir) throw new Error('usage: check-offline-runtime.ts <output dir>')
const base = '/docs/'

const pages = (function walk(d: string): string[] {
  return readdirSync(d).flatMap((e) => {
    const p = join(d, e)
    return statSync(p).isDirectory() ? walk(p) : p.endsWith('.html') && !/\/(200|404)\.html$/.test(p) ? [p] : []
  })
})(dir).map((p) => base + relative(dir, p).replace(/(^|\/)index\.html$/, '$1').replace(/\.html$/, ''))

// The build is made with NUXT_APP_BASE_URL=/docs/, so serve it there.
const server = Bun.serve({
  port: 0,
  async fetch(req) {
    const path = new URL(req.url).pathname
    if (!path.startsWith(base)) return new Response('not found', { status: 404 })
    // Pages are written as name.html (and index.html for a folder).
    const file = join(dir, decodeURIComponent(path.slice(base.length)))
    for (const candidate of [file, file + '.html', join(file, 'index.html')]) {
      const f = Bun.file(candidate)
      if ((await f.exists()) && statSync(candidate).isFile()) return new Response(f)
    }
    return new Response('not found', { status: 404 })
  },
})
const origin = `http://localhost:${server.port}`

const browser = await chromium.launch({ executablePath: process.env.HALYARD_CHROMIUM || undefined })
const external: string[] = []
try {
  const ctx = await browser.newContext()
  // Record and block anything leaving this origin.
  await ctx.route('**/*', (route) => {
    const url = route.request().url()
    if (url.startsWith(origin) || url.startsWith('data:') || url.startsWith('blob:')) return route.continue()
    external.push(url)
    return route.abort()
  })
  for (const path of pages) {
    const page = await ctx.newPage()
    await page.goto(origin + path, { waitUntil: 'networkidle' })
    if (path.includes('daemon-api')) {
      // The reference renders client-side; wait for an operation to appear.
      await page.getByText('Start sending files, folders, or text').first().waitFor({ timeout: 15000 })
    }
    await page.close()
  }
} finally {
  await browser.close()
  server.stop()
}
if (external.length) {
  for (const u of new Set(external)) console.error('external request:', u)
  process.exit(1)
}
console.log(`${pages.length} pages loaded, no external requests`)
