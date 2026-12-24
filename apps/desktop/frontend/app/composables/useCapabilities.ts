// What the running core offers: an older halyard daemon may lack a feature,
// whose buttons then don't show. Empty until known, or without a core.
import { onMounted, ref } from "vue";
import { Service as Sessions } from "#bindings/core";

export function useCapabilities() {
  const list = ref<string[]>([]);
  onMounted(async () => {
    try {
      list.value = ((await Sessions.Capabilities()) ?? []).filter(Boolean);
    } catch {
      /* none */
    }
  });
  return (name: string) => list.value.includes(name);
}
