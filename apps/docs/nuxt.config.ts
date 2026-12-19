// Docs site: one static build is the public website, halyard-server's /docs,
// and the offline Help bundled in the apps. It must make no external
// requests (scripts/check-offline.ts runs on the output).
export default defineNuxtConfig({
  extends: ['docus'],
  modules: ['@nuxt/content'],
  // NUXT_APP_BASE_URL=/docs/ when served by halyard-server.
  app: { baseURL: process.env.NUXT_APP_BASE_URL || '/' },
  site: { name: 'Halyard' },
  icon: {
    // Only bundled icons; never ask the Iconify API.
    provider: 'none',
    clientBundle: { scan: true, includeCustomCollections: true },
  },
  llms: {
    domain: process.env.HALYARD_DOCS_URL || 'https://halyard.invalid',
    title: 'Halyard',
    description: 'Encrypted, resumable file and text transfer between your devices.',
  },
  compatibilityDate: '2026-12-19',
})
