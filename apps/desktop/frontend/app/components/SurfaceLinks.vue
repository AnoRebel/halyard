<script setup lang="ts">
// Links to feature screens the running core supports (see utils/surfaces).
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { computed, onMounted, shallowRef } from "vue";
import { useI18n } from "#imports";
import { Button } from "@crystal-neuo/vue";
import { Service as Sessions } from "#bindings/core";
import { availableSurfaces } from "../utils/surfaces";

const { $t } = useI18n();
const caps = shallowRef<string[]>([]);
onMounted(async () => {
  try {
    caps.value = ((await Sessions.Capabilities()) ?? []).filter(Boolean);
  } catch {
    caps.value = []; // no core yet: nothing to link to
  }
});
const shown = computed(() => availableSurfaces(caps.value));
</script>

<template>
  <nav v-if="shown.length" :aria-label="String($t('desktop.surfaces'))" class="flex items-center gap-1">
    <Button v-for="s in shown" :key="s.id" :href="s.to" variant="ghost" :data-testid="`surface-${s.id}`">
      <component :is="s.icon" :size="16" :stroke-width="1.75" aria-hidden="true" />{{ $t(s.title) }}
    </Button>
  </nav>
</template>
