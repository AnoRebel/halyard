<script setup lang="ts">
import { Alert, Card, Collapsible } from "@crystal-neuo/vue";
import { formatBytes } from "~/composables/useCodeTransfer";

const { $t } = useI18n();
const { info, reachable } = useServerInfo();
const hours = (s: number) => Math.round(s / 3600);
</script>

<template>
  <section class="flex flex-col gap-2 text-sm">
    <Alert v-if="!reachable" variant="warning" live data-testid="server-unreachable">{{ $t("notice.unreachable") }}</Alert>
    <Card v-if="info?.profile === 'demo'" size="sm" data-testid="demo-limits">
      <p class="font-semibold">{{ $t("notice.demo") }}</p>
      <ul class="list-disc pl-5">
        <li v-if="info.limits.session_bytes">{{ $t("notice.session", { size: formatBytes(info.limits.session_bytes) }) }}</li>
        <li v-if="info.limits.day_bytes">{{ $t("notice.day", { size: formatBytes(info.limits.day_bytes) }) }}</li>
        <li v-if="info.limits.drop_ttl_seconds">{{ $t("notice.dropTtl", { hours: hours(info.limits.drop_ttl_seconds) }) }}</li>
      </ul>
      <p>{{ $t("notice.selfHost") }}</p>
    </Card>
    <Collapsible :label="String($t('notice.limitsTitle'))" data-testid="browser-limits">
      <ul class="list-disc pl-5">
        <li data-testid="encryption">{{ $t("notice.encryption") }}</li>
        <li>{{ $t("notice.noLan") }}</li>
        <li>{{ $t("notice.memory") }}</li>
        <li>{{ $t("notice.anonymous") }}</li>
      </ul>
    </Collapsible>
  </section>
</template>
