<!-- // Copyright (c) 2026 Alan <alan.xiao@cionsiu.com> -->
<script setup lang="ts">
// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>

import { ref } from 'vue'
import { useRouter } from 'vue-router'
import {
  Activity,
  Database,
  FileCode2,
  GitBranch,
  GitCompare,
  History,
  KeyRound,
  Layers,
  LogOut,
  Play,
  Server,
  Settings,
  Sliders,
  Tags,
  Users,
} from 'lucide-vue-next'
import ThemeSwitcher from '../components/ThemeSwitcher.vue'
import { useAuth } from '../composables/useAuth'
import { apiRequest } from '../api/client'
import { useToast } from '../composables/useToast'

const router = useRouter()
const { currentUser, canWrite, clearSession } = useAuth()
const { notify } = useToast()

const triggeringSync = ref(false)
const showPwdModal = ref(false)
const curPassword = ref('')
const newPassword = ref('')

const navSections = [
  {
    title: 'Overview',
    items: [{ to: '/dashboard', label: 'Dashboard', icon: Activity }],
  },
  {
    title: 'Infrastructure & Dictionaries',
    items: [
      { to: '/routers', label: 'Border Routers', icon: Server },
      { to: '/logical-systems', label: 'Logical-Systems', icon: Layers },
      { to: '/routing-instances', label: 'Routing-Instances', icon: GitBranch },
      { to: '/communities', label: 'BGP Communities', icon: Tags },
      { to: '/product-profiles', label: 'Product Profiles', icon: Sliders },
    ],
  },
  {
    title: 'IRR & BGP Templates',
    items: [
      { to: '/customers', label: 'Customers & IRR', icon: Users },
      { to: '/peers', label: 'BGP Peer Templates', icon: FileCode2 },
      { to: '/diff-console', label: 'Diff & Approvals', icon: GitCompare },
      { to: '/router-history', label: 'Router History', icon: History },
    ],
  },
  {
    title: 'Administration',
    items: [{ to: '/system', label: 'System & Logs', icon: Settings }],
  },
]

async function triggerFullSync() {
  triggeringSync.value = true
  try {
    await apiRequest('/scheduler/trigger-all', { method: 'POST' })
    notify('Full IRR + Router synchronization pipeline started in background.', 'success')
  } catch (err: any) {
    notify(err.message, 'error')
  } finally {
    triggeringSync.value = false
  }
}

async function submitPasswordChange() {
  try {
    await apiRequest('/auth/password', {
      method: 'PUT',
      body: JSON.stringify({
        current_password: curPassword.value,
        new_password: newPassword.value,
      }),
    })
    notify('Password updated successfully.', 'success')
    showPwdModal.value = false
    curPassword.value = ''
    newPassword.value = ''
  } catch (err: any) {
    notify(err.message, 'error')
  }
}

function handleLogout() {
  clearSession()
  router.push('/login')
}
</script>

<template>
  <div class="app-shell">
    <aside class="sidebar">
      <div class="sidebar-brand">
        <div class="brand-logo">IPP</div>
        <div>
          <div style="font-weight: 700; color: #fff; font-size: 15px">IRR PrefixPilot</div>
          <div style="font-size: 11.5px; color: #94a3b8">BGP Prefix Automation</div>
        </div>
      </div>

      <nav class="sidebar-nav">
        <template v-for="sec in navSections" :key="sec.title">
          <div class="nav-section-label">{{ sec.title }}</div>
          <router-link v-for="item in sec.items" :key="item.to" :to="item.to" class="nav-item">
            <component :is="item.icon" :size="16" />
            <span>{{ item.label }}</span>
          </router-link>
        </template>
      </nav>

      <div style="padding: 14px 16px; border-top: 1px solid rgba(255, 255, 255, 0.08); font-size: 12px; color: #64748b">
        <div style="display: flex; align-items: center; gap: 6px">
          <Database :size="13" />
          <span>Junos LSYS / VR · bgpq4</span>
        </div>
      </div>
    </aside>

    <div class="main-area">
      <header class="topbar">
        <div style="display: flex; align-items: center; gap: 10px">
          <button
            v-if="canWrite"
            type="button"
            class="btn btn-primary btn-sm"
            :disabled="triggeringSync"
            @click="triggerFullSync"
          >
            <Play :size="13" />
            <span>{{ triggeringSync ? 'Triggering...' : 'Run Full Sync Pipeline' }}</span>
          </button>
        </div>

        <div style="display: flex; align-items: center; gap: 12px">
          <ThemeSwitcher />
          <span class="badge badge-neutral">
            {{ currentUser?.username }} ({{ currentUser?.role }})
          </span>
          <button type="button" class="btn btn-sm" title="Change Password" @click="showPwdModal = true">
            <KeyRound :size="14" />
          </button>
          <button type="button" class="btn btn-sm" title="Sign Out" @click="handleLogout">
            <LogOut :size="14" />
          </button>
        </div>
      </header>

      <main class="page-content">
        <router-view />
      </main>
    </div>

    <div v-if="showPwdModal" class="modal-backdrop" @click.self="showPwdModal = false">
      <div class="modal-panel" style="max-width: 420px">
        <div class="modal-header">
          <strong>Change Account Password</strong>
          <button class="btn btn-sm" @click="showPwdModal = false">Close</button>
        </div>
        <form @submit.prevent="submitPasswordChange">
          <div class="modal-body" style="display: flex; flex-direction: column; gap: 12px">
            <div class="form-field">
              <label>Current Password</label>
              <input v-model="curPassword" type="password" class="input" required />
            </div>
            <div class="form-field">
              <label>New Password (min 8 chars)</label>
              <input v-model="newPassword" type="password" class="input" minlength="8" required />
            </div>
          </div>
          <div class="modal-footer">
            <button type="button" class="btn" @click="showPwdModal = false">Cancel</button>
            <button type="submit" class="btn btn-primary">Update Password</button>
          </div>
        </form>
      </div>
    </div>
  </div>
</template>
