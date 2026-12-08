<!-- // Copyright (c) 2026 Alan <alan.xiao@cionsiu.com> -->
<!-- // SPDX-License-Identifier: AGPL-3.0-only -->
<script setup lang="ts">
// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  Activity,
  CalendarClock,
  ChevronRight,
  ClipboardList,
  FileText,
  Pencil,
  Plus,
  RefreshCw,
  Save,
  Search,
  Shield,
  Sliders,
  Trash2,
  Wifi,
  X,
} from 'lucide-vue-next'
import PaginationBar from '../components/PaginationBar.vue'
import SearchableSelect from '../components/SearchableSelect.vue'
import { apiRequest } from '../api/client'
import { useAuth } from '../composables/useAuth'
import { useTimezone } from '../composables/useTimezone'
import { useToast } from '../composables/useToast'

const route = useRoute()
const router = useRouter()
const { currentUser, isAdmin } = useAuth()
const { formatDateTime, setSystemTimezone } = useTimezone()
const { notify } = useToast()

type SysTab = 'settings' | 'logs' | 'audit' | 'users'
const tabRouteMap: Record<SysTab, string> = {
  settings: '/system/settings',
  logs: '/system/logs',
  audit: '/system/audit',
  users: '/system/users',
}

const activeTab = ref<SysTab>((route.meta.tab as SysTab) || 'settings')
const customers = ref<any[]>([])

// Settings & Pipeline Run History state
const settingsMap = ref<Record<string, string>>({})
const schedulerStatus = ref<any>(null)
const nextRunsPreview = ref<string[]>([])
const savingSettings = ref(false)
const testingIRRd = ref(false)

const pipelineRuns = ref<any[]>([])
const runSearch = ref('')
const runTriggerFilter = ref<'' | 'scheduled' | 'manual'>('')
const runPage = ref(1)
const runPageSize = ref(10)

// Rotating Logs state (Searchable Customer dropdown + Level + Keyword + Pagination)
const logType = ref<'peer-sync' | 'system'>('peer-sync')
const logCustomerCode = ref<string>('')
const logLevelFilter = ref<string>('')
const logKeyword = ref('')
const logEntries = ref<any[]>([])
const logPage = ref(1)
const logPageSize = ref(20)

// Audit Trail state (Search + Role filter + Pagination)
const auditLogs = ref<any[]>([])
const auditSearch = ref('')
const auditRoleFilter = ref('')
const auditPage = ref(1)
const auditPageSize = ref(20)

// RBAC Users state (Search + Role/Status filter + Pagination + Create/Edit/Delete)
const users = ref<any[]>([])
const userSearch = ref('')
const userRoleFilter = ref('')
const userStatusFilter = ref('')
const userPage = ref(1)
const userPageSize = ref(20)
const showUserModal = ref(false)
const editingUser = ref<any | null>(null)
const userForm = ref({ username: '', password: '', role: 'operator', enabled: true })

const pageMeta = computed(() => {
  switch (activeTab.value) {
    case 'logs':
      return {
        crumb: 'Rotating Logs',
        title: 'Rotating Operational Logs',
        subtitle:
          'Search and paginate daily rotating peer-sync.log and system.log structured JSON archives across customers and routers',
      }
    case 'audit':
      return {
        crumb: 'Audit Trail',
        title: 'Operator Audit Trail',
        subtitle: 'Immutable audit history of authentication, configuration changes, approvals, and NETCONF pushes',
      }
    case 'users':
      return {
        crumb: 'RBAC Users',
        title: 'RBAC User Accounts',
        subtitle: 'Manage Administrator, Operator, and Read-Only Viewer platform accounts',
      }
    default:
      return {
        crumb: 'Hot Settings & Cron',
        title: 'Hot Settings, Concurrency & Cron History',
        subtitle:
          'Dynamically configure Cron schedules, Public vs Self-Hosted IRRd worker pools, NETCONF Source IP, and verify every scheduled pipeline execution',
      }
  }
})

function switchTab(tab: SysTab) {
  activeTab.value = tab
  if (route.path !== tabRouteMap[tab]) {
    router.push(tabRouteMap[tab])
  }
}

watch(
  () => route.meta.tab,
  (newTab) => {
    if (!newTab) return
    const t = newTab as SysTab
    activeTab.value = t
    if (t === 'settings') loadPipelineRuns()
    else if (t === 'logs') loadLogs()
    else if (t === 'audit') loadAudit()
    else if (t === 'users') loadUsers()
  }
)

watch([runSearch, runTriggerFilter], () => {
  runPage.value = 1
})
watch([logCustomerCode, logLevelFilter, logKeyword, logType], () => {
  logPage.value = 1
})
watch([auditSearch, auditRoleFilter], () => {
  auditPage.value = 1
})
watch([userSearch, userRoleFilter, userStatusFilter], () => {
  userPage.value = 1
})

function slicePage<T>(list: T[], p: number, sz: number): T[] {
  const start = (Math.max(1, p) - 1) * sz
  return list.slice(start, start + sz)
}

const filteredPipelineRuns = computed(() => {
  const kw = runSearch.value.trim().toLowerCase()
  return pipelineRuns.value.filter((r) => {
    if (runTriggerFilter.value === 'scheduled' && r.trigger_type !== 'scheduled') return false
    if (runTriggerFilter.value === 'manual' && r.trigger_type === 'scheduled') return false
    if (kw) {
      const hay = `#${r.id} ${r.trace_id || ''} ${r.trigger_type || ''} ${r.status || ''} ${r.summary || ''}`.toLowerCase()
      if (!hay.includes(kw)) return false
    }
    return true
  })
})
const pagedPipelineRuns = computed(() => slicePage(filteredPipelineRuns.value, runPage.value, runPageSize.value))

const customerLogOptions = computed(() => [
  { value: '', label: `All Customers (${customers.value.length})` },
  ...customers.value.map((c) => {
    const list = Array.isArray(c.asns) && c.asns.length > 0 ? c.asns : [{ asn: c.asn }]
    const sub = list.length > 1 ? `${list.length} ASNs: ${list.map((a: any) => `AS${a.asn}`).join(', ')}` : `AS${c.asn}`
    return {
      value: c.customer_code,
      label: `${c.customer_code} — ${c.customer_name}`,
      sublabel: sub,
      keywords: list.map((a: any) => `AS${a.asn} ${a.asn}`).join(' '),
    }
  }),
])

const filteredLogs = computed(() => {
  const kw = logKeyword.value.trim().toLowerCase()
  return logEntries.value.filter((e) => {
    if (logLevelFilter.value && e.level !== logLevelFilter.value) return false
    if (kw && !JSON.stringify(e).toLowerCase().includes(kw)) return false
    return true
  })
})
const pagedLogs = computed(() => slicePage(filteredLogs.value, logPage.value, logPageSize.value))

function extractLogContextPairs(entry: Record<string, any>): Array<{ key: string; val: string }> {
  const omit = new Set(['time', 'level', 'msg'])
  const priorityOrder = ['trace_id', 'cust', 'policy', 'router', 'lsys', 'vr', 'pl_name', 'af', 'target', 'status', 'duration_ms', 'detail', 'error', 'summary']
  const out: Array<{ key: string; val: string }> = []
  const used = new Set<string>()
  for (const k of priorityOrder) {
    if (entry[k] !== undefined && entry[k] !== null && entry[k] !== '') {
      out.push({ key: k, val: String(entry[k]) })
      used.add(k)
    }
  }
  for (const [k, v] of Object.entries(entry || {})) {
    if (omit.has(k) || used.has(k) || v === undefined || v === null || v === '') continue
    out.push({ key: k, val: typeof v === 'object' ? JSON.stringify(v) : String(v) })
  }
  return out
}

const filteredAuditLogs = computed(() => {
  const kw = auditSearch.value.trim().toLowerCase()
  return auditLogs.value.filter((a) => {
    if (auditRoleFilter.value && a.role !== auditRoleFilter.value) return false
    if (kw) {
      const hay = `${a.username || ''} ${a.role || ''} ${a.action || ''} ${a.client_ip || ''} ${a.detail || ''}`.toLowerCase()
      if (!hay.includes(kw)) return false
    }
    return true
  })
})
const pagedAuditLogs = computed(() => slicePage(filteredAuditLogs.value, auditPage.value, auditPageSize.value))

const filteredUsers = computed(() => {
  const kw = userSearch.value.trim().toLowerCase()
  return users.value.filter((u) => {
    if (userRoleFilter.value && u.role !== userRoleFilter.value) return false
    if (userStatusFilter.value === 'enabled' && !u.enabled) return false
    if (userStatusFilter.value === 'disabled' && u.enabled) return false
    if (kw && !`${u.username} ${u.role}`.toLowerCase().includes(kw)) return false
    return true
  })
})
const pagedUsers = computed(() => slicePage(filteredUsers.value, userPage.value, userPageSize.value))

const cronPresets = [
  { label: 'Every Hour', expr: '0 * * * *' },
  { label: 'Every 2 Hours', expr: '0 */2 * * *' },
  { label: 'Every 4 Hours', expr: '0 */4 * * *' },
  { label: 'Daily 03:00', expr: '0 3 * * *' },
  { label: 'Daily 03:30', expr: '30 3 * * *' },
]

const pinnedTimezones = [
  'UTC',
  'Asia/Hong_Kong',
  'Asia/Shanghai',
  'Asia/Taipei',
  'Asia/Macau',
  'Asia/Singapore',
  'Asia/Tokyo',
  'Asia/Seoul',
  'Asia/Bangkok',
  'Asia/Jakarta',
  'Asia/Kuala_Lumpur',
  'Asia/Kolkata',
  'Asia/Dubai',
  'Europe/London',
  'Europe/Frankfurt',
  'Europe/Amsterdam',
  'Europe/Paris',
  'Europe/Zurich',
  'America/New_York',
  'America/Chicago',
  'America/Denver',
  'America/Los_Angeles',
  'America/Toronto',
  'America/Sao_Paulo',
  'Australia/Sydney',
  'Pacific/Auckland',
]

function getTimezoneOffsetLabel(tz: string): string {
  try {
    const parts = new Intl.DateTimeFormat('en-US', {
      timeZone: tz,
      timeZoneName: 'shortOffset',
    }).formatToParts(new Date())
    const offset = parts.find((p) => p.type === 'timeZoneName')?.value || ''
    return offset.replace('GMT', 'UTC')
  } catch {
    return ''
  }
}

const allTimezoneList = (() => {
  const seen = new Set<string>()
  const ordered: string[] = []
  for (const tz of pinnedTimezones) {
    if (!seen.has(tz)) {
      seen.add(tz)
      ordered.push(tz)
    }
  }
  try {
    const supported: string[] = (Intl as any).supportedValuesOf?.('timeZone') || []
    for (const tz of supported) {
      if (!seen.has(tz)) {
        seen.add(tz)
        ordered.push(tz)
      }
    }
  } catch {
    // Fallback to pinnedTimezones on older runtimes
  }
  return ordered.map((tz) => {
    const off = getTimezoneOffsetLabel(tz)
    return {
      value: tz,
      label: off ? `${tz} (${off})` : tz,
      keywords: `${tz} ${off}`,
    }
  })
})()

const timezoneOptions = computed(() => {
  const cur = (settingsMap.value.sync_timezone || '').trim()
  if (cur && !allTimezoneList.some((item) => item.value === cur)) {
    return [{ value: cur, label: cur }, ...allTimezoneList]
  }
  return allTimezoneList
})

async function loadSettings() {
  const [res, custList] = await Promise.all([
    apiRequest<{ settings: any[]; scheduler: any }>('/settings'),
    apiRequest<any[]>('/customers'),
  ])
  customers.value = custList || []
  schedulerStatus.value = res.scheduler || null
  const map: Record<string, string> = {}
  for (const item of res.settings || []) {
    map[item.setting_key] = item.setting_value == null ? '' : String(item.setting_value)
  }
  if (!map.irr_private_worker_concurrency) {
    map.irr_private_worker_concurrency = '24'
  }
  settingsMap.value = map
  setSystemTimezone(res.scheduler?.timezone || map.sync_timezone)
  await previewCron()
}

async function loadPipelineRuns() {
  pipelineRuns.value = (await apiRequest<any[]>('/scheduler/runs?limit=300')) || []
}

async function previewCron() {
  try {
    const res = await apiRequest<{ next_runs: string[] }>('/settings/cron-preview', {
      method: 'POST',
      body: JSON.stringify({
        cron_expr: settingsMap.value.sync_cron_expr || '0 */2 * * *',
        timezone: settingsMap.value.sync_timezone || 'Asia/Hong_Kong',
      }),
    })
    nextRunsPreview.value = res.next_runs || []
  } catch (err: any) {
    nextRunsPreview.value = [`Invalid Cron/Timezone: ${err.message}`]
  }
}

async function saveSettings() {
  savingSettings.value = true
  try {
    const normalizedPayload: Record<string, string> = {}
    for (const [k, v] of Object.entries(settingsMap.value)) {
      normalizedPayload[k] = v == null ? '' : String(v)
    }
    const res = await apiRequest<{ scheduler: any }>('/settings', {
      method: 'PUT',
      body: JSON.stringify(normalizedPayload),
    })
    settingsMap.value = normalizedPayload
    schedulerStatus.value = res.scheduler || schedulerStatus.value
    setSystemTimezone(res.scheduler?.timezone || normalizedPayload.sync_timezone)
    notify('Dynamic settings hot-reloaded without service restart.', 'success')
    await previewCron()
  } catch (err: any) {
    notify(err.message, 'error')
  } finally {
    savingSettings.value = false
  }
}

async function testIRRd() {
  testingIRRd.value = true
  try {
    const res = await apiRequest<{ message: string }>('/settings/test-irrd', {
      method: 'POST',
      body: JSON.stringify({ irr_server_host: (settingsMap.value.irr_server_host || '').trim() }),
    })
    notify(res.message, 'success')
  } catch (err: any) {
    notify(err.message, 'error')
  } finally {
    testingIRRd.value = false
  }
}

async function loadLogs() {
  const combined = [logCustomerCode.value, logKeyword.value.trim()].filter(Boolean).join(' ')
  const q = encodeURIComponent(combined)
  logEntries.value = (await apiRequest<any[]>(`/logs?type=${logType.value}&limit=1000&q=${q}`)) || []
}

async function loadAudit() {
  const q = encodeURIComponent(auditSearch.value.trim())
  auditLogs.value = (await apiRequest<any[]>(`/audit-logs?limit=1000&q=${q}`)) || []
}

async function loadUsers() {
  if (!isAdmin.value) return
  users.value = (await apiRequest<any[]>('/users')) || []
}

function openCreateUserModal() {
  editingUser.value = null
  userForm.value = { username: '', password: '', role: 'operator', enabled: true }
  showUserModal.value = true
}

function openEditUserModal(u: any) {
  editingUser.value = u
  userForm.value = {
    username: u.username,
    password: '',
    role: u.role || 'operator',
    enabled: Boolean(u.enabled),
  }
  showUserModal.value = true
}

async function saveUser() {
  try {
    if (editingUser.value) {
      await apiRequest(`/users/${editingUser.value.id}`, {
        method: 'PUT',
        body: JSON.stringify({
          role: userForm.value.role,
          password: userForm.value.password,
          enabled: userForm.value.enabled,
        }),
      })
      notify(`User "${editingUser.value.username}" updated.`, 'success')
    } else {
      await apiRequest('/users', {
        method: 'POST',
        body: JSON.stringify(userForm.value),
      })
      notify(`User account "${userForm.value.username}" created.`, 'success')
    }
    showUserModal.value = false
    await loadUsers()
  } catch (err: any) {
    notify(err.message, 'error')
  }
}

async function deleteUserAccount(u: any) {
  if (u.id === currentUser.value?.id) {
    notify('Cannot delete your own currently signed-in account.', 'error')
    return
  }
  if (!confirm(`Delete RBAC user account "${u.username}" (${u.role})?`)) return
  try {
    await apiRequest(`/users/${u.id}`, { method: 'DELETE' })
    notify(`User "${u.username}" deleted.`, 'success')
    await loadUsers()
  } catch (err: any) {
    notify(err.message, 'error')
  }
}

function formatDuration(ms?: number): string {
  if (!ms || ms <= 0) return '< 1 ms'
  if (ms < 1000) return `${ms} ms`
  return `${(ms / 1000).toFixed(2)} s`
}

onMounted(() => {
  loadSettings()
  loadPipelineRuns()
  loadLogs()
  if (activeTab.value === 'audit') loadAudit()
  if (activeTab.value === 'users') loadUsers()
})
</script>

<template>
  <div class="page-stack">
    <div class="page-header">
      <div>
        <div class="breadcrumb">
          <router-link to="/system/settings">System &amp; Logs</router-link>
          <ChevronRight :size="13" />
          <span>{{ pageMeta.crumb }}</span>
        </div>
        <h2 class="page-title">{{ pageMeta.title }}</h2>
        <p class="page-subtitle">{{ pageMeta.subtitle }}</p>
      </div>

      <div style="display: flex; gap: 8px; align-items: center; flex-wrap: wrap">
        <button
          v-if="activeTab === 'settings' && isAdmin"
          type="button"
          class="btn btn-primary"
          :disabled="savingSettings"
          @click="saveSettings"
        >
          <Save :size="15" />
          <span>{{ savingSettings ? 'Applying...' : 'Save & Hot-Reload Settings' }}</span>
        </button>
        <button
          v-else-if="activeTab === 'users' && isAdmin"
          type="button"
          class="btn btn-primary"
          @click="openCreateUserModal"
        >
          <Plus :size="15" />
          <span>New User Account</span>
        </button>
      </div>
    </div>

    <!-- SUB-NAVIGATION BAR -->
    <div class="filter-bar">
      <div class="tabs" style="flex-wrap: wrap">
        <button class="tab-btn" :class="{ active: activeTab === 'settings' }" @click="switchTab('settings')">
          <Sliders :size="14" />
          <span>Hot Settings &amp; Cron</span>
        </button>
        <button class="tab-btn" :class="{ active: activeTab === 'logs' }" @click="switchTab('logs')">
          <FileText :size="14" />
          <span>Rotating Logs</span>
        </button>
        <button class="tab-btn" :class="{ active: activeTab === 'audit' }" @click="switchTab('audit')">
          <ClipboardList :size="14" />
          <span>Audit Trail</span>
        </button>
        <button
          v-if="isAdmin"
          class="tab-btn"
          :class="{ active: activeTab === 'users' }"
          @click="switchTab('users')"
        >
          <Shield :size="14" />
          <span>RBAC Users</span>
        </button>
      </div>
    </div>

    <!-- TAB 1: DYNAMIC SETTINGS + PERSISTENT CRON EXECUTION HISTORY -->
    <template v-if="activeTab === 'settings'">
      <div class="card">
        <form @submit.prevent="saveSettings" style="display: flex; flex-direction: column; gap: 18px">
          <div class="form-section">
            <div class="form-section-head">
              <span class="form-section-title">1. Synchronization Schedule &amp; Autonomous Master Switch</span>
            </div>

            <div class="form-row-3">
              <div class="form-field">
                <label><span>Sync Pipeline Cron Expression</span></label>
                <input v-model="settingsMap.sync_cron_expr" class="input mono" @input="previewCron" />
                <div style="display: flex; gap: 6px; flex-wrap: wrap; margin-top: 4px">
                  <button
                    v-for="pr in cronPresets"
                    :key="pr.expr"
                    type="button"
                    class="btn btn-xs"
                    @click="settingsMap.sync_cron_expr = pr.expr; previewCron()"
                  >
                    {{ pr.label }}
                  </button>
                </div>
              </div>

              <div class="form-field">
                <label><span>Schedule Timezone (IANA)</span></label>
                <SearchableSelect
                  v-model="settingsMap.sync_timezone"
                  :options="timezoneOptions"
                  mono
                  placeholder="Select IANA Timezone..."
                  search-placeholder="Search city, region, or UTC offset..."
                  @change="previewCron"
                />
                <span class="field-hint">Select from standard IANA timezones (with live UTC offset).</span>
              </div>

              <div class="form-field">
                <label><span>Global Auto-Apply Master Switch</span></label>
                <select v-model="settingsMap.global_auto_apply_enabled" class="select">
                  <option value="true">Enabled (Normal Autonomous Operation)</option>
                  <option value="false">Paused (Maintenance Window)</option>
                </select>
                <span class="field-hint">Pauses autonomous NETCONF pushes across all <code>auto_apply</code> peers.</span>
              </div>
            </div>

            <div class="card" style="background: var(--bg-surface); padding: 12px 16px">
              <div style="display: flex; align-items: center; gap: 8px; font-weight: 600; font-size: 12.5px; margin-bottom: 6px">
                <CalendarClock :size="15" />
                <span>Next 5 Scheduled Execution Times</span>
              </div>
              <div class="mono" style="display: flex; gap: 16px; flex-wrap: wrap; font-size: 12px; color: var(--text-secondary)">
                <span v-for="(ts, idx) in nextRunsPreview" :key="idx">{{ idx + 1 }}. {{ ts }}</span>
              </div>
            </div>
          </div>

          <div class="form-section">
            <div class="form-section-head">
              <span class="form-section-title">2. Global IRRd Server &amp; Dual-Tier bgpq4 Concurrency</span>
              <span class="form-section-desc">Independent per-host semaphores for Public vs Self-Hosted IRRd at 1,000–2,000 AS-SET scale</span>
            </div>

            <div class="form-row-3">
              <div class="form-field">
                <label>
                  <span>IRRd Server (bgpq4 -h)</span>
                  <button
                    type="button"
                    class="label-link"
                    :disabled="testingIRRd"
                    @click="testIRRd"
                  >
                    <Wifi :size="11" style="vertical-align: -1px; margin-right: 3px" />
                    <span>{{ testingIRRd ? 'Testing...' : 'Test IRRd' }}</span>
                  </button>
                </label>
                <input
                  v-model="settingsMap.irr_server_host"
                  class="input mono"
                  placeholder="Blank = rr.ntt.net:43 (or e.g. 10.20.1.50:43)"
                />
                <span class="field-hint">Global IRRd host[:port] used unless overridden per IRR policy.</span>
              </div>

              <div class="form-field">
                <label><span>Default IPv4 Max Mask (-4 -m)</span></label>
                <input
                  v-model="settingsMap.irr_max_mask_v4"
                  type="number"
                  min="1"
                  max="32"
                  class="input mono"
                  placeholder="24"
                />
                <span class="field-hint">Valid range 1–32 (standard <code>/24</code>).</span>
              </div>

              <div class="form-field">
                <label><span>Default IPv6 Max Mask (-6 -m)</span></label>
                <input
                  v-model="settingsMap.irr_max_mask_v6"
                  type="number"
                  min="1"
                  max="128"
                  class="input mono"
                  placeholder="48"
                />
                <span class="field-hint">Valid range 1–128 (standard <code>/48</code>).</span>
              </div>
            </div>

            <div class="form-row-2">
              <div class="form-field">
                <label><span>Public IRRd Max Concurrency</span></label>
                <input
                  v-model="settingsMap.irr_worker_concurrency"
                  type="number"
                  min="1"
                  max="64"
                  class="input mono"
                />
                <span class="field-hint">
                  Per public registry (<code>rr.ntt.net</code>, <code>whois.radb.net</code>); recommended <strong>4–8</strong> to avoid TCP rate-limits.
                </span>
              </div>
              <div class="form-field">
                <label><span>Self-Hosted / Private IRRd Max Concurrency</span></label>
                <input
                  v-model="settingsMap.irr_private_worker_concurrency"
                  type="number"
                  min="1"
                  max="128"
                  class="input mono"
                />
                <span class="field-hint">
                  Per internal IRRd (<code>10.x.x.x</code> or custom host); recommended <strong>16–64</strong> for 1K–2K AS-SETs.
                </span>
              </div>
            </div>

            <div class="form-row-2">
              <div class="form-field">
                <label><span>bgpq4 Command Timeout (Sec)</span></label>
                <input v-model="settingsMap.irr_cmd_timeout_sec" type="number" min="5" class="input mono" />
                <span class="field-hint">Recommended <strong>60–90s</strong> when resolving 40K–50K prefix AS-SETs.</span>
              </div>
              <div class="form-field">
                <label><span>Retained bgpq4 Revisions (N)</span></label>
                <input v-model="settingsMap.irr_keep_revisions" type="number" min="1" class="input mono" />
                <span class="field-hint">Change-only SHA-256 revisions archived per IRR policy &amp; address family.</span>
              </div>
            </div>
          </div>

          <div class="form-section">
            <div class="form-section-head">
              <span class="form-section-title">3. Router NETCONF Transport, Retention &amp; Webhook</span>
            </div>

            <div class="form-row-3">
              <div class="form-field">
                <label><span>Default Router Source / Loopback IP</span></label>
                <input
                  v-model="settingsMap.router_default_source_ip"
                  class="input mono"
                  placeholder="Blank = OS route default"
                />
                <span class="field-hint">Local source IP bound for SSH NETCONF sessions.</span>
              </div>
              <div class="form-field">
                <label><span>Max Prefix Lines per Commit</span></label>
                <input v-model="settingsMap.router_max_lines_per_commit" type="number" class="input mono" />
              </div>
              <div class="form-field">
                <label><span>Retained Router Revisions (M)</span></label>
                <input v-model="settingsMap.router_keep_revisions" type="number" class="input mono" />
              </div>
            </div>

            <div class="form-row-3">
              <div class="form-field">
                <label><span>Daily Log Retention (Days)</span></label>
                <input v-model="settingsMap.log_retention_days" type="number" class="input mono" />
              </div>
              <div class="form-field">
                <label><span>Gzip Rotated Daily Logs</span></label>
                <select v-model="settingsMap.log_compress_enabled" class="select">
                  <option value="true">Enabled (.log.YYYY-MM-DD.gz)</option>
                  <option value="false">Disabled (.log.YYYY-MM-DD)</option>
                </select>
              </div>
              <div class="form-field">
                <label><span>Alert / Approval Webhook URL</span></label>
                <input v-model="settingsMap.webhook_notify_url" class="input mono" placeholder="https://..." />
              </div>
            </div>
          </div>

          <div v-if="isAdmin" style="display: flex; justify-content: flex-end">
            <button type="submit" class="btn btn-primary" :disabled="savingSettings">
              <Save :size="15" />
              <span>{{ savingSettings ? 'Applying...' : 'Save & Hot-Reload Settings' }}</span>
            </button>
          </div>
        </form>
      </div>

      <!-- PERSISTENT CRON & MANUAL PIPELINE EXECUTION HISTORY -->
      <div id="pipeline-runs" class="card">
        <div class="card-header-bar">
          <div class="card-title-block">
            <div style="display: flex; align-items: center; gap: 8px">
              <Activity :size="16" style="color: var(--accent)" />
              <strong>Scheduled Cron &amp; Manual Pipeline Execution History</strong>
            </div>
            <p>
              Persistent execution audit of every scheduled Cron tick and manual pipeline run — verifies whether overnight scheduled tasks ran and how many IRR policy snapshots changed vs stayed identical
            </p>
          </div>

          <div style="display: flex; gap: 8px; align-items: center; flex-wrap: wrap">
            <div class="search-input-wrap" style="width: 240px">
              <Search :size="14" class="search-icon" />
              <input
                v-model="runSearch"
                class="input input-sm"
                placeholder="Search trace_id, summary..."
              />
            </div>
            <select v-model="runTriggerFilter" class="select select-sm" style="width: auto">
              <option value="">All Triggers</option>
              <option value="scheduled">Scheduled Cron Only</option>
              <option value="manual">Manual Triggers Only</option>
            </select>
            <button class="btn btn-sm" @click="loadPipelineRuns">
              <RefreshCw :size="13" />
              <span>Refresh</span>
            </button>
          </div>
        </div>

        <div class="table-wrap">
          <table class="data-table">
            <thead>
              <tr>
                <th>Run #</th>
                <th>Trigger</th>
                <th>Started At</th>
                <th>Duration</th>
                <th>IRR Queries</th>
                <th>IRR Snapshots</th>
                <th>Peers</th>
                <th>Status</th>
              </tr>
            </thead>
            <tbody>
              <tr v-if="!pagedPipelineRuns.length">
                <td colspan="8" class="empty-cell">
                  No pipeline executions recorded yet. Click <strong>Run Full Sync Pipeline</strong> in the top bar or wait for the next Cron tick.
                </td>
              </tr>
              <tr v-for="r in pagedPipelineRuns" :key="r.id">
                <td class="mono" :title="`Trace ID: ${r.trace_id}`">#{{ r.id }}</td>
                <td>
                  <span
                    class="badge mono"
                    :class="r.trigger_type === 'scheduled' ? 'badge-info' : 'badge-neutral'"
                  >
                    {{ r.trigger_type }}
                  </span>
                </td>
                <td class="mono" style="font-size: 12px; white-space: nowrap">
                  {{ formatDateTime(r.started_at) }}
                </td>
                <td class="mono" style="white-space: nowrap">{{ formatDuration(r.duration_ms) }}</td>
                <td class="mono" style="font-size: 12px; white-space: nowrap">
                  <span>{{ r.customers_total }} custs</span>
                  <span style="color: var(--text-muted)">
                    ({{ r.unique_queries }}/{{ r.jobs_total }} bgpq4)
                  </span>
                </td>
                <td class="mono" style="font-size: 12px; white-space: nowrap">
                  <span style="color: var(--success)">+{{ r.snapshots_changed }} new vN</span>
                  &middot;
                  <span style="color: var(--text-secondary)">{{ r.snapshots_unchanged }} unchanged</span>
                  <template v-if="r.snapshots_blocked > 0">
                    &middot;
                    <span style="color: var(--warning)">{{ r.snapshots_blocked }} blocked</span>
                  </template>
                </td>
                <td class="mono" style="font-size: 12px; white-space: nowrap">
                  {{ r.peers_in_sync }} sync / {{ r.peers_auto_applied }} auto / {{ r.peers_pending }} pend
                </td>
                <td>
                  <span
                    class="badge"
                    :class="
                      r.status === 'succeeded'
                        ? 'badge-success'
                        : r.status === 'failed'
                          ? 'badge-danger'
                          : 'badge-info'
                    "
                    :title="r.summary"
                  >
                    {{ r.status }}
                  </span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <PaginationBar
          v-model:page="runPage"
          v-model:page-size="runPageSize"
          :total-items="filteredPipelineRuns.length"
          item-label="pipeline runs"
        />
      </div>
    </template>

    <!-- TAB 2: ROTATING LOGS (STRUCTURED ATTRIBUTE CHIPS + SEARCH + PAGINATION) -->
    <div v-if="activeTab === 'logs'" class="card">
      <div class="filter-bar" style="margin-bottom: 14px; background: var(--bg-subtle)">
        <div class="tabs">
          <button class="tab-btn" :class="{ active: logType === 'peer-sync' }" @click="logType = 'peer-sync'; loadLogs()">
            peer-sync.log
          </button>
          <button class="tab-btn" :class="{ active: logType === 'system' }" @click="logType = 'system'; loadLogs()">
            system.log
          </button>
        </div>

        <div class="filter-group">
          <span class="filter-label">Customer:</span>
          <SearchableSelect
            v-model="logCustomerCode"
            :options="customerLogOptions"
            size="sm"
            min-width="220px"
            search-placeholder="Search customer..."
            @change="loadLogs"
          />
        </div>

        <select v-model="logLevelFilter" class="select select-sm" style="width: auto">
          <option value="">All Levels</option>
          <option value="INFO">INFO</option>
          <option value="WARN">WARN</option>
          <option value="ERROR">ERROR</option>
        </select>

        <div class="search-input-wrap" style="flex: 1; max-width: 280px">
          <Search :size="14" class="search-icon" />
          <input
            v-model="logKeyword"
            class="input input-sm"
            placeholder="Search trace_id, router, PL..."
            @keyup.enter="loadLogs"
          />
        </div>
        <button class="btn btn-sm" @click="loadLogs">
          <RefreshCw :size="13" />
          <span>Query Server</span>
        </button>
      </div>

      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th>Timestamp</th>
              <th>Level</th>
              <th>Message / Event</th>
              <th>Structured Context</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="!pagedLogs.length">
              <td colspan="4" class="empty-cell">No matching log entries.</td>
            </tr>
            <tr v-for="(e, idx) in pagedLogs" :key="idx">
              <td class="mono" style="font-size: 12px; white-space: nowrap">{{ formatDateTime(e.time) }}</td>
              <td>
                <span
                  class="badge"
                  :class="e.level === 'ERROR' ? 'badge-danger' : e.level === 'WARN' ? 'badge-warning' : 'badge-info'"
                >
                  {{ e.level }}
                </span>
              </td>
              <td class="mono" style="white-space: nowrap"><strong>{{ e.msg }}</strong></td>
              <td>
                <div class="kv-chips mono">
                  <span v-for="pair in extractLogContextPairs(e)" :key="pair.key" class="kv-chip">
                    <span class="kv-chip-key">{{ pair.key }}=</span>
                    <span>{{ pair.val }}</span>
                  </span>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <PaginationBar
        v-model:page="logPage"
        v-model:page-size="logPageSize"
        :total-items="filteredLogs.length"
        item-label="log entries"
      />
    </div>

    <!-- TAB 3: AUDIT TRAIL (SEARCH + ROLE FILTER + PAGINATION) -->
    <div v-if="activeTab === 'audit'" class="card">
      <div class="filter-bar" style="margin-bottom: 14px; background: var(--bg-subtle)">
        <div class="search-input-wrap" style="flex: 1; max-width: 340px">
          <Search :size="14" class="search-icon" />
          <input
            v-model="auditSearch"
            class="input input-sm"
            placeholder="Search user, action, client IP, or detail..."
            @keyup.enter="loadAudit"
          />
        </div>
        <select v-model="auditRoleFilter" class="select select-sm" style="width: auto">
          <option value="">All Roles</option>
          <option value="admin">admin</option>
          <option value="operator">operator</option>
          <option value="viewer">viewer</option>
        </select>
        <button class="btn btn-sm" @click="loadAudit">
          <RefreshCw :size="13" />
          <span>Refresh</span>
        </button>
      </div>

      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th>Time</th>
              <th>User</th>
              <th>Role</th>
              <th>Action</th>
              <th>Client IP</th>
              <th>Result</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="!pagedAuditLogs.length">
              <td colspan="6" class="empty-cell">No audit trail records match your filter.</td>
            </tr>
            <tr v-for="a in pagedAuditLogs" :key="a.id">
              <td class="mono" style="font-size: 12px; white-space: nowrap">{{ formatDateTime(a.created_at) }}</td>
              <td><strong>{{ a.username }}</strong></td>
              <td><span class="badge badge-neutral">{{ a.role }}</span></td>
              <td class="mono">{{ a.action }}</td>
              <td class="mono">{{ a.client_ip }}</td>
              <td>{{ a.detail }}</td>
            </tr>
          </tbody>
        </table>
      </div>

      <PaginationBar
        v-model:page="auditPage"
        v-model:page-size="auditPageSize"
        :total-items="filteredAuditLogs.length"
        item-label="audit records"
      />
    </div>

    <!-- TAB 4: RBAC USERS (SEARCH + FILTERS + EDIT/DELETE + PAGINATION) -->
    <div v-if="activeTab === 'users' && isAdmin" class="card">
      <div class="filter-bar" style="margin-bottom: 14px; background: var(--bg-subtle)">
        <div class="search-input-wrap" style="flex: 1; max-width: 280px">
          <Search :size="14" class="search-icon" />
          <input v-model="userSearch" class="input input-sm" placeholder="Search username or role..." />
        </div>
        <select v-model="userRoleFilter" class="select select-sm" style="width: auto">
          <option value="">All Roles</option>
          <option value="admin">admin</option>
          <option value="operator">operator</option>
          <option value="viewer">viewer</option>
        </select>
        <select v-model="userStatusFilter" class="select select-sm" style="width: auto">
          <option value="">All Statuses</option>
          <option value="enabled">Enabled</option>
          <option value="disabled">Disabled</option>
        </select>
        <button class="btn btn-sm" @click="loadUsers">
          <RefreshCw :size="13" />
          <span>Refresh</span>
        </button>
      </div>

      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th>ID</th>
              <th>Username</th>
              <th>Role</th>
              <th>Status</th>
              <th>Last Login</th>
              <th class="col-actions">Actions</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="!pagedUsers.length">
              <td colspan="6" class="empty-cell">No RBAC accounts match your filter.</td>
            </tr>
            <tr v-for="u in pagedUsers" :key="u.id">
              <td class="mono">#{{ u.id }}</td>
              <td>
                <div class="cell-row">
                  <strong>{{ u.username }}</strong>
                  <span v-if="u.id === currentUser?.id" class="badge badge-neutral">You</span>
                </div>
              </td>
              <td>
                <span
                  class="badge"
                  :class="u.role === 'admin' ? 'badge-info' : u.role === 'operator' ? 'badge-success' : 'badge-neutral'"
                >
                  {{ u.role }}
                </span>
              </td>
              <td>
                <span class="badge" :class="u.enabled ? 'badge-success' : 'badge-neutral'">
                  {{ u.enabled ? 'Enabled' : 'Disabled' }}
                </span>
              </td>
              <td class="mono" style="font-size: 12px; color: var(--text-muted); white-space: nowrap">
                {{ u.last_login_at ? formatDateTime(u.last_login_at) : 'Never' }}
              </td>
              <td class="col-actions">
                <div class="table-actions">
                  <button
                    class="btn btn-sm btn-icon-sm"
                    title="Edit Role, Password, or Status"
                    @click="openEditUserModal(u)"
                  >
                    <Pencil :size="13" />
                  </button>
                  <button
                    class="btn btn-danger btn-sm btn-icon-sm"
                    :disabled="u.id === currentUser?.id"
                    :title="u.id === currentUser?.id ? 'Cannot delete your own active session' : 'Delete User Account'"
                    @click="deleteUserAccount(u)"
                  >
                    <Trash2 :size="13" />
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <PaginationBar
        v-model:page="userPage"
        v-model:page-size="userPageSize"
        :total-items="filteredUsers.length"
        item-label="user accounts"
      />
    </div>

    <!-- MODAL: CREATE / EDIT RBAC USER -->
    <div v-if="showUserModal" class="modal-backdrop" @click.self="showUserModal = false">
      <div class="modal-panel modal-sm">
        <div class="modal-header">
          <div class="modal-title-group">
            <div class="modal-icon">
              <Shield :size="18" />
            </div>
            <div>
              <h3 class="modal-title">
                {{ editingUser ? `Edit RBAC Account — ${editingUser.username}` : 'Create RBAC User Account' }}
              </h3>
              <p class="modal-subtitle">
                {{ editingUser ? 'Update role assignment, reset password, or toggle account access' : 'Provision operator or read-only viewer access' }}
              </p>
            </div>
          </div>
          <button type="button" class="btn btn-icon" title="Close" @click="showUserModal = false">
            <X :size="15" />
          </button>
        </div>
        <form @submit.prevent="saveUser">
          <div class="modal-body">
            <div class="form-section">
              <div v-if="!editingUser" class="form-field">
                <label><span>Username <span class="req">*</span></span></label>
                <input v-model="userForm.username" class="input" autocomplete="off" required />
              </div>

              <div class="form-field">
                <label>
                  <span>
                    {{ editingUser ? 'Reset Password (Optional)' : 'Initial Password' }}
                    <span v-if="!editingUser" class="req">*</span>
                  </span>
                </label>
                <input
                  v-model="userForm.password"
                  type="password"
                  minlength="8"
                  class="input"
                  :required="!editingUser"
                  :placeholder="editingUser ? 'Leave blank to keep existing password' : 'Minimum 8 characters'"
                />
                <span class="field-hint">Minimum 8 characters required when setting a password.</span>
              </div>

              <div class="form-field">
                <label><span>Assigned Role</span></label>
                <select
                  v-model="userForm.role"
                  class="select"
                  :disabled="Boolean(editingUser && editingUser.id === currentUser?.id)"
                >
                  <option value="admin">admin — Full Infrastructure &amp; System Control</option>
                  <option value="operator">operator — Customers, IRR, Peers &amp; Approvals</option>
                  <option value="viewer">viewer — Read-Only Diff &amp; History Access</option>
                </select>
              </div>

              <label
                class="choice-card"
                :class="{ 'is-checked': userForm.enabled }"
                :style="editingUser && editingUser.id === currentUser?.id ? 'opacity: 0.65; pointer-events: none' : ''"
              >
                <input
                  v-model="userForm.enabled"
                  type="checkbox"
                  :disabled="Boolean(editingUser && editingUser.id === currentUser?.id)"
                />
                <span class="choice-card-body">
                  <span class="choice-card-title">Account Enabled</span>
                  <span class="choice-card-sub">Allow this account to sign in and access API endpoints.</span>
                </span>
              </label>
            </div>
          </div>
          <div class="modal-footer">
            <button type="button" class="btn" @click="showUserModal = false">Cancel</button>
            <button type="submit" class="btn btn-primary">
              {{ editingUser ? 'Save Account Changes' : 'Create User' }}
            </button>
          </div>
        </form>
      </div>
    </div>
  </div>
</template>
