// Receiving in this tab: the offer to answer, the running transfer and what
// arrived. Kept for the whole tab, because panels are rebuilt when the window
// changes width or another start page is chosen, and received files exist
// only here until they are saved.
import { computed, ref, shallowRef } from "vue";
import { createGlobalState } from "@vueuse/core";
import type { ChoosableFile, FileChoice } from "@halyard/ui/app/utils/choose-files";
import type { Choosing, Received } from "~/lib/session";
import { codeFromLink, useCodeTransfer } from "./useCodeTransfer";

export const useReceiving = createGlobalState(() => {
  const busy = ref(false);
  const t = useCodeTransfer("send");
  // What arrived, with a link to save each file. Files got later join the list.
  const files = shallowRef<{ path: string; size: number; url: string }[]>([]);
  const got = shallowRef<Received | null>(null);
  const problems = ref<string[]>([]);
  // The question for several files or a ZIP file, until it is answered.
  const offer = shallowRef<{ o: Choosing; answer: (c: FileChoice | "all" | null) => void } | null>(null);
  const offered = computed(() => offer.value?.o.files() ?? []);

  function add(r: Received) {
    got.value = r;
    files.value = [...files.value, ...r.files.map((f) => ({ path: f.path, size: f.size, url: URL.createObjectURL(f.blob) }))];
    problems.value = r.problems ?? [];
  }
  /** The name a file is saved under when its link is pressed. */
  function rename(url: string, name: string) {
    files.value = files.value.map((f) => (f.url === url ? { ...f, path: [...f.path.split("/").slice(0, -1), name].join("/") } : f));
  }
  function clear() {
    files.value.forEach((f) => URL.revokeObjectURL(f.url));
    files.value = [];
    problems.value = [];
    void got.value?.more?.close();
    got.value = null;
    offer.value = null;
  }
  const ask = (o: Choosing) =>
    new Promise<FileChoice | "all" | null>((ok) => {
      t.names.value = o.files().map((f) => f.path.split("/").pop()!);
      offer.value = {
        o,
        answer: (c) => {
          offer.value = null;
          ok(c);
        },
      };
    });
  async function take(choice: FileChoice, everything: boolean) {
    if (!everything) await offer.value?.o.check(choice); // a wrong password keeps the window open
    offer.value?.answer(everything ? "all" : choice);
  }

  // What was left out, while the sender's tab is still open.
  const more = shallowRef<ChoosableFile[]>();
  async function takeMore(choice: FileChoice) {
    const m = got.value!.more!;
    await m.check(choice);
    const r = await m.take(choice);
    add(r);
    if (!r.left) t.stage.value = "done";
  }

  async function start(mode: "show" | "join", code = "") {
    busy.value = true;
    clear();
    try {
      const tr = await t.pair(mode, code);
      const r = await tr?.receive(t.onProgress, ask);
      if (r) {
        add(r);
        t.names.value = r.files.map((f) => f.path.split("/").pop()!);
      }
    } catch (e) {
      offer.value = null;
      t.fail(e);
    } finally {
      t.done();
      busy.value = false;
    }
  }

  /** Joins the code of the link this page was opened with, once. */
  let joined = "";
  function joinFromLink(): string {
    const code = codeFromLink();
    if (code && code !== joined) void start("join", (joined = code));
    return code;
  }

  return { busy, t, files, got, problems, offer, offered, more, start, take, takeMore, joinFromLink, rename };
});
