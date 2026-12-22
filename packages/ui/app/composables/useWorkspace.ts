// The workspace's state for one app: which panels show, where, in which mode,
// and which page opens first. Saved in this browser/webview (per device).
import { computed, onMounted, ref, type Component } from "vue";
import { useStorage } from "@vueuse/core";
import * as v from "valibot";
import { useCheckedStorage } from "../utils/stored";
import { defaultState, load, pack, preset, START_LAYOUTS, type Item, type Mode, type PanelSize, type Preset, type StartLayout, type WorkspaceState } from "../utils/layout";

export interface PanelDef extends PanelSize {
  title: string; // already translated
  icon: Component;
  component: Component;
}

export const workspaceKey = (app: string) => `halyard.workspace.v1.${app}`;

/**
 * The saved mode and first page, for Settings: changing them leaves the layout
 * as it is (any other saved field is kept; a damaged value starts over, and
 * load() repairs the rest when the workspace opens).
 */
export function useWorkspaceChoices(app: string) {
  const s = useCheckedStorage(workspaceKey(app), v.looseObject({}), {});
  const patch = (p: Partial<Pick<WorkspaceState, "layout" | "mode" | "openTo">>) => (s.value = { ...s.value, v: 1, ...p });
  return {
    layout: computed<StartLayout>({ get: () => (START_LAYOUTS.includes(s.value.layout as StartLayout) ? (s.value.layout as StartLayout) : "panels"), set: (layout) => patch({ layout }) }),
    mode: computed<Mode>({ get: () => (s.value.mode === "free" ? "free" : "grid"), set: (mode) => patch({ mode }) }),
    openTo: computed<string>({ get: () => (typeof s.value.openTo === "string" ? s.value.openTo : "workspace"), set: (openTo) => patch({ openTo }) }),
  };
}

export function useWorkspace(app: string, panels: () => PanelDef[]) {
  const sizes = () => panels().map(({ id, w, h, minW, minH }) => ({ id, w, h, minW, minH }));
  // Read after mounting (the server render has no storage); load() repairs
  // whatever it finds against the panels that exist now.
  const state = useStorage<WorkspaceState>(workspaceKey(app), () => defaultState(sizes()), undefined, {
    initOnMounted: true,
    writeDefaults: false,
    serializer: { read: (raw) => load(raw, sizes()), write: (s) => JSON.stringify(s) },
  });
  const loaded = ref(false);
  onMounted(() => (loaded.value = true)); // after useStorage's own read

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
    setLayout: (layout: StartLayout) => (state.value.layout = layout),
    setOpenTo: (id: string) => (state.value.openTo = id),
    usePreset: (name: Preset) => (state.value = { ...state.value, grid: preset(name, sizes()), free: [] }),
    reset: () => (state.value = { ...defaultState(sizes()), layout: state.value.layout }), // the panels' layout, not the start page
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
