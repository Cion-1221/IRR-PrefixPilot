<!-- // Copyright (c) 2026 Alan <alan.xiao@cionsiu.com> -->
<script setup lang="ts">
// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>

import { ref } from 'vue'
import { useRouter } from 'vue-router'
import { Lock, ShieldCheck } from 'lucide-vue-next'
import ThemeSwitcher from '../components/ThemeSwitcher.vue'
import { apiRequest } from '../api/client'
import { useAuth } from '../composables/useAuth'
import { useToast } from '../composables/useToast'

const router = useRouter()
const { setSession } = useAuth()
const { notify } = useToast()

const username = ref('admin')
const password = ref('')
const loading = ref(false)
const errorMsg = ref('')

async function handleSignIn() {
  errorMsg.value = ''
  loading.value = true
  try {
    const res = await apiRequest<{ token: string; user: any }>('/auth/login', {
      method: 'POST',
      body: JSON.stringify({ username: username.value, password: password.value }),
    })
    setSession(res.token, res.user)
    notify(`Welcome back, ${res.user.username}`, 'success')
    router.push('/dashboard')
  } catch (err: any) {
    errorMsg.value = err.message || 'Authentication failed'
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <div class="login-page">
    <div class="login-topbar">
      <ThemeSwitcher />
    </div>
    <div class="card login-card">
      <div class="login-header">
        <div class="brand-logo" style="width: 42px; height: 42px; font-size: 18px">IPP</div>
        <div>
          <h1 style="margin: 0; font-size: 20px">IRR PrefixPilot</h1>
          <p style="margin: 2px 0 0; color: var(--text-muted); font-size: 12.5px">
            BGP Peer &amp; Prefix-List Automation Platform
          </p>
        </div>
      </div>

      <form @submit.prevent="handleSignIn" style="display: flex; flex-direction: column; gap: 14px; margin-top: 20px">
        <div class="form-field">
          <label>Username</label>
          <input v-model="username" class="input" type="text" autocomplete="username" required />
        </div>
        <div class="form-field">
          <label>Password</label>
          <input
            v-model="password"
            class="input"
            type="password"
            placeholder="Enter password"
            autocomplete="current-password"
            required
          />
        </div>
        <div v-if="errorMsg" class="badge badge-danger" style="padding: 8px 12px; border-radius: 7px">
          {{ errorMsg }}
        </div>
        <button class="btn btn-primary" type="submit" :disabled="loading" style="padding: 10px; margin-top: 4px">
          <Lock :size="15" />
          <span>{{ loading ? 'Signing in...' : 'Sign In' }}</span>
        </button>
      </form>

      <div class="login-hint">
        <ShieldCheck :size="14" />
        <span>Pure IRR (`bgpq4`) · Multi-Router LSYS/VR · Zero-Impact Junos NETCONF</span>
      </div>
    </div>
  </div>
</template>

<style scoped>
.login-page {
  min-height: 100vh;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  padding: 24px;
}
.login-topbar {
  position: fixed;
  top: 18px;
  right: 24px;
}
.login-card {
  width: 100%;
  max-width: 420px;
  padding: 28px;
}
.login-header {
  display: flex;
  align-items: center;
  gap: 14px;
}
.login-hint {
  margin-top: 20px;
  padding-top: 14px;
  border-top: 1px solid var(--border-subtle);
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12px;
  color: var(--text-muted);
}
</style>
