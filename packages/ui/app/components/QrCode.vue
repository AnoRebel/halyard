<script setup lang="ts">
// A QR code of a code or link, for a phone camera. Always dark on light,
// whatever the theme: some scanners can't read an inverted code. Imports are
// explicit so Vitest can mount it.
import { computed } from "vue";
import { encode } from "uqr";

const props = defineProps<{ value: string; label: string }>();
const quiet = 4; // the blank border scanners need

const qr = computed(() => {
  const { data } = encode(props.value, { ecc: "L", border: 0 });
  let d = "";
  data.forEach((row, y) => row.forEach((on, x) => on && (d += `M${x} ${y}h1v1h-1z`)));
  return { d, n: data.length + 2 * quiet };
});
</script>

<template>
  <svg :viewBox="`${-quiet} ${-quiet} ${qr.n} ${qr.n}`" role="img" :aria-label="label" shape-rendering="crispEdges" class="size-40 shrink-0 rounded-md" data-testid="qr">
    <rect :x="-quiet" :y="-quiet" :width="qr.n" :height="qr.n" fill="#fff" />
    <path :d="qr.d" fill="#111" />
  </svg>
</template>
