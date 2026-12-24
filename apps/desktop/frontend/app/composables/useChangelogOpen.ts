// Whether the full changelog, and About, are open. One modal each (in
// ShellDialogs, on every page) answers the Help menu, Settings, the tray and
// the native Help menu.
import { ref } from "vue";

const open = ref(false);
export const useChangelogOpen = () => open;
const about = ref(false);
export const useAboutOpen = () => about;
