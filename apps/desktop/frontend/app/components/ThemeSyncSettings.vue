<script setup lang="ts">
// Settings → Appearance: sync custom looks with paired devices, and
// separately the look in use. Hidden when the core doesn't offer it.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { onMounted, ref } from "vue";
import { useI18n } from "#imports";
import ErrorMessage from "@halyard/ui/app/components/ErrorMessage.vue";
import { Checkbox } from "@crystal-neuo/vue";
import { Service as Core } from "#bindings/core";
import { pull } from "../utils/theme-sync";

const { $t } = useI18n();
const offered = ref(false);
const sync = ref(false);
const active = ref(false);
const error = ref("");

onMounted(async () => {
  try {
    offered.value = ((await Core.Capabilities()) ?? []).includes("themes");
    if (!offered.value) return;
    const v = await Core.Themes();
    sync.value = v.settings.sync;
    active.value = v.settings.sync_active;
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  }
});

const saving = ref(false); // one change at a time
async function save(next: { sync?: boolean; active?: boolean }) {
  const s = next.sync ?? sync.value;
  saving.value = true;
  try {
    const v = await Core.SetThemeSettings({ sync: s, sync_active: s && (next.active ?? active.value) });
    sync.value = v.sync;
    active.value = v.sync_active;
    error.value = "";
    if (v.sync) await pull(Core); // looks made before it was on go up now
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  } finally {
    saving.value = false;
  }
}
</script>

<template>
  <div v-if="offered" class="flex flex-col gap-3" data-testid="theme-sync" :aria-busy="saving">
    <Checkbox :checked="sync" :disabled="saving" :label="String($t('desktop.themeSync.sync'))" data-testid="theme-sync-on" @update:checked="(v: boolean) => save({ sync: v })" />
    <Checkbox :checked="active" :disabled="saving || !sync" :label="String($t('desktop.themeSync.active'))" data-testid="theme-sync-active" @update:checked="(v: boolean) => save({ active: v })" />
    <p class="m-0 text-sm text-muted">{{ $t("desktop.themeSync.hint") }}</p>
    <ErrorMessage v-if="error" :error="error" />
  </div>
</template>
