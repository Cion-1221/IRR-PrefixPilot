// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

import { computed, ref, watchEffect } from 'vue'

export type ThemeMode = 'light' | 'dark' | 'auto'

const STORAGE_KEY = 'ipp_theme_mode'

const stored = (typeof window !== 'undefined' ? localStorage.getItem(STORAGE_KEY) : null) as ThemeMode | null
const themeMode = ref<ThemeMode>(
  stored === 'light' || stored === 'dark' || stored === 'auto' ? stored : 'auto'
)

const systemPrefersDark = ref<boolean>(
  typeof window !== 'undefined' && window.matchMedia
    ? window.matchMedia('(prefers-color-scheme: dark)').matches
    : false
)

if (typeof window !== 'undefined' && window.matchMedia) {
  const mql = window.matchMedia('(prefers-color-scheme: dark)')
  mql.addEventListener('change', (e) => {
    systemPrefersDark.value = e.matches
  })
}

const resolvedTheme = computed<'light' | 'dark'>(() => {
  if (themeMode.value === 'auto') {
    return systemPrefersDark.value ? 'dark' : 'light'
  }
  return themeMode.value
})

watchEffect(() => {
  if (typeof document !== 'undefined') {
    document.documentElement.setAttribute('data-theme', resolvedTheme.value)
    document.documentElement.style.colorScheme = resolvedTheme.value
  }
})

export function useTheme() {
  function setThemeMode(mode: ThemeMode) {
    themeMode.value = mode
    if (typeof window !== 'undefined') {
      localStorage.setItem(STORAGE_KEY, mode)
    }
  }

  return {
    themeMode,
    resolvedTheme,
    setThemeMode,
  }
}
