import { CodeTransfer, type Stage } from "~/lib/transfer";
import type { Progress } from "~/lib/session";

/** The code steps both pages share: connect, show or join a code, report. */
export function useCodeTransfer(counterpart: "send" | "receive") {
  const stage = ref<Stage | "idle" | "error">("idle");
  const code = ref("");
  const progress = ref<Progress | null>(null);
  const error = ref("");
  const link = computed(() => (code.value ? `${location.origin}/${counterpart}#c=${code.value}` : ""));
  let t: CodeTransfer | null = null;

  function fail(e: unknown) {
    stage.value = "error";
    error.value = e instanceof Error ? e.message : String(e);
    t?.close();
  }

  /** Runs the code exchange; returns the transfer, or null after an error. */
  async function pair(mode: "show" | "join", joinCode = ""): Promise<CodeTransfer | null> {
    error.value = "";
    progress.value = null;
    try {
      stage.value = "connecting";
      t = await CodeTransfer.open();
      if (mode === "show") {
        const r = await t.showCode();
        code.value = r.code;
        stage.value = "waiting";
        await r.used;
      } else {
        stage.value = "exchanging";
        // Several codes (separated by spaces or commas) make several recipients of one session.
        for (const c of joinCode.split(/[\s,]+/).filter(Boolean)) await t.joinCode(c);
      }
      return t;
    } catch (e) {
      fail(e);
      return null;
    }
  }

  const onProgress = (s: Stage, p?: Progress) => {
    stage.value = s;
    if (p) progress.value = p;
  };

  onBeforeUnmount(() => t?.close());
  return { stage, code, link, progress, error, pair, fail, onProgress, done: () => t?.close() };
}

/** The code from a link (#c=CODE). */
export const codeFromLink = () => new URLSearchParams(location.hash.slice(1)).get("c") ?? "";

export function formatBytes(n: number): string {
  const u = ["B", "KB", "MB", "GB", "TB"];
  let i = 0;
  while (n >= 1000 && i < u.length - 1) {
    n /= 1000;
    i++;
  }
  return `${i ? n.toFixed(1) : n} ${u[i]}`;
}
