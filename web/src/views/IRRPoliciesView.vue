<!-- // Copyright (c) 2026 Alan <alan.xiao@cionsiu.com> -->
<script setup lang="ts">
// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>

import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Clock, Globe, History, Info, RefreshCw, Search, Sliders, X } from 'lucide-vue-next'
import MonacoDiffViewer from '../components/MonacoDiffViewer.vue'
import PaginationBar from '../components/PaginationBar.vue'
import SearchableSelect from '../components/SearchableSelect.vue'
import { apiRequest } from '../api/client'
import { useAuth } from '../composables/useAuth'
import { useTimezone } from '../composables/useTimezone'
import { useToast } from '../composables/useToast'

const route = useRoute()
const router = useRouter()
const { canWrite } = useAuth()
const { formatDateTime, setSystemTimezone } = useTimezone()
const { notify } = useToast()

const customers = ref<any[]>([])
const filterCustomerId = ref<number>(0)
const searchKeyword = ref('')
const snapStatusFilter = ref('')
const page = ref(1)
const pageSize = ref(20)
const busyCustId = ref<number | null>(null)
const globalMaxMaskV4 = ref<number>(24)
const globalMaxMaskV6 = ref<number>(48)

watch([filterCustomerId, searchKeyword, snapStatusFilter], () => {
  page.value = 1
})

// IRR Policy Modal (Select Customer via Searchable Dropdown)
const showPolicyModal = ref(false)
const policyCustomerId = ref<number>(0)
const autoQueryOnSave = ref(true)
const policyForm = ref({
  as_set_v4: '',
  as_set_v6: '',
  irr_server: '',
  aggregate_enabled: true,
  max_mask_v4: '' as string | number,
  max_mask_v6: '' as string | number,
  max_prefixes_v4: 100000,
  max_prefixes_v6: 100000,
  drop_guard_pct: 80,
  extra_v4_lines: '',
  extra_v6_lines: '',
})

// IRR History & Diff Modal (Diff comparison — intentionally unpaginated)
const showHistoryModal = ref(false)
const selectedCustomer = ref<any>(null)
const historyAF = ref<4 | 6>(4)
const revisions = ref<any[]>([])
const fromVer = ref<number>(0)
const toVer = ref<number>(0)
const diffResult = ref<any>(null)

const currentHistorySnap = computed(() => {
  if (!selectedCustomer.value) return null
  const fresh = customers.value.find((c) => c.id === selectedCustomer.value.id) || selectedCustomer.value
  return getSnap(fresh, historyAF.value)
})

const customerFilterOptions = computed(() => [
  { value: 0, label: `All Customers (${customers.value.length})` },
  ...customers.value.map((c) => ({
    value: c.id,
    label: `${c.customer_code} — ${c.customer_name}`,
    sublabel: c.asn_v6 && c.asn_v6 !== c.asn ? `v4 AS${c.asn} / v6 AS${c.asn_v6}` : `AS${c.asn}`,
    keywords: `AS${c.asn} ${c.asn_v6 || ''} ${c.as_set_v4 || ''} ${c.as_set_v6 || ''}`,
  })),
])

const customerModalOptions = computed(() =>
  customers.value.map((c) => ({
    value: c.id,
    label: `${c.customer_code} — ${c.customer_name}`,
    sublabel: c.asn_v6 && c.asn_v6 !== c.asn ? `v4 AS${c.asn} / v6 AS${c.asn_v6}` : `AS${c.asn}`,
    keywords: `AS${c.asn} ${c.asn_v6 || ''} ${c.as_set_v4 || ''} ${c.as_set_v6 || ''}`,
  }))
)

function matchesSnapFilter(c: any, f: string): boolean {
  if (!f) return true
  const s4 = getSnap(c, 4)
  const s6 = getSnap(c, 6)
  if (f === 'unqueried') return !s4 && !s6
  if (f === 'ok') return s4?.fetch_status === 'ok' || s6?.fetch_status === 'ok'
  if (f === 'blocked') {
    const blocked = (s: any) =>
      s &&
      s.fetch_status !== 'ok' &&
      !(s.latest_version_no === 0 && s.fetch_status === 'empty_blocked')
    return Boolean(blocked(s4) || blocked(s6))
  }
  return true
}

const filteredCustomers = computed(() => {
  const kw = searchKeyword.value.trim().toLowerCase()
  return customers.value.filter((c) => {
    if (filterCustomerId.value > 0 && c.id !== filterCustomerId.value) return false
    if (!matchesSnapFilter(c, snapStatusFilter.value)) return false
    if (kw) {
      const hay = `${c.customer_code} ${c.customer_name} AS${c.asn} ${c.asn_v6 || ''} ${c.as_set_v4 || ''} ${c.as_set_v6 || ''} ${c.irr_server || ''}`.toLowerCase()
      if (!hay.includes(kw)) return false
    }
    return true
  })
})

const pagedCustomers = computed(() => {
  const start = (Math.max(1, page.value) - 1) * pageSize.value
  return filteredCustomers.value.slice(start, start + pageSize.value)
})

const selectedPolicyCustomer = computed(() => customers.value.find((c) => c.id === policyCustomerId.value) || null)

async function loadData() {
  const [custs, st] = await Promise.all([
    apiRequest<any[]>('/customers'),
    apiRequest<{ settings: any[]; scheduler?: any }>('/settings'),
  ])
  customers.value = custs || []
  const tz =
    st?.scheduler?.timezone ||
    (st?.settings || []).find((x: any) => x.setting_key === 'sync_timezone')?.setting_value
  if (tz) {
    setSystemTimezone(tz)
  }
  const m4 = Number((st?.settings || []).find((x: any) => x.setting_key === 'irr_max_mask_v4')?.setting_value)
  const m6 = Number((st?.settings || []).find((x: any) => x.setting_key === 'irr_max_mask_v6')?.setting_value)
  globalMaxMaskV4.value = m4 >= 1 && m4 <= 32 ? m4 : 24
  globalMaxMaskV6.value = m6 >= 1 && m6 <= 128 ? m6 : 48

  const qCustId = Number(route.query.customer_id || 0)
  if (qCustId > 0 && customers.value.some((c) => c.id === qCustId)) {
    filterCustomerId.value = qCustId
  }
}

function parseLinesJSON(raw: string): string {
  try {
    const arr = JSON.parse(raw || '[]')
    return Array.isArray(arr) ? arr.join('\n') : ''
  } catch {
    return ''
  }
}

function populatePolicyForm(c: any) {
  if (!c) return
  policyForm.value = {
    as_set_v4: c.as_set_v4 || '',
    as_set_v6: c.as_set_v6 || '',
    irr_server: c.irr_server || '',
    aggregate_enabled: Boolean(c.aggregate_enabled),
    max_mask_v4: c.max_mask_v4 && c.max_mask_v4 > 0 ? c.max_mask_v4 : '',
    max_mask_v6: c.max_mask_v6 && c.max_mask_v6 > 0 ? c.max_mask_v6 : '',
    max_prefixes_v4: c.max_prefixes_v4 ?? 100000,
    max_prefixes_v6: c.max_prefixes_v6 ?? 100000,
    drop_guard_pct: c.drop_guard_pct || 80,
    extra_v4_lines: parseLinesJSON(c.extra_prefixes_v4_json),
    extra_v6_lines: parseLinesJSON(c.extra_prefixes_v6_json),
  }
}

function openPolicyModal(cust?: any) {
  const target = cust || customers.value.find((c) => c.id === filterCustomerId.value) || customers.value[0]
  if (!target) {
    notify('Create a customer in the Customers module first.', 'info')
    router.push('/customers')
    return
  }
  autoQueryOnSave.value = true
  policyCustomerId.value = target.id
  populatePolicyForm(target)
  showPolicyModal.value = true
}

function onPolicyCustomerChange(val: any) {
  const c = customers.value.find((item) => item.id === Number(val))
  if (c) populatePolicyForm(c)
}

async function saveIRRPolicy() {
  const target = selectedPolicyCustomer.value
  if (!target) {
    notify('Select a customer from the dropdown.', 'error')
    return
  }

  const splitLines = (s: string) =>
    s
      .split(/\r?\n|,/)
      .map((x) => x.trim())
      .filter(Boolean)

  const parsedMaskV4 = Number(policyForm.value.max_mask_v4)
  const parsedMaskV6 = Number(policyForm.value.max_mask_v6)

  const payload = {
    customer_code: target.customer_code,
    customer_name: target.customer_name,
    asn: target.asn,
    asn_v6: target.asn_v6 || 0,
    remark: target.remark || '',
    enabled: target.enabled,
    as_set_v4: policyForm.value.as_set_v4.trim(),
    as_set_v6: policyForm.value.as_set_v6.trim(),
    irr_server: policyForm.value.irr_server.trim(),
    aggregate_enabled: policyForm.value.aggregate_enabled,
    max_mask_v4: Number.isFinite(parsedMaskV4) && parsedMaskV4 > 0 ? parsedMaskV4 : 0,
    max_mask_v6: Number.isFinite(parsedMaskV6) && parsedMaskV6 > 0 ? parsedMaskV6 : 0,
    max_prefixes_v4: Math.max(0, Number(policyForm.value.max_prefixes_v4) || 0),
    max_prefixes_v6: Math.max(0, Number(policyForm.value.max_prefixes_v6) || 0),
    drop_guard_pct: Number(policyForm.value.drop_guard_pct) || 80,
    extra_prefixes_v4_json: JSON.stringify(splitLines(policyForm.value.extra_v4_lines)),
    extra_prefixes_v6_json: JSON.stringify(splitLines(policyForm.value.extra_v6_lines)),
  }

  try {
    await apiRequest(`/customers/${target.id}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    })
    const shouldQuery = autoQueryOnSave.value && target.enabled
    showPolicyModal.value = false
    await loadData()

    if (shouldQuery) {
      notify(`IRR policy saved for ${target.customer_code} — querying live bgpq4 (v4+v6)...`, 'info')
      await refreshIRR(target)
    } else {
      notify(`IRR policy saved for ${target.customer_code}.`, 'success')
    }
  } catch (err: any) {
    notify(err.message, 'error')
  }
}

async function refreshIRR(c: any) {
  busyCustId.value = c.id
  try {
    const res = await apiRequest<{ outcomes: any[] }>(`/customers/${c.id}/refresh-irr`, { method: 'POST' })
    const summary = (res.outcomes || [])
      .map((o) => `IPv${o.AddressFamily}: ${o.PrefixCount} pfxs (${o.Status})`)
      .join(' | ')
    notify(`${c.customer_code} bgpq4 refreshed — ${summary}`, 'success')
    await loadData()
  } catch (err: any) {
    notify(err.message, 'error')
  } finally {
    busyCustId.value = null
  }
}

async function openHistory(c: any, af: 4 | 6 = 4) {
  selectedCustomer.value = c
  historyAF.value = af
  showHistoryModal.value = true
  await loadCustomerRevisions()
}

async function loadCustomerRevisions() {
  if (!selectedCustomer.value) return
  revisions.value =
    (await apiRequest<any[]>(`/customers/${selectedCustomer.value.id}/irr-revisions?af=${historyAF.value}`)) || []
  diffResult.value = null
  if (revisions.value.length >= 2) {
    toVer.value = revisions.value[0].version_no
    fromVer.value = revisions.value[1].version_no
    await compareRevisions()
  } else if (revisions.value.length === 1) {
    toVer.value = revisions.value[0].version_no
    fromVer.value = revisions.value[0].version_no
    await compareRevisions()
  }
}

async function compareRevisions() {
  if (!selectedCustomer.value || !fromVer.value || !toVer.value) return
  diffResult.value = await apiRequest(
    `/customers/${selectedCustomer.value.id}/irr-diff?af=${historyAF.value}&from=v${fromVer.value}&to=v${toVer.value}`
  )
}

function getSnap(c: any, af: number) {
  return (c.snapshots || []).find((s: any) => s.address_family === af)
}

function resolveCustomerTarget(c: any, af: 4 | 6): string {
  const v4Set = (c.as_set_v4 || '').trim()
  const v6Set = (c.as_set_v6 || '').trim()
  if (af === 6) {
    if (v6Set) return v6Set
    if (c.asn_v6 && c.asn_v6 > 0 && c.asn_v6 !== c.asn) return `AS${c.asn_v6}`
    if (v4Set) return v4Set
    return `AS${c.asn_v6 && c.asn_v6 > 0 ? c.asn_v6 : c.asn}`
  }
  return v4Set || `AS${c.asn}`
}

onMounted(loadData)
</script>

<template>
  <div class="page-stack">
    <div class="page-header">
      <div>
        <h2 class="page-title">IRR Policies &amp; Prefix-List Snapshots</h2>
        <p class="page-subtitle">
          Configure <code>AS-SET</code> objects, IRRd <code>-h</code> overrides, <code>-m</code> mask limits, and safety ceilings — automatically queries live <code>bgpq4</code> on save and on every scheduled Cron tick
        </p>
      </div>
      <button v-if="canWrite" class="btn btn-primary" @click="openPolicyModal()">
        <Sliders :size="15" />
        <span>Configure Customer IRR Policy</span>
      </button>
    </div>

    <div class="filter-bar">
      <div class="filter-group">
        <span class="filter-label">Customer:</span>
        <SearchableSelect
          v-model="filterCustomerId"
          :options="customerFilterOptions"
          size="sm"
          min-width="250px"
          search-placeholder="Search customer code, name, ASN..."
        />
      </div>
      <div class="search-input-wrap" style="flex: 1; max-width: 280px">
        <Search :size="14" class="search-icon" />
        <input
          v-model="searchKeyword"
          class="input input-sm"
          placeholder="Search AS-SET, ASN, IRRd host..."
        />
      </div>
      <select v-model="snapStatusFilter" class="select select-sm" style="width: auto">
        <option value="">All Snapshot States</option>
        <option value="ok">Healthy (ok)</option>
        <option value="blocked">Safeguard / Error Blocked</option>
        <option value="unqueried">Not Queried Yet</option>
      </select>
      <button class="btn btn-sm" @click="loadData">
        <RefreshCw :size="13" />
        <span>Refresh</span>
      </button>
    </div>

    <div class="card">
      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th>Customer</th>
              <th>IRR Query Target (v4 &amp; v6)</th>
              <th>Latest IPv4 (`bgpq4 -4`)</th>
              <th>Latest IPv6 (`bgpq4 -6`)</th>
              <th>Mask &amp; Safety Guardrails</th>
              <th>Actions</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="!pagedCustomers.length">
              <td colspan="6" class="empty-cell">
                No customer IRR policies match your filter. Register customers in the
                <a href="/customers" @click.prevent="router.push('/customers')">Customers</a> directory first.
              </td>
            </tr>
            <tr v-for="c in pagedCustomers" :key="c.id">
              <td>
                <strong class="mono">{{ c.customer_code }}</strong>
                <div class="mono" style="font-size: 11.5px; color: var(--text-muted)">
                  {{ c.asn_v6 && c.asn_v6 !== c.asn ? `v4 AS${c.asn} · v6 AS${c.asn_v6}` : `AS${c.asn}` }}
                </div>
              </td>
              <td class="mono">
                <template v-if="resolveCustomerTarget(c, 4) === resolveCustomerTarget(c, 6)">
                  <span>{{ resolveCustomerTarget(c, 4) }}</span>
                  <span class="badge badge-neutral" style="margin-left: 6px">Shared v4+v6</span>
                </template>
                <template v-else>
                  <div>v4: {{ resolveCustomerTarget(c, 4) }}</div>
                  <div style="font-size: 11.5px; color: var(--text-muted)">v6: {{ resolveCustomerTarget(c, 6) }}</div>
                </template>
                <span v-if="c.aggregate_enabled" class="badge badge-info" style="margin-left: 6px">-A</span>
                <span
                  v-if="c.irr_server"
                  class="badge badge-info mono"
                  style="margin-left: 6px"
                  title="Custom IRRd Server (-h Override)"
                >
                  @{{ c.irr_server }}
                </span>
              </td>
              <td>
                <template v-if="getSnap(c, 4)">
                  <template
                    v-if="getSnap(c, 4).latest_version_no === 0 && getSnap(c, 4).fetch_status === 'empty_blocked'"
                  >
                    <span style="color: var(--text-muted)">0 prefixes</span>
                    <span class="badge badge-neutral" style="margin-left: 6px">no v4 routes</span>
                  </template>
                  <template v-else>
                    <strong>{{ getSnap(c, 4).prefix_count }}</strong> pfxs (v{{ getSnap(c, 4).latest_version_no }})
                    <span
                      class="badge"
                      style="margin-left: 6px"
                      :class="getSnap(c, 4).fetch_status === 'ok' ? 'badge-success' : 'badge-warning'"
                    >
                      {{ getSnap(c, 4).fetch_status }}
                    </span>
                  </template>
                  <div
                    v-if="getSnap(c, 4).last_fetched_at"
                    class="mono"
                    style="font-size: 11px; color: var(--text-muted); margin-top: 3px"
                  >
                    <Clock :size="11" style="vertical-align: -1px; margin-right: 3px" />
                    <span>Queried: {{ formatDateTime(getSnap(c, 4).last_fetched_at) }}</span>
                  </div>
                  <div
                    v-if="getSnap(c, 4).error_message && !(getSnap(c, 4).latest_version_no === 0 && getSnap(c, 4).fetch_status === 'empty_blocked')"
                    style="font-size: 11px; color: var(--warning); margin-top: 2px; max-width: 260px"
                    :title="getSnap(c, 4).error_message"
                  >
                    {{ getSnap(c, 4).error_message }}
                  </div>
                </template>
                <span v-else style="color: var(--text-muted)">Not queried yet</span>
              </td>
              <td>
                <template v-if="getSnap(c, 6)">
                  <template
                    v-if="getSnap(c, 6).latest_version_no === 0 && getSnap(c, 6).fetch_status === 'empty_blocked'"
                  >
                    <span style="color: var(--text-muted)">0 prefixes</span>
                    <span class="badge badge-neutral" style="margin-left: 6px">no v6 routes</span>
                  </template>
                  <template v-else>
                    <strong>{{ getSnap(c, 6).prefix_count }}</strong> pfxs (v{{ getSnap(c, 6).latest_version_no }})
                    <span
                      class="badge"
                      style="margin-left: 6px"
                      :class="getSnap(c, 6).fetch_status === 'ok' ? 'badge-success' : 'badge-warning'"
                    >
                      {{ getSnap(c, 6).fetch_status }}
                    </span>
                  </template>
                  <div
                    v-if="getSnap(c, 6).last_fetched_at"
                    class="mono"
                    style="font-size: 11px; color: var(--text-muted); margin-top: 3px"
                  >
                    <Clock :size="11" style="vertical-align: -1px; margin-right: 3px" />
                    <span>Queried: {{ formatDateTime(getSnap(c, 6).last_fetched_at) }}</span>
                  </div>
                  <div
                    v-if="getSnap(c, 6).error_message && !(getSnap(c, 6).latest_version_no === 0 && getSnap(c, 6).fetch_status === 'empty_blocked')"
                    style="font-size: 11px; color: var(--warning); margin-top: 2px; max-width: 260px"
                    :title="getSnap(c, 6).error_message"
                  >
                    {{ getSnap(c, 6).error_message }}
                  </div>
                </template>
                <span v-else style="color: var(--text-muted)">Not queried yet</span>
              </td>
              <td class="mono" style="font-size: 12px">
                <div>
                  v4 Max: {{ c.max_prefixes_v4 === 0 ? 'Unlimited' : c.max_prefixes_v4 }} &middot; v6 Max:
                  {{ c.max_prefixes_v6 === 0 ? 'Unlimited' : c.max_prefixes_v6 }}
                </div>
                <div style="color: var(--text-muted)">
                  -m: /{{ c.max_mask_v4 || globalMaxMaskV4 }} &amp; /{{ c.max_mask_v6 || globalMaxMaskV6 }} &middot; Drop:
                  {{ c.drop_guard_pct }}%
                </div>
              </td>
              <td>
                <div style="display: flex; gap: 6px; flex-wrap: wrap">
                  <button
                    v-if="canWrite"
                    class="btn btn-sm"
                    :disabled="busyCustId === c.id"
                    @click="refreshIRR(c)"
                  >
                    <RefreshCw :size="13" />
                    <span>{{ busyCustId === c.id ? 'Querying...' : 'Query v4+v6' }}</span>
                  </button>
                  <button class="btn btn-sm" title="IPv4 bgpq4 Revisions" @click="openHistory(c, 4)">
                    <History :size="13" />
                    <span>v4 Rev</span>
                  </button>
                  <button class="btn btn-sm" title="IPv6 bgpq4 Revisions" @click="openHistory(c, 6)">
                    <History :size="13" />
                    <span>v6 Rev</span>
                  </button>
                  <button v-if="canWrite" class="btn btn-sm" @click="openPolicyModal(c)">
                    <Sliders :size="13" />
                    <span>IRR Policy</span>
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
        item-label="customer IRR policies"
      />
    </div>

    <!-- MODAL: CONFIGURE CUSTOMER IRR POLICY (SEARCHABLE CUSTOMER DROPDOWN) -->
    <div v-if="showPolicyModal" class="modal-backdrop" @click.self="showPolicyModal = false">
      <div class="modal-panel modal-lg">
        <div class="modal-header">
          <div class="modal-title-group">
            <div class="modal-icon">
              <Globe :size="18" />
            </div>
            <div>
              <h3 class="modal-title">Configure Customer IRR (`bgpq4`) Policy</h3>
              <p class="modal-subtitle">
                Search and select an existing customer from the dropdown to configure AS-SET resolution, mask bounds, and prefix ceilings
              </p>
            </div>
          </div>
          <button type="button" class="btn btn-icon" title="Close" @click="showPolicyModal = false">
            <X :size="15" />
          </button>
        </div>

        <form @submit.prevent="saveIRRPolicy">
          <div class="modal-body">
            <div class="form-section">
              <div class="form-section-head">
                <span class="form-section-title">1. Customer &amp; IRR Objects</span>
                <span class="form-section-desc">Bind policy to an onboarded customer</span>
              </div>

              <div class="form-field">
                <label>
                  <span>Select Customer <span class="req">*</span></span>
                  <button
                    type="button"
                    class="label-link"
                    @click="showPolicyModal = false; router.push('/customers')"
                  >
                    + Manage Customers
                  </button>
                </label>
                <SearchableSelect
                  v-model="policyCustomerId"
                  :options="customerModalOptions"
                  search-placeholder="Type customer code, name, or ASN..."
                  @change="onPolicyCustomerChange"
                />
                <span class="field-hint">
                  Switching customer loads that customer's saved IRR configuration automatically.
                </span>
              </div>

              <div class="form-row-2">
                <div class="form-field">
                  <label><span>IPv4 AS-SET Object</span></label>
                  <input
                    v-model="policyForm.as_set_v4"
                    class="input mono"
                    placeholder="e.g. AS-EXAMPLE or RIR::AS-EXAMPLE"
                  />
                  <span class="field-hint">
                    Leave blank to query origin <code>AS{{ selectedPolicyCustomer?.asn || '65001' }}</code> directly.
                  </span>
                </div>
                <div class="form-field">
                  <label>
                    <span>IPv6 AS-SET Object</span>
                    <button
                      v-if="policyForm.as_set_v4"
                      type="button"
                      class="label-link"
                      @click="policyForm.as_set_v6 = policyForm.as_set_v4"
                    >
                      Copy IPv4 AS-SET
                    </button>
                  </label>
                  <input
                    v-model="policyForm.as_set_v6"
                    class="input mono"
                    placeholder="Shared AS-SET, separate v6 AS-SET, or blank"
                  />
                  <span class="field-hint">Leave blank to reuse IPv4 AS-SET or query customer IPv6 ASN.</span>
                </div>
              </div>
            </div>

            <div class="form-section">
              <div class="form-section-head">
                <span class="form-section-title">2. IRRd Server &amp; Mask Length Policy</span>
                <span class="form-section-desc">Per-customer overrides for <code>bgpq4 -h</code>, <code>-m</code>, and <code>-A</code></span>
              </div>

              <div class="form-row-3">
                <div class="form-field">
                  <label><span>Custom IRRd Server (`-h`)</span></label>
                  <input
                    v-model="policyForm.irr_server"
                    class="input mono"
                    placeholder="e.g. 10.20.1.50:43"
                  />
                  <span class="field-hint">Blank inherits global IRRd server setting.</span>
                </div>
                <div class="form-field">
                  <label><span>IPv4 Max Mask (`-4 -m`)</span></label>
                  <input
                    v-model="policyForm.max_mask_v4"
                    type="number"
                    min="1"
                    max="32"
                    class="input mono"
                    :placeholder="`Global default (/${globalMaxMaskV4})`"
                  />
                  <span class="field-hint">Valid range 1–32; blank inherits global default.</span>
                </div>
                <div class="form-field">
                  <label><span>IPv6 Max Mask (`-6 -m`)</span></label>
                  <input
                    v-model="policyForm.max_mask_v6"
                    type="number"
                    min="1"
                    max="128"
                    class="input mono"
                    :placeholder="`Global default (/${globalMaxMaskV6})`"
                  />
                  <span class="field-hint">Valid range 1–128; blank inherits global default.</span>
                </div>
              </div>

              <label class="choice-card" :class="{ 'is-checked': policyForm.aggregate_enabled }">
                <input v-model="policyForm.aggregate_enabled" type="checkbox" />
                <span class="choice-card-body">
                  <span class="choice-card-title">Enable Contiguous Subnet Aggregation (`bgpq4 -A`)</span>
                  <span class="choice-card-sub">
                    Coalesces adjacent customer subnets into minimal supernets to reduce router prefix-list TCAM usage.
                  </span>
                </span>
              </label>
            </div>

            <div class="form-section">
              <div class="form-section-head">
                <span class="form-section-title">3. Safety Guardrails &amp; Immediate Query</span>
                <span class="form-section-desc">Supports 40K–50K+ large transit AS-SETs (`0` = unlimited ceiling)</span>
              </div>

              <div class="form-row-3">
                <div class="form-field">
                  <label><span>IPv4 Prefix Ceiling</span></label>
                  <input v-model.number="policyForm.max_prefixes_v4" type="number" min="0" class="input mono" />
                  <span class="field-hint">Default 100000 (`0` = unlimited ceiling).</span>
                </div>
                <div class="form-field">
                  <label><span>IPv6 Prefix Ceiling</span></label>
                  <input v-model.number="policyForm.max_prefixes_v6" type="number" min="0" class="input mono" />
                  <span class="field-hint">Default 100000 (`0` = unlimited ceiling).</span>
                </div>
                <div class="form-field">
                  <label><span>Sudden Drop Guard (%)</span></label>
                  <input v-model.number="policyForm.drop_guard_pct" type="number" min="1" max="100" class="input mono" />
                  <span class="field-hint">Blocks push if prefix count drops by &ge; N%.</span>
                </div>
              </div>

              <div class="form-row-2">
                <div class="form-field">
                  <label><span>Static Extra IPv4 Prefixes</span></label>
                  <textarea
                    v-model="policyForm.extra_v4_lines"
                    rows="3"
                    class="textarea mono"
                    placeholder="203.0.113.0/24"
                  />
                  <span class="field-hint">One IPv4 CIDR per line; merged with <code>bgpq4 -4</code> output.</span>
                </div>
                <div class="form-field">
                  <label><span>Static Extra IPv6 Prefixes</span></label>
                  <textarea
                    v-model="policyForm.extra_v6_lines"
                    rows="3"
                    class="textarea mono"
                    placeholder="2001:db8::/32"
                  />
                  <span class="field-hint">One IPv6 CIDR per line; merged with <code>bgpq4 -6</code> output.</span>
                </div>
              </div>

              <label class="choice-card" :class="{ 'is-checked': autoQueryOnSave }">
                <input v-model="autoQueryOnSave" type="checkbox" />
                <span class="choice-card-body">
                  <span class="choice-card-title">Query Live IRR (`bgpq4` v4+v6) Immediately After Saving</span>
                  <span class="choice-card-sub">
                    Automatically runs <code>bgpq4 -4</code> and <code>bgpq4 -6</code> right after saving so prefix snapshots appear immediately.
                  </span>
                </span>
              </label>
            </div>
          </div>

          <div class="modal-footer">
            <button type="button" class="btn" @click="showPolicyModal = false">Cancel</button>
            <button type="submit" class="btn btn-primary">
              {{ autoQueryOnSave ? 'Save & Query v4+v6' : 'Save IRR Policy' }}
            </button>
          </div>
        </form>
      </div>
    </div>

    <!-- MODAL: IRR REVISION HISTORY & DIFF (VERSION DIFF COMPARISON) -->
    <div v-if="showHistoryModal" class="modal-backdrop" @click.self="showHistoryModal = false">
      <div class="modal-panel wide">
        <div class="modal-header">
          <div class="modal-title-group">
            <div class="modal-icon">
              <History :size="18" />
            </div>
            <div>
              <h3 class="modal-title">
                bgpq4 Revision History — {{ selectedCustomer?.customer_code }} (AS{{ selectedCustomer?.asn
                }}{{
                  selectedCustomer?.asn_v6 && selectedCustomer?.asn_v6 !== selectedCustomer?.asn
                    ? ` / v6 AS${selectedCustomer.asn_v6}`
                    : ''
                }})
              </h3>
              <p class="modal-subtitle">Compare historical IRR prefix snapshots across IPv4 and IPv6 families</p>
            </div>
          </div>
          <div style="display: flex; gap: 8px; align-items: center">
            <div class="tabs">
              <button
                type="button"
                class="tab-btn"
                :class="{ active: historyAF === 4 }"
                @click="historyAF = 4; loadCustomerRevisions()"
              >
                IPv4
              </button>
              <button
                type="button"
                class="tab-btn"
                :class="{ active: historyAF === 6 }"
                @click="historyAF = 6; loadCustomerRevisions()"
              >
                IPv6
              </button>
            </div>
            <button type="button" class="btn btn-icon" title="Close" @click="showHistoryModal = false">
              <X :size="15" />
            </button>
          </div>
        </div>

        <div class="modal-body">
          <div
            v-if="currentHistorySnap"
            class="card"
            style="background: var(--bg-subtle); padding: 10px 14px; margin-bottom: 12px; font-size: 12.5px"
          >
            <div style="display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap">
              <div style="display: flex; align-items: center; gap: 8px; flex-wrap: wrap">
                <Clock :size="14" style="color: var(--accent)" />
                <strong>Last Queried (`bgpq4 -{{ historyAF }}`):</strong>
                <span class="mono">{{ formatDateTime(currentHistorySnap.last_fetched_at) }}</span>
                <span
                  class="badge"
                  :class="currentHistorySnap.fetch_status === 'ok' ? 'badge-success' : 'badge-warning'"
                >
                  {{ currentHistorySnap.fetch_status }}
                </span>
              </div>
              <div style="display: flex; align-items: center; gap: 6px; color: var(--text-muted); font-size: 12px">
                <Info :size="13" />
                <span>
                  Change-only archiving: new <code>vN</code> revisions are created only when SHA-256 prefix content changes (<code>+0/-0</code> Cron runs update <strong>Last Queried</strong>).
                </span>
              </div>
            </div>
            <div
              v-if="currentHistorySnap.error_message"
              style="margin-top: 6px; color: var(--warning); font-size: 12px"
            >
              <strong>Safeguard / Query Note:</strong> {{ currentHistorySnap.error_message }}
            </div>
          </div>

          <div v-if="!revisions.length" class="empty-cell">
            No historical <code>bgpq4</code> revisions recorded for IPv{{ historyAF }} yet.
          </div>
          <template v-else>
            <div class="filter-bar" style="padding: 10px 14px">
              <div class="filter-group">
                <span class="filter-label">From:</span>
                <select v-model.number="fromVer" class="select select-sm" style="width: auto" @change="compareRevisions">
                  <option v-for="r in revisions" :key="r.id" :value="r.version_no">
                    v{{ r.version_no }} ({{ r.prefix_count }} pfxs &middot; {{ formatDateTime(r.created_at) }})
                  </option>
                </select>
              </div>
              <div class="filter-group">
                <span class="filter-label">To:</span>
                <select v-model.number="toVer" class="select select-sm" style="width: auto" @change="compareRevisions">
                  <option v-for="r in revisions" :key="r.id" :value="r.version_no">
                    v{{ r.version_no }} ({{ r.prefix_count }} pfxs &middot; +{{ r.added_count }}/-{{ r.removed_count }})
                  </option>
                </select>
              </div>
              <span v-if="diffResult" class="badge badge-info mono">
                +{{ diffResult.added_count }} added / -{{ diffResult.removed_count }} removed
              </span>
            </div>

            <MonacoDiffViewer
              v-if="diffResult"
              :original-text="diffResult.left_text || ''"
              :modified-text="diffResult.right_text || ''"
              :original-label="`bgpq4 Revision v${fromVer}`"
              :modified-label="`bgpq4 Revision v${toVer}`"
              height="450px"
            />
          </template>
        </div>
      </div>
    </div>
  </div>
</template>
