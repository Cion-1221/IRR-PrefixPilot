<!-- // Copyright (c) 2026 Alan <alan.xiao@cionsiu.com> -->
<script setup lang="ts">
// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>

import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { Check, RefreshCw, Send, X } from 'lucide-vue-next'
import MonacoDiffViewer from '../components/MonacoDiffViewer.vue'
import { apiRequest } from '../api/client'
import { useAuth } from '../composables/useAuth'
import { useToast } from '../composables/useToast'

const route = useRoute()
const { canWrite } = useAuth()
const { notify } = useToast()

const pendingTasks = ref<any[]>([])
const peers = ref<any[]>([])
const selectedTaskIds = ref<number[]>([])
const selectedPeerId = ref<number>(0)
const liveDiff = ref<any>(null)
const loadingDiff = ref(false)
const pushing = ref(false)

// Viewer options
const viewFormat = ref<'cidr' | 'stanza'>('cidr')
const sideBySide = ref(true)
const collapseUnchanged = ref(true)

const leftContent = computed(() => {
  if (!liveDiff.value) return ''
  return viewFormat.value === 'stanza'
    ? liveDiff.value.router_junos_stanza || ''
    : liveDiff.value.router_canonical_text || ''
})

const rightContent = computed(() => {
  if (!liveDiff.value) return ''
  return viewFormat.value === 'stanza'
    ? liveDiff.value.irr_junos_stanza || ''
    : liveDiff.value.irr_canonical_text || ''
})

async function loadInitial() {
  const [tasks, peerList] = await Promise.all([
    apiRequest<any[]>('/tasks/pending'),
    apiRequest<any[]>('/peers'),
  ])
  pendingTasks.value = tasks || []
  peers.value = peerList || []

  const qPeerId = Number(route.query.peer_id || 0)
  if (qPeerId > 0) {
    selectedPeerId.value = qPeerId
  } else if (pendingTasks.value.length > 0) {
    selectedPeerId.value = pendingTasks.value[0].peer_id
  } else if (peers.value.length > 0) {
    selectedPeerId.value = peers.value[0].id
  }

  if (selectedPeerId.value > 0) {
    await loadLiveDiff(selectedPeerId.value)
  }
}

async function loadLiveDiff(peerId: number) {
  if (!peerId) return
  selectedPeerId.value = peerId
  loadingDiff.value = true
  try {
    liveDiff.value = await apiRequest(`/peers/${peerId}/live-diff`)
  } catch (err: any) {
    notify(err.message, 'error')
  } finally {
    loadingDiff.value = false
  }
}

async function approveSingleTask(taskId: number) {
  pushing.value = true
  try {
    await apiRequest(`/tasks/${taskId}/approve`, { method: 'POST' })
    notify('Change ticket approved and committed via Junos NETCONF.', 'success')
    await loadInitial()
  } catch (err: any) {
    notify(err.message, 'error')
  } finally {
    pushing.value = false
  }
}

async function rejectSingleTask(taskId: number) {
  try {
    await apiRequest(`/tasks/${taskId}/reject`, { method: 'POST' })
    notify('Pending ticket rejected.', 'info')
    await loadInitial()
  } catch (err: any) {
    notify(err.message, 'error')
  }
}

async function batchApproveSelected() {
  if (!selectedTaskIds.value.length) return
  pushing.value = true
  try {
    const res = await apiRequest<{ succeeded: number }>('/tasks/batch-approve', {
      method: 'POST',
      body: JSON.stringify({ task_ids: selectedTaskIds.value }),
    })
    notify(`Batch approved and pushed ${res.succeeded} ticket(s).`, 'success')
    selectedTaskIds.value = []
    await loadInitial()
  } catch (err: any) {
    notify(err.message, 'error')
  } finally {
    pushing.value = false
  }
}

async function pushPeerDirectly() {
  if (!selectedPeerId.value) return
  if (!confirm('Push the latest bgpq4 prefix-list to the target router via NETCONF replace now?')) return
  pushing.value = true
  try {
    const res = await apiRequest<any>(`/peers/${selectedPeerId.value}/push-now`, { method: 'POST' })
    notify(res.commit_log || 'Committed to router.', 'success')
    await loadLiveDiff(selectedPeerId.value)
  } catch (err: any) {
    notify(err.message, 'error')
  } finally {
    pushing.value = false
  }
}

onMounted(loadInitial)
</script>

<template>
  <div style="display: flex; flex-direction: column; gap: 18px">
    <div style="display: flex; justify-content: space-between; align-items: center; flex-wrap: wrap; gap: 12px">
      <div>
        <h2 style="margin: 0; font-size: 20px">Monaco 10K-Line Diff &amp; Manual Approval Console</h2>
        <p style="margin: 4px 0 0; color: var(--text-muted); font-size: 13px">
          Compare live Router <code>prefix-list</code> (left) against latest <code>bgpq4</code> IRR snapshot (right) with virtualized scrolling
        </p>
      </div>
      <div style="display: flex; gap: 8px; align-items: center">
        <select
          v-model.number="selectedPeerId"
          class="select"
          style="min-width: 300px"
          @change="loadLiveDiff(selectedPeerId)"
        >
          <option :value="0" disabled>-- Select Peer to Inspect Live Diff --</option>
          <option v-for="p in peers" :key="p.id" :value="p.id">
            {{ p.customer_code }} · {{ p.router_name }} · {{ p.prefix_list_name }} [{{ p.sync_status }}]
          </option>
        </select>
        <button class="btn btn-sm" @click="loadInitial">
          <RefreshCw :size="14" />
          <span>Refresh</span>
        </button>
      </div>
    </div>

    <!-- PENDING APPROVAL QUEUE -->
    <div v-if="pendingTasks.length" class="card">
      <div style="display: flex; justify-content: space-between; align-items: center; margin-bottom: 10px">
        <strong>Pending Manual Approval Queue ({{ pendingTasks.length }})</strong>
        <button
          v-if="canWrite && selectedTaskIds.length"
          class="btn btn-success btn-sm"
          :disabled="pushing"
          @click="batchApproveSelected"
        >
          <Check :size="14" />
          <span>Batch Approve &amp; Push ({{ selectedTaskIds.length }})</span>
        </button>
      </div>

      <table class="data-table">
        <thead>
          <tr>
            <th style="width: 36px" />
            <th>Ticket</th>
            <th>Customer</th>
            <th>Router</th>
            <th>LSYS</th>
            <th>Prefix-List</th>
            <th>Line Delta</th>
            <th>Actions</th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="t in pendingTasks"
            :key="t.id"
            style="cursor: pointer"
            @click="loadLiveDiff(t.peer_id)"
          >
            <td @click.stop>
              <input v-model="selectedTaskIds" type="checkbox" :value="t.id" />
            </td>
            <td class="mono">#{{ t.id }}</td>
            <td><strong>{{ t.customer_code }}</strong></td>
            <td class="mono">{{ t.router_name }}</td>
            <td class="mono">{{ t.logical_system || 'Global' }}</td>
            <td class="mono">{{ t.prefix_list_name }}</td>
            <td class="mono">
              <span style="color: var(--success)">+{{ t.added_count }}</span> /
              <span style="color: var(--danger)">-{{ t.removed_count }}</span>
            </td>
            <td @click.stop>
              <div style="display: flex; gap: 6px">
                <button
                  v-if="canWrite"
                  class="btn btn-success btn-sm"
                  :disabled="pushing"
                  @click="approveSingleTask(t.id)"
                >
                  <Check :size="13" />
                  <span>Approve</span>
                </button>
                <button v-if="canWrite" class="btn btn-danger btn-sm" @click="rejectSingleTask(t.id)">
                  <X :size="13" />
                </button>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- DIFF EDITOR PANEL -->
    <div v-if="liveDiff" class="card" style="display: flex; flex-direction: column; gap: 14px">
      <div style="display: flex; justify-content: space-between; align-items: center; flex-wrap: wrap; gap: 12px">
        <div style="display: flex; align-items: center; gap: 10px; flex-wrap: wrap">
          <strong class="mono">{{ liveDiff.peer?.prefix_list_name }}</strong>
          <span class="badge badge-success mono">+{{ liveDiff.added_count }} added</span>
          <span class="badge badge-danger mono">-{{ liveDiff.removed_count }} removed</span>
          <span v-if="!liveDiff.has_changes && liveDiff.router_exists" class="badge badge-success">
            100% In Sync (SHA-256 Verified)
          </span>
          <span v-else-if="!liveDiff.router_exists" class="badge badge-warning">
            Not Yet Present on Router
          </span>
        </div>

        <div style="display: flex; gap: 10px; align-items: center; flex-wrap: wrap">
          <div class="tabs">
            <button class="tab-btn" :class="{ active: viewFormat === 'cidr' }" @click="viewFormat = 'cidr'">
              Canonical CIDR
            </button>
            <button class="tab-btn" :class="{ active: viewFormat === 'stanza' }" @click="viewFormat = 'stanza'">
              Junos Stanza
            </button>
          </div>

          <label style="display: flex; align-items: center; gap: 5px; font-size: 12.5px; cursor: pointer">
            <input v-model="sideBySide" type="checkbox" />
            <span>Side-by-Side</span>
          </label>
          <label style="display: flex; align-items: center; gap: 5px; font-size: 12.5px; cursor: pointer">
            <input v-model="collapseUnchanged" type="checkbox" />
            <span>Fold Unchanged</span>
          </label>

          <button
            v-if="canWrite && liveDiff.pending_task_id"
            class="btn btn-success btn-sm"
            :disabled="pushing"
            @click="approveSingleTask(liveDiff.pending_task_id)"
          >
            <Check :size="14" />
            <span>Approve Ticket #{{ liveDiff.pending_task_id }} &amp; Push</span>
          </button>
          <button
            v-else-if="canWrite && liveDiff.irr_prefix_count > 0 && liveDiff.has_changes"
            class="btn btn-primary btn-sm"
            :disabled="pushing"
            @click="pushPeerDirectly"
          >
            <Send :size="14" />
            <span>Push via NETCONF</span>
          </button>
        </div>
      </div>

      <MonacoDiffViewer
        :original-text="leftContent"
        :modified-text="rightContent"
        :original-label="`Router Live (${liveDiff.router_prefix_count} prefixes · ${liveDiff.peer?.router_name})`"
        :modified-label="`bgpq4 Latest (${liveDiff.irr_prefix_count} prefixes · ${liveDiff.irr_fetch_status || 'n/a'})`"
        :side-by-side="sideBySide"
        :collapse-unchanged="collapseUnchanged"
        height="560px"
      />
    </div>
  </div>
</template>
