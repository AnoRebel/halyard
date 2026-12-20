<script setup lang="ts">
// An OpenAPI reference rendered with Scalar. The documents are bundled (no
// fetch); Scalar's telemetry, proxy, and request client are off so the page
// works offline.
import { ApiReference } from '@scalar/api-reference'
import '@scalar/api-reference/style.css'
import daemon from '../../../../../core/api/daemon.openapi.json'
import server from '../../../../../server/api/server.openapi.json'

const props = defineProps<{ api: 'daemon' | 'server' }>()
const configuration = {
  content: { daemon, server }[props.api],
  telemetry: false,
  proxyUrl: '',
  hideClientButton: true,
  hideTestRequestButton: true,
  showDeveloperTools: 'never' as const,
}
</script>

<template>
  <ClientOnly>
    <ApiReference :configuration="configuration" />
  </ClientOnly>
</template>
