<!-- // Copyright (c) 2026 Alan <alan.xiao@cionsiu.com> -->
<!-- // SPDX-License-Identifier: AGPL-3.0-only -->
<script setup lang="ts">
// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

import { computed, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { Check, RefreshCw, Search, Send, X } from 'lucide-vue-next'
import MonacoDiffViewer from '../components/MonacoDiffViewer.vue'
import PaginationBar from '../components/PaginationBar.vue'
import SearchableSelect from '../components/SearchableSelect.vue'
import { apiRequest } from '../api/client'
import { useAuth } from '../composables/useAuth'
import { useToast } from '../composables/useToast'

const route = useRoute()
const { canWrite } = useAuth()
const { notify } = useToast()

const customers = ref<any[]>([])
const pendingTasks = ref<any[]>([])
const peers = ref<any[]>([])
const selectedCustomerId = ref<number>(0)
const selectedTaskIds = ref<number[]>([])
const selectedPeerId = ref<number>(0)
const liveDiff = ref<any>(null)
const loadingDiff = ref(false)
const pushing = ref(false)

// Pending queue search & pagination
const pendingSearch = ref('')
const pendingPage = ref(1)
const pendingPageSize = ref(10)

watch([selectedCustomerId, pendingSearch], () => {
  pendingPage.value = 1
})

// Viewer options
const viewFormat = ref<'cidr' | 'stanza'>('cidr')
const sideBySide = ref(true)
const collapseUnchanged = ref(true)

function formatCustASNs(c: any): string {
  const list = Array.isArray(c.asns) && c.asns.length > 0 ? c.asns : [{ asn: c.asn }]
  if (list.length > 1) return `${list.length} ASNs: ${list.map((a: any) => `AS${a.asn}`).join(', ')}`
  return c.asn_v6 && c.asn_v6 !== c.asn ? `v4 AS${c.asn} / v6 AS${c.asn_v6}` : `AS${c.asn}`
}

const customerOptions = computed(() => [
  { value: 0, label: `All Customers (${customers.value.length})` },
  ...customers.value.map((c) => ({
    value: c.id,
    label: `${c.customer_code} — ${c.customer_name}`,
    sublabel: formatCustASNs(c),
    keywords: `${(c.asns || []).map((a: any) => `AS${a.asn} ${a.asn} ${a.asn_v6 || ''}`).join(' ')} AS${c.asn} ${c.asn_v6 || ''}`,
  })),
])

const filteredPeers = computed(() => {
  if (!selectedCustomerId.value) return peers.value
  return peers.value.filter((p) => p.customer_id === selectedCustomerId.value)
})

const peerOptions = computed(() =>
  filteredPeers.value.map((p) => ({
    value: p.id,
    label: `${p.customer_code} · ${p.router_name || 'Template Only'} · ${p.prefix_list_name}`,
    sublabel: `${p.logical_system || 'Global'} · Neighbor ${p.neighbor_ip} [${p.sync_status}]`,
    keywords: `${p.neighbor_ip} ${p.bgp_group_name}`,
  }))
)

const filteredPendingTasks = computed(() => {
  const kw = pendingSearch.value.trim().toLowerCase()
  return pendingTasks.value.filter((t) => {
    if (selectedCustomerId.value > 0 && t.customer_id !== selectedCustomerId.value) return false
    if (kw) {
      const hay = `#${t.id} ${t.customer_code || ''} ${t.router_name || ''} ${t.logical_system || 'global'} ${t.prefix_list_name || ''}`.toLowerCase()
      if (!hay.includes(kw)) return false
    }
    return true
  })
})

const pagedPendingTasks = computed(() => {
  const start = (Math.max(1, pendingPage.value) - 1) * pendingPageSize.value
  return filteredPendingTasks.value.slice(start, start + pendingPageSize.value)
})

const isPageAllSelected = computed(
  () =>
    pagedPendingTasks.value.length > 0 &&
    pagedPendingTasks.value.every((t) => selectedTaskIds.value.includes(t.id))
)

function toggleSelectPage(ev: Event) {
  const checked = (ev.target as HTMLInputElement).checked
  const pageIds = pagedPendingTasks.value.map((t) => t.id)
  if (checked) {
    const merged = new Set([...selectedTaskIds.value, ...pageIds])
    selectedTaskIds.value = Array.from(merged)
  } else {
    selectedTaskIds.value = selectedTaskIds.value.filter((id) => !pageIds.includes(id))
  }
}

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
  const [custs, tasks, peerList] = await Promise.all([
    apiRequest<any[]>('/customers'),
    apiRequest<any[]>('/tasks/pending'),
    apiRequest<any[]>('/peers'),
  ])
  customers.value = custs || []
  pendingTasks.value = tasks || []
  peers.value = peerList || []

  const qPeerId = Number(route.query.peer_id || 0)
  if (qPeerId > 0) {
    selectedPeerId.value = qPeerId
  } else if (filteredPendingTasks.value.length > 0) {
    selectedPeerId.value = filteredPendingTasks.value[0].peer_id
  } else if (filteredPeers.value.length > 0) {
    selectedPeerId.value = filteredPeers.value[0].id
  }

  if (selectedPeerId.value > 0) {
    await loadLiveDiff(selectedPeerId.value)
  }
}

async function onCustomerFilterChange() {
  const list = filteredPeers.value
  if (list.length > 0 && !list.some((p) => p.id === selectedPeerId.value)) {
    selectedPeerId.value = list[0].id
    await loadLiveDiff(selectedPeerId.value)
  } else if (!list.length) {
    selectedPeerId.value = 0
    liveDiff.value = null
  }
}

async function loadLiveDiff(peerId: number) {
  if (!peerId) return
  selectedPeerId.value = Number(peerId)
  loadingDiff.value = true
  try {
    liveDiff.value = await apiRequest(`/peers/${selectedPeerId.value}/live-diff`)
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
  <div class="page-stack">
    <div class="page-header">
      <div>
        <h2 class="page-title">Diff &amp; Manual Approval Console</h2>
        <p class="page-subtitle">
          Select customer and peer via searchable dropdown to compare live Router <code>prefix-list</code> (left) against latest <code>bgpq4</code> IRR snapshot (right)
        </p>
      </div>
      <button class="btn btn-sm" :disabled="loadingDiff" @click="loadInitial">
        <RefreshCw :size="14" />
        <span>Refresh</span>
      </button>
    </div>

    <!-- SEARCHABLE CUSTOMER + PEER DROPDOWN SELECTOR BAR -->
    <div class="filter-bar">
      <div class="filter-group">
        <span class="filter-label">Customer:</span>
        <SearchableSelect
          v-model="selectedCustomerId"
          :options="customerOptions"
          size="sm"
          min-width="240px"
          search-placeholder="Search customer code, name, ASN..."
          @change="onCustomerFilterChange"
        />
      </div>

      <div class="filter-group" style="flex: 1; min-width: 280px; max-width: 560px">
        <span class="filter-label">Target Peer:</span>
        <SearchableSelect
          v-model="selectedPeerId"
          :options="peerOptions"
          size="sm"
          placeholder="-- Select Peer to Inspect Live Diff --"
          search-placeholder="Search peer by customer, router, IP, PL..."
          @change="loadLiveDiff($event)"
        />
      </div>
    </div>

    <!-- PENDING APPROVAL QUEUE (SEARCHABLE & PAGINATED) -->
    <div v-if="pendingTasks.length" class="card">
      <div class="card-header-bar">
        <div class="card-title-block">
          <strong>Pending Manual Approval Queue ({{ filteredPendingTasks.length }})</strong>
          <p>Click any ticket row to inspect its side-by-side prefix-list diff below</p>
        </div>

        <div style="display: flex; gap: 10px; align-items: center; flex-wrap: wrap">
          <div class="search-input-wrap" style="width: 260px">
            <Search :size="14" class="search-icon" />
            <input
              v-model="pendingSearch"
              class="input input-sm"
              placeholder="Search ticket, customer, router, PL..."
            />
          </div>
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
      </div>

      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th style="width: 36px">
                <input type="checkbox" :checked="isPageAllSelected" @change="toggleSelectPage" />
              </th>
              <th>Ticket</th>
              <th>Customer</th>
              <th>Router</th>
              <th>LSYS</th>
              <th>Prefix-List</th>
              <th>Line Delta</th>
              <th class="col-actions">Actions</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="!pagedPendingTasks.length">
              <td colspan="8" class="empty-cell">No pending approval tickets match your search filter.</td>
            </tr>
            <tr
              v-for="t in pagedPendingTasks"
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
              <td class="col-actions" @click.stop>
                <div class="table-actions">
                  <button
                    v-if="canWrite"
                    class="btn btn-success btn-sm"
                    :disabled="pushing"
                    @click="approveSingleTask(t.id)"
                  >
                    <Check :size="13" />
                    <span>Approve</span>
                  </button>
                  <button
                    v-if="canWrite"
                    class="btn btn-danger btn-sm btn-icon-sm"
                    title="Reject Pending Ticket"
                    @click="rejectSingleTask(t.id)"
                  >
                    <X :size="13" />
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <PaginationBar
        v-model:page="pendingPage"
        v-model:page-size="pendingPageSize"
        :total-items="filteredPendingTasks.length"
        item-label="pending tickets"
      />
    </div>

    <!-- DIFF EDITOR PANEL (MONACO VIRTUALIZED DIFF) -->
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
            v-else-if="canWrite && liveDiff.irr_prefix_count > 0 && liveDiff.has_changes && liveDiff.peer?.router_id"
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
        :original-label="`Router Live (${liveDiff.router_prefix_count} prefixes · ${liveDiff.peer?.router_name || 'Template Only'})`"
        :modified-label="`bgpq4 Latest (${liveDiff.irr_prefix_count} prefixes · ${liveDiff.irr_fetch_status || 'n/a'})`"
        :side-by-side="sideBySide"
        :collapse-unchanged="collapseUnchanged"
        height="560px"
      />
    </div>

    <div v-else class="card empty-cell">
      Select a customer and BGP peer from the searchable dropdown bar above to inspect live <code>prefix-list</code> diffs.
    </div>
  </div>
</template>
