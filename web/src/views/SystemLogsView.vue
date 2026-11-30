<!-- // Copyright (c) 2026 Alan <alan.xiao@cionsiu.com> -->
<script setup lang="ts">
// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>

import { onMounted, ref } from 'vue'
import { CalendarClock, Plus, RefreshCw, Save, Shield, Wifi, X } from 'lucide-vue-next'
import { apiRequest } from '../api/client'
import { useAuth } from '../composables/useAuth'
import { useToast } from '../composables/useToast'

const { isAdmin } = useAuth()
const { notify } = useToast()

const activeTab = ref<'settings' | 'logs' | 'audit' | 'users'>('settings')
const customers = ref<any[]>([])

// Settings state
const settingsMap = ref<Record<string, string>>({})
const nextRunsPreview = ref<string[]>([])
const savingSettings = ref(false)
const testingIRRd = ref(false)

// Logs state (Customer dropdown + keyword filter)
const logType = ref<'peer-sync' | 'system'>('peer-sync')
const logCustomerCode = ref<string>('')
const logKeyword = ref('')
const logEntries = ref<any[]>([])

// Audit & Users
const auditLogs = ref<any[]>([])
const users = ref<any[]>([])
const showUserModal = ref(false)
const userForm = ref({ username: '', password: '', role: 'operator' })

const cronPresets = [
  { label: 'Every Hour', expr: '0 * * * *' },
  { label: 'Every 2 Hours', expr: '0 */2 * * *' },
  { label: 'Every 4 Hours', expr: '0 */4 * * *' },
  { label: 'Daily 03:30', expr: '30 3 * * *' },
]

async function loadSettings() {
  const [res, custList] = await Promise.all([
    apiRequest<{ settings: any[] }>('/settings'),
    apiRequest<any[]>('/customers'),
  ])
  customers.value = custList || []
  const map: Record<string, string> = {}
  for (const item of res.settings || []) {
    map[item.setting_key] = item.setting_value
  }
  settingsMap.value = map
  await previewCron()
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
    await apiRequest('/settings', {
      method: 'PUT',
      body: JSON.stringify(settingsMap.value),
    })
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
  logEntries.value = (await apiRequest<any[]>(`/logs?type=${logType.value}&limit=200&q=${q}`)) || []
}

async function loadAudit() {
  auditLogs.value = (await apiRequest<any[]>('/audit-logs?limit=150')) || []
}

async function loadUsers() {
  if (!isAdmin.value) return
  users.value = (await apiRequest<any[]>('/users')) || []
}

async function createUser() {
  try {
    await apiRequest('/users', { method: 'POST', body: JSON.stringify(userForm.value) })
    notify('User account created.', 'success')
    showUserModal.value = false
    userForm.value = { username: '', password: '', role: 'operator' }
    await loadUsers()
  } catch (err: any) {
    notify(err.message, 'error')
  }
}

onMounted(() => {
  loadSettings()
  loadLogs()
})
</script>

<template>
  <div class="page-stack">
    <div class="page-header">
      <div>
        <h2 class="page-title">System Configuration, Logs &amp; RBAC</h2>
        <p class="page-subtitle">
          Hot-reload Cron schedules, global IRRd &amp; mask parameters, daily <code>.log.YYYY-MM-DD.gz</code> rotation policies, and RBAC accounts
        </p>
      </div>

      <div class="tabs">
        <button class="tab-btn" :class="{ active: activeTab === 'settings' }" @click="activeTab = 'settings'">
          Hot Settings &amp; Cron
        </button>
        <button class="tab-btn" :class="{ active: activeTab === 'logs' }" @click="activeTab = 'logs'; loadLogs()">
          Rotating Logs
        </button>
        <button class="tab-btn" :class="{ active: activeTab === 'audit' }" @click="activeTab = 'audit'; loadAudit()">
          Audit Trail
        </button>
        <button
          v-if="isAdmin"
          class="tab-btn"
          :class="{ active: activeTab === 'users' }"
          @click="activeTab = 'users'; loadUsers()"
        >
          RBAC Users
        </button>
      </div>
    </div>

    <!-- TAB 1: DYNAMIC SETTINGS -->
    <div v-if="activeTab === 'settings'" class="card">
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
              <input v-model="settingsMap.sync_timezone" class="input mono" @change="previewCron" />
              <span class="field-hint">e.g. <code>UTC</code>, <code>Asia/Hong_Kong</code>, <code>America/New_York</code>.</span>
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
            <span class="form-section-title">2. Global IRRd Server &amp; `bgpq4` Engine Defaults</span>
          </div>

          <div class="form-row-3">
            <div class="form-field">
              <label>
                <span>IRRd Server (`bgpq4 -h`)</span>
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
              <span class="field-hint">Global IRRd host[:port] used unless overridden per customer.</span>
            </div>

            <div class="form-field">
              <label><span>Default IPv4 Max Mask (`-4 -m`)</span></label>
              <input
                v-model="settingsMap.irr_max_mask_v4"
                type="number"
                min="1"
                max="32"
                class="input mono"
                placeholder="24"
              />
              <span class="field-hint">Valid range 1–32 (standard `/24`).</span>
            </div>

            <div class="form-field">
              <label><span>Default IPv6 Max Mask (`-6 -m`)</span></label>
              <input
                v-model="settingsMap.irr_max_mask_v6"
                type="number"
                min="1"
                max="128"
                class="input mono"
                placeholder="48"
              />
              <span class="field-hint">Valid range 1–128 (standard `/48`).</span>
            </div>
          </div>

          <div class="form-row-3">
            <div class="form-field">
              <label><span>`bgpq4` Worker Concurrency</span></label>
              <input v-model="settingsMap.irr_worker_concurrency" type="number" class="input mono" />
            </div>
            <div class="form-field">
              <label><span>`bgpq4` Timeout (Sec)</span></label>
              <input v-model="settingsMap.irr_cmd_timeout_sec" type="number" class="input mono" />
            </div>
            <div class="form-field">
              <label><span>Retained `bgpq4` Revisions (`N`)</span></label>
              <input v-model="settingsMap.irr_keep_revisions" type="number" class="input mono" />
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
              <label><span>Retained Router Revisions (`M`)</span></label>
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

    <!-- TAB 2: ROTATING LOGS (WITH CUSTOMER DROPDOWN) -->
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
          <select v-model="logCustomerCode" class="select select-sm" style="width: auto" @change="loadLogs">
            <option value="">All Customers</option>
            <option v-for="c in customers" :key="c.id" :value="c.customer_code">
              {{ c.customer_code }} — {{ c.customer_name }}
            </option>
          </select>
        </div>

        <input
          v-model="logKeyword"
          class="input input-sm"
          style="max-width: 260px"
          placeholder="Filter trace_id, router, PL..."
          @keyup.enter="loadLogs"
        />
        <button class="btn btn-sm" @click="loadLogs">
          <RefreshCw :size="13" />
          <span>Search</span>
        </button>
      </div>

      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th>Timestamp</th>
              <th>Level</th>
              <th>Message / Event</th>
              <th>Context Attributes</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="!logEntries.length">
              <td colspan="4" class="empty-cell">No matching log entries.</td>
            </tr>
            <tr v-for="(e, idx) in logEntries" :key="idx">
              <td class="mono" style="font-size: 12px; white-space: nowrap">{{ e.time }}</td>
              <td>
                <span
                  class="badge"
                  :class="e.level === 'ERROR' ? 'badge-danger' : e.level === 'WARN' ? 'badge-warning' : 'badge-info'"
                >
                  {{ e.level }}
                </span>
              </td>
              <td class="mono"><strong>{{ e.msg }}</strong></td>
              <td class="mono" style="font-size: 11.5px; color: var(--text-secondary)">
                {{ JSON.stringify(e) }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <!-- TAB 3: AUDIT TRAIL -->
    <div v-if="activeTab === 'audit'" class="card">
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
            <tr v-if="!auditLogs.length">
              <td colspan="6" class="empty-cell">No audit trail records recorded yet.</td>
            </tr>
            <tr v-for="a in auditLogs" :key="a.id">
              <td class="mono" style="font-size: 12px">{{ new Date(a.created_at).toLocaleString() }}</td>
              <td><strong>{{ a.username }}</strong></td>
              <td><span class="badge badge-neutral">{{ a.role }}</span></td>
              <td class="mono">{{ a.action }}</td>
              <td class="mono">{{ a.client_ip }}</td>
              <td>{{ a.detail }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <!-- TAB 4: USERS -->
    <div v-if="activeTab === 'users' && isAdmin" class="card">
      <div class="card-header-bar">
        <div class="card-title-block">
          <strong>Platform RBAC Accounts</strong>
          <p>Role-based access control across Administrator, Operator, and Read-Only Viewer tiers</p>
        </div>
        <button class="btn btn-primary btn-sm" @click="showUserModal = true">
          <Plus :size="14" />
          <span>New User Account</span>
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
            </tr>
          </thead>
          <tbody>
            <tr v-for="u in users" :key="u.id">
              <td class="mono">#{{ u.id }}</td>
              <td><strong>{{ u.username }}</strong></td>
              <td><span class="badge badge-info">{{ u.role }}</span></td>
              <td>
                <span class="badge" :class="u.enabled ? 'badge-success' : 'badge-neutral'">
                  {{ u.enabled ? 'Enabled' : 'Disabled' }}
                </span>
              </td>
              <td style="font-size: 12px; color: var(--text-muted)">
                {{ u.last_login_at ? new Date(u.last_login_at).toLocaleString() : 'Never' }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <!-- MODAL: CREATE RBAC USER -->
    <div v-if="showUserModal" class="modal-backdrop" @click.self="showUserModal = false">
      <div class="modal-panel modal-sm">
        <div class="modal-header">
          <div class="modal-title-group">
            <div class="modal-icon">
              <Shield :size="18" />
            </div>
            <div>
              <h3 class="modal-title">Create RBAC User Account</h3>
              <p class="modal-subtitle">Provision operator or read-only viewer access</p>
            </div>
          </div>
          <button type="button" class="btn btn-icon" title="Close" @click="showUserModal = false">
            <X :size="15" />
          </button>
        </div>
        <form @submit.prevent="createUser">
          <div class="modal-body">
            <div class="form-section">
              <div class="form-field">
                <label><span>Username <span class="req">*</span></span></label>
                <input v-model="userForm.username" class="input" autocomplete="off" required />
              </div>
              <div class="form-field">
                <label><span>Initial Password <span class="req">*</span></span></label>
                <input v-model="userForm.password" type="password" minlength="8" class="input" required />
                <span class="field-hint">Minimum 8 characters required.</span>
              </div>
              <div class="form-field">
                <label><span>Assigned Role</span></label>
                <select v-model="userForm.role" class="select">
                  <option value="admin">admin — Full Infrastructure &amp; System Control</option>
                  <option value="operator">operator — Customers, IRR, Peers &amp; Approvals</option>
                  <option value="viewer">viewer — Read-Only Diff &amp; History Access</option>
                </select>
              </div>
            </div>
          </div>
          <div class="modal-footer">
            <button type="button" class="btn" @click="showUserModal = false">Cancel</button>
            <button type="submit" class="btn btn-primary">Create User</button>
          </div>
        </form>
      </div>
    </div>
  </div>
</template>
