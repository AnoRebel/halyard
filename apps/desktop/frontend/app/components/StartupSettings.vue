<script setup lang="ts">
// Closing the window, opening at login, and starting in the tray.
import { Alert, Checkbox, Select } from "@crystal-neuo/vue";
import { Shell } from "#bindings/shell";

const { t } = useI18n();
const close = ref("ask");
const atLogin = ref(false);
const inTray = ref(false);
const error = ref("");

onMounted(async () => {
  const v = await Shell.Settings();
  close.value = v.close || "ask";
  atLogin.value = v.openAtLogin;
  inTray.value = v.startInTray;
  error.value = v.loginError ?? "";
});

async function run(f: () => Promise<void>) {
  error.value = "";
  try {
    await f();
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  }
}
watch(close, (v) => run(() => Shell.SetClose(v === "ask" ? "" : v)));
const options = computed(() => ["ask", "tray", "quit"].map((v) => ({ value: v, label: String(t(`desktop.startup.close.${v}`)) })));
</script>

<template>
  <div class="flex flex-col gap-3" data-testid="startup-settings">
    <Select v-model="close" :label="String($t('desktop.startup.closeLabel'))" :options="options" data-testid="close-behaviour" />
    <Checkbox
      :checked="atLogin"
      :label="String($t('desktop.startup.atLogin'))"
      data-testid="open-at-login"
      @update:checked="(on) => run(async () => { await Shell.SetOpenAtLogin(on); atLogin = on; })"
    />
    <Checkbox
      :checked="inTray"
      :disabled="!atLogin"
      :label="String($t('desktop.startup.inTray'))"
      data-testid="start-in-tray"
      @update:checked="(on) => run(async () => { await Shell.SetStartInTray(on); inTray = on; })"
    />
    <Alert v-if="error" variant="danger" live data-testid="startup-error">{{ error }}</Alert>
  </div>
</template>
