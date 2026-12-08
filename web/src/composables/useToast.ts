// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

import { ref } from 'vue'

export interface ToastMessage {
  id: number
  text: string
  kind: 'info' | 'success' | 'error'
}

const toasts = ref<ToastMessage[]>([])
let seq = 1

export function useToast() {
  function notify(text: string, kind: 'info' | 'success' | 'error' = 'info') {
    const id = seq++
    toasts.value.push({ id, text, kind })
    setTimeout(() => {
      toasts.value = toasts.value.filter((t) => t.id !== id)
    }, 4200)
  }

  return {
    toasts,
    notify,
  }
}
