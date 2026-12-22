<script setup lang="ts">
import { locale, locales, setLocale, t, type Locale } from './index'
</script>

<template>
  <select :value="locale" :aria-label="t('common.language')" @change="setLocale(($event.target as HTMLSelectElement).value as Locale)">
    <option v-for="item in locales" :key="item.id" :value="item.id" :lang="item.lang">{{ item.name }}</option>
  </select>
</template>
