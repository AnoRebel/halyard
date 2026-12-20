import { watchSystemTheme } from "@crystal-neuo/tokens/runtime";

// System mode (the default) follows the OS while the app runs.
export default defineNuxtPlugin(() => {
  watchSystemTheme();
});
