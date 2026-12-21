// Whether listing devices measures latency (on by default) and runs a
// speed test (off by default), kept on this device.
import { computed } from "vue";
import * as v from "valibot";
import { useCheckedStorage } from "@halyard/ui/app/utils/stored";

const stored = useCheckedStorage("halyard.measure", v.object({ latency: v.optional(v.boolean(), true), speed: v.optional(v.boolean(), false) }), { latency: true, speed: false });
const latency = computed({ get: () => stored.value.latency, set: (x: boolean) => (stored.value = { ...stored.value, latency: x }) });
const speed = computed({ get: () => stored.value.speed, set: (x: boolean) => (stored.value = { ...stored.value, speed: x }) });

export const useMeasureSettings = () => ({ latency, speed });
