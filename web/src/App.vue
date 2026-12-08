<!-- // Copyright (c) 2026 Alan <alan.xiao@cionsiu.com> -->
<!-- // SPDX-License-Identifier: AGPL-3.0-only -->
<script setup lang="ts">
// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

import { useToast } from './composables/useToast'
import './composables/useTheme'

const { toasts } = useToast()
</script>

<template>
  <router-view />
  <div class="toast-stack">
    <div v-for="t in toasts" :key="t.id" class="toast-item" :class="t.kind">
      {{ t.text }}
    </div>
  </div>
</template>
