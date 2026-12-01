<!-- // Copyright (c) 2026 Alan <alan.xiao@cionsiu.com> -->
<script setup lang="ts">
// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>

import { computed, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { FileCode2, Globe, Pencil, Plus, RefreshCw, Search, Trash2, Users, X } from 'lucide-vue-next'
import PaginationBar from '../components/PaginationBar.vue'
import { apiRequest } from '../api/client'
import { useAuth } from '../composables/useAuth'
import { useToast } from '../composables/useToast'

const router = useRouter()
const { canWrite } = useAuth()
const { notify } = useToast()

const customers = ref<any[]>([])
const loading = ref(false)
const queryingCustId = ref<number | null>(null)
const searchQuery = ref('')
const statusFilter = ref<'' | 'enabled' | 'disabled'>('')
const asnModeFilter = ref<'' | 'shared' | 'dual'>('')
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
  asn: 65001,
  asn_v6: '' as string | number,
  as_set_v4: '',
  as_set_v6: '',
  remark: '',
  enabled: true,
})

const filteredCustomers = computed(() => {
  const kw = searchQuery.value.trim().toLowerCase()
  return customers.value.filter((c) => {
    if (statusFilter.value === 'enabled' && !c.enabled) return false
    if (statusFilter.value === 'disabled' && c.enabled) return false
    const isDual = Boolean(c.asn_v6 && c.asn_v6 > 0 && c.asn_v6 !== c.asn)
    if (asnModeFilter.value === 'dual' && !isDual) return false
    if (asnModeFilter.value === 'shared' && isDual) return false
    if (kw) {
      const hay = `${c.customer_code} ${c.customer_name} AS${c.asn} ${c.asn} ${c.asn_v6 || ''} ${c.as_set_v4 || ''} ${c.as_set_v6 || ''} ${c.remark || ''}`.toLowerCase()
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
const dualAsnCount = computed(() => customers.value.filter((c) => c.asn_v6 && c.asn_v6 > 0 && c.asn_v6 !== c.asn).length)

async function loadCustomers() {
  loading.value = true
  try {
    customers.value = (await apiRequest<any[]>('/customers')) || []
  } finally {
    loading.value = false
  }
}

function openNewCustomer() {
  editingCustomer.value = null
  autoQueryOnSave.value = true
  custForm.value = {
    customer_code: '',
    customer_name: '',
    asn: 65001,
    asn_v6: '',
    as_set_v4: '',
    as_set_v6: '',
    remark: '',
    enabled: true,
  }
  showCustModal.value = true
}

function openEditCustomer(c: any) {
  editingCustomer.value = c
  autoQueryOnSave.value = true
  custForm.value = {
    customer_code: c.customer_code,
    customer_name: c.customer_name,
    asn: c.asn,
    asn_v6: c.asn_v6 && c.asn_v6 > 0 ? c.asn_v6 : '',
    as_set_v4: c.as_set_v4 || '',
    as_set_v6: c.as_set_v6 || '',
    remark: c.remark || '',
    enabled: Boolean(c.enabled),
  }
  showCustModal.value = true
}

async function saveCustomer() {
  const parsedV6ASN = Number(custForm.value.asn_v6)
  const baseIRR = editingCustomer.value
    ? {
        irr_server: editingCustomer.value.irr_server || '',
        aggregate_enabled: editingCustomer.value.aggregate_enabled ?? true,
        max_mask_v4: editingCustomer.value.max_mask_v4 || 0,
        max_mask_v6: editingCustomer.value.max_mask_v6 || 0,
        max_prefixes_v4: editingCustomer.value.max_prefixes_v4 ?? 100000,
        max_prefixes_v6: editingCustomer.value.max_prefixes_v6 ?? 100000,
        drop_guard_pct: editingCustomer.value.drop_guard_pct || 80,
        extra_prefixes_v4_json: editingCustomer.value.extra_prefixes_v4_json || '[]',
        extra_prefixes_v6_json: editingCustomer.value.extra_prefixes_v6_json || '[]',
      }
    : {
        irr_server: '',
        aggregate_enabled: true,
        max_mask_v4: 0,
        max_mask_v6: 0,
        max_prefixes_v4: 100000,
        max_prefixes_v6: 100000,
        drop_guard_pct: 80,
        extra_prefixes_v4_json: '[]',
        extra_prefixes_v6_json: '[]',
      }

  const payload = {
    ...baseIRR,
    customer_code: custForm.value.customer_code.trim().toUpperCase(),
    customer_name: custForm.value.customer_name.trim(),
    asn: Number(custForm.value.asn),
    asn_v6: Number.isFinite(parsedV6ASN) && parsedV6ASN > 0 ? parsedV6ASN : 0,
    as_set_v4: custForm.value.as_set_v4.trim(),
    as_set_v6: custForm.value.as_set_v6.trim(),
    remark: custForm.value.remark.trim(),
    enabled: custForm.value.enabled,
  }

  try {
    let saved: any
    if (editingCustomer.value) {
      saved = await apiRequest(`/customers/${editingCustomer.value.id}`, {
        method: 'PUT',
        body: JSON.stringify(payload),
      })
    } else {
      saved = await apiRequest('/customers', {
        method: 'POST',
        body: JSON.stringify(payload),
      })
    }

    const shouldQuery = autoQueryOnSave.value && payload.enabled && saved?.id
    showCustModal.value = false
    await loadCustomers()

    if (shouldQuery) {
      queryingCustId.value = saved.id
      notify(`Customer ${payload.customer_code} saved — querying live bgpq4 (v4+v6)...`, 'info')
      try {
        const res = await apiRequest<{ outcomes: any[] }>(`/customers/${saved.id}/refresh-irr`, { method: 'POST' })
        const summary = (res.outcomes || [])
          .map((o) => `IPv${o.AddressFamily}: ${o.PrefixCount} pfxs (${o.Status})`)
          .join(' | ')
        notify(`${payload.customer_code} IRR queried — ${summary}`, 'success')
        await loadCustomers()
      } catch (qErr: any) {
        notify(`Customer saved, but initial bgpq4 query failed: ${qErr.message}`, 'error')
      } finally {
        queryingCustId.value = null
      }
    } else {
      notify(editingCustomer.value ? 'Customer profile updated.' : 'Customer created.', 'success')
    }
  } catch (err: any) {
    notify(err.message, 'error')
  }
}

async function deleteCustomer(c: any) {
  if (!confirm(`Delete customer "${c.customer_code}" and its associated IRR snapshots?`)) return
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
          Centralized master registry for downstream BGP customers and Autonomous System Numbers — supports IRR-only prefix tracking without BGP peer creation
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
        <div class="metric-sub">Master downstream customer entities</div>
      </div>
      <div class="card">
        <div class="metric-title">Active Accounts</div>
        <div class="metric-value">{{ enabledCount }}</div>
        <div class="metric-sub">Included in scheduled IRR Cron sync</div>
      </div>
      <div class="card">
        <div class="metric-title">Separate IPv4 / IPv6 ASNs</div>
        <div class="metric-value">{{ dualAsnCount }}</div>
        <div class="metric-sub">{{ customers.length - dualAsnCount }} using unified Dual-Stack ASN</div>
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
          <option value="shared">Shared Dual-Stack ASN</option>
          <option value="dual">Dedicated IPv6 ASN</option>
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
              <th>Primary ASN (IPv4)</th>
              <th>IPv6 ASN Mode</th>
              <th>IRR Object (`AS-SET`)</th>
              <th>Service Remark</th>
              <th>Status</th>
              <th>Actions</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="!pagedCustomers.length">
              <td colspan="8" class="empty-cell">
                No customer records match your filter. Click <strong>New Customer</strong> to register a downstream customer.
              </td>
            </tr>
            <tr v-for="c in pagedCustomers" :key="c.id">
              <td>
                <strong class="mono" style="font-size: 13.5px">{{ c.customer_code }}</strong>
              </td>
              <td>{{ c.customer_name }}</td>
              <td class="mono">
                <strong>AS{{ c.asn }}</strong>
              </td>
              <td class="mono">
                <template v-if="c.asn_v6 && c.asn_v6 !== c.asn">
                  <span>AS{{ c.asn_v6 }}</span>
                  <span class="badge badge-info" style="margin-left: 6px">Dedicated v6</span>
                </template>
                <template v-else>
                  <span style="color: var(--text-muted)">AS{{ c.asn }}</span>
                  <span class="badge badge-neutral" style="margin-left: 6px">Shared v4+v6</span>
                </template>
              </td>
              <td class="mono">
                <span>{{ c.as_set_v4 || `AS${c.asn}` }}</span>
                <span v-if="queryingCustId === c.id" class="badge badge-info" style="margin-left: 6px">Querying...</span>
              </td>
              <td style="color: var(--text-secondary)">{{ c.remark || '-' }}</td>
              <td>
                <span class="badge" :class="c.enabled ? 'badge-success' : 'badge-neutral'">
                  {{ c.enabled ? 'Enabled' : 'Disabled' }}
                </span>
              </td>
              <td>
                <div style="display: flex; gap: 6px; flex-wrap: wrap">
                  <button
                    class="btn btn-sm"
                    title="Configure IRR Policy & Prefix Snapshots"
                    @click="router.push({ path: '/irr', query: { customer_id: c.id } })"
                  >
                    <Globe :size="13" />
                    <span>IRR Policy</span>
                  </button>
                  <button
                    class="btn btn-sm"
                    title="View or Create BGP Peer Templates"
                    @click="router.push({ path: '/peers', query: { customer_id: c.id } })"
                  >
                    <FileCode2 :size="13" />
                    <span>Peers</span>
                  </button>
                  <button v-if="canWrite" class="btn btn-sm" title="Edit Customer" @click="openEditCustomer(c)">
                    <Pencil :size="13" />
                    <span>Edit</span>
                  </button>
                  <button v-if="canWrite" class="btn btn-danger btn-sm" title="Delete Customer" @click="deleteCustomer(c)">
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

    <!-- MODAL: CREATE / EDIT CUSTOMER -->
    <div v-if="showCustModal" class="modal-backdrop" @click.self="showCustModal = false">
      <div class="modal-panel modal-md">
        <div class="modal-header">
          <div class="modal-title-group">
            <div class="modal-icon">
              <Users :size="18" />
            </div>
            <div>
              <h3 class="modal-title">{{ editingCustomer ? 'Edit Customer Profile' : 'Create New Customer' }}</h3>
              <p class="modal-subtitle">
                Register downstream customer identity, ASN, and optional AS-SET — automatically queries live bgpq4 upon saving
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
                <span class="form-section-desc">Used across policy naming and dropdown selectors</span>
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
                <span class="form-section-title">2. Autonomous System &amp; IRR `AS-SET`</span>
                <span class="form-section-desc">Supports Dual-Stack ASN and optional AS-SET quick entry</span>
              </div>
              <div class="form-row-2">
                <div class="form-field">
                  <label><span>Primary / IPv4 ASN <span class="req">*</span></span></label>
                  <input v-model.number="custForm.asn" type="number" min="1" class="input mono" required />
                  <span class="field-hint">Covers both IPv4 and IPv6 sessions when IPv6 ASN is left blank.</span>
                </div>
                <div class="form-field">
                  <label><span>Dedicated IPv6 ASN</span></label>
                  <input
                    v-model="custForm.asn_v6"
                    type="number"
                    min="1"
                    class="input mono"
                    placeholder="Optional (blank = same as Primary ASN)"
                  />
                  <span class="field-hint">Fill only if the customer peers IPv6 under a different ASN.</span>
                </div>
              </div>

              <div class="form-row-2">
                <div class="form-field">
                  <label><span>IPv4 / Shared `AS-SET`</span></label>
                  <input
                    v-model="custForm.as_set_v4"
                    class="input mono"
                    placeholder="Optional (e.g. AS-EXAMPLE; blank queries AS<ASN>)"
                  />
                  <span class="field-hint">Advanced IRRd -h, -m, and ceilings can be tuned in IRR Policies.</span>
                </div>
                <div class="form-field">
                  <label>
                    <span>IPv6 `AS-SET`</span>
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

            <div class="form-section">
              <div class="form-section-head">
                <span class="form-section-title">3. Notes &amp; Immediate IRR Sync</span>
              </div>
              <div class="form-field">
                <label><span>Service Remark</span></label>
                <input v-model="custForm.remark" class="input" placeholder="Optional circuit ID, account note, or NOC contact" />
              </div>

              <label class="choice-card" :class="{ 'is-checked': autoQueryOnSave }">
                <input v-model="autoQueryOnSave" type="checkbox" />
                <span class="choice-card-body">
                  <span class="choice-card-title">Query Live IRR (`bgpq4` v4+v6) Immediately After Saving</span>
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
                    Include in scheduled Cron <code>bgpq4</code> synchronization and BGP Peer Turn-Up templates.
                  </span>
                </span>
              </label>
            </div>
          </div>

          <div class="modal-footer">
            <button type="button" class="btn" @click="showCustModal = false">Cancel</button>
            <button type="submit" class="btn btn-primary">
              {{ editingCustomer ? 'Save Changes' : 'Create Customer' }}
            </button>
          </div>
        </form>
      </div>
    </div>
  </div>
</template>
