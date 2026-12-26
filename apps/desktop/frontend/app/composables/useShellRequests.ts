// What the tray or a notification asked for that a screen has to finish:
// ShellDialogs sets these, the screen acts on them and clears them. Refs,
// not events, because the screen may only open because of the request.
import { ref } from "vue";
import type { Link } from "#bindings/links";

const session = ref(""); // a transfer to show in Transfers
const cancel = ref(""); // a transfer to ask about cancelling
const choose = ref(""); // a waiting transfer to list the files of
const checkUpdates = ref(false); // look for an update once Updates is open
const updateNotice = ref(false); // show what the found update brings
const downloadUpdate = ref(false); // download it once Updates is open
const shared = ref<{ files: string[]; text: string; to: string }>(); // from another app, for quick send
const link = ref<Link>(); // scanned, for the start page to ask about
export const useShellRequests = () => ({ link, session, cancel, choose, checkUpdates, updateNotice, downloadUpdate, shared });
