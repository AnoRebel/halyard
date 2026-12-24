<script setup lang="ts">
// Settings → Appearance: a translucent window, its blur, and how much of
// the background covers what's behind. The window is made once, so all but
// the opacity apply at the next start.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { computed, onMounted, ref } from "vue";
import { useDebounceFn } from "@vueuse/core";
import { useI18n } from "#imports";
import ErrorMessage from "@halyard/ui/app/components/ErrorMessage.vue";
import { Button, Checkbox, Slider } from "@crystal-neuo/vue";
import { Shell } from "#bindings/shell";
import { READABLE_OPACITY, showOpacity } from "../utils/canvas";

const { $t } = useI18n();
const on = ref(false);
const blur = ref(true);
const opacity = ref(0); // percent; 0 is the look's default
const made = ref({ translucent: false, blur: true }); // how the open window was made
const saving = ref(true);
const error = ref("");
const pending = computed(() => !saving.value && (on.value !== made.value.translucent || (on.value && blur.value !== made.value.blur)));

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
    made.value = await Shell.Window();
    const s = await Shell.Settings();
    on.value = s.translucent;
    blur.value = s.blur;
    opacity.value = s.opacity;
  }),
);
const save = (v: boolean) =>
  run(async () => {
    await Shell.SetTranslucent(v);
    on.value = v;
  });
const saveBlur = (v: boolean) =>
  run(async () => {
    await Shell.SetBlur(v);
    blur.value = v;
  });
// Shown at once, saved once the slider rests; the slider stays usable meanwhile.
const storeOpacity = useDebounceFn(async () => {
  error.value = "";
  await Shell.SetOpacity(opacity.value).catch((e: unknown) => (error.value = e instanceof Error ? e.message : String(e)));
}, 300);
function setOpacity(percent: number) {
  opacity.value = percent;
  showOpacity(percent);
  void storeOpacity();
}
</script>

<template>
  <div class="flex flex-col gap-3" data-testid="window-settings" :aria-busy="saving">
    <Checkbox :checked="on" :disabled="saving" :label="String($t('desktop.window.translucent'))" data-testid="translucent" @update:checked="save" />
    <p class="m-0 text-sm text-muted">{{ $t("desktop.window.hint") }}</p>
    <div v-if="on" class="flex flex-col gap-3 border-l border-line pl-4" data-testid="translucent-options">
      <Checkbox :checked="blur" :disabled="saving" :label="String($t('desktop.window.blur'))" data-testid="window-blur" @update:checked="saveBlur" />
      <p class="m-0 text-sm text-muted">{{ $t("desktop.window.blurHint") }}</p>
      <div class="flex flex-wrap items-end gap-3">
        <Slider
          class="w-full max-w-xs"
          :model-value="opacity || READABLE_OPACITY"
          :min="50"
          :max="100"
          :step="5"
          :label="String($t('desktop.window.opacity'))"
          :value-text="`${opacity || READABLE_OPACITY}%`"
          data-testid="window-opacity"
          @update:model-value="setOpacity"
        />
        <Button v-if="opacity" variant="ghost" size="sm" data-testid="window-opacity-reset" @click="setOpacity(0)">{{ $t("desktop.window.opacityReset") }}</Button>
      </div>
      <p class="m-0 text-sm" role="status" data-testid="window-opacity-low">{{ opacity && opacity < READABLE_OPACITY ? $t("desktop.window.opacityLow", { percent: READABLE_OPACITY }) : "" }}</p>
    </div>
    <p class="m-0 text-sm" role="status" data-testid="translucent-pending">{{ pending ? $t("desktop.window.restart") : "" }}</p>
    <ErrorMessage v-if="error" :error="error" data-testid="window-error" />
  </div>
</template>
