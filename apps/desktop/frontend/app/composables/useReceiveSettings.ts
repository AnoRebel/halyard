// Where received transfers go, whether paired devices ask first, and whether
// the device is hidden, shared by the Receive panel and Settings (one copy,
// so a change in one shows in both). Every save sends them all, store (a
// storage plugin, set with the CLI or API) included, so it isn't cleared.
import { ref } from "vue";
import { Service as Sessions } from "#bindings/core";
import { chooseFolder } from "./useFolder";

const dest = ref("");
const askPaired = ref(false);
const hidden = ref(false);
let store = "";
const error = ref("");

async function save(next: { dest?: string; askPaired?: boolean; hidden?: boolean }) {
  try {
    const s = await Sessions.SetReceiveSettings({
      dest: next.dest ?? dest.value,
      ask_paired: next.askPaired ?? askPaired.value,
      hidden: next.hidden ?? hidden.value,
      store,
    });
    dest.value = s.dest;
    askPaired.value = s.ask_paired;
    hidden.value = s.hidden;
    store = s.store;
    error.value = "";
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  }
}

export function useReceiveSettings() {
  return {
    dest,
    askPaired,
    hidden,
    error,
    async load() {
      try {
        const s = await Sessions.ReceiveSettings();
        dest.value = s.dest;
        askPaired.value = s.ask_paired;
        hidden.value = s.hidden;
        store = s.store;
        error.value = "";
      } catch (e) {
        error.value = e instanceof Error ? e.message : String(e);
      }
    },
    setAskPaired: (on: boolean) => save({ askPaired: on }),
    setHidden: (on: boolean) => save({ hidden: on }),
    // Opens the folder dialog at the current folder; cancelled leaves it.
    async choose() {
      const dir = await chooseFolder(dest.value);
      if (dir) await save({ dest: dir });
    },
    useDefault: () => save({ dest: "" }),
  };
}
