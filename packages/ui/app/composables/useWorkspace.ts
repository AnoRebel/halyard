// The workspace's state for one app: which panels show, where, in which mode,
// and which page opens first. Saved in this browser/webview (per device).
import type { Component } from "vue";
import { defaultState, load, pack, preset, type Item, type Mode, type PanelSize, type Preset, type WorkspaceState } from "../utils/layout";

export interface PanelDef extends PanelSize {
  title: string; // already translated
  icon: Component;
  component: Component;
}

export const workspaceKey = (app: string) => `halyard.workspace.v1.${app}`;

/** Change the saved mode or first page without touching the layout (Settings). */
export function patchWorkspace(app: string, patch: Partial<Pick<WorkspaceState, "mode" | "openTo">>) {
  let s: Record<string, unknown> = {};
  try {
    s = JSON.parse(localStorage.getItem(workspaceKey(app)) ?? "{}") ?? {};
  } catch {
    /* corrupt: start over, load() repairs the rest */
  }
  localStorage.setItem(workspaceKey(app), JSON.stringify({ ...s, v: 1, ...patch }));
}

export function readWorkspace(app: string): Pick<WorkspaceState, "mode" | "openTo"> {
  try {
    const s = JSON.parse(localStorage.getItem(workspaceKey(app)) ?? "{}") ?? {};
    return { mode: s.mode === "free" ? "free" : "grid", openTo: typeof s.openTo === "string" ? s.openTo : "workspace" };
  } catch {
    return { mode: "grid", openTo: "workspace" };
  }
}

export function useWorkspace(app: string, panels: () => PanelDef[]) {
  const sizes = () => panels().map(({ id, w, h, minW, minH }) => ({ id, w, h, minW, minH }));
  const state = ref<WorkspaceState>(defaultState(sizes()));
  const loaded = ref(false);

  onMounted(() => {
    state.value = load(localStorage.getItem(workspaceKey(app)), sizes());
    loaded.value = true;
  });
  watch(
    state,
    (s) => {
      if (loaded.value) localStorage.setItem(workspaceKey(app), JSON.stringify(s));
    },
    { deep: true },
  );

  const visible = computed(() => new Set(state.value.grid.map((i) => i.id)));
  const hidden = computed(() => panels().filter((p) => !visible.value.has(p.id)));

  return {
    state,
    loaded,
    sizes,
    hidden,
    setGrid: (grid: Item[]) => (state.value.grid = grid),
    setFree: (free: Item[]) => (state.value.free = free),
    setMode: (mode: Mode) => (state.value.mode = mode),
    setOpenTo: (id: string) => (state.value.openTo = id),
    usePreset: (name: Preset) => (state.value = { ...state.value, grid: preset(name, sizes()), free: [] }),
    reset: () => (state.value = defaultState(sizes())),
    hide: (id: string) => {
      state.value.grid = state.value.grid.filter((i) => i.id !== id);
      state.value.free = state.value.free.filter((i) => i.id !== id);
    },
    add: (id: string) => {
      const p = sizes().find((s) => s.id === id);
      if (p && !visible.value.has(id)) state.value.grid = pack([p], state.value.grid);
    },
  };
}
