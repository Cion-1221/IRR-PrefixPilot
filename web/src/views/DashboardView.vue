<!-- // Copyright (c) 2026 Alan <alan.xiao@cionsiu.com> -->
<script setup lang="ts">
// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>

import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { AlertTriangle, CheckCircle2, Clock, RefreshCw } from 'lucide-vue-next'
import { apiRequest } from '../api/client'

const router = useRouter()
const data = ref<any>(null)
const loading = ref(false)
const nowTick = ref(Date.now())
let timer: number | undefined

async function loadDashboard() {
  loading.value = true
  try {
    data.value = await apiRequest('/dashboard')
  } finally {
    loading.value = false
  }
}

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
  if (!ts) return 'Never'
  return new Date(ts).toLocaleString()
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
  <div style="display: flex; flex-direction: column; gap: 20px">
    <div style="display: flex; align-items: center; justify-content: space-between">
      <div>
        <h2 style="margin: 0; font-size: 20px">Global Operations Overview</h2>
        <p style="margin: 4px 0 0; color: var(--text-muted); font-size: 13px">
          Real-time synchronization posture across Juniper MX border routers, customer IRR AS-SETs, and BGP peers
        </p>
      </div>
      <button class="btn btn-sm" :disabled="loading" @click="loadDashboard">
        <RefreshCw :size="14" />
        <span>Refresh</span>
      </button>
    </div>

    <div v-if="data" class="grid-metrics">
      <div class="card">
        <div class="metric-title">Border Routers Online</div>
        <div class="metric-value">{{ data.routers_online }} / {{ data.routers_total }}</div>
        <div class="metric-sub">NETCONF Port 830 Reachability</div>
      </div>

      <div class="card">
        <div class="metric-title">Downstream Customers</div>
        <div class="metric-value">{{ data.customers_total }}</div>
        <div class="metric-sub">Managed ASN / AS-SET Entities</div>
      </div>

      <div class="card">
        <div class="metric-title">Total BGP Peers</div>
        <div class="metric-value">{{ data.peers_total }}</div>
        <div class="metric-sub">
          {{ data.peers_in_sync }} in-sync · {{ data.peers_drifted }} drifted · {{ data.peers_error }} errors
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
        <div class="metric-sub">Click to review in Monaco Diff Console →</div>
      </div>

      <div class="card">
        <div class="metric-title">Next Scheduled Sync</div>
        <div class="metric-value mono" style="font-size: 21px">{{ nextRunCountdown }}</div>
        <div class="metric-sub mono">
          {{ data.scheduler?.cron_expr }} ({{ data.scheduler?.timezone }})
        </div>
      </div>
    </div>

    <div v-if="data?.scheduler?.last_run_summary" class="card" style="display: flex; align-items: center; gap: 12px">
      <CheckCircle2 v-if="!data.scheduler.last_run_summary.startsWith('Failed')" :size="18" color="var(--success)" />
      <AlertTriangle v-else :size="18" color="var(--danger)" />
      <div style="font-size: 13px">
        <strong>Last Pipeline Summary ({{ formatTime(data.scheduler.last_run_at) }}):</strong>
        <span style="margin-left: 8px; color: var(--text-secondary)">{{ data.scheduler.last_run_summary }}</span>
      </div>
    </div>

    <div class="card">
      <div style="display: flex; justify-content: space-between; align-items: center; margin-bottom: 12px">
        <h3 style="margin: 0; font-size: 15px">Recent Synchronization &amp; Approval Activity</h3>
        <span style="font-size: 12px; color: var(--text-muted)">Latest 20 execution records</span>
      </div>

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
          <tr v-if="!data?.recent_tasks?.length">
            <td colspan="10" style="text-align: center; color: var(--text-muted); padding: 28px">
              No synchronization tasks recorded yet. Add Routers, Customers, and Peers to begin.
            </td>
          </tr>
          <tr v-for="t in data?.recent_tasks || []" :key="t.id">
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
            <td style="font-size: 12px; color: var(--text-muted)">
              <Clock :size="12" style="vertical-align: -2px; margin-right: 4px" />
              {{ formatTime(t.updated_at) }}
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>
