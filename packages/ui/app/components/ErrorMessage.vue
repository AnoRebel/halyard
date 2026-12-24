<script setup lang="ts">
// An error as a person needs it: what happened and what to do, with the
// original message folded under Details for whoever helps them.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { useI18n } from "#imports";
import { Alert, Collapsible } from "@crystal-neuo/vue";
import { useProblem } from "../composables/useProblem";

withDefaults(
  defineProps<{
    error: string;
    title?: string; // what didn't work: "Couldn't connect to the server"
    text?: string; // instead of the text picked from the error
    variant?: "danger" | "warning";
    plain?: boolean; // without the box, inside a row
  }>(),
  { variant: "danger" },
);
const { $t } = useI18n();
const problem = useProblem();
</script>

<template>
  <component :is="plain ? 'div' : Alert" v-bind="plain ? {} : { variant, live: true, title }" :class="plain ? 'text-xs text-muted' : undefined">
    <p class="m-0" data-testid="problem">{{ text ?? problem(error) }}</p>
    <Collapsible v-if="error" class="error-details mt-1" :label="String($t('errors.details'))" data-testid="problem-details">
      <p class="m-0 font-mono text-xs break-words select-text">{{ error }}</p>
    </Collapsible>
  </component>
</template>
