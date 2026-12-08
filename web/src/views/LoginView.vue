<!-- // Copyright (c) 2026 Alan <alan.xiao@cionsiu.com> -->
<!-- // SPDX-License-Identifier: AGPL-3.0-only -->
<script setup lang="ts">
// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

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

    <div class="login-center">
      <div class="card login-card">
        <div class="login-header">
          <div class="brand-logo" style="width: 44px; height: 44px; font-size: 16px; border-radius: 11px">IPP</div>
          <div>
            <h1 style="margin: 0; font-size: 20px; letter-spacing: -0.02em">IRR PrefixPilot</h1>
            <p style="margin: 3px 0 0; color: var(--text-muted); font-size: 12.5px">
              BGP Peer &amp; Prefix-List Automation Platform
            </p>
          </div>
        </div>

        <form @submit.prevent="handleSignIn" class="login-form">
          <div class="form-field">
            <label><span>Username <span class="req">*</span></span></label>
            <input v-model="username" class="input" type="text" autocomplete="username" required />
          </div>
          <div class="form-field">
            <label><span>Password <span class="req">*</span></span></label>
            <input
              v-model="password"
              class="input"
              type="password"
              placeholder="Enter operator password"
              autocomplete="current-password"
              required
            />
          </div>
          <div v-if="errorMsg" class="badge badge-danger" style="padding: 8px 12px; border-radius: 8px">
            {{ errorMsg }}
          </div>
          <button class="btn btn-primary" type="submit" :disabled="loading" style="min-height: 40px; margin-top: 4px">
            <Lock :size="15" />
            <span>{{ loading ? 'Signing in...' : 'Sign In to Console' }}</span>
          </button>
        </form>

        <div class="login-hint">
          <ShieldCheck :size="15" style="flex-shrink: 0; color: var(--accent)" />
          <span>Pure IRR (`bgpq4`) &middot; Multi-Router LSYS/VR &middot; Zero-Impact Junos NETCONF</span>
        </div>
      </div>
    </div>

    <footer class="login-footer">
      Copyright &copy; 2026 <a href="mailto:alan.xiao@cionsiu.com" style="font-weight: 600">Alan</a>. All rights reserved.
    </footer>
  </div>
</template>

<style scoped>
.login-page {
  min-height: 100vh;
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  padding: 20px 24px;
  background: radial-gradient(circle at 50% 0%, var(--accent-soft), transparent 55%);
}
.login-topbar {
  display: flex;
  justify-content: flex-end;
}
.login-center {
  display: flex;
  align-items: center;
  justify-content: center;
  flex: 1;
  padding: 24px 0;
}
.login-card {
  width: 100%;
  max-width: 430px;
  padding: 30px;
  box-shadow: var(--shadow-md);
}
.login-header {
  display: flex;
  align-items: center;
  gap: 14px;
}
.login-form {
  display: flex;
  flex-direction: column;
  gap: 15px;
  margin-top: 22px;
}
.login-hint {
  margin-top: 22px;
  padding-top: 15px;
  border-top: 1px solid var(--border-subtle);
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12px;
  color: var(--text-muted);
}
.login-footer {
  text-align: center;
  font-size: 12px;
  color: var(--text-muted);
  padding: 6px 0;
}
.login-footer a {
  color: var(--text-secondary);
  text-decoration: none;
}
.login-footer a:hover {
  color: var(--accent);
}
</style>
