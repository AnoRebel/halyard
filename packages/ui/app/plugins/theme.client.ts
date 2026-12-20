// The pre-paint script applied the stored CSS; re-apply from the current
// definition so a built-in changed by an update takes effect.
export default defineNuxtPlugin(() => applyTheme(activeTheme()));
