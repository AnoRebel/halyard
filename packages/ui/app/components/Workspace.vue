<script setup lang="ts">
// The workspace: panels on a 12-column grid (default) or a free canvas,
// moved and resized by pointer or keyboard (utils/layout does the maths),
// saved per device (useWorkspace). Narrow screens get one column.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import ErrorBoundary from "./ErrorBoundary.vue";
import { computed, nextTick, ref, useTemplateRef, watch } from "vue";
import { useI18n } from "#imports";
import { Button, Menu } from "@crystal-neuo/vue";
import { useEventListener, useResizeObserver } from "@vueuse/core";
import { ArrowLeft, LayoutGrid, Plus } from "@lucide/vue";
import { clampFree, clampGrid, COLS, freeToGrid, gridToFree, moveTo, nudge, order, resizeTo, step, toFront, type Item, type StartLayout } from "../utils/layout";
import { useWorkspace, type PanelDef } from "../composables/useWorkspace";
import WorkspacePanel from "./WorkspacePanel.vue";

// Slot end: after Arrange, at the right end of the toolbar (the web app's Menu); also beside Back in the full-size view.
// show: a panel to bring into view, added back if hidden, focusing its
// [data-reveal=focus] control if there is one (the tray's quick actions);
// a new object asks again.
// layouts: the set start-page arrangements this app offers besides Panels;
// each is drawn by the #layout slot.
const props = defineProps<{ app: string; panels: PanelDef[]; show?: { id: string; focus?: string }; layouts?: StartLayout[] }>();
// ready: panels are on screen and still (for tours that point at them).
// layout: a start layout is shown (once loaded, and on every change).
const emit = defineEmits<{ ready: []; layout: [layout: StartLayout] }>();
const { $t } = useI18n();
const ws = useWorkspace(props.app, () => props.panels);
const state = ws.state;
// A saved layout this app doesn't offer (Station in the browser) shows Panels.
const layout = computed<StartLayout>(() => (props.layouts?.includes(state.value.layout) ? state.value.layout : "panels"));
// layout: emitted once the layout is on screen (first drawn, or a switch's
// animation done), so its tour finds what it points at.
watch(
  [layout, ws.loaded],
  ([l, ok], [before, wasLoaded]) => {
    if (!ok) return;
    if (!wasLoaded) emit("layout", l);
    else if (l !== before) {
      picked.value = null; // a lifted or dragged panel doesn't survive into another layout
      drag.value = null;
      announcement.value = String($t("workspace.layoutChanged", { layout: String($t(`workspace.layouts.${l}`)) }));
    }
  },
  { flush: "post" },
);
const entered = () => emit("layout", layout.value);

// --- geometry ---
const GAP = 12;
const ROW = 32; // grid row height, px
const NARROW = 768;
const canvas = useTemplateRef<HTMLElement>("canvas");
const width = ref(0);
// Panels animate their moves only after they have been placed once, so the
// first paint doesn't fly them in from the corner.
const placed = ref(false);
let placing = false; // once: more resizes before those frames must not say ready again
useResizeObserver(canvas, ([e]) => {
  width.value = e!.contentRect.width;
  if (placed.value || placing) return;
  placing = true;
  requestAnimationFrame(() =>
    requestAnimationFrame(() => {
      placed.value = true;
      emit("ready");
    }),
  );
});
const colW = computed(() => Math.max(1, (width.value - GAP * (COLS - 1)) / COLS));
const narrow = computed(() => width.value > 0 && width.value < NARROW);
const panel = (id: string) => props.panels.find((p) => p.id === id)!;
const visiblePanels = computed(() => order(state.value.grid).map(panel).filter(Boolean));

// Free positions for every visible panel; those never placed start where the grid has them.
const freeLayout = computed(() => {
  const fromGrid = gridToFree(state.value.grid, colW.value, ROW, GAP);
  const saved = new Map(state.value.free.map((i) => [i.id, i]));
  const ids = [...state.value.free.map((i) => i.id), ...state.value.grid.map((i) => i.id).filter((id) => !saved.has(id))];
  return ids.filter((id) => fromGrid.some((g) => g.id === id)).map((id) => saved.get(id) ?? fromGrid.find((g) => g.id === id)!);
});

// --- dragging (pointer) ---
interface Drag {
  id: string;
  kind: "move" | "resize";
  pointer: number;
  x0: number;
  y0: number;
  from: Item; // px rect at start
  base: Item[]; // grid at start
  rect: Item; // px rect now
  preview: Item[]; // grid with the panel at its target cell
}
const drag = ref<Drag | null>(null);

function rectOf(id: string): Item {
  if (state.value.mode === "free") return freeLayout.value.find((i) => i.id === id)!;
  return gridToFree(state.value.grid.filter((i) => i.id === id), colW.value, ROW, GAP)[0]!;
}

function begin(id: string, kind: Drag["kind"], e: PointerEvent) {
  if (narrow.value || e.button !== 0) return;
  e.preventDefault();
  (e.currentTarget as HTMLElement).setPointerCapture?.(e.pointerId);
  const from = rectOf(id);
  if (state.value.mode === "free") ws.setFree(toFront(freeLayout.value, id));
  drag.value = { id, kind, pointer: e.pointerId, x0: e.clientX, y0: e.clientY, from, base: state.value.grid, rect: from, preview: state.value.grid };
}
// While mounted; each handler does nothing unless a drag is under way.
useEventListener("pointermove", onMove);
useEventListener("pointerup", onUp);
useEventListener("pointercancel", () => drag.value && cancel());
useEventListener("keydown", onDragKey);

function onMove(e: PointerEvent) {
  const d = drag.value;
  if (!d || e.pointerId !== d.pointer) return;
  const dx = e.clientX - d.x0;
  const dy = e.clientY - d.y0;
  const r = d.kind === "move" ? { ...d.from, x: d.from.x + dx, y: Math.max(0, d.from.y + dy) } : { ...d.from, w: d.from.w + dx, h: d.from.h + dy };
  if (state.value.mode === "free") {
    d.rect = clampFree(r, width.value);
    return;
  }
  d.rect = { ...r, w: Math.max(r.w, colW.value), h: Math.max(r.h, ROW) };
  const sizes = ws.sizes();
  const cx = Math.round(r.x / (colW.value + GAP));
  const cy = Math.round(r.y / (ROW + GAP));
  const cw = Math.round((r.w + GAP) / (colW.value + GAP));
  const ch = Math.round((r.h + GAP) / (ROW + GAP));
  d.preview = d.kind === "move" ? moveTo(d.base, d.id, cx, cy, sizes) : resizeTo(d.base, d.id, cw, ch, sizes);
}

function onUp(e: PointerEvent) {
  const d = drag.value;
  if (!d || e.pointerId !== d.pointer) return;
  if (state.value.mode === "free") ws.setFree(freeLayout.value.map((i) => (i.id === d.id ? d.rect : i)));
  else ws.setGrid(d.preview);
  end();
  announce(d.id);
}

function cancel() {
  end();
}
function onDragKey(e: KeyboardEvent) {
  if (e.key === "Escape" && drag.value) cancel();
}
function end() {
  drag.value = null;
}

// --- keyboard ---
const picked = ref<{ id: string; grid: Item[]; free: Item[] } | null>(null);
const announcement = ref("");
const FREE_STEP = 8;

function announce(id: string, prefix = "") {
  const p = panel(id);
  if (state.value.mode === "free") {
    const r = freeLayout.value.find((i) => i.id === id)!;
    announcement.value = `${prefix}${$t("workspace.atFree", { panel: p.title, x: r.x, y: r.y, w: r.w, h: r.h })}`;
    return;
  }
  const c = state.value.grid.find((i) => i.id === id)!;
  announcement.value = `${prefix}${$t("workspace.at", { panel: p.title, col: c.x + 1, row: c.y + 1, w: c.w, h: c.h })}`;
}

const ARROWS: Record<string, [number, number]> = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] };

function onKey(id: string, e: KeyboardEvent) {
  const p = picked.value;
  if (e.key === " " || e.key === "Enter") {
    e.preventDefault();
    if (p && p.id !== id) return; // another panel is held: drop that one first
    if (p) {
      picked.value = null;
      announce(id, `${$t("workspace.dropped")} `);
      refocusHandle(id);
    } else {
      picked.value = { id, grid: state.value.grid, free: freeLayout.value };
      if (state.value.mode === "free") ws.setFree(toFront(freeLayout.value, id));
      announcement.value = String($t("workspace.picked", { panel: panel(id).title }));
    }
    return;
  }
  if (!p || p.id !== id) return;
  if (e.key === "Escape") {
    e.preventDefault();
    ws.setGrid(p.grid);
    ws.setFree(p.free);
    picked.value = null;
    announce(id, `${$t("workspace.cancelled")} `);
    refocusHandle(id);
    return;
  }
  const a = ARROWS[e.key];
  if (!a) return;
  e.preventDefault();
  const [dx, dy] = a;
  if (state.value.mode === "free") {
    const r = freeLayout.value.find((i) => i.id === id)!;
    const n = e.shiftKey ? { ...r, w: r.w + dx * FREE_STEP, h: r.h + dy * FREE_STEP } : { ...r, x: r.x + dx * FREE_STEP, y: r.y + dy * FREE_STEP };
    ws.setFree(freeLayout.value.map((i) => (i.id === id ? clampFree(n, width.value) : i)));
  } else {
    ws.setGrid(nudge(state.value.grid, id, dx, dy, e.shiftKey, ws.sizes()));
  }
  announce(id);
}

// --- what is drawn where ---
const shown = computed<Item[]>(() => {
  const d = drag.value;
  if (state.value.mode === "free") return freeLayout.value.map((i) => (d && i.id === d.id ? d.rect : i));
  const grid = gridToFree(d ? d.preview : state.value.grid, colW.value, ROW, GAP);
  return d ? grid.map((i) => (i.id === d.id ? d.rect : i)) : grid;
});
const outline = computed(() => {
  const d = drag.value;
  if (!d || state.value.mode === "free") return null;
  return gridToFree(d.preview.filter((i) => i.id === d.id), colW.value, ROW, GAP)[0] ?? null;
});
// Panels in the DOM in reading order, so Tab follows what is on screen. The
// order holds while a panel moves: moving a focused element would drop focus.
let reading: string[] = [];
const drawn = computed(() => {
  const now = order(state.value.mode === "free" ? freeLayout.value : state.value.grid);
  if (!drag.value && !picked.value) reading = now;
  const at = new Map(shown.value.map((r, i) => [r.id, { r, i }]));
  return [...reading, ...now.filter((id) => !reading.includes(id))].flatMap((id) => {
    const x = at.get(id);
    return x ? [{ r: x.r, z: drag.value?.id === id ? 100 : state.value.mode === "free" ? x.i + 1 : 1 }] : [];
  });
});
// After a drop the panel may move in the DOM: keep the keyboard on its handle.
async function refocusHandle(id: string) {
  await nextTick();
  const h = root.value?.querySelector<HTMLElement>(`[data-panel="${CSS.escape(id)}"] [data-testid="panel-handle"]`);
  if (h && document.activeElement !== h) h.focus();
}
const height = computed(() => Math.max(0, ...shown.value.map((i) => i.y + i.h)) + GAP);
const style = (r: Item, z: number) => ({ transform: `translate3d(${r.x}px, ${r.y}px, 0)`, width: `${r.w}px`, height: `${r.h}px`, zIndex: z });

// --- full size, menus ---
const full = ref<string | null>(null);
const root = useTemplateRef<HTMLElement>("root");
// Opening a panel full size and coming back keep the keyboard where it was.
async function openFull(id: string) {
  full.value = id;
  await nextTick();
  root.value?.querySelector<HTMLElement>('[data-testid="back-to-workspace"]')?.focus();
}
async function closeFull() {
  const id = full.value;
  full.value = null;
  await nextTick();
  if (id) root.value?.querySelector<HTMLElement>(`[data-panel="${CSS.escape(id)}"] [data-testid="panel-menu"] button`)?.focus();
}
const fullPanel = computed(() => (full.value ? props.panels.find((p) => p.id === full.value) : undefined));
watch(ws.loaded, async (ok) => {
  if (!ok) return;
  if (state.value.openTo !== "workspace") full.value = state.value.openTo;
  await nextTick();
  // Empty workspace or one panel full size: nothing to place. A start page
  // other than Panels has its own tour; the panels' tour waits for Panels.
  if (!canvas.value && layout.value === "panels") emit("ready");
});

watch(
  () => [props.show, ws.loaded.value] as const,
  async ([want, ok]) => {
    if (!want?.id || !ok) return;
    ws.add(want.id);
    if (full.value && full.value !== want.id) full.value = null;
    await nextTick();
    const find = () => document.querySelector<HTMLElement>(`[data-panel="${CSS.escape(want.id)}"]`);
    let el = find();
    if (!el && layout.value !== "panels") {
      full.value = want.id; // a start page without that panel (Station has no Receive): open it full size
      await nextTick();
      el = find();
    }
    el?.scrollIntoView({ block: "nearest" });
    const t = want.focus ? el?.querySelector<HTMLElement>(`[data-reveal="${CSS.escape(want.focus)}"]`) : null;
    const control = "button, input, textarea, select";
    (t?.matches(control) ? t : t?.querySelector<HTMLElement>(control))?.focus(); // a component may wrap the control
  },
  { immediate: true },
);

function tidy() {
  if (state.value.mode !== "free") return;
  ws.setGrid(freeToGrid(freeLayout.value, colW.value, ROW, GAP, ws.sizes()));
  ws.setFree([]);
  ws.setMode("grid");
}

const startItems = computed(() =>
  props.layouts?.length
    ? [
        {
          type: "submenu" as const,
          label: String($t("workspace.start")),
          items: (["panels", ...props.layouts] as StartLayout[]).map((l) => ({ type: "radio" as const, label: String($t(`workspace.layouts.${l}`)), checked: layout.value === l, onSelect: () => ws.setLayout(l) })),
        },
      ]
    : [],
);
const arrange = computed(() =>
  layout.value !== "panels"
    ? startItems.value // the set layouts have nothing to arrange
    : [...startItems.value, ...(startItems.value.length ? [{ separator: true as const }] : []), ...panelItems.value],
);
const panelItems = computed(() => [
  ...(ws.hidden.value.length
    ? [{ type: "submenu" as const, label: String($t("workspace.add")), items: ws.hidden.value.map((p) => ({ label: p.title, onSelect: () => ws.add(p.id) })) }]
    : []),
  { type: "submenu" as const, label: String($t("workspace.presets")), items: (["simple", "standard", "power"] as const).map((n) => ({ label: String($t(`workspace.preset.${n}`)), onSelect: () => ws.usePreset(n) })) },
  { separator: true as const },
  { type: "radio" as const, label: String($t("workspace.grid")), checked: state.value.mode === "grid", onSelect: () => ws.setMode("grid") },
  { type: "radio" as const, label: String($t("workspace.free")), checked: state.value.mode === "free", onSelect: () => ws.setMode("free") },
  { label: String($t("workspace.tidy")), disabled: state.value.mode !== "free", onSelect: tidy },
  { separator: true as const },
  { label: String($t("workspace.reset")), onSelect: ws.reset },
]);

// Keep sizes valid if the panels on offer change (e.g. an app update).
watch(
  () => props.panels.map((p) => p.id).join(),
  () => ws.setGrid(state.value.grid.map((i) => clampGrid(i, ws.sizes().find((s) => s.id === i.id)))),
);
</script>

<template>
  <section ref="root" class="flex flex-col gap-3" data-testid="workspace" :data-mode="state.mode" :data-tour="'workspace'">
    <div v-if="fullPanel" class="flex min-h-[60dvh] flex-col gap-3" data-testid="workspace-full">
      <div class="flex min-h-12 items-center gap-3">
        <Button variant="ghost" size="sm" data-testid="back-to-workspace" @click="closeFull">
          <ArrowLeft :size="16" :stroke-width="1.75" aria-hidden="true" />{{ $t("workspace.back") }}
        </Button>
        <div class="ml-auto"><ErrorBoundary :where="String($t('errors.header'))" corner><slot name="end" /></ErrorBoundary></div>
      </div>
      <WorkspacePanel :panel="fullPanel" narrow solo class="flex-1" />
    </div>

    <template v-else>
      <div class="@container flex min-h-12 items-center gap-3">
        <ErrorBoundary :where="String($t('errors.header'))" corner><slot name="title" /></ErrorBoundary>
        <div class="ml-auto flex items-center gap-2"><ErrorBoundary :where="String($t('errors.header'))" corner><slot name="actions" /></ErrorBoundary></div>
        <Menu :items="arrange" trigger-variant="ghost" data-testid="arrange" data-tour="arrange">
          <template #trigger><LayoutGrid :size="16" :stroke-width="1.75" aria-hidden="true" />{{ $t("workspace.arrange") }}</template>
        </Menu>
        <ErrorBoundary :where="String($t('errors.header'))" corner><slot name="end" /></ErrorBoundary>
      </div>

      <Transition name="ws-layout" mode="out-in" @after-enter="entered">
      <div v-if="layout !== 'panels'" :key="layout" data-testid="start-layout" :data-layout="layout">
        <ErrorBoundary :where="String($t('errors.startPage'))"><slot name="layout" :layout="layout" /></ErrorBoundary>
      </div>
      <div v-else key="panels">
      <div v-if="!state.grid.length" class="grid place-items-center gap-3 rounded-lg border border-dashed border-line-soft px-6 py-16 text-center" data-testid="workspace-empty">
        <p class="font-semibold">{{ $t("workspace.empty") }}</p>
        <p class="max-w-[48ch] text-sm text-muted">{{ $t("workspace.emptyHint") }}</p>
        <div class="flex flex-wrap justify-center gap-2">
          <Button v-for="p in ws.hidden.value" :key="p.id" variant="secondary" size="sm" @click="ws.add(p.id)">
            <Plus :size="16" :stroke-width="1.75" aria-hidden="true" />{{ p.title }}
          </Button>
        </div>
      </div>

      <div v-else-if="narrow" ref="canvas" class="flex flex-col gap-3">
        <WorkspacePanel
          v-for="(p, i) in visiblePanels"
          :key="p.id"
          :panel="p"
          narrow
          :first="i === 0"
          :last="i === visiblePanels.length - 1"
          class="min-h-64"
          @hide="ws.hide(p.id)"
          @full="openFull(p.id)"
          @step="(by) => ws.setGrid(step(state.grid, p.id, by))"
        />
      </div>

      <div v-else ref="canvas" class="ws-canvas relative" :class="{ 'is-dragging': drag, 'is-placed': placed }" :style="{ height: `${height}px` }">
        <div v-if="outline" class="ws-outline" :style="style(outline, 0)" aria-hidden="true" />
        <WorkspacePanel
          v-for="{ r, z } in width ? drawn : []"
          :key="r.id"
          :panel="panel(r.id)"
          class="ws-item"
          :class="{ 'is-held': drag?.id === r.id }"
          :style="style(r, z)"
          :picked="picked?.id === r.id"
          :dragging="drag?.id === r.id"
          @move="(e) => begin(r.id, 'move', e)"
          @resize="(e) => begin(r.id, 'resize', e)"
          @key="(e) => onKey(r.id, e)"
          @hide="ws.hide(r.id)"
          @full="openFull(r.id)"
        />
      </div>
      </div>
      </Transition>
    </template>
    <p class="sr-only" aria-live="polite" data-testid="workspace-live">{{ announcement }}</p>
  </section>
</template>

<style scoped>
.ws-item {
  position: absolute;
  top: 0;
  left: 0;
  will-change: transform;
}
.is-placed > .ws-item {
  transition:
    transform var(--motion-duration-base) var(--motion-easing-emphasized),
    box-shadow var(--motion-duration-base) var(--motion-easing-standard);
}
.is-placed > .ws-item.is-held {
  transition: box-shadow var(--motion-duration-base) var(--motion-easing-standard);
}
.ws-canvas.is-dragging {
  user-select: none;
}
.ws-outline {
  position: absolute;
  top: 0;
  left: 0;
  border-radius: var(--radius-lg, 12px);
  border: 1.5px dashed color-mix(in oklab, var(--color-sail) 70%, transparent);
  background: color-mix(in oklab, var(--color-sail) 6%, transparent);
  transition: transform var(--motion-duration-fast) var(--motion-easing-standard);
}
/* Switching the start layout: the old one fades out, the new one rises in. */
.ws-layout-enter-active,
.ws-layout-leave-active {
  transition:
    opacity var(--motion-duration-base) var(--motion-easing-standard),
    transform var(--motion-duration-base) var(--motion-easing-emphasized);
}
.ws-layout-enter-from {
  opacity: 0;
  transform: translateY(6px);
}
.ws-layout-leave-to {
  opacity: 0;
}
@media (prefers-reduced-motion: reduce) {
  .ws-layout-enter-active,
  .ws-layout-leave-active,
  .is-placed > .ws-item,
  .is-placed > .ws-item.is-held,
  .ws-outline {
    transition: none;
  }
}
</style>
