<script setup lang="ts">
// One signal flag (letter flag or numeral pennant); decorative, so hidden from
// assistive tech: the text next to it carries the meaning.
import { PENNANT, flagDef } from "../utils/flags";

const props = defineProps<{ flag: string }>();
const def = computed(() => flagDef(props.flag));
const clip = useId();
</script>

<template>
  <svg v-if="def" class="signal-flag" viewBox="0 0 30 20" aria-hidden="true" focusable="false">
    <template v-if="def.pennant">
      <clipPath :id="clip"><path :d="PENNANT" /></clipPath>
      <g :clip-path="`url(#${clip})`">
        <component :is="s[0]" v-for="(s, i) in def.shapes" :key="i" v-bind="s[1]" />
      </g>
      <path :d="PENNANT" class="signal-flag-edge" />
    </template>
    <template v-else>
      <component :is="s[0]" v-for="(s, i) in def.shapes" :key="i" v-bind="s[1]" />
      <rect x=".5" y=".5" width="29" height="19" class="signal-flag-edge" />
    </template>
  </svg>
</template>

<style>
.signal-flag { display: block; width: 1.5em; height: 1em; overflow: visible; flex: none; }
/* An edge in the text colour, faint: keeps white and black fields visible on any surface. */
.signal-flag-edge { fill: none; stroke: currentColor; stroke-opacity: .28; stroke-width: 1; vector-effect: non-scaling-stroke; }
</style>
