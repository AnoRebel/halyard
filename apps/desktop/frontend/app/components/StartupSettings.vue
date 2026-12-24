<script setup lang="ts">
// Closing the window, opening at login, and starting in the tray.
import { Checkbox, Select } from "@crystal-neuo/vue";
import ErrorMessage from "@halyard/ui/app/components/ErrorMessage.vue";
import { Shell } from "#bindings/shell";

const { t } = useI18n();
const close = ref("ask");
const atLogin = ref(false);
const inTray = ref(false);
const error = ref("");
// Disabled until the settings are read, and while one is being saved.
const saving = ref(true);

onMounted(async () => {
  const v = await Shell.Settings();
  close.value = v.close || "ask";
  atLogin.value = v.openAtLogin;
  inTray.value = v.startInTray;
  error.value = v.loginError ?? "";
  saving.value = false;
});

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
watch(close, (v) => run(() => Shell.SetClose(v === "ask" ? "" : v)));
const options = computed(() => ["ask", "tray", "quit"].map((v) => ({ value: v, label: String(t(`desktop.startup.close.${v}`)) })));
</script>

<template>
  <div class="flex flex-col gap-3" data-testid="startup-settings" :aria-busy="saving">
    <Select v-model="close" :disabled="saving" :label="String($t('desktop.startup.closeLabel'))" :options="options" data-testid="close-behaviour" />
    <Checkbox
      :checked="atLogin"
      :disabled="saving"
      :label="String($t('desktop.startup.atLogin'))"
      data-testid="open-at-login"
      @update:checked="(on) => run(async () => { await Shell.SetOpenAtLogin(on); atLogin = on; })"
    />
    <Checkbox
      :checked="inTray"
      :disabled="saving || !atLogin"
      :label="String($t('desktop.startup.inTray'))"
      data-testid="start-in-tray"
      @update:checked="(on) => run(async () => { await Shell.SetStartInTray(on); inTray = on; })"
    />
    <ErrorMessage v-if="error" :error="error" data-testid="startup-error" />
  </div>
</template>
