import { FolderKey, FolderSync } from "@lucide/vue";
import { registerSurface } from "../utils/surfaces";

// The feature screens this app has; the start page links each one only when
// the running core reports its capability.
export default defineNuxtPlugin(() => {
  registerSurface({ id: "grants", capability: "grants", title: "desktop.grants.title", icon: FolderKey, to: "/grants" });
  registerSurface({ id: "sync", capability: "sync", title: "desktop.sync.title", icon: FolderSync, to: "/sync" });
});
