<!-- // Copyright (c) 2026 Alan <alan.xiao@cionsiu.com> -->
<!-- // SPDX-License-Identifier: AGPL-3.0-only -->
<script setup lang="ts">
// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { RefreshCw, RotateCcw } from 'lucide-vue-next'
import MonacoDiffViewer from '../components/MonacoDiffViewer.vue'
import SearchableSelect from '../components/SearchableSelect.vue'
import { apiRequest } from '../api/client'
import { useAuth } from '../composables/useAuth'
import { useTimezone } from '../composables/useTimezone'
import { useToast } from '../composables/useToast'

const route = useRoute()
const { canWrite } = useAuth()
const { formatDateTime, ensureTimezoneLoaded } = useTimezone()
const { notify } = useToast()

const customers = ref<any[]>([])
const peers = ref<any[]>([])
const selectedCustomerId = ref<number>(0)
const selectedPeerId = ref<number>(0)
const revisions = ref<any[]>([])
const fromVer = ref<number>(0)
const toVer = ref<number>(0)
const diffData = ref<any>(null)
const displayMode = ref<'stanza' | 'cidr'>('stanza')
const rollingBack = ref(false)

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
    label: `${p.customer_code} · ${p.router_name || 'Template Only'} (${p.logical_system || 'Global'}) · ${p.prefix_list_name}`,
    sublabel: `Neighbor ${p.neighbor_ip}`,
    keywords: `${p.neighbor_ip} ${p.bgp_group_name}`,
  }))
)

async function loadInitial() {
  const [custList, peerList] = await Promise.all([
    apiRequest<any[]>('/customers'),
    apiRequest<any[]>('/peers'),
  ])
  customers.value = custList || []
  peers.value = peerList || []

  const qId = Number(route.query.peer_id || 0)
  if (qId > 0) {
    selectedPeerId.value = qId
  } else if (filteredPeers.value.length > 0) {
    selectedPeerId.value = filteredPeers.value[0].id
  }
  if (selectedPeerId.value > 0) {
    await loadRevisions()
  }
}

async function onCustomerFilterChange() {
  const list = filteredPeers.value
  if (list.length > 0 && !list.some((p) => p.id === selectedPeerId.value)) {
    selectedPeerId.value = list[0].id
    await loadRevisions()
  } else if (!list.length) {
    selectedPeerId.value = 0
    revisions.value = []
    diffData.value = null
  }
}

async function loadRevisions() {
  if (!selectedPeerId.value) return
  revisions.value = (await apiRequest<any[]>(`/peers/${selectedPeerId.value}/router-revisions`)) || []
  diffData.value = null
  if (revisions.value.length >= 2) {
    toVer.value = revisions.value[0].version_no
    fromVer.value = revisions.value[1].version_no
    await loadVersionDiff()
  } else if (revisions.value.length === 1) {
    toVer.value = revisions.value[0].version_no
    fromVer.value = revisions.value[0].version_no
    await loadVersionDiff()
  }
}

async function loadVersionDiff() {
  if (!selectedPeerId.value || !fromVer.value || !toVer.value) return
  diffData.value = await apiRequest(
    `/peers/${selectedPeerId.value}/router-diff?from=v${fromVer.value}&to=v${toVer.value}`
  )
}

async function rollbackTo(versionNo: number) {
  if (!confirm(`Roll back this Peer's router prefix-list to historical revision v${versionNo} via NETCONF?`)) return
  rollingBack.value = true
  try {
    await apiRequest(`/peers/${selectedPeerId.value}/rollback/v${versionNo}`, { method: 'POST' })
    notify(`Successfully rolled back router prefix-list to v${versionNo}.`, 'success')
    await loadRevisions()
  } catch (err: any) {
    notify(err.message, 'error')
  } finally {
    rollingBack.value = false
  }
}

function sourceBadge(src: string) {
  switch (src) {
    case 'auto_apply':
      return 'badge-success'
    case 'manual_approve':
      return 'badge-info'
    case 'rollback':
      return 'badge-warning'
    default:
      return 'badge-danger'
  }
}

onMounted(loadInitial)
</script>

<template>
  <div class="page-stack">
    <div class="page-header">
      <div>
        <h2 class="page-title">Router Oxidized-Style Configuration History</h2>
        <p class="page-subtitle">
          Select customer and peer via searchable dropdown to inspect historical router <code>prefix-list</code> revisions and perform 1-click NETCONF rollbacks
        </p>
      </div>
      <button class="btn btn-sm" @click="loadInitial">
        <RefreshCw :size="14" />
        <span>Refresh</span>
      </button>
    </div>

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
          placeholder="-- Select Peer --"
          search-placeholder="Search peer by customer, router, IP, PL..."
          @change="loadRevisions"
        />
      </div>
    </div>

    <div class="card">
      <div v-if="!revisions.length" class="empty-cell">
        No historical router revisions collected for this Peer yet. Trigger router collection or sync first.
      </div>

      <template v-else>
        <div
          style="display: flex; justify-content: space-between; align-items: center; flex-wrap: wrap; gap: 12px; margin-bottom: 14px"
        >
          <div style="display: flex; gap: 10px; align-items: center; flex-wrap: wrap">
            <span class="filter-label">From:</span>
            <select v-model.number="fromVer" class="select select-sm" style="width: auto" @change="loadVersionDiff">
              <option v-for="r in revisions" :key="r.id" :value="r.version_no">
                v{{ r.version_no }} ({{ r.change_source }} &middot; {{ r.prefix_count }} pfxs)
              </option>
            </select>
            <span class="filter-label">To:</span>
            <select v-model.number="toVer" class="select select-sm" style="width: auto" @change="loadVersionDiff">
              <option v-for="r in revisions" :key="r.id" :value="r.version_no">
                v{{ r.version_no }} ({{ r.change_source }} &middot; {{ r.prefix_count }} pfxs)
              </option>
            </select>
            <span v-if="diffData" class="badge badge-info mono">
              +{{ diffData.added_count }} / -{{ diffData.removed_count }}
            </span>
          </div>

          <div class="tabs">
            <button class="tab-btn" :class="{ active: displayMode === 'stanza' }" @click="displayMode = 'stanza'">
              Oxidized Junos Stanza
            </button>
            <button class="tab-btn" :class="{ active: displayMode === 'cidr' }" @click="displayMode = 'cidr'">
              Canonical CIDR
            </button>
          </div>
        </div>

        <MonacoDiffViewer
          v-if="diffData"
          :original-text="(displayMode === 'stanza' ? diffData.left_stanza : diffData.left_text) || ''"
          :modified-text="(displayMode === 'stanza' ? diffData.right_stanza : diffData.right_text) || ''"
          :original-label="`Router Revision v${fromVer}`"
          :modified-label="`Router Revision v${toVer}`"
          height="420px"
        />

        <div class="table-wrap" style="margin-top: 18px">
          <table class="data-table">
            <thead>
              <tr>
                <th>Revision</th>
                <th>Change Source</th>
                <th>Operator</th>
                <th>Prefixes</th>
                <th>Delta</th>
                <th>Archived At</th>
                <th v-if="canWrite" class="col-actions">Rollback</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="r in revisions" :key="r.id">
                <td class="mono"><strong>v{{ r.version_no }}</strong></td>
                <td><span class="badge" :class="sourceBadge(r.change_source)">{{ r.change_source }}</span></td>
                <td class="mono">{{ r.operator }}</td>
                <td class="mono">{{ Number(r.prefix_count || 0).toLocaleString('en-US') }}</td>
                <td class="mono">
                  <span style="color: var(--success)">+{{ r.added_count }}</span> /
                  <span style="color: var(--danger)">-{{ r.removed_count }}</span>
                </td>
                <td class="mono" style="font-size: 12px; color: var(--text-muted); white-space: nowrap">
                  {{ formatDateTime(r.created_at) }}
                </td>
                <td v-if="canWrite" class="col-actions">
                  <div class="table-actions">
                    <button class="btn btn-sm" :disabled="rollingBack" @click="rollbackTo(r.version_no)">
                      <RotateCcw :size="13" />
                      <span>Rollback to v{{ r.version_no }}</span>
                    </button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </template>
    </div>
  </div>
</template>
