<script setup lang="ts">
// The set start-page arrangements both apps share, built from the app's own
// panels (send, receive, transfers) and a status strip:
// - Hoist: sending first, large, with Receive and the status beside it and
//   Transfers below.
// - Signal log: Send and Receive side by side (both as high as Send needs:
//   h-0 with min-h-full fills the row without growing it, so a long Receive
//   scrolls) over a full-width transfer ledger.
// Narrow screens get one column. Imports are explicit so Vitest can mount it.
import { computed } from "vue";
import type { PanelDef } from "../composables/useWorkspace";
import ErrorBoundary from "./ErrorBoundary.vue";
import StatusStrip from "./StatusStrip.vue";
import WorkspacePanel from "./WorkspacePanel.vue";

const props = defineProps<{ layout: string; panels: PanelDef[]; status: { key: string; label: string; value: string }[] }>();
const by = computed(() => new Map(props.panels.map((p) => [p.id, p])));
const send = computed(() => by.value.get("send"));
const receive = computed(() => by.value.get("receive"));
const transfers = computed(() => by.value.get("transfers"));
</script>

<template>
  <div v-if="layout === 'hoist'" class="grid gap-3 lg:grid-cols-12" data-testid="layout-hoist">
    <WorkspacePanel v-if="send" :panel="send" narrow solo class="min-h-[26rem] lg:col-span-8 lg:row-span-2" />
    <WorkspacePanel v-if="receive" :panel="receive" narrow solo class="min-h-64 lg:col-span-4" />
    <ErrorBoundary :where="String($t('workspace.status.label'))" corner><StatusStrip class="self-start lg:col-span-4" :items="status" /></ErrorBoundary>
    <WorkspacePanel v-if="transfers" :panel="transfers" narrow solo class="min-h-64 lg:col-span-12" />
  </div>

  <div v-else class="flex flex-col gap-3" data-testid="layout-log">
    <div class="grid gap-3 lg:grid-cols-12">
      <WorkspacePanel v-if="send" :panel="send" narrow solo class="lg:col-span-7" />
      <WorkspacePanel v-if="receive" :panel="receive" narrow solo class="lg:col-span-5 lg:h-0 lg:min-h-full" />
    </div>
    <ErrorBoundary :where="String($t('workspace.status.label'))" corner><StatusStrip :items="status" /></ErrorBoundary>
    <WorkspacePanel v-if="transfers" :panel="transfers" narrow solo class="min-h-[50dvh]" />
  </div>
</template>
