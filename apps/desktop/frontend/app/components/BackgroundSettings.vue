<script setup lang="ts">
// Whether the phone lets Halyard keep going in the background, and the button
// to allow it. In Settings, and as a hint while a transfer runs (hint: only
// while it isn't allowed, until dismissed).
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { computed, onMounted, ref, watch } from "vue";
import { useDocumentVisibility, useWindowFocus } from "@vueuse/core";
import * as v from "valibot";
import { BatteryCharging } from "@lucide/vue";
import { Button } from "@crystal-neuo/vue";
import InfoTip from "@halyard/ui/app/components/InfoTip.vue";
import ErrorMessage from "@halyard/ui/app/components/ErrorMessage.vue";
import { readStored, writeStored } from "@halyard/ui/app/utils/stored";
import { Background } from "#bindings/mobile";

const props = defineProps<{ hint?: boolean }>();
const DISMISSED = "halyard.background-hint-dismissed";
const allowed = ref<boolean>(); // unknown until read
const dismissed = ref(readStored(DISMISSED, v.boolean(), false));
const error = ref("");
const shown = computed(() => (props.hint ? allowed.value === false && !dismissed.value : true));

async function run(f: () => Promise<void>) {
  error.value = "";
  try {
    await f();
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  }
}
const read = () => run(async () => void (allowed.value = await Background.Allowed()));
onMounted(read);
// Android asks on its own screen: read the answer when this one is back.
const focused = useWindowFocus();
const visibility = useDocumentVisibility();
watch([focused, visibility], () => focused.value && visibility.value === "visible" && void read());

function dismiss() {
  dismissed.value = true;
  writeStored(DISMISSED, true);
}
</script>

<template>
  <div v-if="shown" class="flex flex-col gap-3" :class="{ 'mb-4': hint }" data-testid="background-settings">
    <p v-if="allowed" class="m-0 text-sm" aria-live="polite" data-testid="background-allowed">{{ $t("desktop.background.allowed") }}</p>
    <div v-else class="m-0 text-sm text-muted">
      {{ $t("desktop.background.ask") }}
      <InfoTip :about="String($t('desktop.background.title'))" :text="String($t('desktop.background.tip'))" />
    </div>
    <div class="flex flex-wrap gap-2">
      <Button v-if="allowed === false" variant="secondary" size="sm" data-testid="background-allow" @click="run(() => Background.Ask())">
        <BatteryCharging :size="14" :stroke-width="1.75" aria-hidden="true" />{{ $t("desktop.background.allow") }}
      </Button>
      <Button v-if="hint" variant="ghost" size="sm" data-testid="background-dismiss" @click="dismiss">{{ $t("desktop.background.dismiss") }}</Button>
    </div>
    <template v-if="!hint">
      <p class="m-0 text-sm text-muted">{{ $t("desktop.background.phone") }}</p>
      <Button class="self-start" variant="ghost" size="sm" data-testid="background-phone" @click="run(() => Background.OpenSettings())">{{ $t("desktop.background.openPhone") }}</Button>
    </template>
    <ErrorMessage v-if="error" :error="error" data-testid="background-error" />
  </div>
</template>
