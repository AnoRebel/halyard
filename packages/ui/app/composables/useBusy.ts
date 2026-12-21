// Which action is running, so its button shows a spinner (Crystal Neuo's
// Button `loading`) and the controls it would race with are disabled.
// One action at a time per component: a second press while busy is ignored.
import { ref } from "vue";

export function useBusy() {
  const busy = ref(""); // the running action's key, "" when idle
  async function run<T>(key: string, fn: () => Promise<T>): Promise<T | undefined> {
    if (busy.value) return undefined;
    busy.value = key;
    try {
      return await fn();
    } finally {
      busy.value = "";
    }
  }
  return { busy, run };
}
