// Sending in this tab: what was chosen, and the running transfer or upload.
// Kept for the whole tab, because panels are rebuilt when the window changes
// width or another start page is chosen.
import { ref } from "vue";
import { createGlobalState } from "@vueuse/core";
import { createDrop, discardUpload, pendingUpload, resumeUpload } from "~/lib/drop";
import type { Outgoing } from "~/lib/session";
import { useCodeTransfer } from "./useCodeTransfer";

export const useSending = createGlobalState(() => {
  const files = ref<File[]>([]);
  const text = ref("");
  const busy = ref(false);
  const t = useCodeTransfer("receive");
  const dropLink = ref("");
  const pending = ref(false); // an unfinished upload from before

  function outgoing(): Outgoing {
    if (files.value.length) return { files: files.value.map((f) => ({ path: f.webkitRelativePath || f.name, file: f })) };
    return { text: text.value };
  }

  async function start(mode: "show" | "join", code = "") {
    const out = outgoing();
    busy.value = true;
    dropLink.value = "";
    try {
      const tr = await t.pair(mode, code, "files" in out ? out.files.map((f) => f.path.split("/").pop()!) : []);
      if (tr) await tr.send(out, t.onProgress, tr.peers.length > 1 ? t.track : undefined);
    } catch (e) {
      t.fail(e);
    } finally {
      t.done();
      busy.value = false;
    }
  }

  /** A link drop: upload now, the recipient downloads later. */
  async function drop(resume = false) {
    busy.value = true;
    t.reset();
    dropLink.value = "";
    try {
      dropLink.value = resume ? await resumeUpload((p) => t.onProgress("transferring", p)) : await createDrop(outgoing(), t.onProgress);
      t.onProgress("done");
    } catch (e) {
      t.fail(e);
    } finally {
      pending.value = !!pendingUpload();
      busy.value = false;
    }
  }

  function discard() {
    discardUpload();
    pending.value = false;
  }

  return { files, text, busy, t, recipients: t.recipients, dropLink, pending, start, drop, discard };
});
