<script setup lang="ts">
// The app lock (Android): off until switched on, and Android asks for the
// finger or PIN both ways, so what the box shows is what Android answered.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { onMounted, ref } from "vue";
import { useEventListener } from "@vueuse/core";
import { Button, Checkbox } from "@crystal-neuo/vue";
import InfoTip from "@halyard/ui/app/components/InfoTip.vue";
import ErrorMessage from "@halyard/ui/app/components/ErrorMessage.vue";
import { useBusy } from "@halyard/ui/app/composables/useBusy";
import { Background } from "#bindings/mobile";

const on = ref(false);
const possible = ref<boolean>(); // unknown until read
const refused = ref(false);
const error = ref("");
const { busy, run } = useBusy();

async function take(f: () => ReturnType<typeof Background.Lock>) {
  error.value = "";
  try {
    const l = await f();
    on.value = l.on;
    possible.value = l.possible;
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  }
}
const read = () => take(() => Background.Lock());
onMounted(read);
useEventListener(document, "visibilitychange", () => void (!document.hidden && !busy.value && read())); // back from the phone's settings

const set = (want: boolean) =>
  run("lock", async () => {
    refused.value = false;
    await take(() => Background.SetLock(want));
    refused.value = !error.value && on.value !== want;
  });
</script>

<template>
  <div class="flex flex-col gap-3" data-testid="lock-settings">
    <Checkbox :checked="on" :disabled="!!busy || !possible" :label="String($t('desktop.lock.on'))" data-testid="lock-on" @update:checked="set" />
    <div class="m-0 text-sm text-muted">
      {{ $t("desktop.lock.hint") }}
      <InfoTip :about="String($t('desktop.lock.title'))" :text="String($t('desktop.lock.tip'))" />
    </div>
    <div v-if="possible === false" class="flex flex-col gap-2" data-testid="lock-impossible">
      <p class="m-0 text-sm">{{ $t("desktop.lock.impossible") }}</p>
      <Button class="self-start" variant="secondary" size="sm" data-testid="lock-again" @click="read">{{ $t("desktop.lock.again") }}</Button>
    </div>
    <p class="m-0 text-sm" aria-live="polite" data-testid="lock-refused">{{ refused ? $t("desktop.lock.refused") : "" }}</p>
    <ErrorMessage v-if="error" :error="error" data-testid="lock-error" />
  </div>
</template>
