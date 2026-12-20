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
