<script setup lang="ts">
import { Download, Send } from "@lucide/vue";

const { $t } = useI18n();
const route = useRoute();
const tour = useTour();
onMounted(() => tour("welcome", { replay: route.query.tour === "1" }));
</script>

<template>
  <main class="mx-auto flex min-h-dvh max-w-xl flex-col justify-center gap-6 p-6">
    <header class="flex items-center gap-3 text-sail">
      <HalyardMark :size="40" />
      <h1 class="text-3xl font-semibold">{{ $t("app.name") }}</h1>
    </header>
    <p>{{ $t("app.tagline") }}</p>
    <div class="flex gap-3">
      <NuxtLink to="/send" data-tour="send" class="flex items-center gap-2 rounded-lg bg-sail px-4 py-2 text-sail-ink">
        <Send :size="18" aria-hidden="true" />{{ $t("home.send") }}
      </NuxtLink>
      <NuxtLink to="/receive" data-tour="receive" class="flex items-center gap-2 rounded-lg border border-sail px-4 py-2">
        <Download :size="18" aria-hidden="true" />{{ $t("home.receive") }}
      </NuxtLink>
    </div>
    <ServerNotice />
  </main>
</template>
