// What the tray or a notification asked for that a screen has to finish:
// ShellDialogs sets these, the screen acts on them and clears them. Refs,
// not events, because the screen may only open because of the request.
import { ref } from "vue";

const session = ref(""); // a transfer to show in Transfers
const checkUpdates = ref(false); // look for an update once Updates is open
export const useShellRequests = () => ({ session, checkUpdates });
