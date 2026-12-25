<script setup lang="ts">
// Scan a QR code with the camera. The camera runs only while the dialog is
// open. read gets the text of each code seen: it takes it and returns "",
// which closes the dialog, or says why not, and scanning goes on. Pictures
// are never kept. Imports are explicit so Vitest can mount it.
import { nextTick, onBeforeUnmount, ref, watch } from "vue";
import { useI18n } from "#imports";
import { Alert, Button, Modal } from "@crystal-neuo/vue";
import { useIntervalFn } from "@vueuse/core";
import { qrDetector } from "../utils/qr-detector";

const open = defineModel<boolean>("open", { required: true });
const props = defineProps<{ read: (text: string) => string | Promise<string> }>();
const { $t } = useI18n();
const video = ref<HTMLVideoElement>();
const error = ref("");
let stream: MediaStream | null = null;
let session = 0; // each opening; a camera that arrives for an older one is stopped at once
let busy = -1; // the opening whose scan is running: a scan that never ends blocks only its own
const { pause, resume } = useIntervalFn(tick, 300, { immediate: false });

async function start() {
  stop();
  const mine = ++session;
  error.value = "";
  try {
    const s = await navigator.mediaDevices.getUserMedia({ video: { facingMode: "environment" }, audio: false });
    if (mine !== session || !open.value || !video.value) {
      s.getTracks().forEach((t) => t.stop());
      return;
    }
    stream = s;
    video.value.srcObject = s;
    await video.value.play();
    if (mine === session) resume();
  } catch (e) {
    if (mine !== session) return;
    stop();
    error.value = String($t(e instanceof DOMException && e.name === "NotAllowedError" ? "scan.denied" : "scan.noCamera"));
  }
}

function stop() {
  session++;
  pause();
  stream?.getTracks().forEach((t) => t.stop());
  stream = null;
  if (video.value) video.value.srcObject = null;
}

async function tick() {
  if (busy === session || !video.value || video.value.readyState < 2) return;
  const mine = (busy = session); // the dialog may close or reopen while the reader works
  try {
    const found = await (await qrDetector()).detect(video.value);
    if (mine !== session) return;
    for (const r of found) {
      const problem = await props.read(r.rawValue);
      if (mine !== session) return;
      error.value = problem;
      if (!problem) {
        open.value = false;
        return;
      }
    }
  } catch {
    if (mine !== session) return;
    stop(); // no reader here: the camera has nothing to do
    error.value = String($t("scan.unsupported"));
  } finally {
    if (busy === mine) busy = -1;
  }
}

watch(open, (o) => (o ? nextTick(start) : stop()), { immediate: true });
onBeforeUnmount(stop);
</script>

<template>
  <Modal v-model:open="open" :title="String($t('scan.title'))" data-testid="scanner">
    <div class="flex flex-col gap-3">
      <!-- A see-through poster: Android draws a large play sign otherwise. -->
      <video ref="video" poster="data:image/gif;base64,R0lGODlhAQABAAAAACH5BAEKAAEALAAAAAABAAEAAAICTAEAOw==" class="aspect-square w-full rounded-md bg-black object-cover" playsinline muted aria-hidden="true" />
      <p class="text-sm text-muted">{{ $t("scan.hint") }}</p>
      <Alert v-if="error" variant="warning" live data-testid="scan-error">{{ error }}</Alert>
      <Button variant="secondary" class="self-start" data-testid="scan-close" @click="open = false">{{ $t("scan.close") }}</Button>
    </div>
  </Modal>
</template>
