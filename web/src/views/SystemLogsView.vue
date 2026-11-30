<!-- // Copyright (c) 2026 Alan <alan.xiao@cionsiu.com> -->
<script setup lang="ts">
// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>

import { onMounted, ref } from 'vue'
import { CalendarClock, Plus, RefreshCw, Save, Wifi } from 'lucide-vue-next'
import { apiRequest } from '../api/client'
import { useAuth } from '../composables/useAuth'
import { useToast } from '../composables/useToast'

const { isAdmin } = useAuth()
const { notify } = useToast()

const activeTab = ref<'settings' | 'logs' | 'audit' | 'users'>('settings')

// Settings state
const settingsMap = ref<Record<string, string>>({})
const nextRunsPreview = ref<string[]>([])
const savingSettings = ref(false)
const testingIRRd = ref(false)

// Logs state
const logType = ref<'peer-sync' | 'system'>('peer-sync')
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
  const res = await apiRequest<{ settings: any[] }>('/settings')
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
  const q = encodeURIComponent(logKeyword.value.trim())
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
  <div style="display: flex; flex-direction: column; gap: 18px">
    <div style="display: flex; justify-content: space-between; align-items: center; flex-wrap: wrap; gap: 12px">
      <div>
        <h2 style="margin: 0; font-size: 20px">System Configuration, Logs &amp; RBAC</h2>
        <p style="margin: 4px 0 0; color: var(--text-muted); font-size: 13px">
          Hot-reload Cron schedules, dual-track revision retention, daily <code>.log.YYYY-MM-DD.gz</code> rotation policies, and RBAC accounts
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
        <div class="form-grid">
          <div class="form-field">
            <label>Sync Pipeline Cron Expression</label>
            <input v-model="settingsMap.sync_cron_expr" class="input mono" @input="previewCron" />
            <div style="display: flex; gap: 6px; flex-wrap: wrap; margin-top: 4px">
              <button
                v-for="pr in cronPresets"
                :key="pr.expr"
                type="button"
                class="btn btn-sm"
                @click="settingsMap.sync_cron_expr = pr.expr; previewCron()"
              >
                {{ pr.label }}
              </button>
            </div>
          </div>

          <div class="form-field">
            <label>Schedule Timezone (IANA)</label>
            <input v-model="settingsMap.sync_timezone" class="input mono" @change="previewCron" />
          </div>

          <div class="form-field">
            <label>Global Auto-Apply Master Switch</label>
            <select v-model="settingsMap.global_auto_apply_enabled" class="select">
              <option value="true">Enabled (Normal Autonomous Operation)</option>
              <option value="false">Paused (Emergency Maintenance Window)</option>
            </select>
          </div>
        </div>

        <div class="card" style="background: var(--bg-elevated); padding: 12px 16px">
          <div style="display: flex; align-items: center; gap: 8px; font-weight: 600; font-size: 12.5px; margin-bottom: 6px">
            <CalendarClock :size="15" />
            <span>Next 5 Scheduled Execution Times Preview</span>
          </div>
          <div class="mono" style="display: flex; gap: 14px; flex-wrap: wrap; font-size: 12px; color: var(--text-secondary)">
            <span v-for="(ts, idx) in nextRunsPreview" :key="idx">{{ idx + 1 }}. {{ ts }}</span>
          </div>
        </div>

        <div class="form-grid">
          <div class="form-field">
            <label style="display: flex; justify-content: space-between; align-items: center; gap: 6px">
              <span>IRRd Server Address (`bgpq4 -h`, Self-Hosted or Public)</span>
              <button
                type="button"
                class="btn btn-sm"
                style="padding: 1px 7px; font-size: 11px"
                :disabled="testingIRRd"
                @click="testIRRd"
              >
                <Wifi :size="11" />
                <span>{{ testingIRRd ? 'Testing...' : 'Test IRRd' }}</span>
              </button>
            </label>
            <input
              v-model="settingsMap.irr_server_host"
              class="input mono"
              placeholder="Blank = default rr.ntt.net:43 (or e.g. 10.20.1.50:43)"
            />
          </div>
          <div class="form-field">
            <label>Default IPv4 Max Mask (`bgpq4 -4 -m`, 1–32)</label>
            <input
              v-model="settingsMap.irr_max_mask_v4"
              type="number"
              min="1"
              max="32"
              class="input mono"
              placeholder="24"
            />
          </div>
          <div class="form-field">
            <label>Default IPv6 Max Mask (`bgpq4 -6 -m`, 1–128)</label>
            <input
              v-model="settingsMap.irr_max_mask_v6"
              type="number"
              min="1"
              max="128"
              class="input mono"
              placeholder="48"
            />
          </div>
          <div class="form-field">
            <label>`bgpq4` Worker Pool Concurrency</label>
            <input v-model="settingsMap.irr_worker_concurrency" type="number" class="input mono" />
          </div>
          <div class="form-field">
            <label>`bgpq4` Command Timeout (Sec)</label>
            <input v-model="settingsMap.irr_cmd_timeout_sec" type="number" class="input mono" />
          </div>
          <div class="form-field">
            <label>Retained `bgpq4` History Revisions (`N`)</label>
            <input v-model="settingsMap.irr_keep_revisions" type="number" class="input mono" />
          </div>
          <div class="form-field">
            <label>Retained Router History Revisions (`M`)</label>
            <input v-model="settingsMap.router_keep_revisions" type="number" class="input mono" />
          </div>
          <div class="form-field">
            <label>Max Prefix Lines per NETCONF Commit</label>
            <input v-model="settingsMap.router_max_lines_per_commit" type="number" class="input mono" />
          </div>
          <div class="form-field">
            <label>Default Router NETCONF Source / Loopback IP</label>
            <input
              v-model="settingsMap.router_default_source_ip"
              class="input mono"
              placeholder="Blank = OS routing default (or e.g. 10.255.255.10)"
            />
          </div>
          <div class="form-field">
            <label>Daily Log Retention Days (`.log.YYYY-MM-DD`)</label>
            <input v-model="settingsMap.log_retention_days" type="number" class="input mono" />
          </div>
          <div class="form-field">
            <label>Gzip Rotated Daily Logs (`.log.YYYY-MM-DD.gz`)</label>
            <select v-model="settingsMap.log_compress_enabled" class="select">
              <option value="true">Enabled (Gzip Compress Historical Archives)</option>
              <option value="false">Disabled (Keep Uncompressed .log.YYYY-MM-DD)</option>
            </select>
          </div>
          <div class="form-field">
            <label>Alert / Approval Webhook URL (Slack / Lark / Telegram)</label>
            <input v-model="settingsMap.webhook_notify_url" class="input mono" placeholder="https://..." />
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

    <!-- TAB 2: ROTATING LOGS -->
    <div v-if="activeTab === 'logs'" class="card">
      <div style="display: flex; gap: 10px; align-items: center; margin-bottom: 14px; flex-wrap: wrap">
        <div class="tabs">
          <button class="tab-btn" :class="{ active: logType === 'peer-sync' }" @click="logType = 'peer-sync'; loadLogs()">
            peer-sync.log
          </button>
          <button class="tab-btn" :class="{ active: logType === 'system' }" @click="logType = 'system'; loadLogs()">
            system.log
          </button>
        </div>
        <input
          v-model="logKeyword"
          class="input"
          style="max-width: 280px"
          placeholder="Filter by trace_id, customer, router..."
          @keyup.enter="loadLogs"
        />
        <button class="btn btn-sm" @click="loadLogs">
          <RefreshCw :size="13" />
          <span>Search</span>
        </button>
      </div>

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
            <td colspan="4" style="text-align: center; padding: 24px; color: var(--text-muted)">No matching log entries.</td>
          </tr>
          <tr v-for="(e, idx) in logEntries" :key="idx">
            <td class="mono" style="font-size: 12px; white-space: nowrap">{{ e.time }}</td>
            <td>
              <span class="badge" :class="e.level === 'ERROR' ? 'badge-danger' : e.level === 'WARN' ? 'badge-warning' : 'badge-info'">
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

    <!-- TAB 3: AUDIT TRAIL -->
    <div v-if="activeTab === 'audit'" class="card">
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

    <!-- TAB 4: USERS -->
    <div v-if="activeTab === 'users' && isAdmin" class="card">
      <div style="display: flex; justify-content: space-between; align-items: center; margin-bottom: 12px">
        <strong>Platform RBAC Accounts</strong>
        <button class="btn btn-primary btn-sm" @click="showUserModal = true">
          <Plus :size="14" />
          <span>Create User</span>
        </button>
      </div>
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
            <td><span class="badge" :class="u.enabled ? 'badge-success' : 'badge-neutral'">{{ u.enabled ? 'Enabled' : 'Disabled' }}</span></td>
            <td style="font-size: 12px; color: var(--text-muted)">
              {{ u.last_login_at ? new Date(u.last_login_at).toLocaleString() : 'Never' }}
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <div v-if="showUserModal" class="modal-backdrop" @click.self="showUserModal = false">
      <div class="modal-panel" style="max-width: 420px">
        <div class="modal-header">
          <strong>Create RBAC User</strong>
          <button class="btn btn-sm" @click="showUserModal = false">Close</button>
        </div>
        <form @submit.prevent="createUser">
          <div class="modal-body" style="display: flex; flex-direction: column; gap: 12px">
            <div class="form-field">
              <label>Username *</label>
              <input v-model="userForm.username" class="input" required />
            </div>
            <div class="form-field">
              <label>Initial Password (min 8 chars) *</label>
              <input v-model="userForm.password" type="password" minlength="8" class="input" required />
            </div>
            <div class="form-field">
              <label>Role</label>
              <select v-model="userForm.role" class="select">
                <option value="admin">admin (Full Infrastructure &amp; Settings Control)</option>
                <option value="operator">operator (Customers, Peers, &amp; Diff Approvals)</option>
                <option value="viewer">viewer (Read-Only Diff &amp; History Access)</option>
              </select>
            </div>
          </div>
          <div class="modal-footer">
            <button type="button" class="btn" @click="showUserModal = false">Cancel</button>
            <button type="submit" class="btn btn-primary">Create</button>
          </div>
        </form>
      </div>
    </div>
  </div>
</template>
