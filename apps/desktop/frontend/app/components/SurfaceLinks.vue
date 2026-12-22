<script setup lang="ts">
// Links to feature screens the running core supports (see utils/surfaces).
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { computed, onMounted, shallowRef } from "vue";
import { useI18n } from "#imports";
import { Button } from "@crystal-neuo/vue";
import { NuxtLink } from "#components";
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
    <!-- In-app navigation (a page load of /grants would miss the window's router). Below
         a wide window the links are icons, named for screen readers and on hover. -->
    <Button v-for="s in shown" :key="s.id" :href="s.to" :link-as="NuxtLink" variant="ghost" class="whitespace-nowrap" :title="String($t(s.title))" :aria-label="String($t(s.title))" :data-testid="`surface-${s.id}`">
      <component :is="s.icon" :size="16" :stroke-width="1.75" aria-hidden="true" /><span class="hidden whitespace-nowrap @5xl:inline">{{ $t(s.title) }}</span>
    </Button>
  </nav>
</template>
