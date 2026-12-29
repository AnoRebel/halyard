<script setup lang="ts">
// Quick send: one transfer, without the main window. On computers this page
// has a window of its own (internal/quick); on Android it is a panel over the
// app it was opened from, in the one window Halyard has there.
import { navigateTo, useI18n } from "#imports";
import { onKeyStroke } from "@vueuse/core";
import { X } from "@lucide/vue";
import { Button } from "@crystal-neuo/vue";
import { Events, Window } from "@wailsio/runtime";
import { onBeforeUnmount, onMounted, ref } from "vue";
import ErrorBoundary from "@halyard/ui/app/components/ErrorBoundary.vue";
import { holdTours } from "@halyard/ui/app/utils/tour";
import { Background } from "#bindings/mobile";
import QuickSend from "../components/QuickSend.vue";
import { useShellRequests } from "../composables/useShellRequests";
import { onAndroid } from "../utils/platform";

const { $t } = useI18n();
const { session, choose } = useShellRequests();
const android = onAndroid();
const bar = ref(0); // the height of Android's navigation bar, which the panel covers

async function close() {
  if (!android) return void Window.Close();
  await Background.Leave().catch(() => {});
  await navigateTo("/", { replace: true }); // for the next time Halyard is opened
}
let offs: (() => void)[] = [];
onMounted(async () => {
  if (!android) return;
  // A notification opened meanwhile: the start page shows its transfer.
  const show = (id: unknown) => {
    session.value = String(id ?? "");
    void navigateTo("/?panel=transfers", { replace: true });
  };
  offs = [
    Events.On("halyard:open-session", (ev) => show(ev.data)),
    Events.On("halyard:choose-files", (ev) => {
      choose.value = String(ev.data ?? "");
      show(ev.data);
    }),
    Events.On("halyard:cancel-session", (ev) => show(ev.data)),
  ];
  holdTours(true); // the start page's, which can still be open
  const height = await Background.Panel(true).catch(() => -1);
  if (height < 0) return;
  bar.value = height;
  document.documentElement.classList.add("over-app");
});
onBeforeUnmount(() => {
  if (!android) return;
  offs.forEach((off) => off());
  holdTours(false);
  document.documentElement.classList.remove("over-app");
  void Background.Panel(false).catch(() => {});
});
onKeyStroke("Escape", close);
</script>

<template>
  <div v-if="android" class="flex h-dvh flex-col justify-end">
    <div class="min-h-12 flex-1" aria-hidden="true" @click="close" />
    <main class="quick-panel flex min-h-0 flex-col gap-3 rounded-t-2xl p-4" :style="{ paddingBottom: `calc(1rem + ${bar}px)` }">
      <header class="flex items-center gap-2">
        <h1 class="m-0 text-base font-semibold">{{ $t("desktop.quick.title") }}</h1>
        <Button variant="ghost" size="sm" class="ml-auto" data-back data-testid="quick-leave" @click="close">
          <X :size="16" :stroke-width="1.75" aria-hidden="true" /><span class="sr-only">{{ $t("desktop.quick.close") }}</span>
        </Button>
      </header>
      <ErrorBoundary :where="String($t('desktop.quick.title'))"><QuickSend @close="close" /></ErrorBoundary>
    </main>
  </div>
  <main v-else class="flex h-dvh flex-col p-4">
    <h1 class="sr-only">{{ $t("desktop.quick.title") }}</h1>
    <ErrorBoundary :where="String($t('desktop.quick.title'))"><QuickSend @close="close" /></ErrorBoundary>
  </main>
</template>

<style>
/* The app underneath shows through; Android dims it. */
html.over-app, html.over-app body { background: transparent; }
.quick-panel { max-height: calc(100dvh - 3rem); background: var(--surface-app); border-top: 1px solid var(--border-subtle); }
@media (prefers-reduced-motion: no-preference) {
  html.over-app .quick-panel { animation: quick-up 220ms cubic-bezier(0.2, 0.8, 0.2, 1); }
}
@keyframes quick-up { from { transform: translateY(2rem); opacity: 0; } }
</style>
