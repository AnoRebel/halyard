// Nuxt's auto-imports for components under test. useI18n returns the key and
// its parameters, so assertions don't depend on English.
export const useI18n = () => ({
  $t: (k: string, p?: Record<string, unknown>) => (p ? `${k} ${JSON.stringify(p)}` : k),
  $has: () => false,
});
export const useRouter = () => ({ resolve: () => ({ matched: [] }), push: async () => {}, currentRoute: { value: { path: "/" } } });
export const navigateTo = async (_to: unknown, _o?: unknown) => {};
