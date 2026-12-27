<script setup lang="ts">
// Settings → Appearance, shared by the web and desktop apps: the look (with
// previews), mode, density, platform style, and text size; custom looks
// (duplicate, create, edit, delete, import, export).
import { Button, Checkbox, SegmentedControl, Select } from "@crystal-neuo/vue";
import ErrorMessage from "./ErrorMessage.vue";
import { computed, getCurrentInstance, onBeforeUnmount, ref, watchEffect } from "vue";
import { DENSITIES, MODES, PLATFORMS, TEXT_SIZES, deleteLook, readAppearance, saveLook, setDensityPref, setLook, setMode, setPlatformPref, setTextSize } from "../utils/appearance";
import { customLooks, duplicate, exportLook, importLook, isCustom, type CustomLook } from "../utils/custom-looks";
import { BUILTIN_LOOKS } from "../utils/looks";
import { CLOCKS, clockSetting, formatTime } from "../utils/dates";
import { splashSetting } from "../utils/splash";

const proxy = getCurrentInstance()!.proxy!;
const t = (key: string, params?: Record<string, string>) => String(proxy.$t(key, params));

const state = ref(readAppearance());
const customs = ref<CustomLook[]>(customLooks());
const looks = computed(() => [...BUILTIN_LOOKS, ...customs.value.map((l) => ({ id: l.id, label: l.label, base: l.base, builtin: false }))]);
const refresh = () => {
  customs.value = customLooks();
  state.value = readAppearance();
};

// Previews of custom looks need their stylesheets while this page is open.
const previews = document.createElement("style");
document.head.appendChild(previews);
watchEffect(() => (previews.textContent = customs.value.map((l) => l.css).join("\n")));
onBeforeUnmount(() => previews.remove());

function pick(id: string) {
  setLook(id);
  refresh();
}
const options = (values: readonly string[], key: string) => values.map((v) => ({ value: v, label: t(`appearance.${key}.${v}`) }));
const mode = computed({ get: () => state.value.mode, set: (v) => (setMode(v), refresh()) });
const density = computed({ get: () => state.value.density, set: (v) => (setDensityPref(v), refresh()) });
const platform = computed({ get: () => state.value.platform, set: (v) => (setPlatformPref(v), refresh()) });
const clockExample = computed(() => t("appearance.clockExample", { time: formatTime(new Date()) }));
const textSize = computed({ get: () => String(state.value.textSize), set: (v: string) => (setTextSize(Number(v)), refresh()) });

const editing = ref<{ draft: Omit<CustomLook, "css">; readonly: boolean; source: string; n: number } | null>(null);
const editorOpen = ref(false);
let opened = 0; // each opening mounts a fresh editor: nothing left over from the last one
function edit(draft: Omit<CustomLook, "css">, readonly = false, source = draft.id) {
  editing.value = { draft, readonly, source, n: ++opened };
  editorOpen.value = true;
}
const labelOf = (id: string) => looks.value.find((l) => l.id === id)?.label ?? id;
const copyOf = (id: string) => edit(duplicate(id, t("appearance.copyOf", { name: labelOf(id) })));
function view(id: string) {
  const custom = customs.value.find((l) => l.id === id);
  if (custom) return edit({ ...custom });
  edit(duplicate(id, labelOf(id)), true, id);
}
function saved(look: CustomLook) {
  saveLook(look);
  editorOpen.value = false;
  refresh();
}
const confirmDelete = ref("");
function remove(id: string) {
  if (confirmDelete.value !== id) return (confirmDelete.value = id);
  deleteLook(id);
  confirmDelete.value = "";
  refresh();
}

function download(look: CustomLook) {
  const a = document.createElement("a");
  a.href = URL.createObjectURL(new Blob([exportLook(look)], { type: "application/json" }));
  a.download = `${look.label.replace(/[^\w -]+/g, "_")}.halyard-look.json`;
  a.click();
  URL.revokeObjectURL(a.href);
}
const importError = ref("");
async function upload(e: Event) {
  const input = e.target as HTMLInputElement;
  const file = input.files?.[0];
  input.value = "";
  if (!file) return;
  importError.value = "";
  try {
    saveLook(await importLook(await file.text(), customs.value));
    refresh();
  } catch (err) {
    importError.value = err instanceof Error ? err.message : String(err);
  }
}
</script>

<template>
  <div class="flex flex-col gap-6">
    <fieldset class="flex flex-col gap-3" data-tour="looks">
      <legend class="mb-2 font-semibold">{{ t("appearance.look") }}</legend>
      <div class="grid grid-cols-2 gap-3 sm:grid-cols-3">
        <div v-for="l in looks" :key="l.id" class="flex flex-col gap-1">
          <label :data-material="l.id" class="flex cursor-pointer flex-col gap-2 rounded-lg border border-line bg-canvas p-3 text-fg has-[:checked]:ring-2 has-[:checked]:ring-sail" :data-testid="`look-${l.id}`">
            <span class="flex items-center gap-2">
              <input type="radio" name="look" :value="l.id" :checked="state.look === l.id" @change="pick(l.id)" >
              <span class="font-semibold">{{ l.label }}</span>
            </span>
            <span class="flex gap-1" aria-hidden="true">
              <span class="h-4 w-8 rounded-sm bg-sail" /><span class="h-4 w-8 rounded-sm border border-line bg-surface" /><span class="h-4 w-8 rounded-sm bg-fg" />
            </span>
            <span v-if="l.base" class="text-xs text-muted">{{ t("appearance.basedOn", { base: labelOf(l.base) }) }}</span>
          </label>
          <div class="flex flex-wrap gap-1">
            <Button variant="ghost" size="sm" :data-testid="`look-view-${l.id}`" @click="view(l.id)">{{ isCustom(l.id) ? t("appearance.edit") : t("appearance.details") }}</Button>
            <Button variant="ghost" size="sm" :data-testid="`look-copy-${l.id}`" @click="copyOf(l.id)">{{ t("appearance.duplicate") }}</Button>
            <template v-if="isCustom(l.id)">
              <Button variant="ghost" size="sm" :data-testid="`look-export-${l.id}`" @click="download(customs.find((c) => c.id === l.id)!)">{{ t("appearance.export") }}</Button>
              <Button variant="ghost" size="sm" :data-testid="`look-delete-${l.id}`" @click="remove(l.id)">{{ confirmDelete === l.id ? t("appearance.confirmDelete") : t("appearance.delete") }}</Button>
            </template>
          </div>
        </div>
      </div>
      <div class="flex flex-wrap gap-2" data-tour="new-look">
        <Button variant="secondary" data-testid="look-new" @click="edit(duplicate('refraction', t('appearance.newLook')))">{{ t("appearance.newLook") }}</Button>
        <label class="cn-button cn-button--secondary cn-button--size-md cursor-pointer has-[:focus-visible]:outline-2 has-[:focus-visible]:outline-offset-2 has-[:focus-visible]:outline-sail">
          {{ t("appearance.import") }}
          <input type="file" accept="application/json,.json" class="sr-only" data-testid="look-import" @change="upload" >
        </label>
      </div>
      <ErrorMessage v-if="importError" :error="importError" :text="t('appearance.importFailed')" data-testid="look-import-error" />
    </fieldset>

    <div class="flex flex-col gap-2" data-tour="mode">
      <p class="font-semibold" aria-hidden="true">{{ t("appearance.modeLabel") }}</p>
      <SegmentedControl v-model="mode" :label="t('appearance.modeLabel')" :options="options(MODES, 'mode')" data-testid="mode" />
    </div>
    <div class="flex flex-col gap-2">
      <p class="font-semibold" aria-hidden="true">{{ t("appearance.densityLabel") }}</p>
      <SegmentedControl v-model="density" :label="t('appearance.densityLabel')" :options="options(DENSITIES, 'density')" data-testid="density" />
    </div>
    <div class="flex flex-col gap-2">
      <p class="font-semibold" aria-hidden="true">{{ t("appearance.clockLabel") }}</p>
      <SegmentedControl v-model="clockSetting" :label="t('appearance.clockLabel')" :options="options(CLOCKS, 'clock')" data-testid="clock" />
      <p class="m-0 text-sm text-muted" data-testid="clock-example">{{ clockExample }}</p>
    </div>
    <div class="flex flex-wrap gap-4">
      <Select v-model="platform" :label="t('appearance.platformLabel')" :options="options(['auto', ...PLATFORMS], 'platform')" data-testid="platform" />
      <Select v-model="textSize" :label="t('appearance.textSizeLabel')" :options="TEXT_SIZES.map((s) => ({ value: String(s), label: `${s}%` }))" data-testid="text-size" />
    </div>
    <Checkbox v-model:checked="splashSetting" :label="t('appearance.splash')" data-testid="splash" />

    <LookEditor v-if="editing" :key="editing.n" v-model:open="editorOpen" :draft="editing.draft" :readonly="editing.readonly" @save="saved" @duplicate="copyOf(editing.source)" />
  </div>
</template>
