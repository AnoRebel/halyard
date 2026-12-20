<script setup lang="ts">
import { Download, Send } from "@lucide/vue";
import { Button } from "@crystal-neuo/vue";
import { NuxtLink } from "#components";

const { $t } = useI18n();
const route = useRoute();
const tour = useTour();
onMounted(() => tour("welcome", { replay: route.query.tour === "1" }));
</script>

<template>
  <main class="mx-auto flex min-h-dvh max-w-xl flex-col justify-center gap-6 p-6">
    <header class="flex items-center gap-3 text-sail-text">
      <HalyardMark :size="40" />
      <h1 class="text-3xl font-semibold">{{ $t("app.name") }}</h1>
    </header>
    <p>{{ $t("app.tagline") }}</p>
    <div class="flex gap-3">
      <Button href="/send" :link-as="NuxtLink" variant="primary" data-tour="send"><Send :size="18" aria-hidden="true" />{{ $t("home.send") }}</Button>
      <Button href="/receive" :link-as="NuxtLink" variant="secondary" data-tour="receive"><Download :size="18" aria-hidden="true" />{{ $t("home.receive") }}</Button>
    </div>
    <ServerNotice />
  </main>
</template>
