<script setup lang="ts">
// Settings → Workspace: snapping grid or free placement, and what opens first.
import { SegmentedControl, Select } from "@crystal-neuo/vue";
import { patchWorkspace, readWorkspace } from "../composables/useWorkspace";

const props = defineProps<{ app: string; panels: { id: string; title: string }[] }>();
const { $t } = useI18n();
const mode = ref("grid");
const openTo = ref("workspace");
onMounted(() => {
  const s = readWorkspace(props.app);
  mode.value = s.mode;
  openTo.value = props.panels.some((p) => p.id === s.openTo) ? s.openTo : "workspace";
});
watch(mode, (m) => patchWorkspace(props.app, { mode: m === "free" ? "free" : "grid" }));
watch(openTo, (o) => patchWorkspace(props.app, { openTo: o }));

const modes = computed(() => [
  { value: "grid", label: String($t("workspace.grid")) },
  { value: "free", label: String($t("workspace.free")) },
]);
const pages = computed(() => [{ value: "workspace", label: String($t("workspace.openWorkspace")) }, ...props.panels.map((p) => ({ value: p.id, label: p.title }))]);
</script>

<template>
  <div class="flex flex-col gap-4">
    <div class="flex flex-col gap-2">
      <p class="font-semibold" aria-hidden="true">{{ $t("workspace.layoutLabel") }}</p>
      <SegmentedControl v-model="mode" :label="String($t('workspace.layoutLabel'))" :options="modes" data-testid="workspace-mode" />
    </div>
    <Select v-model="openTo" class="max-w-xs" :label="String($t('workspace.openToLabel'))" :options="pages" data-testid="workspace-open-to" />
    <p class="max-w-[60ch] text-sm text-muted">{{ $t("workspace.settingsHint") }}</p>
  </div>
</template>
