<!-- // Copyright (c) 2026 Alan <alan.xiao@cionsiu.com> -->
<script setup lang="ts">
// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>

import { Monitor, Moon, Sun } from 'lucide-vue-next'
import { useTheme, type ThemeMode } from '../composables/useTheme'

const { themeMode, setThemeMode } = useTheme()

const options: { value: ThemeMode; label: string }[] = [
  { value: 'light', label: 'Light' },
  { value: 'dark', label: 'Dark' },
  { value: 'auto', label: 'Auto' },
]
</script>

<template>
  <div class="tabs" role="group" aria-label="Theme Mode Selector">
    <button
      v-for="opt in options"
      :key="opt.value"
      type="button"
      class="tab-btn"
      :class="{ active: themeMode === opt.value }"
      :title="`Switch theme to ${opt.label}`"
      @click="setThemeMode(opt.value)"
    >
      <Sun v-if="opt.value === 'light'" :size="14" />
      <Moon v-else-if="opt.value === 'dark'" :size="14" />
      <Monitor v-else :size="14" />
      <span>{{ opt.label }}</span>
    </button>
  </div>
</template>
