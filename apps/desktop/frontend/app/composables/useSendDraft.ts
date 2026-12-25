// What the Send panel is about to send. Kept while Halyard runs, because
// panels are rebuilt when the window changes width or another start page is
// chosen.
import { ref } from "vue";
import { createGlobalState } from "@vueuse/core";

export const useSendDraft = createGlobalState(() => ({
  files: ref<string[]>([]),
  text: ref(""),
  to: ref<string[]>([]),
  mode: ref("e2e"),
  via: ref<Record<string, string>>({}), // recipient → connection; absent = automatic
}));
