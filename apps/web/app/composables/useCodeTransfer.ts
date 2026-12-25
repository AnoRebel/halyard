import { computed, reactive, ref } from "vue";
import { CodeTransfer, type Recipient, type Stage } from "~/lib/transfer";
import type { Progress } from "~/lib/session";
import { RateMeter, type Rate } from "@halyard/ui/app/utils/rate";

/** A transfer started in this tab, for the Transfers panel. */
export interface TabTransfer {
  id: number;
  direction: "send" | "receive";
  names: string[]; // its files, once known
  started: Date | null; // when data first moved
  ended: Date | null;
  stage: Stage | "idle" | "error";
  progress: Progress | null;
  rate: Rate;
  error: string;
  recipients: Recipient[]; // a send to several: each one's own state and progress
}
// This tab's transfers, newest first (module state: the web app is client-only).
export const tabTransfers = ref<TabTransfer[]>([]);
let nextId = 1;
/** Whether it is over: what "Clear finished" and the × take off the list. */
export const ended = (t: TabTransfer) => ["done", "partial", "declined", "error"].includes(t.stage);
export const forget = (ids: readonly number[]) => (tabTransfers.value = tabTransfers.value.filter((t) => !ids.includes(t.id)));

/**
 * The code steps both pages share: connect, show or join a code, report.
 * Called once per direction (useSending, useReceiving): a transfer belongs to
 * the tab, not to the panel that shows it.
 */
export function useCodeTransfer(counterpart: "send" | "receive") {
  const stage = ref<Stage | "idle" | "error">("idle");
  const code = ref("");
  const progress = ref<Progress | null>(null);
  const rate = ref<Rate>({});
  const meter = new RateMeter();
  const error = ref("");
  const recipients = ref<Recipient[]>([]);
  const names = ref<string[]>([]);
  const started = ref<Date | null>(null);
  const finished = ref<Date | null>(null);
  const link = computed(() => (code.value ? `${location.origin}/${counterpart}#c=${code.value}` : ""));
  let t: CodeTransfer | null = null;
  let entry = 0; // the running transfer's id in tabTransfers

  /** Clears what a previous transfer or drop left behind. Its entry in the list keeps how it ended. */
  function reset() {
    tabTransfers.value = tabTransfers.value.map((x) => (x.id === entry ? { ...x } : x)); // no longer follows the refs
    entry = 0;
    stage.value = "idle"; // nothing of the last transfer shows while the next starts
    code.value = "";
    error.value = "";
    progress.value = null;
    meter.reset();
    rate.value = {};
    recipients.value = [];
    names.value = [];
    started.value = finished.value = null;
  }

  /** Records one recipient's state (a send to several). */
  function track(r: Recipient) {
    const i = recipients.value.findIndex((x) => x.id === r.id);
    if (i < 0) recipients.value.push(r);
    else recipients.value[i] = r;
  }

  function fail(e: unknown) {
    stage.value = "error";
    finished.value = new Date();
    meter.reset();
    rate.value = {};
    error.value = e instanceof Error ? e.message : String(e);
    t?.close();
  }

  /** Runs the code exchange; returns the transfer, or null after an error. */
  async function pair(mode: "show" | "join", joinCode = "", files: string[] = []): Promise<CodeTransfer | null> {
    reset();
    names.value = files;
    // reactive() unwraps the refs, so the entry follows this transfer live.
    entry = nextId++;
    tabTransfers.value.unshift(reactive({ id: entry, direction: counterpart === "receive" ? "send" : "receive", names, started, ended: finished, stage, progress, rate, error, recipients }) as TabTransfer);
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
    if (s === "transferring") started.value ??= new Date();
    if (s === "done" || s === "partial" || s === "declined") finished.value = new Date();
    const now = performance.now();
    if (p && s === "transferring") {
      meter.add(now, p.bytes);
      rate.value = meter.read(now, p.total);
    } else if (s === "done" || s === "partial") {
      rate.value = { averageBytesPerSecond: meter.average(now) };
    }
  };

  return { stage, code, link, progress, rate, error, recipients, names, reset, track, pair, fail, onProgress, done: () => t?.close() };
}

/** The code from a link (#c=CODE). */
export const codeFromLink = () => new URLSearchParams(location.hash.slice(1)).get("c") ?? "";

export { formatBytes } from "@halyard/ui/app/utils/bytes";
