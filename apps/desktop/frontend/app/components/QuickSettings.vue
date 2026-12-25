<script setup lang="ts">
// Settings → General: where quick send can be opened from.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { onMounted, ref, shallowRef } from "vue";
import { useEventListener } from "@vueuse/core";
import { useI18n } from "#imports";
import { Button, Checkbox, Kbd } from "@crystal-neuo/vue";
import ErrorMessage from "@halyard/ui/app/components/ErrorMessage.vue";
import { Shell } from "#bindings/shell";
import type { QuickView } from "#bindings/shell";
import { shortcutOf } from "../utils/shortcut";

const { $t } = useI18n();
const v = shallowRef<QuickView>();
const saving = ref(true);
const error = ref("");
const recording = ref(false);
const wrong = ref(false); // keys that can't be a shortcut were pressed

async function run(f: () => Promise<unknown>) {
  error.value = "";
  saving.value = true;
  try {
    await f();
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  }
  try {
    v.value = await Shell.QuickSettings();
  } catch (e) {
    error.value ||= e instanceof Error ? e.message : String(e);
  }
  saving.value = false;
}
onMounted(() => run(async () => {}));

function record() {
  recording.value = true;
  wrong.value = false;
}
// Before anything else on the page sees the keys.
useEventListener(
  "keydown",
  (e: KeyboardEvent) => {
    if (!recording.value || e.key === "Tab") return;
    e.preventDefault();
    e.stopImmediatePropagation();
    if (e.key === "Escape") return void (recording.value = false);
    const keys = shortcutOf(e, navigator.platform.startsWith("Mac"));
    if (!keys) return void (wrong.value = !["Control", "Alt", "Shift", "Meta", "OS", "Super"].includes(e.key));
    recording.value = false;
    void run(() => Shell.SetShortcut(keys));
  },
  { capture: true },
);
</script>

<template>
  <div class="flex flex-col gap-4" data-testid="quick-settings" :aria-busy="saving">
    <p class="m-0 text-sm text-muted">{{ $t("desktop.quick.settingsHint") }}</p>
    <div v-if="v?.menuOffered" class="flex flex-col gap-1">
      <Checkbox :checked="v.menu" :disabled="saving" :label="String($t('desktop.quick.menu'))" data-testid="file-menu" @update:checked="(on: boolean) => run(() => Shell.SetFileMenu(on))" />
      <p class="m-0 text-sm text-muted">{{ $t("desktop.quick.menuHint") }}</p>
    </div>
    <div class="flex flex-col gap-2">
      <div class="flex flex-wrap items-center gap-3">
        <span class="text-sm font-medium">{{ $t("desktop.quick.shortcut") }}</span>
        <span v-if="recording" class="text-sm" role="status" data-testid="shortcut-press">{{ $t(wrong ? "desktop.quick.shortcutNeeds" : "desktop.quick.shortcutPress") }}</span>
        <template v-else>
          <Kbd v-if="v?.shortcut" :shortcut="v.shortcut" data-testid="shortcut" />
          <span v-else class="text-sm text-muted">{{ $t("desktop.quick.shortcutNone") }}</span>
          <Button variant="secondary" size="sm" :disabled="saving" data-testid="shortcut-set" @click="record">{{ $t(v?.shortcut ? "desktop.quick.shortcutChange" : "desktop.quick.shortcutSet") }}</Button>
          <Button v-if="v?.shortcut" variant="ghost" size="sm" :disabled="saving" data-testid="shortcut-remove" @click="run(() => Shell.SetShortcut(''))">{{ $t("desktop.quick.shortcutRemove") }}</Button>
        </template>
      </div>
      <p class="m-0 text-sm text-muted">{{ $t("desktop.quick.shortcutHint") }}</p>
      <p v-if="v?.shortcut && v.suggested" class="m-0 text-sm text-muted" data-testid="shortcut-suggested">{{ $t("desktop.quick.shortcutSuggested") }} <code>halyard-desktop --send</code></p>
    </div>
    <ErrorMessage v-if="error" :error="error" data-testid="quick-error" />
  </div>
</template>
