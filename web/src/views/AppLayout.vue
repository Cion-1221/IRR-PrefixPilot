<!-- // Copyright (c) 2026 Alan <alan.xiao@cionsiu.com> -->
<!-- // SPDX-License-Identifier: AGPL-3.0-only -->
<script setup lang="ts">
// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  Activity,
  ChevronDown,
  ClipboardList,
  Database,
  FileCode2,
  FileText,
  GitBranch,
  GitCompare,
  Globe,
  History,
  KeyRound,
  Layers,
  LogOut,
  Play,
  Server,
  Settings,
  Shield,
  Sliders,
  Tags,
  Users,
  X,
} from 'lucide-vue-next'
import ThemeSwitcher from '../components/ThemeSwitcher.vue'
import { useAuth } from '../composables/useAuth'
import { apiRequest } from '../api/client'
import { useTimezone } from '../composables/useTimezone'
import { useToast } from '../composables/useToast'

const route = useRoute()
const router = useRouter()
const { currentUser, canWrite, isAdmin, clearSession } = useAuth()
const { ensureTimezoneLoaded } = useTimezone()
const { notify } = useToast()

onMounted(() => {
  ensureTimezoneLoaded()
})

const triggeringSync = ref(false)
const showPwdModal = ref(false)
const curPassword = ref('')
const newPassword = ref('')
const routersExpanded = ref(true)
const systemExpanded = ref(true)

const routerSubItems = [
  { to: '/routers/logical-systems', label: 'Logical-Systems', icon: Layers },
  { to: '/routers/routing-instances', label: 'Routing-Instances', icon: GitBranch },
  { to: '/routers/communities', label: 'BGP Communities', icon: Tags },
  { to: '/routers/product-profiles', label: 'Product Profiles', icon: Sliders },
]

const systemSubItems = computed(() => {
  const items = [
    { to: '/system/settings', label: 'Hot Settings & Cron', icon: Sliders },
    { to: '/system/logs', label: 'Rotating Logs', icon: FileText },
    { to: '/system/audit', label: 'Audit Trail', icon: ClipboardList },
  ]
  if (isAdmin.value) {
    items.push({ to: '/system/users', label: 'RBAC Users', icon: Shield })
  }
  return items
})

const isRoutersRootActive = computed(() => route.path === '/routers')
const isRoutersSectionActive = computed(() => route.path === '/routers' || route.path.startsWith('/routers/'))
const isSystemSectionActive = computed(() => route.path === '/system' || route.path.startsWith('/system/'))

watch(
  () => route.path,
  (p) => {
    if (p.startsWith('/routers/')) {
      routersExpanded.value = true
    }
    if (p === '/system' || p.startsWith('/system/')) {
      systemExpanded.value = true
    }
  },
  { immediate: true }
)

const customerRoutingItems = [
  { to: '/customers', label: 'Customers', icon: Users },
  { to: '/irr', label: 'IRR Policies & Prefix Lists', icon: Globe },
  { to: '/peers', label: 'BGP Peer Templates', icon: FileCode2 },
]

const changeControlItems = [
  { to: '/diff-console', label: 'Diff & Approvals', icon: GitCompare },
  { to: '/router-history', label: 'Router History', icon: History },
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
        <div style="min-width: 0">
          <div style="font-weight: 700; color: #ffffff; font-size: 14.5px; letter-spacing: -0.01em">
            IRR PrefixPilot
          </div>
          <div style="font-size: 11.5px; color: #94a3b8">BGP &amp; IRR Automation</div>
        </div>
      </div>

      <nav class="sidebar-nav" aria-label="Primary Navigation">
        <div class="nav-section-label">Overview</div>
        <router-link to="/dashboard" class="nav-item">
          <Activity :size="16" />
          <span>Dashboard</span>
        </router-link>

        <div class="nav-section-label">Infrastructure</div>
        <div class="nav-parent-wrap">
          <div
            class="nav-parent-row"
            :class="{
              'parent-exact-active': isRoutersRootActive,
              'parent-has-active': isRoutersSectionActive,
            }"
          >
            <router-link to="/routers" class="nav-parent-link" @click="routersExpanded = true">
              <Server :size="16" />
              <span>Border Routers</span>
            </router-link>
            <button
              type="button"
              class="nav-chevron-btn"
              :title="routersExpanded ? 'Collapse router dictionaries' : 'Expand router dictionaries'"
              @click.stop="routersExpanded = !routersExpanded"
            >
              <ChevronDown
                :size="15"
                :style="{ transform: routersExpanded ? 'rotate(0deg)' : 'rotate(-90deg)', transition: 'transform 0.18s ease' }"
              />
            </button>
          </div>

          <div v-show="routersExpanded" class="nav-children">
            <router-link v-for="sub in routerSubItems" :key="sub.to" :to="sub.to" class="nav-subitem">
              <component :is="sub.icon" :size="14" />
              <span>{{ sub.label }}</span>
            </router-link>
          </div>
        </div>

        <div class="nav-section-label">Customer &amp; Routing</div>
        <router-link v-for="item in customerRoutingItems" :key="item.to" :to="item.to" class="nav-item">
          <component :is="item.icon" :size="16" />
          <span>{{ item.label }}</span>
        </router-link>

        <div class="nav-section-label">Change Control</div>
        <router-link v-for="item in changeControlItems" :key="item.to" :to="item.to" class="nav-item">
          <component :is="item.icon" :size="16" />
          <span>{{ item.label }}</span>
        </router-link>

        <div class="nav-section-label">Administration</div>
        <div class="nav-parent-wrap">
          <div
            class="nav-parent-row"
            :class="{
              'parent-has-active': isSystemSectionActive,
            }"
          >
            <router-link to="/system/settings" class="nav-parent-link" @click="systemExpanded = true">
              <Settings :size="16" />
              <span>System &amp; Logs</span>
            </router-link>
            <button
              type="button"
              class="nav-chevron-btn"
              :title="systemExpanded ? 'Collapse system menu' : 'Expand system menu'"
              @click.stop="systemExpanded = !systemExpanded"
            >
              <ChevronDown
                :size="15"
                :style="{ transform: systemExpanded ? 'rotate(0deg)' : 'rotate(-90deg)', transition: 'transform 0.18s ease' }"
              />
            </button>
          </div>

          <div v-show="systemExpanded" class="nav-children">
            <router-link v-for="sub in systemSubItems" :key="sub.to" :to="sub.to" class="nav-subitem">
              <component :is="sub.icon" :size="14" />
              <span>{{ sub.label }}</span>
            </router-link>
          </div>
        </div>
      </nav>

      <div class="sidebar-meta">
        <Database :size="13" />
        <span>Junos LSYS / VR · bgpq4 Engine</span>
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

        <div style="display: flex; align-items: center; gap: 10px">
          <ThemeSwitcher />
          <span class="badge badge-neutral">
            {{ currentUser?.username }} · {{ currentUser?.role }}
          </span>
          <button type="button" class="btn btn-icon" title="Change Password" @click="showPwdModal = true">
            <KeyRound :size="14" />
          </button>
          <button type="button" class="btn btn-icon" title="Sign Out" @click="handleLogout">
            <LogOut :size="14" />
          </button>
        </div>
      </header>

      <main class="page-content">
        <router-view />
      </main>

      <footer class="app-footer">
        <span>
          Copyright &copy; 2026 <a href="mailto:alan.xiao@cionsiu.com" style="font-weight: 600">Alan</a>. All rights reserved.
        </span>
        <span>IRR PrefixPilot &middot; BGP Prefix &amp; Routing Policy Automation</span>
      </footer>
    </div>

    <div v-if="showPwdModal" class="modal-backdrop" @click.self="showPwdModal = false">
      <div class="modal-panel modal-sm">
        <div class="modal-header">
          <div class="modal-title-group">
            <div class="modal-icon">
              <KeyRound :size="18" />
            </div>
            <div>
              <h3 class="modal-title">Change Account Password</h3>
              <p class="modal-subtitle">Update credentials for your current operator session</p>
            </div>
          </div>
          <button type="button" class="btn btn-icon" title="Close" @click="showPwdModal = false">
            <X :size="15" />
          </button>
        </div>
        <form @submit.prevent="submitPasswordChange">
          <div class="modal-body">
            <div class="form-section">
              <div class="form-field">
                <label><span>Current Password <span class="req">*</span></span></label>
                <input v-model="curPassword" type="password" class="input" autocomplete="current-password" required />
              </div>
              <div class="form-field">
                <label><span>New Password <span class="req">*</span></span></label>
                <input
                  v-model="newPassword"
                  type="password"
                  class="input"
                  minlength="8"
                  autocomplete="new-password"
                  required
                />
                <span class="field-hint">Minimum 8 characters required.</span>
              </div>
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
