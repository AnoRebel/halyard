<script setup lang="ts">
// The OpenAPI document is bundled (no fetch); Scalar's telemetry, proxy,
// and request client are off so the page works offline.
import { ApiReference } from '@scalar/api-reference'
import '@scalar/api-reference/style.css'
import spec from '../../../../../core/api/daemon.openapi.json'

const configuration = {
  content: spec,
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
