<script setup lang="ts">
import { Download, Send } from "@lucide/vue";

const { $t } = useI18n();
</script>

<template>
  <main class="mx-auto flex min-h-dvh max-w-xl flex-col justify-center gap-6 p-6">
    <header class="flex items-center gap-3 text-sail">
      <HalyardMark :size="40" />
      <h1 class="text-3xl font-semibold">{{ $t("app.name") }}</h1>
    </header>
    <p>{{ $t("app.tagline") }}</p>
    <div class="flex gap-3">
      <button type="button" disabled class="flex items-center gap-2 rounded-lg bg-sail px-4 py-2 text-sail-ink opacity-60">
        <Send :size="18" aria-hidden="true" />{{ $t("home.send") }}
      </button>
      <button type="button" disabled class="flex items-center gap-2 rounded-lg border border-sail px-4 py-2 opacity-60">
        <Download :size="18" aria-hidden="true" />{{ $t("home.receive") }}
      </button>
    </div>
    <p class="text-sm opacity-75">{{ $t("home.soon") }}</p>
  </main>
</template>
