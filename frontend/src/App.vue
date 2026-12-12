<script setup lang="ts">
import { defineAsyncComponent } from 'vue'

const Editor = new URLSearchParams(location.search).has('prototype')
  ? defineAsyncComponent(() => import('./components/FlowEditor.vue'))
  : defineAsyncComponent(() => import('./managed/Workspace.vue'))
</script>

<template>
  <Editor />
</template>
