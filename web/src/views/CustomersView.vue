<!-- // Copyright (c) 2026 Alan <alan.xiao@cionsiu.com> -->
<!-- // SPDX-License-Identifier: AGPL-3.0-only -->
<script setup lang="ts">
// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

import { computed, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { FileCode2, Globe, Pencil, Plus, RefreshCw, Search, Trash2, Users, X } from 'lucide-vue-next'
import PaginationBar from '../components/PaginationBar.vue'
import { apiRequest } from '../api/client'
import { useAuth } from '../composables/useAuth'
import { useToast } from '../composables/useToast'

interface ASNRowForm {
  asn: number | string
  asn_v6: number | string
  label: string
}

const router = useRouter()
const { canWrite } = useAuth()
const { notify } = useToast()

const customers = ref<any[]>([])
const loading = ref(false)
const queryingCustId = ref<number | null>(null)
const searchQuery = ref('')
const statusFilter = ref<'' | 'enabled' | 'disabled'>('')
const asnModeFilter = ref<'' | 'single' | 'multi' | 'dual_v6'>('')
const page = ref(1)
const pageSize = ref(20)

watch([searchQuery, statusFilter, asnModeFilter], () => {
  page.value = 1
})

const showCustModal = ref(false)
const editingCustomer = ref<any | null>(null)
const autoQueryOnSave = ref(true)
const custForm = ref({
  customer_code: '',
  customer_name: '',
  asns: [{ asn: 65001, asn_v6: '', label: '' }] as ASNRowForm[],
  as_set_v4: '',
  as_set_v6: '',
  remark: '',
  enabled: true,
})

function getCustomerASNs(c: any): Array<{ asn: number; asn_v6?: number; label?: string }> {
  if (Array.isArray(c.asns) && c.asns.length > 0) {
    return c.asns.filter((x: any) => Number(x.asn) > 0)
  }
  if (c.asns_json) {
    try {
      const parsed = JSON.parse(c.asns_json)
      if (Array.isArray(parsed) && parsed.length > 0) {
        return parsed.filter((x: any) => Number(x.asn) > 0)
      }
    } catch {
      // fall through
    }
  }
  if (c.asn > 0) {
    return [{ asn: Number(c.asn), asn_v6: c.asn_v6 && c.asn_v6 > 0 ? Number(c.asn_v6) : 0 }]
  }
  return []
}

function hasDedicatedV6ASN(c: any): boolean {
  return getCustomerASNs(c).some((item) => item.asn_v6 && item.asn_v6 > 0 && item.asn_v6 !== item.asn)
}

const filteredCustomers = computed(() => {
  const kw = searchQuery.value.trim().toLowerCase()
  return customers.value.filter((c) => {
    if (statusFilter.value === 'enabled' && !c.enabled) return false
    if (statusFilter.value === 'disabled' && c.enabled) return false
    const asnList = getCustomerASNs(c)
    if (asnModeFilter.value === 'multi' && asnList.length < 2) return false
    if (asnModeFilter.value === 'single' && asnList.length !== 1) return false
    if (asnModeFilter.value === 'dual_v6' && !hasDedicatedV6ASN(c)) return false
    if (kw) {
      const asnTokens = asnList
        .map((a) => `AS${a.asn} ${a.asn} ${a.asn_v6 ? `AS${a.asn_v6} ${a.asn_v6}` : ''} ${a.label || ''}`)
        .join(' ')
      const polTokens = (c.irr_policies || [])
        .map((p: any) => `${p.policy_code} ${p.as_set_v4 || ''} ${p.as_set_v6 || ''}`)
        .join(' ')
      const hay = `${c.customer_code} ${c.customer_name} ${asnTokens} ${polTokens} ${c.as_set_v4 || ''} ${c.as_set_v6 || ''} ${c.remark || ''}`.toLowerCase()
      if (!hay.includes(kw)) return false
    }
    return true
  })
})

const pagedCustomers = computed(() => {
  const start = (Math.max(1, page.value) - 1) * pageSize.value
  return filteredCustomers.value.slice(start, start + pageSize.value)
})

const enabledCount = computed(() => customers.value.filter((c) => c.enabled).length)
const multiAsnCount = computed(() => customers.value.filter((c) => getCustomerASNs(c).length > 1).length)
const totalBoundAsnsCount = computed(() =>
  customers.value.reduce((acc, c) => acc + Math.max(1, getCustomerASNs(c).length), 0)
)

async function loadCustomers() {
  loading.value = true
  try {
    customers.value = (await apiRequest<any[]>('/customers')) || []
  } finally {
    loading.value = false
  }
}

function addASNRow() {
  custForm.value.asns.push({ asn: '', asn_v6: '', label: '' })
}

function removeASNRow(idx: number) {
  if (custForm.value.asns.length <= 1) return
  custForm.value.asns.splice(idx, 1)
}

function openNewCustomer() {
  editingCustomer.value = null
  autoQueryOnSave.value = true
  custForm.value = {
    customer_code: '',
    customer_name: '',
    asns: [{ asn: 65001, asn_v6: '', label: '' }],
    as_set_v4: '',
    as_set_v6: '',
    remark: '',
    enabled: true,
  }
  showCustModal.value = true
}

function openEditCustomer(c: any) {
  editingCustomer.value = c
  autoQueryOnSave.value = false
  const existingASNs = getCustomerASNs(c)
  custForm.value = {
    customer_code: c.customer_code,
    customer_name: c.customer_name,
    asns:
      existingASNs.length > 0
        ? existingASNs.map((item) => ({
            asn: item.asn,
            asn_v6: item.asn_v6 && item.asn_v6 > 0 && item.asn_v6 !== item.asn ? item.asn_v6 : '',
            label: item.label || '',
          }))
        : [{ asn: c.asn, asn_v6: c.asn_v6 && c.asn_v6 > 0 ? c.asn_v6 : '', label: '' }],
    as_set_v4: c.as_set_v4 || '',
    as_set_v6: c.as_set_v6 || '',
    remark: c.remark || '',
    enabled: Boolean(c.enabled),
  }
  showCustModal.value = true
}

async function saveCustomer() {
  const normalizedASNs: Array<{ asn: number; asn_v6?: number; label?: string }> = []
  const seenASN = new Set<number>()
  for (const row of custForm.value.asns) {
    const primary = Number(row.asn)
    if (!Number.isFinite(primary) || primary <= 0) {
      notify('Every ASN row must specify a valid positive ASN.', 'error')
      return
    }
    if (seenASN.has(primary)) continue
    seenASN.add(primary)
    const v6 = Number(row.asn_v6)
    normalizedASNs.push({
      asn: primary,
      asn_v6: Number.isFinite(v6) && v6 > 0 && v6 !== primary ? v6 : 0,
      label: (row.label || '').trim(),
    })
  }
  if (!normalizedASNs.length) {
    notify('At least one customer ASN is required.', 'error')
    return
  }

  const firstASN = normalizedASNs[0]!

  try {
    let saved: any
    if (editingCustomer.value) {
      const payload = {
        customer_code: custForm.value.customer_code.trim().toUpperCase(),
        customer_name: custForm.value.customer_name.trim(),
        asn: firstASN.asn,
        asn_v6: firstASN.asn_v6 || 0,
        asns: normalizedASNs,
        remark: custForm.value.remark.trim(),
        enabled: custForm.value.enabled,
      }
      saved = await apiRequest(`/customers/${editingCustomer.value.id}?profile_only=1`, {
        method: 'PUT',
        body: JSON.stringify(payload),
      })
      showCustModal.value = false
      await loadCustomers()
      notify(`Customer ${payload.customer_code} updated (${normalizedASNs.length} ASN${normalizedASNs.length > 1 ? 's' : ''}).`, 'success')
      return
    }

    const createPayload = {
      customer_code: custForm.value.customer_code.trim().toUpperCase(),
      customer_name: custForm.value.customer_name.trim(),
      asn: firstASN.asn,
      asn_v6: firstASN.asn_v6 || 0,
      asns: normalizedASNs,
      as_set_v4: custForm.value.as_set_v4.trim(),
      as_set_v6: custForm.value.as_set_v6.trim(),
      irr_server: '',
      aggregate_enabled: true,
      max_mask_v4: 0,
      max_mask_v6: 0,
      max_prefixes_v4: 100000,
      max_prefixes_v6: 100000,
      drop_guard_pct: 80,
      extra_prefixes_v4_json: '[]',
      extra_prefixes_v6_json: '[]',
      remark: custForm.value.remark.trim(),
      enabled: custForm.value.enabled,
    }

    saved = await apiRequest('/customers', {
      method: 'POST',
      body: JSON.stringify(createPayload),
    })

    const shouldQuery = autoQueryOnSave.value && createPayload.enabled && saved?.id
    showCustModal.value = false
    await loadCustomers()

    if (shouldQuery) {
      queryingCustId.value = saved.id
      notify(`Customer ${createPayload.customer_code} created — querying live bgpq4 (v4+v6)...`, 'info')
      try {
        const res = await apiRequest<{ outcomes: any[] }>(`/customers/${saved.id}/refresh-irr`, { method: 'POST' })
        const summary = (res.outcomes || [])
          .map((o) => `IPv${o.AddressFamily}: ${Number(o.PrefixCount || 0).toLocaleString('en-US')} pfxs (${o.Status})`)
          .join(' | ')
        notify(`${createPayload.customer_code} IRR queried — ${summary}`, 'success')
        await loadCustomers()
      } catch (qErr: any) {
        notify(`Customer created, but initial bgpq4 query failed: ${qErr.message}`, 'error')
      } finally {
        queryingCustId.value = null
      }
    } else {
      notify('Customer created.', 'success')
    }
  } catch (err: any) {
    notify(err.message, 'error')
  }
}

async function deleteCustomer(c: any) {
  if (!confirm(`Delete customer "${c.customer_code}" and all associated IRR policies & snapshots?`)) return
  try {
    await apiRequest(`/customers/${c.id}`, { method: 'DELETE' })
    notify('Customer deleted.', 'success')
    await loadCustomers()
  } catch (err: any) {
    notify(err.message, 'error')
  }
}

onMounted(loadCustomers)
</script>

<template>
  <div class="page-stack">
    <div class="page-header">
      <div>
        <h2 class="page-title">Customers Directory</h2>
        <p class="page-subtitle">
          Centralized master registry for downstream BGP customers, multiple bound ASNs per customer, and shared or ASN-dedicated IRR policy pools
        </p>
      </div>
      <button v-if="canWrite" class="btn btn-primary" @click="openNewCustomer">
        <Plus :size="15" />
        <span>New Customer</span>
      </button>
    </div>

    <div class="grid-metrics">
      <div class="card">
        <div class="metric-title">Registered Customers</div>
        <div class="metric-value">{{ customers.length }}</div>
        <div class="metric-sub">{{ totalBoundAsnsCount }} total customer ASNs bound</div>
      </div>
      <div class="card">
        <div class="metric-title">Active Accounts</div>
        <div class="metric-value">{{ enabledCount }}</div>
        <div class="metric-sub">Included in scheduled IRR Cron sync</div>
      </div>
      <div class="card">
        <div class="metric-title">Multi-ASN Customers</div>
        <div class="metric-value">{{ multiAsnCount }}</div>
        <div class="metric-sub">{{ customers.length - multiAsnCount }} single-ASN customer accounts</div>
      </div>
    </div>

    <div class="filter-bar">
      <div class="search-input-wrap" style="flex: 1; max-width: 340px">
        <Search :size="14" class="search-icon" />
        <input
          v-model="searchQuery"
          class="input input-sm"
          placeholder="Search customer code, organization, ASN, AS-SET..."
        />
      </div>
      <div class="filter-group">
        <span class="filter-label">ASN Mode:</span>
        <select v-model="asnModeFilter" class="select select-sm" style="width: auto">
          <option value="">All ASN Modes</option>
          <option value="single">Single ASN</option>
          <option value="multi">Multi-ASN (2+ ASNs)</option>
          <option value="dual_v6">Dedicated IPv6 ASN</option>
        </select>
      </div>
      <div class="filter-group">
        <span class="filter-label">Status:</span>
        <select v-model="statusFilter" class="select select-sm" style="width: auto">
          <option value="">All Customers</option>
          <option value="enabled">Enabled Only</option>
          <option value="disabled">Disabled Only</option>
        </select>
      </div>
      <button class="btn btn-sm" :disabled="loading" @click="loadCustomers">
        <RefreshCw :size="13" />
        <span>Refresh</span>
      </button>
    </div>

    <div class="card">
      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th>Customer Code</th>
              <th>Organization / Full Name</th>
              <th>Bound Customer ASNs</th>
              <th>IRR Policy Pool</th>
              <th>Service Remark</th>
              <th>Status</th>
              <th class="col-actions">Actions</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="!pagedCustomers.length">
              <td colspan="7" class="empty-cell">
                No customer records match your filter. Click <strong>New Customer</strong> to register a downstream customer.
              </td>
            </tr>
            <tr v-for="c in pagedCustomers" :key="c.id">
              <td>
                <strong class="mono" style="font-size: 13.5px">{{ c.customer_code }}</strong>
              </td>
              <td>{{ c.customer_name }}</td>
              <td>
                <div class="cell-row">
                  <span
                    v-for="item in getCustomerASNs(c).slice(0, 4)"
                    :key="item.asn"
                    class="badge badge-neutral mono"
                    :title="item.label || `AS${item.asn}`"
                  >
                    <strong>AS{{ item.asn }}</strong>
                    <template v-if="item.asn_v6 && item.asn_v6 !== item.asn"> / v6:AS{{ item.asn_v6 }}</template>
                    <template v-if="item.label"> &middot; {{ item.label }}</template>
                  </span>
                  <span v-if="getCustomerASNs(c).length > 4" class="badge badge-info">
                    +{{ getCustomerASNs(c).length - 4 }} more
                  </span>
                  <span v-else-if="getCustomerASNs(c).length > 1" class="badge badge-info">
                    {{ getCustomerASNs(c).length }} ASNs
                  </span>
                </div>
              </td>
              <td class="mono">
                <div class="cell-row">
                  <template v-if="(c.irr_policies || []).length > 0">
                    <span
                      v-for="pol in (c.irr_policies || []).slice(0, 2)"
                      :key="pol.id"
                      class="badge"
                      :class="pol.shared_prefix_list ? 'badge-info' : 'badge-neutral'"
                      :title="pol.display_name || pol.policy_code"
                    >
                      {{ (c.irr_policies || []).length > 1 || pol.policy_code !== 'DEFAULT' ? `${pol.policy_code}: ` : '' }}{{ pol.as_set_v4 || `AS${pol.origin_asn || c.asn}` }}
                    </span>
                    <span v-if="(c.irr_policies || []).length > 2" class="badge badge-info">
                      +{{ c.irr_policies.length - 2 }} more
                    </span>
                  </template>
                  <span v-else style="color: var(--text-muted); font-size: 12px">No IRR Policy</span>
                  <span v-if="queryingCustId === c.id" class="badge badge-info">Querying...</span>
                </div>
              </td>
              <td style="color: var(--text-secondary)">{{ c.remark || '-' }}</td>
              <td>
                <span class="badge" :class="c.enabled ? 'badge-success' : 'badge-neutral'">
                  {{ c.enabled ? 'Enabled' : 'Disabled' }}
                </span>
              </td>
              <td class="col-actions">
                <div class="table-actions">
                  <button
                    class="btn btn-sm"
                    title="Configure Shared or Per-ASN IRR Policies"
                    @click="router.push({ path: '/irr', query: { customer_id: c.id } })"
                  >
                    <Globe :size="13" />
                    <span>Policies ({{ (c.irr_policies || []).length }})</span>
                  </button>
                  <button
                    class="btn btn-sm"
                    title="View or Create BGP Peer Templates"
                    @click="router.push({ path: '/peers', query: { customer_id: c.id } })"
                  >
                    <FileCode2 :size="13" />
                    <span>Peers</span>
                  </button>
                  <button
                    v-if="canWrite"
                    class="btn btn-sm btn-icon-sm"
                    title="Edit Customer & ASNs"
                    @click="openEditCustomer(c)"
                  >
                    <Pencil :size="13" />
                  </button>
                  <button
                    v-if="canWrite"
                    class="btn btn-danger btn-sm btn-icon-sm"
                    title="Delete Customer"
                    @click="deleteCustomer(c)"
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
        v-model:page="page"
        v-model:page-size="pageSize"
        :total-items="filteredCustomers.length"
        item-label="customers"
      />
    </div>

    <!-- MODAL: CREATE / EDIT CUSTOMER (MULTI-ASN SUPPORTED) -->
    <div v-if="showCustModal" class="modal-backdrop" @click.self="showCustModal = false">
      <div class="modal-panel modal-lg">
        <div class="modal-header">
          <div class="modal-title-group">
            <div class="modal-icon">
              <Users :size="18" />
            </div>
            <div>
              <h3 class="modal-title">{{ editingCustomer ? 'Edit Customer & Bound ASNs' : 'Create New Customer' }}</h3>
              <p class="modal-subtitle">
                Bind one or multiple ASNs to a single customer entity — ASNs can share one AS-SET or use separate AS-SET policies in IRR Policies
              </p>
            </div>
          </div>
          <button type="button" class="btn btn-icon" title="Close" @click="showCustModal = false">
            <X :size="15" />
          </button>
        </div>

        <form @submit.prevent="saveCustomer">
          <div class="modal-body">
            <div class="form-section">
              <div class="form-section-head">
                <span class="form-section-title">1. Customer Identity</span>
                <span class="form-section-desc">Used across Junos policy naming and dropdown selectors</span>
              </div>
              <div class="form-row-2">
                <div class="form-field">
                  <label><span>Customer Short Code <span class="req">*</span></span></label>
                  <input v-model="custForm.customer_code" class="input mono" placeholder="e.g. CUST01" required />
                  <span class="field-hint">Uppercase identifier embedded in Junos policy and prefix-list names.</span>
                </div>
                <div class="form-field">
                  <label><span>Organization / Full Name <span class="req">*</span></span></label>
                  <input v-model="custForm.customer_name" class="input" placeholder="e.g. Example Telecom Ltd." required />
                  <span class="field-hint">Display name shown in customer selectors and audit logs.</span>
                </div>
              </div>
            </div>

            <div class="form-section">
              <div class="form-section-head">
                <span class="form-section-title">
                  2. Bound Autonomous System Numbers ({{ custForm.asns.length }} ASN{{ custForm.asns.length > 1 ? 's' : '' }})
                </span>
                <button type="button" class="btn btn-sm" @click="addASNRow">
                  <Plus :size="13" />
                  <span>Add Another ASN</span>
                </button>
              </div>
              <span class="field-hint" style="display: block; margin-bottom: 8px">
                Add all ASNs owned by this customer that peer with your network. Row #1 acts as the primary default ASN; each BGP Peer session can select any ASN listed here.
              </span>

              <div style="display: flex; flex-direction: column; gap: 8px">
                <div
                  v-for="(row, idx) in custForm.asns"
                  :key="idx"
                  class="card"
                  style="padding: 10px 12px; background: var(--bg-surface)"
                >
                  <div class="asn-row-grid">
                    <div class="form-field" style="margin: 0">
                      <label>
                        <span>{{ idx === 0 ? 'Primary / IPv4 ASN' : `Additional ASN #${idx + 1}` }} <span class="req">*</span></span>
                      </label>
                      <input
                        v-model.number="row.asn"
                        type="number"
                        min="1"
                        class="input input-sm mono"
                        placeholder="e.g. 65001"
                        required
                      />
                    </div>
                    <div class="form-field" style="margin: 0">
                      <label><span>Dedicated IPv6 ASN</span></label>
                      <input
                        v-model="row.asn_v6"
                        type="number"
                        min="1"
                        class="input input-sm mono"
                        placeholder="Optional (same as ASN)"
                      />
                    </div>
                    <div class="form-field" style="margin: 0">
                      <label><span>Region / Role Label</span></label>
                      <input
                        v-model="row.label"
                        class="input input-sm"
                        placeholder="Optional (e.g. APAC Transit, IXP)"
                      />
                    </div>
                    <button
                      type="button"
                      class="btn btn-danger btn-sm btn-icon-sm"
                      :disabled="custForm.asns.length <= 1"
                      title="Remove ASN"
                      @click="removeASNRow(idx)"
                    >
                      <Trash2 :size="13" />
                    </button>
                  </div>
                </div>
              </div>
            </div>

            <div v-if="!editingCustomer" class="form-section">
              <div class="form-section-head">
                <span class="form-section-title">3. Initial Default IRR AS-SET (Optional Quick Setup)</span>
                <span class="form-section-desc">Additional shared or per-ASN IRR policies can be added anytime in IRR Policies</span>
              </div>
              <div class="form-row-2">
                <div class="form-field">
                  <label><span>IPv4 / Shared AS-SET</span></label>
                  <input
                    v-model="custForm.as_set_v4"
                    class="input mono"
                    placeholder="Optional (e.g. AS-EXAMPLE; blank queries AS<ASN>)"
                  />
                  <span class="field-hint">Creates the initial DEFAULT policy; add more policies in IRR Policies for multi-AS-SET setups.</span>
                </div>
                <div class="form-field">
                  <label>
                    <span>IPv6 AS-SET</span>
                    <button
                      v-if="custForm.as_set_v4"
                      type="button"
                      class="label-link"
                      @click="custForm.as_set_v6 = custForm.as_set_v4"
                    >
                      Copy IPv4 AS-SET
                    </button>
                  </label>
                  <input
                    v-model="custForm.as_set_v6"
                    class="input mono"
                    placeholder="Optional (blank reuses IPv4 AS-SET or v6 ASN)"
                  />
                  <span class="field-hint">Leave blank to reuse the shared Dual-Stack AS-SET.</span>
                </div>
              </div>
            </div>

            <div v-else class="info-banner">
              <strong>IRR Policy Pool Preserved:</strong> Saving changes here updates customer identity and bound ASNs without overwriting existing IRR policies. Manage shared or ASN-specific <code>AS-SET</code> objects in
              <a
                href="/irr"
                @click.prevent="showCustModal = false; router.push({ path: '/irr', query: { customer_id: editingCustomer.id } })"
              >
                IRR Policies ({{ (editingCustomer.irr_policies || []).length }})
              </a>.
            </div>

            <div class="form-section">
              <div class="form-section-head">
                <span class="form-section-title">{{ editingCustomer ? '3. Notes & Account Status' : '4. Notes & Immediate IRR Sync' }}</span>
              </div>
              <div class="form-field">
                <label><span>Service Remark</span></label>
                <input v-model="custForm.remark" class="input" placeholder="Optional circuit ID, account note, or NOC contact" />
              </div>

              <label v-if="!editingCustomer" class="choice-card" :class="{ 'is-checked': autoQueryOnSave }">
                <input v-model="autoQueryOnSave" type="checkbox" />
                <span class="choice-card-body">
                  <span class="choice-card-title">Query Live IRR (<code>bgpq4</code> v4+v6) Immediately After Saving</span>
                  <span class="choice-card-sub">
                    Populates IPv4 and IPv6 prefix-list v1 snapshots right away — even if no BGP Peer is created yet.
                  </span>
                </span>
              </label>

              <label class="choice-card" :class="{ 'is-checked': custForm.enabled }">
                <input v-model="custForm.enabled" type="checkbox" />
                <span class="choice-card-body">
                  <span class="choice-card-title">Customer Account Enabled</span>
                  <span class="choice-card-sub">
                    Include all enabled IRR policies of this customer in scheduled Cron <code>bgpq4</code> synchronization.
                  </span>
                </span>
              </label>
            </div>
          </div>

          <div class="modal-footer">
            <button type="button" class="btn" @click="showCustModal = false">Cancel</button>
            <button type="submit" class="btn btn-primary">
              {{ editingCustomer ? 'Save Customer & ASNs' : 'Create Customer' }}
            </button>
          </div>
        </form>
      </div>
    </div>
  </div>
</template>
