<script setup lang="ts">
// The desktop start page: the workspace. ?panel= (the tray's quick actions)
// brings a panel forward and focuses ?focus=.
import { Button } from "@crystal-neuo/vue";
import { useIntervalFn } from "@vueuse/core";
import { useRouteName } from "@halyard/ui/app/composables/useRouteName";
import { statusItems } from "@halyard/ui/app/utils/status";
import { ArrowLeftRight, Download, Network, Send, Settings } from "@lucide/vue";
import type { PanelDef } from "@halyard/ui/app/composables/useWorkspace";
import { Service as About } from "#bindings/about";
import { Service as Sessions } from "#bindings/core";
import { DesktopDevicesPanel, DesktopReceivePanel, DesktopSendPanel, DesktopStation, DesktopTransfersPanel, NuxtLink } from "#components";
import type { SessionInfo } from "../../bindings/github.com/AnoRebel/halyard/core/pkg/engine/models";

const { $t } = useI18n();
const problem = useProblem();
const tour = useTour(); // the workspace tour, once its panels are placed
const version = ref("");
const engine = ref("");
onMounted(async () => {
  version.value = await About.Version();
  const s = await Sessions.Status();
  engine.value = String(s.error ? $t("desktop.engine.failed", { error: problem(s.error) }) : $t(`desktop.engine.${s.mode}`));
});

// The status strip (Hoist and Signal log): what is moving now.
// ponytail: polls Sessions() beside the Transfers panel's own poll; share one if it ever matters.
const running = shallowRef<SessionInfo[]>([]);
useIntervalFn(async () => (running.value = ((await Sessions.Sessions().catch(() => [])) ?? []).filter((s): s is SessionInfo => !!s && s.state === "running")), 1000, { immediateCallback: true });
const routeName = useRouteName();
const status = computed(() =>
  statusItems($t, routeName, engine.value, running.value.map((s) => ({ routes: s.peers.map((p) => p.path ?? ""), bytesPerSecond: s.bytes_per_second, etaSeconds: s.eta_seconds }))),
);
const layouts = ["hoist", "log", "station"] as const;
// Station starts its own tour once its devices are listed.
// A layout's tour runs only while that layout is still shown.
const layout = ref("panels");
const layoutTour = (l: string) => (layout.value = l) !== "panels" && l !== "station" && tour(`layout-${l}`, { when: () => layout.value === l });

const route = useRoute();
const show = computed(() => (route.query.panel ? { id: String(route.query.panel), focus: String(route.query.focus ?? ""), at: route.query.at } : undefined));
const panels = computed<PanelDef[]>(() => [
  { id: "send", title: String($t("home.send")), icon: Send, component: DesktopSendPanel, w: 8, h: 12, minW: 4, minH: 8 },
  { id: "receive", title: String($t("home.receive")), icon: Download, component: DesktopReceivePanel, w: 4, h: 12, minW: 3, minH: 6 },
  { id: "transfers", title: String($t("home.transfers")), icon: ArrowLeftRight, component: DesktopTransfersPanel, w: 12, h: 10, minW: 4, minH: 4 },
  { id: "devices", title: String($t("desktop.devices.title")), icon: Network, component: DesktopDevicesPanel, w: 12, h: 8, minW: 4, minH: 5 },
]);
</script>

<template>
  <main class="mx-auto flex min-h-dvh max-w-6xl flex-col gap-4 px-4 pt-4 pb-8 md:px-6">
    <ErrorBoundary :where="String($t('home.receive'))"><LinkPanel /></ErrorBoundary>
    <!-- In one column the Receive panel may be far down: a question shows here first.
         Panels are side by side from about 800px, the other start pages from lg. -->
    <div :class="layout === 'panels' ? 'min-[50rem]:hidden' : 'lg:hidden'"><ErrorBoundary :where="String($t('home.receive'))"><RequestList /></ErrorBoundary></div>
    <Workspace app="desktop" :panels="panels" :show="show" :layouts="[...layouts]" @ready="tour('workspace')" @layout="layoutTour">
      <template #title>
        <header class="flex min-w-0 items-center gap-3 text-sail-text">
          <HalyardMark :size="28" :moving="running.length > 0" class="shrink-0" />
          <h1 class="sr-only m-0 shrink-0 text-xl font-semibold sm:not-sr-only">{{ $t("app.name") }}</h1>
          <p class="m-0 hidden truncate text-sm text-muted lg:block" data-testid="engine" :title="version ? String($t('desktop.version', { version })) : undefined">{{ engine }}</p>
        </header>
      </template>
      <template #layout="{ layout: l }">
        <DesktopStation v-if="l === 'station'" @ready="tour('layout-station', { when: () => layout === 'station' })" />
        <StartLayout v-else :layout="l" :panels="panels" :status="status" />
      </template>
      <template #actions>
        <UpdateNotice />
        <HelpMenu @tour="tour('workspace', { replay: true })" />
        <Button href="/settings" :link-as="NuxtLink" variant="ghost" data-testid="open-settings">
          <Settings :size="16" :stroke-width="1.75" aria-hidden="true" /><span class="sr-only sm:not-sr-only">{{ $t("settings.title") }}</span>
        </Button>
      </template>
    </Workspace>
    <p v-if="version" class="text-xs text-muted" data-testid="version">{{ $t("desktop.version", { version }) }}</p>
    <ErrorBoundary :where="String($t('errors.dialog'))" corner><ShellDialogs /></ErrorBoundary>
  </main>
</template>
