// Where received transfers go and whether paired devices ask first, shared by
// the Receive panel and Settings (one copy, so a change in one shows in both).
import { ref } from "vue";
import { Service as Sessions } from "#bindings/core";

const dest = ref("");
const askPaired = ref(false);
const error = ref("");

async function save(next: { dest?: string; askPaired?: boolean }) {
  try {
    const s = await Sessions.SetReceiveSettings({ dest: next.dest ?? dest.value, ask_paired: next.askPaired ?? askPaired.value });
    dest.value = s.dest;
    askPaired.value = s.ask_paired;
    error.value = "";
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  }
}

export function useReceiveSettings() {
  return {
    dest,
    askPaired,
    error,
    async load() {
      try {
        const s = await Sessions.ReceiveSettings();
        dest.value = s.dest;
        askPaired.value = s.ask_paired;
        error.value = "";
      } catch (e) {
        error.value = e instanceof Error ? e.message : String(e);
      }
    },
    setAskPaired: (on: boolean) => save({ askPaired: on }),
    // Opens the folder dialog at the current folder; cancelled leaves it.
    async choose() {
      const dir = await Sessions.ChooseFolder(dest.value).catch(() => "");
      if (dir) await save({ dest: dir });
    },
    useDefault: () => save({ dest: "" }),
  };
}
