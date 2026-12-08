// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

import { useAuth } from '../composables/useAuth'

export async function apiRequest<T = any>(
  path: string,
  options: RequestInit = {}
): Promise<T> {
  const { token, clearSession } = useAuth()
  const headers = new Headers(options.headers || {})
  if (!headers.has('Content-Type') && options.body) {
    headers.set('Content-Type', 'application/json')
  }
  if (token.value) {
    headers.set('Authorization', `Bearer ${token.value}`)
  }

  const resp = await fetch(`/api/v1${path}`, {
    ...options,
    headers,
  })

  if (resp.status === 401 && !path.startsWith('/auth/login')) {
    clearSession()
    if (window.location.pathname !== '/login') {
      window.location.href = '/login'
    }
    throw new Error('Session expired. Please sign in again.')
  }

  const text = await resp.text()
  let data: any = null
  if (text) {
    try {
      data = JSON.parse(text)
    } catch {
      data = text
    }
  }

  if (!resp.ok) {
    const errMsg = (data && typeof data === 'object' && data.error) ? data.error : `HTTP ${resp.status}`
    throw new Error(errMsg)
  }

  return data as T
}
