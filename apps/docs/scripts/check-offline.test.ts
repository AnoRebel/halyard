import { expect, test } from 'bun:test'
import { findExternal } from './check-offline'

test('flags loading tags, css urls, and CDN hosts', () => {
  expect(findExternal('a.html', '<script src="https://x.example/a.js"></script>')).toHaveLength(1)
  expect(findExternal('a.html', '<link rel="stylesheet" href="//x.example/a.css">')).toHaveLength(1)
  expect(findExternal('a.css', 'b{background:url(https://x.example/i.png)}')).toHaveLength(1)
  expect(findExternal('a.js', 'fetch("https://api.iconify.design/lucide.json")')).toEqual(['api.iconify.design'])
})

test('allows links, canonical metadata, and local assets', () => {
  expect(findExternal('a.html', '<a href="https://go.dev">Go</a>')).toEqual([])
  expect(findExternal('a.html', '<link rel="canonical" href="https://halyard.invalid/">')).toEqual([])
  expect(findExternal('a.html', '<script src="/_nuxt/app.js"></script><img src="/logo.svg">')).toEqual([])
})
