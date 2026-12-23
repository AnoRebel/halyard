<script setup lang="ts">
// Nuxt's error page: a page that couldn't load at all.
import type { NuxtError } from "#app";

defineProps<{ error: NuxtError }>();
</script>

<template>
  <FatalError :error="error" @home="clearError({ redirect: '/' })" />
</template>
