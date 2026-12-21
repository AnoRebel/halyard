<script setup lang="ts">
// A one-shot code with its numeral pennants hoisted above the digits. The
// digits stay plain text (copy, screen readers, tests read the code itself);
// the pennants rise in one after another when the code appears.
import { codeGroups } from "../utils/flags";

const props = defineProps<{ code: string }>();
const groups = computed(() => codeGroups(props.code));
const offset = (g: number) => groups.value.slice(0, g).reduce((n, x) => n + x.length, 0);
</script>

<template>
  <div><p :key="code" class="code-hoist m-0! flex flex-wrap items-end gap-x-1 gap-y-2" data-testid="code">
    <template v-for="(group, g) in groups" :key="g">
      <span v-if="g" class="code-hoist-sep">-</span>
      <span class="inline-flex gap-0.5">
        <span v-for="(d, i) in group" :key="i" class="code-hoist-digit" :style="{ '--i': offset(g) + i }">
          <SignalFlag :flag="d" class="code-hoist-flag" />
          <span>{{ d }}</span>
        </span>
      </span>
    </template>
  </p></div>
</template>

<style>
.code-hoist { font: 600 1.375rem/1 var(--font-family-mono); font-variant-numeric: tabular-nums; }
.code-hoist-digit { display: inline-flex; flex-direction: column; align-items: center; gap: .3125rem; min-width: 1.25rem; }
.code-hoist-flag { font-size: .8125rem; }
.code-hoist-sep { color: var(--content-tertiary); padding-bottom: .1em; }
@media (prefers-reduced-motion: no-preference) {
  .code-hoist-flag { animation: code-hoist var(--motion-duration-base, 200ms) var(--motion-easing-emphasized, ease-out) both; animation-delay: calc(var(--i) * 35ms); }
}
@keyframes code-hoist { from { opacity: 0; transform: translateY(.5rem); } }
</style>
