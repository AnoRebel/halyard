<script setup lang="ts">
// Scan another device's QR code (on the phone). A pairing link opens the
// Pair a device question; a code or drop link is asked about at the top of
// the start page. Nothing happens before the user agrees, as with any link.
// ponytail: phones only; computers would need camera access per web view.
import { ref } from "vue";
import { useI18n } from "#imports";
import { Button } from "@crystal-neuo/vue";
import { QrCode as QrIcon } from "@lucide/vue";
import QrScanner from "@halyard/ui/app/components/QrScanner.vue";
import { Service as Links } from "#bindings/links";
import { usePairing } from "../composables/usePairing";
import { useShellRequests } from "../composables/useShellRequests";
import { onAndroid } from "../utils/platform";

const { $t } = useI18n();
const scanning = ref(false);
const pairing = usePairing();
const { link } = useShellRequests();
async function read(text: string) {
  const s = await Links.Scan(text);
  if (!s.link) return String($t(`desktop.scan.${s.problem}`));
  if (s.link.kind === "pair") pairing.show("use", s.link.ticket ?? "");
  else {
    pairing.open.value = false;
    link.value = s.link;
  }
  return "";
}
</script>

<template>
  <template v-if="onAndroid()">
    <Button variant="secondary" type="button" class="self-start" data-testid="scan" @click="scanning = true">
      <QrIcon :size="16" :stroke-width="1.75" aria-hidden="true" />{{ $t("desktop.scan.button") }}
    </Button>
    <QrScanner v-model:open="scanning" :read="read" />
  </template>
</template>
