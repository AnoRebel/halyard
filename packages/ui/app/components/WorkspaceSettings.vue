<script setup lang="ts">
// Settings → Workspace: the start page's layout, snapping grid or free
// placement for Panels, and what opens first.
import { SegmentedControl, Select } from "@crystal-neuo/vue";
import { useWorkspaceChoices } from "../composables/useWorkspace";
import type { StartLayout } from "../utils/layout";

// layouts: the set arrangements this app offers besides Panels.
const props = defineProps<{ app: string; panels: { id: string; title: string }[]; layouts?: StartLayout[] }>();
const { $t } = useI18n();
const saved = useWorkspaceChoices(props.app);
const mode = computed({ get: () => saved.mode.value, set: (m: string) => (saved.mode.value = m === "free" ? "free" : "grid") });
const openTo = computed({
  get: () => (props.panels.some((p) => p.id === saved.openTo.value) ? saved.openTo.value : "workspace"),
  set: (o: string) => (saved.openTo.value = o),
});

const layout = computed({
  get: () => (props.layouts?.includes(saved.layout.value) ? saved.layout.value : "panels"),
  set: (l: string) => (saved.layout.value = l as StartLayout),
});
const layouts = computed(() => (["panels", ...(props.layouts ?? [])] as StartLayout[]).map((l) => ({ value: l, label: `${$t(`workspace.layouts.${l}`)}: ${$t(`workspace.layoutHints.${l}`)}` })));
const modes = computed(() => [
  { value: "grid", label: String($t("workspace.grid")) },
  { value: "free", label: String($t("workspace.free")) },
]);
const pages = computed(() => [{ value: "workspace", label: String($t("workspace.openWorkspace")) }, ...props.panels.map((p) => ({ value: p.id, label: p.title }))]);
</script>

<template>
  <div class="flex flex-col gap-4">
    <div v-if="layouts.length > 1" class="flex flex-col gap-1">
      <Select v-model="layout" class="max-w-md" :label="String($t('workspace.start'))" :options="layouts" data-testid="workspace-layout" />
      <p class="m-0 max-w-[60ch] text-sm text-muted">{{ $t("workspace.startHint") }}</p>
    </div>
    <div v-if="layout === 'panels'" class="flex flex-col gap-2">
      <p class="font-semibold" aria-hidden="true">{{ $t("workspace.layoutLabel") }}</p>
      <SegmentedControl v-model="mode" :label="String($t('workspace.layoutLabel'))" :options="modes" data-testid="workspace-mode" />
    </div>
    <Select v-model="openTo" class="max-w-xs" :label="String($t('workspace.openToLabel'))" :options="pages" data-testid="workspace-open-to" />
    <p class="max-w-[60ch] text-sm text-muted">{{ $t("workspace.settingsHint") }}</p>
  </div>
</template>
