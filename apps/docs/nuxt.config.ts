// Docs site: one static build is the public website, halyard-server's /docs,
// and the offline Help bundled in the apps. It must make no external
// requests (scripts/check-offline.ts runs on the output).
// HALYARD_DOCS_URL is set only for the public website: it alone gets a
// sitemap and robots.txt. The /docs and offline Help copies have no URL.
const siteUrl = process.env.HALYARD_DOCS_URL
const baseURL = process.env.NUXT_APP_BASE_URL || '/'

export default defineNuxtConfig({
  extends: ['docus'],
  modules: ['@nuxt/content'],
  // NUXT_APP_BASE_URL=/docs/ when served by halyard-server.
  // Icon links don't get the base path added, so they carry it themselves.
  app: {
    baseURL,
    head: { link: [{ rel: 'icon', href: `${baseURL}favicon.ico`, sizes: '32x32' }] },
  },
  // Docus adds the main icon link from here (its default is /favicon.ico).
  appConfig: { header: { logo: { favicon: `${baseURL}favicon.svg` } } },
  site: { name: 'Halyard', url: siteUrl, indexable: !!siteUrl },
  sitemap: { enabled: !!siteUrl },
  robots: { robotsTxt: !!siteUrl },
  // Social preview images need a native renderer and are no use offline.
  ogImage: { enabled: false },
  icon: {
    // Only bundled icons; never ask the Iconify API.
    provider: 'none',
    clientBundle: { scan: true, includeCustomCollections: true },
  },
  llms: {
    domain: siteUrl || 'https://halyard.invalid',
    title: 'Halyard',
    description: 'Encrypted, resumable file and text transfer between your devices.',
  },
  // A page that fails to render fails the build, instead of shipping a
  // site with missing pages.
  nitro: { prerender: { failOnError: true } },
  compatibilityDate: '2026-12-19',
})
