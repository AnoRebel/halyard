<script setup lang="ts">
onMounted(() => useTour()("receive"));
</script>

<template>
  <main class="mx-auto flex min-h-dvh max-w-xl flex-col gap-6 px-6 pt-5 pb-6">
    <div class="flex min-h-12 items-center justify-between gap-3">
      <NuxtLink to="/" class="flex min-h-12 items-center gap-2 text-sail-text no-underline"><HalyardMark :size="28" /><span class="font-semibold">{{ $t("app.name") }}</span></NuxtLink>
      <ErrorBoundary :where="String($t('errors.header'))" corner><AppMenu /></ErrorBoundary>
    </div>
    <h1 class="text-2xl font-semibold">{{ $t("receive.title") }}</h1>
    <ErrorBoundary :where="String($t('home.receive'))"><ReceivePanel /></ErrorBoundary>
    <ServerNotice />
  </main>
</template>
