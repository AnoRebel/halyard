// Finding and choosing among many transfers, the same in both apps: search,
// filters, order, a selection to act on at once, and a page at a time. The
// tools show only once a list is long enough to need them, and a filter
// never keeps hiding things after they are gone.
import { computed, reactive, ref, toValue, watch, type MaybeRefOrGetter } from "vue";

export type TransferGroup = "going" | "paused" | "done" | "failed";
export interface ListedTransfer {
  id: string;
  direction: "send" | "receive";
  group: TransferGroup;
  text: string; // what search looks in: names, devices, state
  size: number;
  devices?: string[]; // names, for the device filter
}

export const GROUPS = ["all", "going", "paused", "done", "failed"] as const;
export const ORDERS = ["newest", "oldest", "largest", "name"] as const;
export const MANY = 5; // more than this many: show the tools
export const PAGE = 30;

/** The group a state of the core or the browser belongs to. */
export const groupOf = (state: string): TransferGroup =>
  state === "completed" || state === "partial" ? "done" : state === "failed" || state === "declined" ? "failed" : state === "paused" ? "paused" : "going";

export function useTransferList<T extends ListedTransfer>(source: MaybeRefOrGetter<readonly T[]>) {
  const view = reactive({ query: "", group: "all" as (typeof GROUPS)[number], direction: "all" as "all" | "send" | "receive", device: "", order: "newest" as (typeof ORDERS)[number] });
  const selecting = ref(false);
  const picked = ref(new Set<string>());
  const pages = ref(1);

  const items = computed(() => toValue(source)); // newest first
  const many = computed(() => items.value.length > MANY);
  const filtered = computed(() => view.query.trim() !== "" || view.group !== "all" || view.direction !== "all" || view.device !== "");
  const devices = computed(() => [...new Set(items.value.flatMap((t) => t.devices ?? []))].sort((a, b) => a.localeCompare(b)));
  const matching = computed(() => {
    if (!many.value) return [...items.value];
    const words = view.query.toLowerCase().split(/\s+/).filter(Boolean);
    const out = items.value.filter((t) => {
      const text = t.text.toLowerCase();
      return (view.group === "all" || t.group === view.group) && (view.direction === "all" || t.direction === view.direction) && (!view.device || !!t.devices?.includes(view.device)) && words.every((w) => text.includes(w));
    });
    if (view.order === "oldest") out.reverse();
    if (view.order === "largest") out.sort((a, b) => b.size - a.size);
    if (view.order === "name") out.sort((a, b) => a.text.localeCompare(b.text, undefined, { numeric: true, sensitivity: "base" }));
    return out;
  });
  const shown = computed(() => matching.value.slice(0, pages.value * PAGE));
  // What is selected and can be seen: a filter also narrows what the buttons act on.
  const selected = computed(() => matching.value.filter((t) => picked.value.has(t.id)));

  function reset() {
    Object.assign(view, { query: "", group: "all", direction: "all", device: "" });
  }
  function select(id: string, on: boolean) {
    const next = new Set(picked.value);
    if (on) next.add(id);
    else next.delete(id);
    picked.value = next;
  }
  function selectAll(on: boolean) {
    picked.value = new Set(on ? matching.value.map((t) => t.id) : []);
  }
  watch(devices, (d) => d.includes(view.device) || (view.device = "")); // its last one is gone
  watch(selecting, (on) => on || selectAll(false));
  watch(many, (m) => {
    if (m) return;
    reset();
    selecting.value = false;
  });
  watch(view, () => (pages.value = 1), { flush: "sync" }); // before reveal sets it
  // Makes one visible (chosen in the tray, say), whatever the filters are.
  function reveal(id: string) {
    if (!items.value.some((t) => t.id === id)) return;
    if (!matching.value.some((t) => t.id === id)) reset();
    pages.value = Math.max(pages.value, Math.ceil((matching.value.findIndex((t) => t.id === id) + 1) / PAGE));
  }
  return reactive({ view, items, many, devices, filtered, matching, shown, selecting, picked, selected, select, selectAll, reset, reveal, more: () => void pages.value++ });
}
export type TransferList = ReturnType<typeof useTransferList>;
