// What the tray or a notification asked for that a screen has to finish:
// ShellDialogs sets these, the screen acts on them and clears them. Refs,
// not events, because the screen may only open because of the request.
import { ref } from "vue";

const session = ref(""); // a transfer to show in Transfers
const cancel = ref(""); // a transfer to ask about cancelling
const choose = ref(""); // a waiting transfer to list the files of
const checkUpdates = ref(false); // look for an update once Updates is open
const shared = ref<{ files: string[]; text: string }>(); // from another app, to send
export const useShellRequests = () => ({ session, cancel, choose, checkUpdates, shared });
