// Theme sync on the desktop: the user's custom looks (kept in the window's
// storage) mirror into the core's theme store, which exchanges them with
// paired devices that turned theme sync on (core/pkg/themes). Another
// device's looks come back as definitions only: each is checked and
// compiled here like an import, so nothing received reaches CSS unchecked.
import { adoptLook, customLooks, exportLook } from "@halyard/ui/app/utils/custom-looks";
import { deleteLook, onLookChange, quietly, readAppearance, saveLook, setLook } from "@halyard/ui/app/utils/appearance";

export interface ThemeCore {
  Capabilities(): Promise<string[] | null>;
  Themes(): Promise<{ settings: { sync: boolean; sync_active: boolean }; themes: { [id: string]: { data?: unknown; deleted?: boolean } | null | undefined } | null; active?: { id: string } | null }>;
  PutTheme(id: string, data: unknown): Promise<void>;
  DeleteTheme(id: string): Promise<void>;
  SetActiveTheme(id: string): Promise<void>;
}

const definition = (l: Parameters<typeof exportLook>[0]) => JSON.parse(exportLook(l));

/** Brings this window's looks in step with the store: applies other devices' edits and deletions, uploads looks the store hasn't seen. */
export async function pull(core: ThemeCore) {
  const view = await core.Themes();
  if (!view.settings?.sync) return;
  const stored = view.themes ?? {};
  const local = customLooks();
  for (const [id, t] of Object.entries(stored)) {
    if (!t) continue;
    const mine = local.find((l) => l.id === id);
    if (t.deleted) {
      if (mine) quietly(() => deleteLook(id));
      continue;
    }
    if (mine && JSON.stringify(definition(mine)) === JSON.stringify(t.data)) continue;
    try {
      const look = await adoptLook(id, t.data);
      quietly(() => saveLook(look));
    } catch {
      /* a definition this version can't check or that fails the contrast gates: skipped */
    }
  }
  for (const l of local) if (!(l.id in stored)) await core.PutTheme(l.id, definition(l));
  const active = view.active?.id;
  if (view.settings.sync_active && active && active !== readAppearance().look) quietly(() => setLook(active));
}

/** Starts mirroring when the core offers theme sync; returns the stop. */
export async function startThemeSync(core: ThemeCore, on: (event: string, f: () => void) => () => void): Promise<() => void> {
  const caps = await core.Capabilities().catch(() => null);
  if (!caps?.includes("themes")) return () => {};
  const offChange = onLookChange((c) => {
    const done = c.kind === "save" ? core.PutTheme(c.look.id, definition(c.look)) : c.kind === "delete" ? core.DeleteTheme(c.id) : core.SetActiveTheme(c.id);
    done.catch(() => {}); // the next pull or edit tries again
  });
  const sync = () => void pull(core).catch(() => {});
  const offEvent = on("halyard:themes", sync);
  sync();
  return () => {
    offChange();
    offEvent();
  };
}
