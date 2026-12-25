// The paired devices to send to. The saved ones are there at once; then the
// networks are searched, and last each connection is measured (per the
// setting), which waits for devices that are off.
import { ref, shallowRef } from "vue";
import { Service as Sessions } from "#bindings/core";
import type { PeerConnections } from "../../bindings/github.com/AnoRebel/halyard/core/pkg/engine/models";
import { useMeasureSettings } from "./useMeasureSettings";

// Found on a network, or answered a measurement. A saved address ("manual")
// alone says nothing about now.
export const isHere = (p: PeerConnections) => !!p.sources?.some((s) => s !== "manual") || !!p.connections?.some((c) => c?.measurement && !c.error);

export function usePeerSearch() {
  const { latency } = useMeasureSettings();
  const peers = shallowRef<PeerConnections[]>([]);
  const looking = ref(true);
  const error = ref("");
  let run = 0;
  async function look() {
    const id = ++run;
    looking.value = true;
    try {
      const steps = [...(peers.value.length ? [] : [() => Sessions.SavedPeers()]), () => Sessions.Peers(false, false), ...(latency.value ? [() => Sessions.Peers(true, false)] : [])];
      for (const step of steps) {
        const found = ((await step()) ?? []).filter((p): p is PeerConnections => !!p && p.paired);
        if (id !== run) return; // a later search took over
        peers.value = found;
        error.value = "";
      }
    } catch (e) {
      if (id === run) error.value = e instanceof Error ? e.message : String(e);
    } finally {
      if (id === run) looking.value = false;
    }
  }
  return { peers, looking, error, look };
}
