<script lang="ts">
let hoisted = false; // once per start, not on every page that shows the mark
</script>

<script setup lang="ts">
// The sail a halyard hoists. It goes up once when Halyard opens, rocks while
// something is being transferred (moving), and sways under the pointer.
// Still for people who ask their system for less motion.
defineProps<{ size?: number; moving?: boolean }>();
// The start screen shows it going up already (spa-loading-template.html).
const hoist = !hoisted && !document.querySelector("#halyard-splash:not(.is-skipped)");
hoisted = true;
</script>

<template>
  <svg class="mark" :class="{ 'is-hoisting': hoist, 'is-moving': moving }" :width="size ?? 32" :height="size ?? 32" viewBox="0 0 32 32" aria-hidden="true">
    <g class="mark-sails">
      <path class="mark-sail" d="M14 3 L14 24 L4 24 Z" fill="currentColor" />
      <path class="mark-sail mark-jib" d="M17 6 L17 24 L28 24 Z" fill="currentColor" opacity="0.6" />
    </g>
    <path d="M3 27 H29" stroke="currentColor" stroke-width="2" stroke-linecap="round" />
  </svg>
</template>

<style scoped>
.mark { overflow: visible; }
.mark-sails { transform-origin: 16px 27px; }
.mark-sail { transform-origin: 16px 24px; }
@media (prefers-reduced-motion: no-preference) {
  .is-hoisting .mark-sail { animation: mark-hoist 700ms cubic-bezier(0.22, 1, 0.36, 1) both; }
  .is-hoisting .mark-jib { animation-delay: 140ms; }
  .mark:hover .mark-sails { animation: mark-rock 1.6s ease-in-out; }
  .is-moving .mark-sails, .is-moving:hover .mark-sails { animation: mark-rock 3.2s ease-in-out infinite; }
}
@keyframes mark-hoist { from { transform: scaleY(0); } }
@keyframes mark-rock {
  25% { transform: rotate(5deg); }
  75% { transform: rotate(-4deg); }
}
</style>
