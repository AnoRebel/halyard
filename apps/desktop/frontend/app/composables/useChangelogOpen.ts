// Whether the full changelog is open. One modal (in ShellDialogs, on every
// page) answers the Help menu, Settings and the native Help menu.
import { ref } from "vue";

const open = ref(false);
export const useChangelogOpen = () => open;
