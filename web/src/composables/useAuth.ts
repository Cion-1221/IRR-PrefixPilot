// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

import { computed, ref } from 'vue'

export interface AuthUser {
  id: number
  username: string
  role: 'admin' | 'operator' | 'viewer'
  enabled: boolean
}

const TOKEN_KEY = 'ipp_jwt_token'
const USER_KEY = 'ipp_user_profile'

const token = ref<string>(localStorage.getItem(TOKEN_KEY) || '')
const currentUser = ref<AuthUser | null>(readSavedUser())

function readSavedUser(): AuthUser | null {
  try {
    const raw = localStorage.getItem(USER_KEY)
    return raw ? (JSON.parse(raw) as AuthUser) : null
  } catch {
    return null
  }
}

export function useAuth() {
  const isAuthenticated = computed(() => Boolean(token.value))
  const canWrite = computed(() => currentUser.value?.role === 'admin' || currentUser.value?.role === 'operator')
  const isAdmin = computed(() => currentUser.value?.role === 'admin')

  function setSession(newToken: string, user: AuthUser) {
    token.value = newToken
    currentUser.value = user
    localStorage.setItem(TOKEN_KEY, newToken)
    localStorage.setItem(USER_KEY, JSON.stringify(user))
  }

  function clearSession() {
    token.value = ''
    currentUser.value = null
    localStorage.removeItem(TOKEN_KEY)
    localStorage.removeItem(USER_KEY)
  }

  return {
    token,
    currentUser,
    isAuthenticated,
    canWrite,
    isAdmin,
    setSession,
    clearSession,
  }
}
