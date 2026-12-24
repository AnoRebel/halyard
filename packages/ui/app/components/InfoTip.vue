<script setup lang="ts">
// A small "i" beside a label or hint, for the detail most people don't need.
// It opens on click, tap or Enter: a hover tooltip can't be opened by touch.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { useI18n } from "#imports";
import { Popover } from "@crystal-neuo/vue";
import { Info } from "@lucide/vue";

defineProps<{ about: string; text: string }>();
const { $t } = useI18n();
</script>

<template>
  <Popover class="info-tip" size="sm" trigger-variant="ghost" data-testid="info-tip">
    <template #trigger>
      <Info :size="15" :stroke-width="1.75" aria-hidden="true" />
      <span class="sr-only">{{ $t("errors.about", { what: about }) }}</span>
    </template>
    <p class="m-0 text-sm font-normal">{{ text }}</p>
  </Popover>
</template>

<style>
/* Small and quiet: it sits in a line of text. 28px clears WCAG's 24px target. */
.info-tip { display: inline-block; flex: none; line-height: 0; vertical-align: middle; margin-block: -0.375rem; }
.info-tip > .cn-button { min-width: 0; min-height: 0; width: 1.75rem; height: 1.75rem; padding: 0; border-color: transparent; border-radius: 999px; background: transparent; box-shadow: none; color: var(--content-secondary); }
.info-tip > .cn-button:hover { color: var(--content-primary); background: var(--surface-raised-3, var(--border-subtle)); }
.info-tip > .cn-popover { line-height: 1.5; }
@media (pointer: coarse) { .info-tip > .cn-button { width: 2.5rem; height: 2.5rem; } }
</style>
