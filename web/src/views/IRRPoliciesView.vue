<!-- // Copyright (c) 2026 Alan <alan.xiao@cionsiu.com> -->
<!-- // SPDX-License-Identifier: AGPL-3.0-only -->
<script setup lang="ts">
// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Clock, Globe, History, Info, Pencil, Plus, RefreshCw, Search, Trash2, X } from 'lucide-vue-next'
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
const policies = ref<any[]>([])
const filterCustomerId = ref<number>(0)
const searchKeyword = ref('')
const snapStatusFilter = ref('')
const page = ref(1)
const pageSize = ref(20)
const busyPolicyId = ref<number | null>(null)
const globalMaxMaskV4 = ref<number>(24)
const globalMaxMaskV6 = ref<number>(48)

watch([filterCustomerId, searchKeyword, snapStatusFilter], () => {
  page.value = 1
})

// Create / Edit IRR Policy Modal
const showPolicyModal = ref(false)
const editingPolicyId = ref<number | null>(null)
const policyCustomerId = ref<number>(0)
const asnScopeMode = ref<'all' | 'selected'>('all')
const autoQueryOnSave = ref(true)
const policyForm = ref({
  policy_code: 'DEFAULT',
  display_name: '',
  bound_asns: [] as number[],
  shared_prefix_list: false,
  is_default: false,
  enabled: true,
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
  remark: '',
})

// IRR History & Diff Modal
const showHistoryModal = ref(false)
const selectedPolicy = ref<any>(null)
const historyAF = ref<4 | 6>(4)
const revisions = ref<any[]>([])
const fromVer = ref<number>(0)
const toVer = ref<number>(0)
const diffResult = ref<any>(null)

function formatNum(val: number | undefined | null): string {
  return Number(val || 0).toLocaleString('en-US')
}

function formatCeiling(val: number | undefined | null): string {
  if (val === 0) return 'Unlimited'
  const n = Number(val ?? 100000)
  return n.toLocaleString('en-US')
}

function getCustomerASNs(c: any): Array<{ asn: number; asn_v6?: number; label?: string }> {
  if (!c) return []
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

function formatCustomerASNSublabel(c: any): string {
  const list = getCustomerASNs(c)
  if (list.length > 1) {
    return `${list.length} ASNs: ${list.map((a) => `AS${a.asn}`).join(', ')}`
  }
  if (c.asn_v6 && c.asn_v6 !== c.asn) {
    return `v4 AS${c.asn} / v6 AS${c.asn_v6}`
  }
  return `AS${c.asn}`
}

function formatPolicyASNScope(pol: any): string {
  const bound: number[] = Array.isArray(pol.bound_asns) ? pol.bound_asns : []
  if (bound.length > 0) {
    if (bound.length <= 3) return `Bound: ${bound.map((a) => `AS${a}`).join(', ')}`
    return `Bound: ${bound.slice(0, 3).map((a) => `AS${a}`).join(', ')} +${bound.length - 3}`
  }
  const custASNs: any[] = Array.isArray(pol.customer_asns) ? pol.customer_asns : []
  if (custASNs.length > 1) {
    if (custASNs.length <= 3) {
      return `All ASNs: ${custASNs.map((a) => `AS${a.asn}`).join(', ')}`
    }
    return `All ${custASNs.length} ASNs (${custASNs.slice(0, 2).map((a) => `AS${a.asn}`).join(', ')} +${custASNs.length - 2})`
  }
  if (custASNs[0]) {
    const a = custASNs[0]
    return a.asn_v6 && a.asn_v6 !== a.asn ? `AS${a.asn} · v6 AS${a.asn_v6}` : `AS${a.asn}`
  }
  return pol.origin_asn ? `AS${pol.origin_asn}` : ''
}

const currentHistorySnap = computed(() => {
  if (!selectedPolicy.value) return null
  const fresh = policies.value.find((p) => p.id === selectedPolicy.value.id) || selectedPolicy.value
  return getSnap(fresh, historyAF.value)
})

const sharedPoliciesCount = computed(
  () => policies.value.filter((p) => !Array.isArray(p.bound_asns) || p.bound_asns.length === 0).length
)
const sharedPLCount = computed(() => policies.value.filter((p) => p.shared_prefix_list).length)
const healthyV4Count = computed(() => policies.value.filter((p) => getSnap(p, 4)?.fetch_status === 'ok').length)
const healthyV6Count = computed(() => policies.value.filter((p) => getSnap(p, 6)?.fetch_status === 'ok').length)

const customerFilterOptions = computed(() => [
  { value: 0, label: `All Customers (${customers.value.length})` },
  ...customers.value.map((c) => ({
    value: c.id,
    label: `${c.customer_code} — ${c.customer_name}`,
    sublabel: formatCustomerASNSublabel(c),
    keywords: getCustomerASNs(c)
      .map((a) => `AS${a.asn} ${a.asn} ${a.asn_v6 || ''} ${a.label || ''}`)
      .join(' '),
  })),
])

const customerModalOptions = computed(() =>
  customers.value.map((c) => ({
    value: c.id,
    label: `${c.customer_code} — ${c.customer_name}`,
    sublabel: formatCustomerASNSublabel(c),
    keywords: getCustomerASNs(c)
      .map((a) => `AS${a.asn} ${a.asn} ${a.asn_v6 || ''} ${a.label || ''}`)
      .join(' '),
  }))
)

function matchesSnapFilter(p: any, f: string): boolean {
  if (!f) return true
  const s4 = getSnap(p, 4)
  const s6 = getSnap(p, 6)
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

const filteredPolicies = computed(() => {
  const kw = searchKeyword.value.trim().toLowerCase()
  return policies.value.filter((p) => {
    if (filterCustomerId.value > 0 && p.customer_id !== filterCustomerId.value) return false
    if (!matchesSnapFilter(p, snapStatusFilter.value)) return false
    if (kw) {
      const asnStr = [
        ...(p.bound_asns || []).map((a: number) => `AS${a} ${a}`),
        ...(p.customer_asns || []).map((a: any) => `AS${a.asn} ${a.asn} ${a.asn_v6 || ''}`),
      ].join(' ')
      const hay = `${p.customer_code || ''} ${p.customer_name || ''} ${p.policy_code || ''} ${p.display_name || ''} ${asnStr} ${p.as_set_v4 || ''} ${p.as_set_v6 || ''} ${p.irr_server || ''}`.toLowerCase()
      if (!hay.includes(kw)) return false
    }
    return true
  })
})

const pagedPolicies = computed(() => {
  const start = (Math.max(1, page.value) - 1) * pageSize.value
  return filteredPolicies.value.slice(start, start + pageSize.value)
})

const selectedPolicyCustomer = computed(() => customers.value.find((c) => c.id === policyCustomerId.value) || null)

const selectableCustomerASNChoices = computed(() => {
  const list = getCustomerASNs(selectedPolicyCustomer.value)
  const out: Array<{ asn: number; desc: string }> = []
  const seen = new Set<number>()
  for (const item of list) {
    if (item.asn > 0 && !seen.has(item.asn)) {
      seen.add(item.asn)
      const parts: string[] = []
      if (item.asn_v6 && item.asn_v6 > 0 && item.asn_v6 !== item.asn) {
        parts.push(`paired v6 AS${item.asn_v6}`)
      }
      if (item.label) parts.push(item.label)
      out.push({ asn: item.asn, desc: parts.join(' · ') || 'Customer ASN' })
    }
    if (item.asn_v6 && item.asn_v6 > 0 && item.asn_v6 !== item.asn && !seen.has(item.asn_v6)) {
      seen.add(item.asn_v6)
      out.push({ asn: item.asn_v6, desc: `Dedicated IPv6 ASN (for AS${item.asn})` })
    }
  }
  return out
})

async function loadData() {
  const [custs, pols, st] = await Promise.all([
    apiRequest<any[]>('/customers'),
    apiRequest<any[]>('/irr-policies'),
    apiRequest<{ settings: any[]; scheduler?: any }>('/settings'),
  ])
  customers.value = custs || []
  policies.value = pols || []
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

function suggestNextPolicyCode(cust: any): string {
  if (!cust) return 'POLICY-2'
  const existing = policies.value.filter((p) => p.customer_id === cust.id)
  if (existing.length === 0) return 'DEFAULT'
  const asnList = getCustomerASNs(cust)
  for (const a of asnList) {
    const candidate = `AS${a.asn}`
    if (!existing.some((p) => p.policy_code === candidate)) {
      return candidate
    }
  }
  return `POLICY-${existing.length + 1}`
}

function openCreatePolicyModal(cust?: any) {
  const target = cust || customers.value.find((c) => c.id === filterCustomerId.value) || customers.value[0]
  if (!target) {
    notify('Create a customer in the Customers module first.', 'info')
    router.push('/customers')
    return
  }
  editingPolicyId.value = null
  policyCustomerId.value = target.id
  autoQueryOnSave.value = true
  const existingCount = policies.value.filter((p) => p.customer_id === target.id).length
  const asnList = getCustomerASNs(target)
  asnScopeMode.value = existingCount > 0 && asnList.length > 1 ? 'selected' : 'all'
  policyForm.value = {
    policy_code: suggestNextPolicyCode(target),
    display_name: '',
    bound_asns: asnScopeMode.value === 'selected' && asnList[1] ? [asnList[1].asn] : [],
    shared_prefix_list: asnList.length > 1 && asnScopeMode.value === 'all',
    is_default: existingCount === 0,
    enabled: true,
    as_set_v4: '',
    as_set_v6: '',
    irr_server: '',
    aggregate_enabled: true,
    max_mask_v4: '',
    max_mask_v6: '',
    max_prefixes_v4: 100000,
    max_prefixes_v6: 100000,
    drop_guard_pct: 80,
    extra_v4_lines: '',
    extra_v6_lines: '',
    remark: '',
  }
  showPolicyModal.value = true
}

function openEditPolicyModal(pol: any) {
  editingPolicyId.value = pol.id
  policyCustomerId.value = pol.customer_id
  autoQueryOnSave.value = true
  const bound: number[] = Array.isArray(pol.bound_asns)
    ? pol.bound_asns.map((n: any) => Number(n)).filter((n: number) => n > 0)
    : []
  asnScopeMode.value = bound.length > 0 ? 'selected' : 'all'
  const cleanDisplayName = pol.display_name === 'Default Customer IRR Policy' ? '' : pol.display_name || ''
  policyForm.value = {
    policy_code: pol.policy_code || 'DEFAULT',
    display_name: cleanDisplayName,
    bound_asns: bound,
    shared_prefix_list: Boolean(pol.shared_prefix_list),
    is_default: Boolean(pol.is_default),
    enabled: pol.enabled !== false,
    as_set_v4: pol.as_set_v4 || '',
    as_set_v6: pol.as_set_v6 || '',
    irr_server: pol.irr_server || '',
    aggregate_enabled: Boolean(pol.aggregate_enabled),
    max_mask_v4: pol.max_mask_v4 && pol.max_mask_v4 > 0 ? pol.max_mask_v4 : '',
    max_mask_v6: pol.max_mask_v6 && pol.max_mask_v6 > 0 ? pol.max_mask_v6 : '',
    max_prefixes_v4: pol.max_prefixes_v4 ?? 100000,
    max_prefixes_v6: pol.max_prefixes_v6 ?? 100000,
    drop_guard_pct: pol.drop_guard_pct || 80,
    extra_v4_lines: parseLinesJSON(pol.extra_prefixes_v4_json),
    extra_v6_lines: parseLinesJSON(pol.extra_prefixes_v6_json),
    remark: pol.remark || '',
  }
  showPolicyModal.value = true
}

function onPolicyCustomerChange(val: any) {
  if (editingPolicyId.value) return
  const c = customers.value.find((item) => item.id === Number(val))
  if (!c) return
  const asnList = getCustomerASNs(c)
  policyForm.value.policy_code = suggestNextPolicyCode(c)
  policyForm.value.bound_asns = []
  policyForm.value.shared_prefix_list = asnList.length > 1
  asnScopeMode.value = 'all'
}

async function saveIRRPolicy() {
  const target = selectedPolicyCustomer.value
  if (!target) {
    notify('Select a customer from the dropdown.', 'error')
    return
  }
  if (asnScopeMode.value === 'selected' && policyForm.value.bound_asns.length === 0) {
    notify('Select at least one customer ASN, or switch to Shared Across All Customer ASNs.', 'error')
    return
  }

  const splitLines = (s: string) =>
    s
      .split(/\r?\n|,/)
      .map((x) => x.trim())
      .filter(Boolean)

  const parsedMaskV4 = Number(policyForm.value.max_mask_v4)
  const parsedMaskV6 = Number(policyForm.value.max_mask_v6)
  const boundASNs = asnScopeMode.value === 'selected' ? policyForm.value.bound_asns : []

  const payload = {
    customer_id: target.id,
    policy_code: (policyForm.value.policy_code || 'DEFAULT').trim().toUpperCase(),
    display_name: policyForm.value.display_name.trim(),
    bound_asns: boundASNs,
    origin_asn: boundASNs[0] || target.asn,
    shared_prefix_list: policyForm.value.shared_prefix_list,
    is_default: policyForm.value.is_default,
    enabled: policyForm.value.enabled,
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
    remark: policyForm.value.remark.trim(),
  }

  try {
    let saved: any
    if (editingPolicyId.value) {
      saved = await apiRequest(`/irr-policies/${editingPolicyId.value}`, {
        method: 'PUT',
        body: JSON.stringify(payload),
      })
    } else {
      saved = await apiRequest('/irr-policies', {
        method: 'POST',
        body: JSON.stringify(payload),
      })
    }

    const shouldQuery = autoQueryOnSave.value && payload.enabled && target.enabled && saved?.id
    showPolicyModal.value = false
    await loadData()

    if (shouldQuery) {
      notify(`Policy ${payload.policy_code} saved for ${target.customer_code} — querying live bgpq4 (v4+v6)...`, 'info')
      await refreshPolicy(saved)
    } else {
      notify(`IRR policy ${payload.policy_code} saved for ${target.customer_code}.`, 'success')
    }
  } catch (err: any) {
    notify(err.message, 'error')
  }
}

async function refreshPolicy(pol: any) {
  busyPolicyId.value = pol.id
  try {
    const res = await apiRequest<{ outcomes: any[] }>(`/irr-policies/${pol.id}/refresh`, { method: 'POST' })
    const summary = (res.outcomes || [])
      .map((o) => `IPv${o.AddressFamily}: ${formatNum(o.PrefixCount)} pfxs (${o.Status})`)
      .join(' | ')
    notify(`${pol.customer_code || ''} [${pol.policy_code}] refreshed — ${summary}`, 'success')
    await loadData()
  } catch (err: any) {
    notify(err.message, 'error')
  } finally {
    busyPolicyId.value = null
  }
}

async function deletePolicy(pol: any) {
  if (!confirm(`Delete IRR policy "${pol.policy_code}" under ${pol.customer_code} and its historical snapshots?`)) return
  try {
    await apiRequest(`/irr-policies/${pol.id}`, { method: 'DELETE' })
    notify(`IRR policy ${pol.policy_code} deleted.`, 'success')
    await loadData()
  } catch (err: any) {
    notify(err.message, 'error')
  }
}

async function openHistory(pol: any, af: 4 | 6 = 4) {
  selectedPolicy.value = pol
  historyAF.value = af
  showHistoryModal.value = true
  await loadPolicyRevisions()
}

async function loadPolicyRevisions() {
  if (!selectedPolicy.value) return
  revisions.value =
    (await apiRequest<any[]>(`/irr-policies/${selectedPolicy.value.id}/revisions?af=${historyAF.value}`)) || []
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
  if (!selectedPolicy.value || !fromVer.value || !toVer.value) return
  diffResult.value = await apiRequest(
    `/irr-policies/${selectedPolicy.value.id}/diff?af=${historyAF.value}&from=v${fromVer.value}&to=v${toVer.value}`
  )
}

function getSnap(pol: any, af: number) {
  return (pol.snapshots || []).find((s: any) => s.address_family === af)
}

function resolvePolicyTarget(pol: any, af: 4 | 6): string {
  const v4Set = (pol.as_set_v4 || '').trim()
  const v6Set = (pol.as_set_v6 || '').trim()
  const baseASN = pol.origin_asn || pol.customer_asns?.[0]?.asn || 65001
  const v6ASN = pol.origin_asn_v6 && pol.origin_asn_v6 > 0 ? pol.origin_asn_v6 : baseASN
  if (af === 6) {
    if (v6Set) return v6Set
    if (v6ASN !== baseASN) return `AS${v6ASN}`
    if (v4Set) return v4Set
    return `AS${v6ASN}`
  }
  return v4Set || `AS${baseASN}`
}

onMounted(loadData)
</script>

<template>
  <div class="page-stack">
    <div class="page-header">
      <div>
        <h2 class="page-title">IRR Policies &amp; Prefix-List Snapshots</h2>
        <p class="page-subtitle">
          Configure shared or ASN-dedicated <code>AS-SET</code> policies per customer, IRRd <code>-h</code> overrides, and shared router prefix-list deduplication — queries live <code>bgpq4</code> on save and on every Cron tick
        </p>
      </div>
      <button v-if="canWrite" class="btn btn-primary" @click="openCreatePolicyModal()">
        <Plus :size="15" />
        <span>New IRR Policy</span>
      </button>
    </div>

    <div class="grid-metrics">
      <div class="card">
        <div class="metric-title">Configured IRR Policies</div>
        <div class="metric-value">{{ policies.length }}</div>
        <div class="metric-sub">Across {{ customers.length }} registered customer accounts</div>
      </div>
      <div class="card">
        <div class="metric-title">Shared / Multi-ASN Policies</div>
        <div class="metric-value">{{ sharedPoliciesCount }}</div>
        <div class="metric-sub">{{ sharedPLCount }} using deduplicated Shared Prefix-List</div>
      </div>
      <div class="card">
        <div class="metric-title">Healthy Snapshots</div>
        <div class="metric-value">{{ healthyV4Count }} v4 / {{ healthyV6Count }} v6</div>
        <div class="metric-sub">Active verified bgpq4 prefix snapshots</div>
      </div>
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
          placeholder="Search policy code, AS-SET, ASN..."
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
              <th>Customer &amp; Policy</th>
              <th>IRR Query Target</th>
              <th>IPv4 Snapshot</th>
              <th>IPv6 Snapshot</th>
              <th>Guardrails</th>
              <th class="col-actions">Actions</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="!pagedPolicies.length">
              <td colspan="6" class="empty-cell">
                No customer IRR policies match your filter. Click <strong>New IRR Policy</strong> to create one, or register customers in
                <a href="/customers" @click.prevent="router.push('/customers')">Customers</a> first.
              </td>
            </tr>
            <tr v-for="pol in pagedPolicies" :key="pol.id">
              <td>
                <div class="cell-stack">
                  <div class="cell-row">
                    <strong class="mono" style="font-size: 13.5px">{{ pol.customer_code }}</strong>
                    <span class="badge mono" :class="pol.is_default ? 'badge-info' : 'badge-neutral'">
                      {{ pol.policy_code }}
                    </span>
                    <span
                      v-if="pol.shared_prefix_list"
                      class="badge badge-success"
                      title="Multiple Peer ASNs referencing this policy share one PL-C-<SCOPE>-<CUST>-<POLICY> prefix-list on the router"
                    >
                      Shared PL
                    </span>
                    <span v-if="!pol.enabled" class="badge badge-neutral">Disabled</span>
                  </div>
                  <div
                    v-if="pol.display_name && pol.display_name !== 'Default Customer IRR Policy'"
                    style="font-size: 11.5px; color: var(--text-secondary)"
                  >
                    {{ pol.display_name }}
                  </div>
                  <div class="mono" style="font-size: 11.5px; color: var(--text-muted)">
                    {{ formatPolicyASNScope(pol) }}
                  </div>
                </div>
              </td>

              <td class="mono">
                <div class="cell-stack">
                  <template v-if="resolvePolicyTarget(pol, 4) === resolvePolicyTarget(pol, 6)">
                    <div class="cell-row">
                      <span style="font-weight: 600">{{ resolvePolicyTarget(pol, 4) }}</span>
                      <span class="badge badge-neutral">v4+v6</span>
                      <span v-if="pol.aggregate_enabled" class="badge badge-info" title="bgpq4 -A subnet aggregation">-A</span>
                      <span
                        v-if="pol.irr_server"
                        class="badge badge-info mono"
                        title="Custom IRRd Server (-h Override)"
                      >
                        @{{ pol.irr_server }}
                      </span>
                    </div>
                  </template>
                  <template v-else>
                    <div class="cell-row">
                      <span>v4: <strong>{{ resolvePolicyTarget(pol, 4) }}</strong></span>
                      <span v-if="pol.aggregate_enabled" class="badge badge-info" title="bgpq4 -A subnet aggregation">-A</span>
                      <span
                        v-if="pol.irr_server"
                        class="badge badge-info mono"
                        title="Custom IRRd Server (-h Override)"
                      >
                        @{{ pol.irr_server }}
                      </span>
                    </div>
                    <div style="font-size: 11.5px; color: var(--text-muted)">
                      v6: {{ resolvePolicyTarget(pol, 6) }}
                    </div>
                  </template>
                </div>
              </td>

              <td>
                <div v-if="getSnap(pol, 4)" class="cell-stack">
                  <div
                    v-if="getSnap(pol, 4).latest_version_no === 0 && getSnap(pol, 4).fetch_status === 'empty_blocked'"
                    class="cell-row"
                  >
                    <span style="color: var(--text-muted)">0 pfxs</span>
                    <span class="badge badge-neutral">no v4 routes</span>
                  </div>
                  <div v-else class="cell-row" style="white-space: nowrap">
                    <span>
                      <strong class="mono">{{ formatNum(getSnap(pol, 4).prefix_count) }}</strong>
                      pfxs
                      <span class="mono" style="color: var(--text-muted); font-size: 11.5px">
                        (v{{ getSnap(pol, 4).latest_version_no }})
                      </span>
                    </span>
                    <span
                      class="badge"
                      :class="getSnap(pol, 4).fetch_status === 'ok' ? 'badge-success' : 'badge-warning'"
                    >
                      {{ getSnap(pol, 4).fetch_status }}
                    </span>
                  </div>
                  <div
                    v-if="getSnap(pol, 4).last_fetched_at"
                    class="cell-meta mono"
                    :title="`Last queried: ${formatDateTime(getSnap(pol, 4).last_fetched_at)}`"
                  >
                    <Clock :size="11" />
                    <span>{{ formatDateTime(getSnap(pol, 4).last_fetched_at) }}</span>
                  </div>
                  <div
                    v-if="getSnap(pol, 4).error_message && !(getSnap(pol, 4).latest_version_no === 0 && getSnap(pol, 4).fetch_status === 'empty_blocked')"
                    style="font-size: 11px; color: var(--warning); max-width: 240px"
                    :title="getSnap(pol, 4).error_message"
                  >
                    {{ getSnap(pol, 4).error_message }}
                  </div>
                </div>
                <span v-else style="color: var(--text-muted); font-size: 12px">Not queried yet</span>
              </td>

              <td>
                <div v-if="getSnap(pol, 6)" class="cell-stack">
                  <div
                    v-if="getSnap(pol, 6).latest_version_no === 0 && getSnap(pol, 6).fetch_status === 'empty_blocked'"
                    class="cell-row"
                  >
                    <span style="color: var(--text-muted)">0 pfxs</span>
                    <span class="badge badge-neutral">no v6 routes</span>
                  </div>
                  <div v-else class="cell-row" style="white-space: nowrap">
                    <span>
                      <strong class="mono">{{ formatNum(getSnap(pol, 6).prefix_count) }}</strong>
                      pfxs
                      <span class="mono" style="color: var(--text-muted); font-size: 11.5px">
                        (v{{ getSnap(pol, 6).latest_version_no }})
                      </span>
                    </span>
                    <span
                      class="badge"
                      :class="getSnap(pol, 6).fetch_status === 'ok' ? 'badge-success' : 'badge-warning'"
                    >
                      {{ getSnap(pol, 6).fetch_status }}
                    </span>
                  </div>
                  <div
                    v-if="getSnap(pol, 6).last_fetched_at"
                    class="cell-meta mono"
                    :title="`Last queried: ${formatDateTime(getSnap(pol, 6).last_fetched_at)}`"
                  >
                    <Clock :size="11" />
                    <span>{{ formatDateTime(getSnap(pol, 6).last_fetched_at) }}</span>
                  </div>
                  <div
                    v-if="getSnap(pol, 6).error_message && !(getSnap(pol, 6).latest_version_no === 0 && getSnap(pol, 6).fetch_status === 'empty_blocked')"
                    style="font-size: 11px; color: var(--warning); max-width: 240px"
                    :title="getSnap(pol, 6).error_message"
                  >
                    {{ getSnap(pol, 6).error_message }}
                  </div>
                </div>
                <span v-else style="color: var(--text-muted); font-size: 12px">Not queried yet</span>
              </td>

              <td class="mono" style="font-size: 12px; white-space: nowrap">
                <div class="cell-stack">
                  <div v-if="pol.max_prefixes_v4 === pol.max_prefixes_v6">
                    Max: <strong>{{ formatCeiling(pol.max_prefixes_v4) }}</strong>
                  </div>
                  <div v-else>
                    Max: {{ formatCeiling(pol.max_prefixes_v4) }} / {{ formatCeiling(pol.max_prefixes_v6) }}
                  </div>
                  <div style="color: var(--text-muted)">
                    -m /{{ pol.max_mask_v4 || globalMaxMaskV4 }} &middot; /{{ pol.max_mask_v6 || globalMaxMaskV6 }} &middot; Drop
                    {{ pol.drop_guard_pct }}%
                  </div>
                </div>
              </td>

              <td class="col-actions">
                <div class="table-actions">
                  <button
                    v-if="canWrite"
                    class="btn btn-sm"
                    :disabled="busyPolicyId === pol.id"
                    title="Query live bgpq4 (-4 & -6) immediately"
                    @click="refreshPolicy(pol)"
                  >
                    <RefreshCw :size="13" />
                    <span>{{ busyPolicyId === pol.id ? 'Querying...' : 'Query' }}</span>
                  </button>
                  <button class="btn btn-sm" title="IPv4 bgpq4 Revision History & Diff" @click="openHistory(pol, 4)">
                    <History :size="13" />
                    <span>v4</span>
                  </button>
                  <button class="btn btn-sm" title="IPv6 bgpq4 Revision History & Diff" @click="openHistory(pol, 6)">
                    <History :size="13" />
                    <span>v6</span>
                  </button>
                  <button
                    v-if="canWrite"
                    class="btn btn-sm btn-icon-sm"
                    title="Edit IRR Policy"
                    @click="openEditPolicyModal(pol)"
                  >
                    <Pencil :size="13" />
                  </button>
                  <button
                    v-if="canWrite"
                    class="btn btn-danger btn-sm btn-icon-sm"
                    title="Delete IRR Policy"
                    @click="deletePolicy(pol)"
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
        :total-items="filteredPolicies.length"
        item-label="IRR policies"
      />
    </div>

    <!-- MODAL: CREATE / EDIT CUSTOMER IRR POLICY -->
    <div v-if="showPolicyModal" class="modal-backdrop" @click.self="showPolicyModal = false">
      <div class="modal-panel modal-lg">
        <div class="modal-header">
          <div class="modal-title-group">
            <div class="modal-icon">
              <Globe :size="18" />
            </div>
            <div>
              <h3 class="modal-title">
                {{ editingPolicyId ? 'Edit Customer IRR Policy' : 'Create Customer IRR Policy (bgpq4)' }}
              </h3>
              <p class="modal-subtitle">
                Supports one shared AS-SET across multiple customer ASNs, dedicated AS-SETs per ASN, or hybrid combinations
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
                <span class="form-section-title">1. Customer, Policy Identity &amp; Applicable ASNs</span>
                <button
                  type="button"
                  class="label-link"
                  @click="showPolicyModal = false; router.push('/customers')"
                >
                  + Manage Customers &amp; ASNs
                </button>
              </div>

              <div class="form-field">
                <label><span>Customer <span class="req">*</span></span></label>
                <SearchableSelect
                  v-model="policyCustomerId"
                  :options="customerModalOptions"
                  :disabled="Boolean(editingPolicyId)"
                  search-placeholder="Type customer code, name, or ASN..."
                  @change="onPolicyCustomerChange"
                />
              </div>

              <div class="form-row-2">
                <div class="form-field">
                  <label><span>Policy Code <span class="req">*</span></span></label>
                  <input
                    v-model="policyForm.policy_code"
                    class="input mono"
                    placeholder="e.g. DEFAULT, SHARED-ALL, AS65002"
                    required
                  />
                  <span class="field-hint">
                    Unique identifier under this customer; embedded in shared prefix-list names when enabled.
                  </span>
                </div>
                <div class="form-field">
                  <label><span>Policy Display Name</span></label>
                  <input
                    v-model="policyForm.display_name"
                    class="input"
                    placeholder="Optional (e.g. Global Shared AS-SET, IXP Only)"
                  />
                  <span class="field-hint">Descriptive label shown in BGP Peer Wizard selectors.</span>
                </div>
              </div>

              <div class="form-field">
                <label><span>Applicable Customer ASNs</span></label>
                <div class="form-row-2" style="margin-bottom: 8px">
                  <label class="choice-card" :class="{ 'is-checked': asnScopeMode === 'all' }">
                    <input v-model="asnScopeMode" type="radio" value="all" />
                    <span class="choice-card-body">
                      <span class="choice-card-title">Shared Across All Customer ASNs</span>
                      <span class="choice-card-sub">
                        Available to every ASN bound to {{ selectedPolicyCustomer?.customer_code || 'this customer' }}.
                      </span>
                    </span>
                  </label>
                  <label class="choice-card" :class="{ 'is-checked': asnScopeMode === 'selected' }">
                    <input v-model="asnScopeMode" type="radio" value="selected" />
                    <span class="choice-card-body">
                      <span class="choice-card-title">Bind to Specific Customer ASN(s)</span>
                      <span class="choice-card-sub">
                        Auto-selected when creating a BGP Peer under the chosen ASN(s).
                      </span>
                    </span>
                  </label>
                </div>

                <div v-if="asnScopeMode === 'selected'" class="choice-grid">
                  <label
                    v-for="item in selectableCustomerASNChoices"
                    :key="item.asn"
                    class="choice-card"
                    :class="{ 'is-checked': policyForm.bound_asns.includes(item.asn) }"
                  >
                    <input v-model="policyForm.bound_asns" type="checkbox" :value="item.asn" />
                    <span class="choice-card-body">
                      <span class="choice-card-title mono">AS{{ item.asn }}</span>
                      <span class="choice-card-sub">{{ item.desc }}</span>
                    </span>
                  </label>
                </div>
              </div>

              <label class="choice-card" :class="{ 'is-checked': policyForm.shared_prefix_list }">
                <input v-model="policyForm.shared_prefix_list" type="checkbox" />
                <span class="choice-card-body">
                  <span class="choice-card-title">
                    Share Single Router Prefix-List Across Multiple Peer ASNs (<code>PL-C-&lt;SCOPE&gt;-&lt;CUST&gt;-{{
                      policyForm.policy_code && policyForm.policy_code.toUpperCase() !== 'DEFAULT'
                        ? policyForm.policy_code.toUpperCase()
                        : 'SHARED'
                    }}</code>)
                  </span>
                  <span class="choice-card-sub">
                    Recommended when multiple ASNs of this customer peer on the same router using this AS-SET: pushes one shared prefix-list instead of duplicating 40K–50K prefixes per ASN, while keeping separate <code>peer-as</code>, <code>bgp group</code>, and <code>RP-C-...</code> policies per Peer.
                  </span>
                </span>
              </label>

              <div class="form-row-2" style="margin-top: 10px">
                <div class="form-field">
                  <label><span>IPv4 AS-SET Object</span></label>
                  <input
                    v-model="policyForm.as_set_v4"
                    class="input mono"
                    placeholder="e.g. AS-EXAMPLE or RIR::AS-EXAMPLE"
                  />
                  <span class="field-hint">
                    Leave blank to query origin
                    <code>AS{{ policyForm.bound_asns[0] || selectedPolicyCustomer?.asn || '65001' }}</code> directly.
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
                <span class="form-section-desc">Per-policy overrides for <code>bgpq4 -h</code>, <code>-m</code>, and <code>-A</code></span>
              </div>

              <div class="form-row-3">
                <div class="form-field">
                  <label><span>Custom IRRd Server (-h)</span></label>
                  <input
                    v-model="policyForm.irr_server"
                    class="input mono"
                    placeholder="e.g. 10.20.1.50:43"
                  />
                  <span class="field-hint">Blank inherits global IRRd server setting.</span>
                </div>
                <div class="form-field">
                  <label><span>IPv4 Max Mask (-4 -m)</span></label>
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
                  <label><span>IPv6 Max Mask (-6 -m)</span></label>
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
                  <span class="choice-card-title">Enable Contiguous Subnet Aggregation (<code>bgpq4 -A</code>)</span>
                  <span class="choice-card-sub">
                    Coalesces adjacent customer subnets into minimal supernets to reduce router prefix-list TCAM usage.
                  </span>
                </span>
              </label>
            </div>

            <div class="form-section">
              <div class="form-section-head">
                <span class="form-section-title">3. Safety Guardrails &amp; Immediate Query</span>
                <span class="form-section-desc">Supports 40K–50K+ large transit AS-SETs (<code>0</code> = unlimited ceiling)</span>
              </div>

              <div class="form-row-3">
                <div class="form-field">
                  <label><span>IPv4 Prefix Ceiling</span></label>
                  <input v-model.number="policyForm.max_prefixes_v4" type="number" min="0" class="input mono" />
                  <span class="field-hint">Default 100,000 (<code>0</code> = unlimited ceiling).</span>
                </div>
                <div class="form-field">
                  <label><span>IPv6 Prefix Ceiling</span></label>
                  <input v-model.number="policyForm.max_prefixes_v6" type="number" min="0" class="input mono" />
                  <span class="field-hint">Default 100,000 (<code>0</code> = unlimited ceiling).</span>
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

              <div class="form-row-2">
                <label class="choice-card" :class="{ 'is-checked': policyForm.is_default }">
                  <input v-model="policyForm.is_default" type="checkbox" />
                  <span class="choice-card-body">
                    <span class="choice-card-title">Set as Customer Default IRR Policy</span>
                    <span class="choice-card-sub">
                      Used as fallback when a Peer ASN does not have an ASN-specific policy bound.
                    </span>
                  </span>
                </label>

                <label class="choice-card" :class="{ 'is-checked': policyForm.enabled }">
                  <input v-model="policyForm.enabled" type="checkbox" />
                  <span class="choice-card-body">
                    <span class="choice-card-title">Policy Enabled</span>
                    <span class="choice-card-sub">
                      Included in scheduled Cron <code>bgpq4</code> synchronization runs.
                    </span>
                  </span>
                </label>
              </div>

              <label class="choice-card" :class="{ 'is-checked': autoQueryOnSave }">
                <input v-model="autoQueryOnSave" type="checkbox" />
                <span class="choice-card-body">
                  <span class="choice-card-title">Query Live IRR (<code>bgpq4</code> v4+v6) Immediately After Saving</span>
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

    <!-- MODAL: IRR REVISION HISTORY & DIFF -->
    <div v-if="showHistoryModal" class="modal-backdrop" @click.self="showHistoryModal = false">
      <div class="modal-panel wide">
        <div class="modal-header">
          <div class="modal-title-group">
            <div class="modal-icon">
              <History :size="18" />
            </div>
            <div>
              <h3 class="modal-title">
                bgpq4 Revision History — {{ selectedPolicy?.customer_code }} [{{ selectedPolicy?.policy_code }}]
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
                @click="historyAF = 4; loadPolicyRevisions()"
              >
                IPv4
              </button>
              <button
                type="button"
                class="tab-btn"
                :class="{ active: historyAF === 6 }"
                @click="historyAF = 6; loadPolicyRevisions()"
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
                <strong>Last Queried (<code>bgpq4 -{{ historyAF }}</code>):</strong>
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
                    v{{ r.version_no }} ({{ formatNum(r.prefix_count) }} pfxs &middot; {{ formatDateTime(r.created_at) }})
                  </option>
                </select>
              </div>
              <div class="filter-group">
                <span class="filter-label">To:</span>
                <select v-model.number="toVer" class="select select-sm" style="width: auto" @change="compareRevisions">
                  <option v-for="r in revisions" :key="r.id" :value="r.version_no">
                    v{{ r.version_no }} ({{ formatNum(r.prefix_count) }} pfxs &middot; +{{ r.added_count }}/-{{ r.removed_count }})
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
