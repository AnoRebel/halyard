// Choosing a folder, for every screen that needs one. Android lets Halyard use
// folders outside its own downloads only once the user allows it, so
// FolderAccess.vue (in app.vue, once) explains that first and waits.
import { ref } from "vue";
import { Background } from "#bindings/mobile";
import { Service as Core } from "#bindings/core";
import { onAndroid, onPhone } from "../utils/platform";

const asking = ref(false); // the explanation is open
const error = ref(""); // why the chosen folder can't be used
let answer: ((allowed: boolean) => void) | undefined;

const ask = () =>
  new Promise<boolean>((resolve) => {
    answer?.(false);
    answer = resolve;
    asking.value = true;
  });
const settle = (allowed: boolean) => {
  asking.value = false;
  answer?.(allowed);
  answer = undefined;
};

/** Opens the system's folder dialog at dir. Empty when nothing was chosen. */
export async function chooseFolder(dir: string): Promise<string> {
  error.value = "";
  try {
    if (onAndroid() && !(await Background.FilesAllowed()) && !(await ask())) return "";
    return await Core.ChooseFolder(dir);
  } catch (e) {
    // On computers, some systems call closing the dialog an error.
    if (onPhone()) error.value = e instanceof Error ? e.message : String(e);
    return "";
  }
}

export const useFolderAccess = () => ({ asking, error, settle });
