// Transfers waiting for an answer, asked for every second, once for all the
// places that show them.
// ponytail: polls; use the event stream if it ever matters.
import { computed, ref, shallowRef } from "vue";
import { createSharedComposable, useIntervalFn } from "@vueuse/core";
import { Service as Sessions } from "#bindings/core";
import type { Request } from "../../bindings/github.com/AnoRebel/halyard/core/pkg/engine/models";

export const useRequests = createSharedComposable(() => {
  const requests = shallowRef<Request[]>([]);
  const error = ref(""); // listing failed
  const later = shallowRef<ReadonlySet<string>>(new Set()); // the popup was closed for these
  async function refresh() {
    try {
      requests.value = ((await Sessions.Requests()) ?? []).filter(Boolean) as Request[];
      error.value = "";
    } catch (e) {
      error.value = e instanceof Error ? e.message : String(e);
    }
  }
  useIntervalFn(refresh, 1000);
  void refresh();
  const fresh = computed(() => requests.value.filter((r) => !later.value.has(r.session)));
  const postpone = () => (later.value = new Set(requests.value.map((r) => r.session)));
  return { requests, fresh, error, refresh, postpone };
});
