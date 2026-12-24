<script setup lang="ts">
// Settings → Appearance: a translucent window. The window is made once, so
// a change applies at the next start.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { computed, onMounted, ref } from "vue";
import { useI18n } from "#imports";
import { Alert, Checkbox } from "@crystal-neuo/vue";
import { Shell } from "#bindings/shell";

const { $t } = useI18n();
const on = ref(false);
const now = ref(false); // how the open window was made
const saving = ref(true);
const error = ref("");
const pending = computed(() => !saving.value && on.value !== now.value);

async function run(f: () => Promise<void>) {
  error.value = "";
  saving.value = true;
  try {
    await f();
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  } finally {
    saving.value = false;
  }
}
onMounted(() =>
  run(async () => {
    now.value = await Shell.Translucent();
    on.value = (await Shell.Settings()).translucent;
  }),
);
const save = (v: boolean) =>
  run(async () => {
    await Shell.SetTranslucent(v);
    on.value = v;
  });
</script>

<template>
  <div class="flex flex-col gap-3" data-testid="window-settings" :aria-busy="saving">
    <Checkbox :checked="on" :disabled="saving" :label="String($t('desktop.window.translucent'))" data-testid="translucent" @update:checked="save" />
    <p class="m-0 text-sm text-muted">{{ $t("desktop.window.hint") }}</p>
    <p class="m-0 text-sm" role="status" data-testid="translucent-pending">{{ pending ? $t("desktop.window.restart") : "" }}</p>
    <Alert v-if="error" variant="danger" live data-testid="window-error">{{ error }}</Alert>
  </div>
</template>
