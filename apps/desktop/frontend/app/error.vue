<script setup lang="ts">
// Nuxt's error page: a page that couldn't load at all. Reports still open in
// the system browser.
import type { NuxtError } from "#app";
import { openURL } from "./utils/platform";
import { reportKey } from "@halyard/ui/app/composables/useReport";
import { Service as About } from "#bindings/about";

defineProps<{ error: NuxtError }>();
const version = ref("");
onMounted(async () => (version.value = await About.Version().catch(() => "")));
provide(reportKey, { app: "desktop", version, open: openURL });
</script>

<template>
  <FatalError :error="error" @home="clearError({ redirect: '/' })" />
</template>
