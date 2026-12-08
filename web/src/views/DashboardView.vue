<!-- // Copyright (c) 2026 Alan <alan.xiao@cionsiu.com> -->
<!-- // SPDX-License-Identifier: AGPL-3.0-only -->
<script setup lang="ts">
// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { AlertTriangle, CheckCircle2, Clock, RefreshCw, Search } from 'lucide-vue-next'
import PaginationBar from '../components/PaginationBar.vue'
import { apiRequest } from '../api/client'
import { useTimezone } from '../composables/useTimezone'

const router = useRouter()
const { formatDateTime, setSystemTimezone } = useTimezone()
const data = ref<any>(null)
const allTasks = ref<any[]>([])
const loading = ref(false)
const nowTick = ref(Date.now())
let timer: number | undefined

// Activity table search & pagination
const taskSearch = ref('')
const taskStatusFilter = ref('')
const taskModeFilter = ref('')
const taskPage = ref(1)
const taskPageSize = ref(10)

watch([taskSearch, taskStatusFilter, taskModeFilter], () => {
  taskPage.value = 1
})

async function loadDashboard() {
  loading.value = true
  try {
    const [dash, tasks] = await Promise.all([
      apiRequest<any>('/dashboard'),
      apiRequest<any[]>('/tasks?limit=1000'),
    ])
    data.value = dash
    if (dash?.scheduler?.timezone) {
      setSystemTimezone(dash.scheduler.timezone)
    }
    allTasks.value = tasks || dash?.recent_tasks || []
  } finally {
    loading.value = false
  }
}

const filteredTasks = computed(() => {
  const kw = taskSearch.value.trim().toLowerCase()
  return allTasks.value.filter((t) => {
    if (taskStatusFilter.value && t.status !== taskStatusFilter.value) return false
    if (taskModeFilter.value && t.sync_mode !== taskModeFilter.value) return false
    if (kw) {
      const hay = `#${t.id} ${t.customer_code || ''} ${t.router_name || ''} ${t.logical_system || 'global'} ${t.prefix_list_name || ''} ${t.status || ''}`.toLowerCase()
      if (!hay.includes(kw)) return false
    }
    return true
  })
})

const pagedTasks = computed(() => {
  const start = (Math.max(1, taskPage.value) - 1) * taskPageSize.value
  return filteredTasks.value.slice(start, start + taskPageSize.value)
})

const nextRunCountdown = computed(() => {
  const nextStr = data.value?.scheduler?.next_run_at
  if (!nextStr) return 'N/A'
  const diffMs = new Date(nextStr).getTime() - nowTick.value
  if (diffMs <= 0) return 'Running / Imminent'
  const totalSec = Math.floor(diffMs / 1000)
  const hrs = Math.floor(totalSec / 3600)
  const mins = Math.floor((totalSec % 3600) / 60)
  const secs = totalSec % 60
  return `${hrs}h ${mins}m ${secs}s`
})

function formatTime(ts?: string) {
  return formatDateTime(ts)
}

function statusBadge(st: string) {
  switch (st) {
    case 'succeeded':
      return 'badge-success'
    case 'pending_approval':
      return 'badge-warning'
    case 'failed':
      return 'badge-danger'
    default:
      return 'badge-info'
  }
}

onMounted(() => {
  loadDashboard()
  timer = window.setInterval(() => {
    nowTick.value = Date.now()
  }, 1000)
})

onBeforeUnmount(() => {
  if (timer) clearInterval(timer)
})
</script>

<template>
  <div class="page-stack">
    <div class="page-header">
      <div>
        <h2 class="page-title">Global Operations Overview</h2>
        <p class="page-subtitle">
          Real-time synchronization posture across Juniper Junos border routers, customer IRR <code>AS-SET</code> snapshots, and BGP peer templates
        </p>
      </div>
      <button class="btn btn-sm" :disabled="loading" @click="loadDashboard">
        <RefreshCw :size="14" />
        <span>Refresh</span>
      </button>
    </div>

    <div v-if="data" class="grid-metrics">
      <div class="card" style="cursor: pointer" @click="router.push('/routers')">
        <div class="metric-title">Border Routers Online</div>
        <div class="metric-value">{{ data.routers_online }} / {{ data.routers_total }}</div>
        <div class="metric-sub">NETCONF Port 830 Reachability &rarr;</div>
      </div>

      <div class="card" style="cursor: pointer" @click="router.push('/customers')">
        <div class="metric-title">Downstream Customers</div>
        <div class="metric-value">{{ data.customers_total }}</div>
        <div class="metric-sub">Managed ASN Entities &rarr;</div>
      </div>

      <div class="card" style="cursor: pointer" @click="router.push('/peers')">
        <div class="metric-title">BGP Peer Templates</div>
        <div class="metric-value">{{ data.peers_total }}</div>
        <div class="metric-sub">
          {{ data.peers_in_sync }} in-sync &middot; {{ data.peers_drifted }} drifted &middot; {{ data.peers_error }} errors
        </div>
      </div>

      <div class="card">
        <div class="metric-title">Prefix-List Sync Rate</div>
        <div class="metric-value">{{ Number(data.sync_rate_pct || 0).toFixed(1) }}%</div>
        <div class="metric-sub">
          <span v-if="data.global_auto_apply_enabled" class="badge badge-success">Global Auto-Apply ON</span>
          <span v-else class="badge badge-warning">Global Auto-Apply Paused</span>
        </div>
      </div>

      <div class="card" style="cursor: pointer" @click="router.push('/diff-console')">
        <div class="metric-title">Pending Manual Approvals</div>
        <div class="metric-value" :style="{ color: data.pending_tasks_count > 0 ? 'var(--warning)' : undefined }">
          {{ data.pending_tasks_count }}
        </div>
        <div class="metric-sub">Review in Monaco Diff Console &rarr;</div>
      </div>

      <div class="card" style="cursor: pointer" @click="router.push('/system/settings')">
        <div class="metric-title">Next Scheduled Sync</div>
        <div class="metric-value mono" style="font-size: 21px">{{ nextRunCountdown }}</div>
        <div class="metric-sub mono">
          {{ data.scheduler?.cron_expr }} ({{ data.scheduler?.timezone }}) &rarr;
        </div>
      </div>
    </div>

    <div
      v-if="data?.scheduler?.last_run_summary"
      class="card"
      style="display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap"
    >
      <div style="display: flex; align-items: center; gap: 10px; font-size: 13px">
        <CheckCircle2 v-if="!data.scheduler.last_run_summary.startsWith('Failed')" :size="18" color="var(--success)" />
        <AlertTriangle v-else :size="18" color="var(--danger)" />
        <div>
          <strong>Last Pipeline Summary ({{ formatTime(data.scheduler.last_run_at) }}):</strong>
          <span style="margin-left: 8px; color: var(--text-secondary)">{{ data.scheduler.last_run_summary }}</span>
        </div>
      </div>
      <button class="btn btn-sm" @click="router.push('/system/settings')">
        <span>Cron Run History &rarr;</span>
      </button>
    </div>

    <div class="card">
      <div class="card-header-bar">
        <div class="card-title-block">
          <strong>Synchronization &amp; Approval Activity</strong>
          <p>Search and paginate automated or operator-approved prefix-list execution tasks</p>
        </div>

        <div style="display: flex; gap: 8px; align-items: center; flex-wrap: wrap">
          <div class="search-input-wrap" style="width: 260px">
            <Search :size="14" class="search-icon" />
            <input
              v-model="taskSearch"
              class="input input-sm"
              placeholder="Search customer, router, PL..."
            />
          </div>
          <select v-model="taskModeFilter" class="select select-sm" style="width: auto">
            <option value="">All Modes</option>
            <option value="observe_only">observe_only</option>
            <option value="manual_approve">manual_approve</option>
            <option value="auto_apply">auto_apply</option>
          </select>
          <select v-model="taskStatusFilter" class="select select-sm" style="width: auto">
            <option value="">All Statuses</option>
            <option value="succeeded">succeeded</option>
            <option value="pending_approval">pending_approval</option>
            <option value="failed">failed</option>
            <option value="rejected">rejected</option>
          </select>
        </div>
      </div>

      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th>ID</th>
              <th>Customer</th>
              <th>Target Router</th>
              <th>Scope (LSYS)</th>
              <th>Prefix-List</th>
              <th>Delta</th>
              <th>Mode</th>
              <th>Status</th>
              <th>Commit Time</th>
              <th>Updated At</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="!pagedTasks.length">
              <td colspan="10" class="empty-cell">
                No synchronization tasks match your filter.
              </td>
            </tr>
            <tr v-for="t in pagedTasks" :key="t.id">
              <td class="mono">#{{ t.id }}</td>
              <td><strong>{{ t.customer_code || `Cust #${t.customer_id}` }}</strong></td>
              <td class="mono">{{ t.router_name || `Router #${t.router_id}` }}</td>
              <td class="mono">{{ t.logical_system || 'Global' }}</td>
              <td class="mono">{{ t.prefix_list_name }}</td>
              <td class="mono">
                <span style="color: var(--success)">+{{ t.added_count }}</span> /
                <span style="color: var(--danger)">-{{ t.removed_count }}</span>
              </td>
              <td><span class="badge badge-neutral">{{ t.sync_mode }}</span></td>
              <td><span class="badge" :class="statusBadge(t.status)">{{ t.status }}</span></td>
              <td class="mono">{{ t.commit_duration_ms ? `${t.commit_duration_ms} ms` : '-' }}</td>
              <td style="font-size: 12px; color: var(--text-muted); white-space: nowrap">
                <Clock :size="12" style="vertical-align: -2px; margin-right: 4px" />
                {{ formatTime(t.updated_at) }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <PaginationBar
        v-model:page="taskPage"
        v-model:page-size="taskPageSize"
        :total-items="filteredTasks.length"
        item-label="synchronization tasks"
      />
    </div>
  </div>
</template>
