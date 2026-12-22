// Nuxt's auto-imports for components under test. useI18n returns the key and
// its parameters, so assertions don't depend on English.
export const useI18n = () => ({
  $t: (k: string, p?: Record<string, unknown>) => (p ? `${k} ${JSON.stringify(p)}` : k),
  $has: (k: string) => k === "route.lan", // one translated route, for the route-name test
});
