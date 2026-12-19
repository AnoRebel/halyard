// Fails when the generated docs would make a network request to another
// host: loading tags in HTML, url()/@import in CSS, and known CDN/telemetry
// hosts anywhere. Plain links (<a href>) and metadata are allowed.
// Usage: bun scripts/check-offline.ts <output dir>
import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join } from 'node:path'

const deniedHosts = [
  'fonts.googleapis.com', 'fonts.gstatic.com', 'api.iconify.design', 'api.simplesvg.com',
  'api.unisvg.com', 'cdn.jsdelivr.net', 'unpkg.com', 'proxy.scalar.com', 'api.scalar.com',
]

export function findExternal(name: string, text: string): string[] {
  const out: string[] = []
  if (name.endsWith('.html')) {
    for (const m of text.matchAll(/<(script|img|iframe|source|video|audio)\b[^>]*\ssrc=["']?(https?:)?\/\/[^"'\s>]+/gi))
      out.push(m[0])
    for (const m of text.matchAll(/<link\b[^>]*>/gi)) {
      const tag = m[0]
      if (/\shref=["']?(https?:)?\/\//i.test(tag) && !/rel=["']?(canonical|alternate)\b/i.test(tag)) out.push(tag)
    }
  }
  if (name.endsWith('.css') || name.endsWith('.html')) {
    for (const m of text.matchAll(/(url\(\s*["']?|@import\s+["'])(https?:)?\/\/[^"')\s]+/gi)) out.push(m[0])
  }
  for (const host of deniedHosts) if (text.includes(host)) out.push(host)
  return out
}

function walk(dir: string): string[] {
  return readdirSync(dir).flatMap((e) => {
    const p = join(dir, e)
    return statSync(p).isDirectory() ? walk(p) : [p]
  })
}

if (import.meta.main) {
  const dir = process.argv[2]
  if (!dir) throw new Error('usage: check-offline.ts <dir>')
  let bad = 0
  for (const f of walk(dir).filter((f) => /\.(html|css|js|mjs|json)$/.test(f))) {
    for (const hit of findExternal(f, readFileSync(f, 'utf8'))) {
      console.error(`${f}: ${hit.slice(0, 160)}`)
      bad++
    }
  }
  if (bad) process.exit(1)
  console.log('no external requests found')
}
