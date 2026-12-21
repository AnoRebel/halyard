<script setup lang="ts">
// Send and Receive until their desktop screens land (desktop-app 3.1).
defineProps<{ what: "send" | "receive" }>();
const { $t } = useI18n();
</script>

<template>
  <div class="grid h-full place-content-center gap-2 text-center">
    <p class="font-semibold">{{ $t(`desktop.coming.${what}`) }}</p>
    <p class="max-w-[44ch] text-sm text-muted">{{ $t("desktop.coming.hint") }}</p>
    <code class="mx-auto rounded-md border border-line px-2 py-1 text-sm">{{ what === "send" ? "halyard send --peer NAME FILE" : "halyard recv" }}</code>
  </div>
</template>
