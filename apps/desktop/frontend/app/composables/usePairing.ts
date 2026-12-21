// The Pair a device dialog's shared state: the Devices panel and pair links
// open it, and lists reload when paired changes.
import { ref } from "vue";

const open = ref(false);
const mode = ref<"show" | "use">("show");
const ticket = ref(""); // filled in from a halyard://pair link
const paired = ref(0);

export function usePairing() {
  function show(m: "show" | "use", t = "") {
    mode.value = m;
    ticket.value = t;
    open.value = true;
  }
  return { open, mode, ticket, paired, show };
}
