<script setup lang="ts">
// The quick send window (internal/quick): one transfer, without the main window.
import { useI18n } from "#imports";
import QuickSend from "../components/QuickSend.vue";

const { $t } = useI18n();
</script>

<template>
  <main class="flex h-dvh flex-col p-4">
    <h1 class="sr-only">{{ $t("desktop.quick.title") }}</h1>
    <QuickSend />
  </main>
</template>
