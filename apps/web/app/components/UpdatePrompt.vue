<script setup lang="ts">
// A new build is waiting (the service worker found it): show what it changes,
// read from the new build itself, and apply it only when the user agrees.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { ref, watch } from "vue";
import { useI18n, useNuxtApp } from "#imports";
import { Button } from "@crystal-neuo/vue";
import ChangelogModal from "@halyard/ui/app/components/ChangelogModal.vue";
import { fetchBuildVersion, loadBuildVersion, useBuildVersion } from "~/composables/useBuildVersion";
import { ChangelogSchema, type Changelog } from "@halyard/ui/app/utils/changelog";
import * as v from "valibot";

const { $pwa } = useNuxtApp();
const { $t } = useI18n();
const open = ref(false);
const current = useBuildVersion();
const next = ref("");
const changelog = ref<Changelog>({ versions: [] });

watch(
  () => $pwa?.needRefresh,
  async (need) => {
    if (!need) return;
    const fresh = `?fresh=${Date.now()}`; // not the precached copies: the new build's own
    // The range "from current to next" needs both versions before it shows.
    current.value ||= await loadBuildVersion();
    // Separately: a changelog that fails to load still leaves the version known.
    next.value = await fetchBuildVersion(fresh).catch(() => $t("update.unknown") as string);
    changelog.value = await fetch("/changelog.json" + fresh)
      .then(async (r) => v.parse(ChangelogSchema, await r.json()))
      .catch(() => ({ versions: [] }));
    open.value = true;
  },
  { immediate: true },
);

const apply = () => $pwa?.updateServiceWorker(true);
</script>

<template>
  <div>
    <Button v-if="$pwa?.needRefresh && !open" variant="primary" class="fixed right-4 bottom-4" data-testid="update-available" @click="open = true">
      {{ $t("update.available") }}
    </Button>
    <ChangelogModal v-model:open="open" :changelog="changelog" mode="update" :current="current" :next="next" @apply="apply" />
  </div>
</template>
