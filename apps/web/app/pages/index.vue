<script setup lang="ts">
// Home: the workspace. The browser offers the panels it can run; paired
// devices and files need the desktop app or the CLI.
import { ArrowLeftRight, Download, Send } from "@lucide/vue";
import type { PanelDef } from "@halyard/ui/app/composables/useWorkspace";
import { ReceivePanel, SendPanel, TransfersPanel } from "#components";

const { $t } = useI18n();
const route = useRoute();
const tour = useTour();
// After the panels are placed: the tour points at them.
const startTour = () => tour("welcome", { replay: route.query.tour === "1" });

const panels = computed<PanelDef[]>(() => [
  { id: "send", title: String($t("home.send")), icon: Send, component: SendPanel, w: 8, h: 17, minW: 4, minH: 8 },
  { id: "receive", title: String($t("home.receive")), icon: Download, component: ReceivePanel, w: 4, h: 17, minW: 3, minH: 7 },
  { id: "transfers", title: String($t("home.transfers")), icon: ArrowLeftRight, component: TransfersPanel, w: 12, h: 6, minW: 4, minH: 4 },
]);
</script>

<template>
  <main class="mx-auto flex min-h-dvh max-w-6xl flex-col gap-4 px-4 pt-5 pb-10 md:px-6">
    <Workspace app="web" :panels="panels" toolbar-class="pr-24 2xl:pr-0" @ready="startTour">
      <template #title>
        <header class="flex min-w-0 items-center gap-3 text-sail-text">
          <HalyardMark :size="28" />
          <h1 class="m-0! text-xl! font-semibold!">{{ $t("app.name") }}</h1>
          <p class="m-0! hidden truncate text-sm text-muted lg:block">{{ $t("app.tagline") }}</p>
        </header>
      </template>
    </Workspace>
    <ServerNotice />
  </main>
</template>
