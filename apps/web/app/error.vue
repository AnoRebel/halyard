<script setup lang="ts">
// Nuxt's error page: a page that couldn't load at all.
import type { NuxtError } from "#app";
import { reportKey } from "@halyard/ui/app/composables/useReport";

defineProps<{ error: NuxtError }>();
provide(reportKey, { app: "web", version: useBuildVersion(), open: (url: string) => window.open(url, "_blank", "noopener") });
</script>

<template>
  <FatalError :error="error" @home="clearError({ redirect: '/' })" />
</template>
