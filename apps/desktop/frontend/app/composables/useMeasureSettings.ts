// Whether listing devices measures latency (on by default) and runs a
// speed test (off by default), kept on this device.
import { ref, watch } from "vue";

const KEY = "halyard.measure";
const saved = (() => {
  try {
    return JSON.parse(localStorage.getItem(KEY) ?? "{}") as { latency?: boolean; speed?: boolean };
  } catch {
    return {};
  }
})();
const latency = ref(saved.latency ?? true);
const speed = ref(saved.speed ?? false);
watch([latency, speed], ([l, s]) => localStorage.setItem(KEY, JSON.stringify({ latency: l, speed: s })));

export const useMeasureSettings = () => ({ latency, speed });
