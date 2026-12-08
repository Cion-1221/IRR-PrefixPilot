<!-- // Copyright (c) 2026 Alan <alan.xiao@cionsiu.com> -->
<!-- // SPDX-License-Identifier: AGPL-3.0-only -->
<script setup lang="ts">
// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  Copy,
  Download,
  Eye,
  FileCode2,
  GitCompare,
  History,
  Pencil,
  Plus,
  RefreshCw,
  Search,
  Trash2,
  X,
} from 'lucide-vue-next'
import PaginationBar from '../components/PaginationBar.vue'
import SearchableSelect from '../components/SearchableSelect.vue'
import { apiRequest } from '../api/client'
import { useAuth } from '../composables/useAuth'
import { useToast } from '../composables/useToast'

const route = useRoute()
const router = useRouter()
const { canWrite } = useAuth()
const { notify } = useToast()

const peers = ref<any[]>([])
const routers = ref<any[]>([])
const logicalSystemsDict = ref<any[]>([])
const routingInstancesDict = ref<any[]>([])
const customers = ref<any[]>([])
const irrPolicies = ref<any[]>([])
const communities = ref<any[]>([])
const profiles = ref<any[]>([])

// Main table filters & pagination
const filterCustomerId = ref<number>(0)
const filterRouterId = ref<number>(0)
const filterLSYS = ref<string>('__ALL__')
const filterVR = ref<string>('__ALL__')
const filterSyncMode = ref<string>('')
const filterSyncStatus = ref<string>('')
const searchKeyword = ref<string>('')
const page = ref(1)
const pageSize = ref(20)

watch([filterCustomerId, filterRouterId, filterLSYS, filterVR, filterSyncMode, filterSyncStatus, searchKeyword], () => {
  page.value = 1
})

// 4-Step Turn-Up Wizard
const showWizard = ref(false)
const wizardStep = ref<1 | 2 | 3 | 4>(1)
const editingPeerId = ref<number | null>(null)
const previewLoading = ref(false)
const previewData = ref<any>(null)
const sessionStackMode = ref<'v4' | 'v6' | 'dual'>('v4')

// Wizard internal search & pagination for large router/community sets
const wizardRouterSearch = ref('')
const wizardRouterPage = ref(1)
const wizardRouterPageSize = ref(12)

const wizardCommSearch = ref('')
const wizardCommCategory = ref('')
const wizardCommPage = ref(1)
const wizardCommPageSize = ref(12)

watch(wizardRouterSearch, () => (wizardRouterPage.value = 1))
watch([wizardCommSearch, wizardCommCategory], () => (wizardCommPage.value = 1))

const wizardStepsMeta = [
  { step: 1 as const, label: 'Customer, ASN & Policy' },
  { step: 2 as const, label: 'Context & Session' },
  { step: 3 as const, label: 'Communities & RTBH' },
  { step: 4 as const, label: 'Preview & Save' },
]

const form = ref({
  customer_id: 0,
  peer_asn: 0,
  irr_policy_id: 0,
  shared_prefix_list: false,
  router_ids: [] as number[],
  product_profile_id: null as number | null,
  logical_system: '',
  routing_instance: '',
  address_family: 4,
  dual_stack: false,
  dest_tag: '',
  bgp_group_name: '',
  bgp_group_name_v6: '',
  neighbor_ip: '',
  local_ip_cidr: '',
  neighbor_ip_v6: '',
  local_ip_cidr_v6: '',
  interface_name: 'ae0',
  vlan_unit: 0,
  prefix_list_name: '',
  prefix_list_name_v6: '',
  policy_in_name: '',
  policy_out_name: '',
  export_route_mode: 'full',
  bgp_prefix_limit: 0,
  bgp_prefix_limit_v6: 0,
  md5_key: '',
  rtbh_community_name: 'COMM-RTBH-ALL',
  community_ids: [] as number[],
  sync_mode: 'observe_only',
  enabled: true,
  refresh_irr_first: true,
})

// Vault & Per-Peer Logs Modal
const showVaultModal = ref(false)
const activePeer = ref<any>(null)
const loadingVaultConfig = ref(false)
const peerLogs = ref<any[]>([])
const peerLogSearch = ref('')
const peerLogPage = ref(1)
const peerLogPageSize = ref(20)
const vaultTab = ref<'config' | 'logs'>('config')

watch(peerLogSearch, () => (peerLogPage.value = 1))

function parseJSONArr(raw: string): any[] {
  try {
    const arr = JSON.parse(raw || '[]')
    return Array.isArray(arr) ? arr : []
  } catch {
    return []
  }
}

function slicePage<T>(list: T[], p: number, sz: number): T[] {
  const start = (Math.max(1, p) - 1) * sz
  return list.slice(start, start + sz)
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

const selectedWizardCustomer = computed(() => customers.value.find((c) => c.id === form.value.customer_id) || null)

const wizardCustomerASNOptions = computed(() => {
  const cust = selectedWizardCustomer.value
  if (!cust) return []
  const list = getCustomerASNs(cust)
  const out: Array<{ asn: number; label: string }> = []
  const seen = new Set<number>()
  for (const item of list) {
    if (item.asn > 0 && !seen.has(item.asn)) {
      seen.add(item.asn)
      const v6Info =
        item.asn_v6 && item.asn_v6 > 0 && item.asn_v6 !== item.asn ? ` (Dual-Stack v6: AS${item.asn_v6})` : ''
      const roleInfo = item.label ? ` — ${item.label}` : ''
      out.push({ asn: item.asn, label: `AS${item.asn}${v6Info}${roleInfo}` })
    }
    if (
      sessionStackMode.value === 'v6' &&
      item.asn_v6 &&
      item.asn_v6 > 0 &&
      item.asn_v6 !== item.asn &&
      !seen.has(item.asn_v6)
    ) {
      seen.add(item.asn_v6)
      out.push({ asn: item.asn_v6, label: `AS${item.asn_v6} — Dedicated IPv6 ASN (paired with AS${item.asn})` })
    }
  }
  return out
})

const wizardCustomerPolicies = computed(() =>
  irrPolicies.value.filter((pol) => pol.customer_id === form.value.customer_id)
)

function formatPolicyOptionLabel(pol: any): string {
  const target = pol.as_set_v4 || pol.as_set_v6 || `AS${pol.origin_asn || ''}`
  const s4 = (pol.snapshots || []).find((s: any) => s.address_family === 4)
  const s6 = (pol.snapshots || []).find((s: any) => s.address_family === 6)
  const counts = `v4:${s4?.prefix_count ?? 0} / v6:${s6?.prefix_count ?? 0}`
  const scope =
    Array.isArray(pol.bound_asns) && pol.bound_asns.length > 0
      ? `Bound: ${pol.bound_asns.map((a: number) => `AS${a}`).join(',')}`
      : 'Shared'
  const sharedTag = pol.shared_prefix_list ? ' · Shared PL' : ''
  return `[${pol.policy_code}] ${target} (${counts} · ${scope}${sharedTag})`
}

function resolveBestPolicyForASN(customerId: number, peerASN: number): any | null {
  const pols = irrPolicies.value.filter((p) => p.customer_id === customerId)
  if (!pols.length) return null
  if (peerASN > 0) {
    const exact = pols.find((p) => Array.isArray(p.bound_asns) && p.bound_asns.includes(peerASN))
    if (exact) return exact
  }
  const sharedDef = pols.find((p) => (!p.bound_asns || p.bound_asns.length === 0) && p.is_default)
  if (sharedDef) return sharedDef
  const anyShared = pols.find((p) => !p.bound_asns || p.bound_asns.length === 0)
  return anyShared || pols[0]
}

function onWizardCustomerChange(val: any) {
  const custId = Number(val)
  const cust = customers.value.find((c) => c.id === custId)
  if (!cust) return
  const asnList = getCustomerASNs(cust)
  const defaultASN = asnList[0]?.asn || cust.asn
  form.value.peer_asn = defaultASN
  const bestPol = resolveBestPolicyForASN(custId, defaultASN)
  form.value.irr_policy_id = bestPol?.id || 0
  form.value.shared_prefix_list = Boolean(bestPol?.shared_prefix_list)
}

function onWizardPeerASNChange() {
  if (editingPeerId.value) return
  const bestPol = resolveBestPolicyForASN(form.value.customer_id, form.value.peer_asn)
  if (bestPol) {
    form.value.irr_policy_id = bestPol.id
    form.value.shared_prefix_list = Boolean(bestPol.shared_prefix_list)
  }
}

function onWizardPolicyChange() {
  const pol = irrPolicies.value.find((p) => p.id === form.value.irr_policy_id)
  if (pol) {
    form.value.shared_prefix_list = Boolean(pol.shared_prefix_list)
  }
}

// Searchable dropdown options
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

const customerWizardOptions = computed(() =>
  customers.value.map((c) => ({
    value: c.id,
    label: `${c.customer_code} — ${c.customer_name}`,
    sublabel: `${formatCustomerASNSublabel(c)} · ${(c.irr_policies || []).length || 1} IRR Polic${
      ((c.irr_policies || []).length || 1) > 1 ? 'ies' : 'y'
    }`,
    keywords: getCustomerASNs(c)
      .map((a) => `AS${a.asn} ${a.asn} ${a.asn_v6 || ''} ${a.label || ''}`)
      .join(' '),
  }))
)

const routerFilterOptions = computed(() => [
  { value: 0, label: `All Routers (${routers.value.length})` },
  ...routers.value.map((r) => ({
    value: r.id,
    label: `${r.site_code ? `[${r.site_code}] ` : ''}${r.name}`,
    sublabel: r.host,
    keywords: r.ipt_summary || '',
  })),
])

const profileSelectOptions = computed(() => [
  { value: 0, label: '-- Custom Manual Selection --' },
  ...profiles.value.map((prof) => ({
    value: prof.id,
    label: `${prof.code} — ${prof.display_name}`,
    sublabel: `LS: ${prof.default_logical_system || 'Global'} · VR: ${prof.default_routing_instance || 'Main'}`,
  })),
])

const selectableLSYSOptions = computed(() => {
  const chosenRouterIds = form.value.router_ids
  const names: string[] = []

  for (const ls of logicalSystemsDict.value) {
    if (!ls.enabled) continue
    const rids: number[] = parseJSONArr(ls.router_ids_json)
    if (rids.length === 0 || chosenRouterIds.length === 0 || chosenRouterIds.some((id) => rids.includes(id))) {
      if (!names.includes(ls.name)) names.push(ls.name)
    }
  }

  for (const rid of chosenRouterIds) {
    const r = routers.value.find((item) => item.id === rid)
    for (const lsName of parseJSONArr(r?.available_lsys_json)) {
      if (lsName && !names.includes(lsName)) names.push(lsName)
    }
  }
  return names
})

const wizardLSSelectOptions = computed(() => [
  { value: '', label: 'Global / Root (No Logical-System)' },
  ...selectableLSYSOptions.value.map((n) => ({ value: n, label: n })),
])

const selectableVROptions = computed(() => {
  const chosenRouterIds = form.value.router_ids
  const chosenLS = form.value.logical_system
  const names: string[] = []

  for (const vr of routingInstancesDict.value) {
    if (!vr.enabled) continue
    if (vr.parent_logical_system && vr.parent_logical_system !== chosenLS) continue
    const rids: number[] = parseJSONArr(vr.router_ids_json)
    if (rids.length === 0 || chosenRouterIds.length === 0 || chosenRouterIds.some((id) => rids.includes(id))) {
      if (!names.includes(vr.name)) names.push(vr.name)
    }
  }

  for (const rid of chosenRouterIds) {
    const r = routers.value.find((item) => item.id === rid)
    for (const vrName of parseJSONArr(r?.available_vrs_json)) {
      if (vrName && !names.includes(vrName)) names.push(vrName)
    }
  }
  return names
})

const wizardVRSelectOptions = computed(() => [
  { value: '', label: 'Main Routing Table (inet.0 / inet6.0)' },
  ...selectableVROptions.value.map((n) => ({ value: n, label: n })),
])

const filterLSYSOptions = computed(() => {
  const s = new Set<string>()
  logicalSystemsDict.value.forEach((ls) => ls.name && s.add(ls.name))
  peers.value.forEach((p) => p.logical_system && s.add(p.logical_system))
  return [
    { value: '__ALL__', label: 'All Logical-Systems' },
    { value: '', label: 'Global (Root)' },
    ...Array.from(s).map((ls) => ({ value: ls, label: ls })),
  ]
})

const filterVROptions = computed(() => {
  const s = new Set<string>()
  routingInstancesDict.value.forEach((vr) => vr.name && s.add(vr.name))
  peers.value.forEach((p) => p.routing_instance && s.add(vrNameSafe(p.routing_instance)))
  return [
    { value: '__ALL__', label: 'All Routing-Instances' },
    { value: '', label: 'Main Table (inet.0)' },
    ...Array.from(s).map((vr) => ({ value: vr, label: vr })),
  ]
})

function vrNameSafe(v: string): string {
  return v || ''
}

const filteredPeers = computed(() => {
  const kw = searchKeyword.value.trim().toLowerCase()
  return peers.value.filter((p) => {
    if (filterCustomerId.value > 0 && p.customer_id !== filterCustomerId.value) return false
    if (filterRouterId.value > 0 && p.router_id !== filterRouterId.value) return false
    if (filterLSYS.value !== '__ALL__' && p.logical_system !== filterLSYS.value) return false
    if (filterVR.value !== '__ALL__' && p.routing_instance !== filterVR.value) return false
    if (filterSyncMode.value && p.sync_mode !== filterSyncMode.value) return false
    if (filterSyncStatus.value && p.sync_status !== filterSyncStatus.value) return false
    if (kw) {
      const hay = `${p.customer_code} ${p.customer_name} AS${p.customer_asn} ${p.irr_policy_code || ''} ${p.router_name || ''} ${p.neighbor_ip} ${p.local_ip_cidr || ''} ${p.prefix_list_name} ${p.bgp_group_name}`.toLowerCase()
      if (!hay.includes(kw)) return false
    }
    return true
  })
})

const pagedPeers = computed(() => slicePage(filteredPeers.value, page.value, pageSize.value))

const rtbhOptions = computed(() => communities.value.filter((c) => c.category === 'rtbh' && c.enabled))
const importCommunities = computed(() => communities.value.filter((c) => c.category !== 'rtbh' && c.enabled))

const wizardFilteredRouters = computed(() => {
  const kw = wizardRouterSearch.value.trim().toLowerCase()
  if (!kw) return routers.value
  return routers.value.filter((r) =>
    `${r.name} ${r.site_code || ''} ${r.host} ${r.ipt_summary || ''}`.toLowerCase().includes(kw)
  )
})
const wizardPagedRouters = computed(() =>
  slicePage(wizardFilteredRouters.value, wizardRouterPage.value, wizardRouterPageSize.value)
)

const wizardFilteredComms = computed(() => {
  const kw = wizardCommSearch.value.trim().toLowerCase()
  return importCommunities.value.filter((c) => {
    if (wizardCommCategory.value && c.category !== wizardCommCategory.value) return false
    if (kw) {
      const hay = `${c.policy_name} ${c.community_value || ''} ${c.description || ''}`.toLowerCase()
      if (!hay.includes(kw)) return false
    }
    return true
  })
})
const wizardPagedComms = computed(() =>
  slicePage(wizardFilteredComms.value, wizardCommPage.value, wizardCommPageSize.value)
)

const filteredPeerLogs = computed(() => {
  const kw = peerLogSearch.value.trim().toLowerCase()
  if (!kw) return peerLogs.value
  return peerLogs.value.filter((e) => JSON.stringify(e).toLowerCase().includes(kw))
})
const pagedPeerLogs = computed(() => slicePage(filteredPeerLogs.value, peerLogPage.value, peerLogPageSize.value))

async function loadAll() {
  const [p, r, ls, vr, cust, pols, comm, prof] = await Promise.all([
    apiRequest<any[]>('/peers'),
    apiRequest<any[]>('/routers'),
    apiRequest<any[]>('/logical-systems'),
    apiRequest<any[]>('/routing-instances'),
    apiRequest<any[]>('/customers'),
    apiRequest<any[]>('/irr-policies'),
    apiRequest<any[]>('/communities'),
    apiRequest<any[]>('/product-profiles'),
  ])
  peers.value = p || []
  routers.value = r || []
  logicalSystemsDict.value = ls || []
  routingInstancesDict.value = vr || []
  customers.value = cust || []
  irrPolicies.value = pols || []
  communities.value = comm || []
  profiles.value = prof || []

  const qCustId = Number(route.query.customer_id || 0)
  if (qCustId > 0 && customers.value.some((c) => c.id === qCustId)) {
    filterCustomerId.value = qCustId
  }
}

function applyProductProfile(profileId: number | null) {
  const normalized = profileId && profileId > 0 ? profileId : null
  form.value.product_profile_id = normalized
  const prof = profiles.value.find((x) => x.id === normalized)
  if (!prof) return
  form.value.logical_system = prof.default_logical_system || ''
  form.value.routing_instance = prof.default_routing_instance || ''
  form.value.dest_tag = prof.dest_tag || ''
  form.value.community_ids = parseJSONArr(prof.default_community_ids_json)
  if (prof.rtbh_community_id) {
    const rtbh = communities.value.find((c) => c.id === prof.rtbh_community_id)
    if (rtbh) form.value.rtbh_community_name = rtbh.policy_name
  }
}

function onLogicalSystemChange() {
  if (form.value.routing_instance && !selectableVROptions.value.includes(form.value.routing_instance)) {
    form.value.routing_instance = ''
  }
}

function onSessionStackModeChange() {
  if (sessionStackMode.value === 'dual') {
    form.value.dual_stack = true
    form.value.address_family = 4
  } else if (sessionStackMode.value === 'v6') {
    form.value.dual_stack = false
    form.value.address_family = 6
  } else {
    form.value.dual_stack = false
    form.value.address_family = 4
  }
}

function openNewPeerWizard() {
  if (!customers.value.length) {
    notify('Create a customer in the Customers module first.', 'info')
    router.push('/customers')
    return
  }
  editingPeerId.value = null
  wizardStep.value = 1
  previewData.value = null
  sessionStackMode.value = 'v4'
  wizardRouterSearch.value = ''
  wizardCommSearch.value = ''
  wizardCommCategory.value = ''
  const defaultCustId =
    filterCustomerId.value > 0 ? filterCustomerId.value : customers.value[0]?.id || 0
  const cust = customers.value.find((c) => c.id === defaultCustId)
  const defaultASN = getCustomerASNs(cust)[0]?.asn || cust?.asn || 0
  const bestPol = resolveBestPolicyForASN(defaultCustId, defaultASN)

  form.value = {
    customer_id: defaultCustId,
    peer_asn: defaultASN,
    irr_policy_id: bestPol?.id || 0,
    shared_prefix_list: Boolean(bestPol?.shared_prefix_list),
    router_ids: [],
    product_profile_id: null,
    logical_system: '',
    routing_instance: '',
    address_family: 4,
    dual_stack: false,
    dest_tag: '',
    bgp_group_name: '',
    bgp_group_name_v6: '',
    neighbor_ip: '',
    local_ip_cidr: '',
    neighbor_ip_v6: '',
    local_ip_cidr_v6: '',
    interface_name: 'ae0',
    vlan_unit: 0,
    prefix_list_name: '',
    prefix_list_name_v6: '',
    policy_in_name: '',
    policy_out_name: '',
    export_route_mode: 'full',
    bgp_prefix_limit: 0,
    bgp_prefix_limit_v6: 0,
    md5_key: '',
    rtbh_community_name: rtbhOptions.value[0]?.policy_name || 'COMM-RTBH-ALL',
    community_ids: [],
    sync_mode: 'observe_only',
    enabled: true,
    refresh_irr_first: true,
  }
  showWizard.value = true
}

function openEditPeer(p: any) {
  editingPeerId.value = p.id
  wizardStep.value = 1
  previewData.value = null
  sessionStackMode.value = p.address_family === 6 ? 'v6' : 'v4'
  wizardRouterSearch.value = ''
  wizardCommSearch.value = ''
  wizardCommCategory.value = ''
  const savedComms = parseJSONArr(p.selected_communities_json)
  const peerPol = irrPolicies.value.find((x) => x.id === p.irr_policy_id) || resolveBestPolicyForASN(p.customer_id, p.peer_asn || p.customer_asn)
  form.value = {
    customer_id: p.customer_id,
    peer_asn: p.peer_asn || p.customer_asn || 0,
    irr_policy_id: p.irr_policy_id || peerPol?.id || 0,
    shared_prefix_list: Boolean(peerPol?.shared_prefix_list),
    router_ids: p.router_id ? [p.router_id] : [],
    product_profile_id: p.product_profile_id,
    logical_system: p.logical_system,
    routing_instance: p.routing_instance,
    address_family: p.address_family,
    dual_stack: false,
    dest_tag: '',
    bgp_group_name: p.bgp_group_name,
    bgp_group_name_v6: '',
    neighbor_ip: p.neighbor_ip,
    local_ip_cidr: p.local_ip_cidr,
    neighbor_ip_v6: '',
    local_ip_cidr_v6: '',
    interface_name: p.interface_name,
    vlan_unit: p.vlan_unit,
    prefix_list_name: p.prefix_list_name,
    prefix_list_name_v6: '',
    policy_in_name: p.policy_in_name,
    policy_out_name: p.policy_out_name,
    export_route_mode: p.export_route_mode,
    bgp_prefix_limit: p.bgp_prefix_limit,
    bgp_prefix_limit_v6: 0,
    md5_key: '',
    rtbh_community_name: p.rtbh_community_name,
    community_ids: savedComms.map((x: any) => x.id),
    sync_mode: p.sync_mode,
    enabled: p.enabled,
    refresh_irr_first: false,
  }
  showWizard.value = true
}

async function generatePreview() {
  if (!form.value.customer_id) {
    notify('Select a customer first.', 'error')
    return
  }
  previewLoading.value = true
  try {
    previewData.value = await apiRequest('/peers/preview-config', {
      method: 'POST',
      body: JSON.stringify({
        ...form.value,
        router_id: form.value.router_ids[0] || 0,
      }),
    })
    if (!form.value.bgp_prefix_limit && previewData.value?.recommended_prefix_limit) {
      form.value.bgp_prefix_limit = previewData.value.recommended_prefix_limit
    }
    if (form.value.dual_stack && !form.value.bgp_prefix_limit_v6 && previewData.value?.recommended_prefix_limit_v6) {
      form.value.bgp_prefix_limit_v6 = previewData.value.recommended_prefix_limit_v6
    }
    wizardStep.value = 4
  } catch (err: any) {
    notify(err.message, 'error')
  } finally {
    previewLoading.value = false
  }
}

async function submitPeerWizard() {
  try {
    if (editingPeerId.value) {
      await apiRequest(`/peers/${editingPeerId.value}`, {
        method: 'PUT',
        body: JSON.stringify({
          ...form.value,
          router_id: form.value.router_ids[0] || 0,
        }),
      })
      notify('BGP Peer template updated in Web Vault (not pushed to router).', 'success')
    } else {
      const res = await apiRequest<{ peers: any[] }>('/peers', {
        method: 'POST',
        body: JSON.stringify(form.value),
      })
      notify(`Saved ${res.peers.length} BGP Peer template(s) to Web Vault (not pushed to router).`, 'success')
    }
    showWizard.value = false
    await loadAll()
  } catch (err: any) {
    notify(err.message, 'error')
  }
}

function downloadPreviewConfig() {
  const txt = previewData.value?.rendered_config_text || ''
  const name = previewData.value?.naming?.bgp_group_name || 'bgp-peer-template'
  const blob = new Blob([txt], { type: 'text/plain;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = `${name}.junos.set.conf`
  a.click()
  URL.revokeObjectURL(url)
}

async function ensurePeerConfigLoaded(p: any): Promise<string> {
  if (p.saved_bgp_config_text) return p.saved_bgp_config_text
  loadingVaultConfig.value = true
  try {
    const res = await apiRequest<{ config_text: string }>(`/peers/${p.id}/bgp-config`)
    p.saved_bgp_config_text = res.config_text || ''
    return p.saved_bgp_config_text
  } finally {
    loadingVaultConfig.value = false
  }
}

async function openVault(p: any, tab: 'config' | 'logs' = 'config') {
  activePeer.value = p
  vaultTab.value = tab
  peerLogSearch.value = ''
  peerLogPage.value = 1
  showVaultModal.value = true
  if (tab === 'config') {
    await ensurePeerConfigLoaded(p)
  } else {
    await loadPeerLogs(p.id)
  }
}

async function loadPeerLogs(peerId: number) {
  peerLogs.value = (await apiRequest<any[]>(`/peers/${peerId}/logs?limit=500`)) || []
}

async function copyText(text: string) {
  await navigator.clipboard.writeText(text || '')
  notify('Junos configuration copied to clipboard.', 'success')
}

async function downloadConfig(p: any) {
  const txt = await ensurePeerConfigLoaded(p)
  const blob = new Blob([txt || ''], { type: 'text/plain;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = `${p.bgp_group_name}.junos.set.conf`
  a.click()
  URL.revokeObjectURL(url)
}

async function deletePeer(id: number) {
  if (!confirm('Delete this BGP Peer template and archived config?')) return
  try {
    await apiRequest(`/peers/${id}`, { method: 'DELETE' })
    notify('Peer template deleted.', 'success')
    await loadAll()
  } catch (err: any) {
    notify(err.message, 'error')
  }
}

function syncBadgeClass(st: string) {
  switch (st) {
    case 'in_sync':
      return 'badge-success'
    case 'pending_approval':
      return 'badge-warning'
    case 'drifted':
      return 'badge-info'
    case 'error':
      return 'badge-danger'
    default:
      return 'badge-neutral'
  }
}

onMounted(loadAll)
</script>

<template>
  <div class="page-stack">
    <div class="page-header">
      <div>
        <h2 class="page-title">BGP Peer Templates &amp; Configuration Vault</h2>
        <p class="page-subtitle">
          Select customer, specific Peer ASN, and shared or ASN-dedicated IRR Policy to render hardened Junos BGP Peer <code>set</code> templates — BGP Peer configurations are displayed on the Web UI only and never pushed directly to routers
        </p>
      </div>
      <button v-if="canWrite" class="btn btn-primary" @click="openNewPeerWizard">
        <Plus :size="15" />
        <span>New BGP Peer Template</span>
      </button>
    </div>

    <!-- FILTER BAR (SEARCHABLE DROPDOWNS + KEYWORD SEARCH) -->
    <div class="filter-bar">
      <div class="filter-group">
        <span class="filter-label">Customer:</span>
        <SearchableSelect
          v-model="filterCustomerId"
          :options="customerFilterOptions"
          size="sm"
          min-width="220px"
          search-placeholder="Search customer code, name, ASN..."
        />
      </div>

      <SearchableSelect
        v-model="filterRouterId"
        :options="routerFilterOptions"
        size="sm"
        min-width="180px"
        search-placeholder="Search router..."
      />

      <SearchableSelect
        v-model="filterLSYS"
        :options="filterLSYSOptions"
        size="sm"
        mono
        min-width="175px"
        search-placeholder="Search LSYS..."
      />

      <SearchableSelect
        v-model="filterVR"
        :options="filterVROptions"
        size="sm"
        mono
        min-width="175px"
        search-placeholder="Search VR..."
      />

      <select v-model="filterSyncMode" class="select select-sm" style="width: auto">
        <option value="">All Sync Modes</option>
        <option value="observe_only">observe_only</option>
        <option value="manual_approve">manual_approve</option>
        <option value="auto_apply">auto_apply</option>
      </select>

      <select v-model="filterSyncStatus" class="select select-sm" style="width: auto">
        <option value="">All Statuses</option>
        <option value="in_sync">in_sync</option>
        <option value="drifted">drifted</option>
        <option value="pending_approval">pending_approval</option>
        <option value="error">error</option>
      </select>

      <div class="search-input-wrap" style="flex: 1; min-width: 190px; max-width: 260px">
        <Search :size="14" class="search-icon" />
        <input
          v-model="searchKeyword"
          class="input input-sm"
          placeholder="Search IP, ASN, PL, policy..."
        />
      </div>

      <button class="btn btn-sm" @click="loadAll">
        <RefreshCw :size="13" />
        <span>Refresh</span>
      </button>
    </div>

    <!-- PEERS TABLE + PAGINATION -->
    <div class="card">
      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th>Customer &amp; ASN</th>
              <th>Target Router</th>
              <th>LSYS / VR</th>
              <th>Neighbor IP</th>
              <th>Target Prefix-List</th>
              <th>Sync Mode</th>
              <th>Sync Status</th>
              <th class="col-actions">Actions</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="!pagedPeers.length">
              <td colspan="8" class="empty-cell">
                No BGP Peer templates match the current filters. Click <strong>New BGP Peer Template</strong> to generate one.
              </td>
            </tr>
            <tr v-for="p in pagedPeers" :key="p.id">
              <td>
                <div class="cell-stack">
                  <div class="cell-row">
                    <strong class="mono">{{ p.customer_code }}</strong>
                    <span
                      v-if="p.irr_policy_code && p.irr_policy_code !== 'DEFAULT'"
                      class="badge badge-info mono"
                      :title="`IRR Target: ${p.irr_query_target || ''}`"
                    >
                      {{ p.irr_policy_code }}
                    </span>
                  </div>
                  <div class="mono" style="font-size: 11.5px; color: var(--text-muted)">AS{{ p.customer_asn }}</div>
                </div>
              </td>
              <td class="mono">
                <template v-if="p.router_id">
                  <div class="cell-row">
                    <span v-if="p.site_code" class="badge badge-neutral">{{ p.site_code }}</span>
                    <span>{{ p.router_name }}</span>
                  </div>
                </template>
                <span v-else class="badge badge-neutral">Template Only</span>
              </td>
              <td class="mono" style="font-size: 12px">
                <div>LS: {{ p.logical_system || 'Global' }}</div>
                <div style="color: var(--text-muted)">VR: {{ p.routing_instance || 'inet.0' }}</div>
              </td>
              <td class="mono">
                <div class="cell-row">
                  <span>{{ p.neighbor_ip }}</span>
                  <span class="badge badge-neutral">IPv{{ p.address_family }}</span>
                </div>
              </td>
              <td class="mono" style="font-size: 12px">{{ p.prefix_list_name }}</td>
              <td><span class="badge badge-neutral">{{ p.sync_mode }}</span></td>
              <td>
                <span v-if="!p.router_id" class="badge badge-neutral">template_only</span>
                <span v-else class="badge" :class="syncBadgeClass(p.sync_status)">{{ p.sync_status }}</span>
              </td>
              <td class="col-actions">
                <div class="table-actions">
                  <button class="btn btn-sm" title="View Archived BGP Config & Logs" @click="openVault(p, 'config')">
                    <FileCode2 :size="13" />
                    <span>Template</span>
                  </button>
                  <button
                    class="btn btn-sm"
                    title="Open Live Diff Console"
                    @click="router.push({ path: '/diff-console', query: { peer_id: p.id } })"
                  >
                    <GitCompare :size="13" />
                    <span>Diff</span>
                  </button>
                  <button
                    class="btn btn-sm btn-icon-sm"
                    title="Router Oxidized History"
                    @click="router.push({ path: '/router-history', query: { peer_id: p.id } })"
                  >
                    <History :size="13" />
                  </button>
                  <button
                    v-if="canWrite"
                    class="btn btn-sm btn-icon-sm"
                    title="Edit BGP Peer Template"
                    @click="openEditPeer(p)"
                  >
                    <Pencil :size="13" />
                  </button>
                  <button
                    v-if="canWrite"
                    class="btn btn-danger btn-sm btn-icon-sm"
                    title="Delete BGP Peer Template"
                    @click="deletePeer(p.id)"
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
        :total-items="filteredPeers.length"
        item-label="BGP peer templates"
      />
    </div>

    <!-- ==================== 4-STEP PEER TURN-UP WIZARD ==================== -->
    <div v-if="showWizard" class="modal-backdrop" @click.self="showWizard = false">
      <div class="modal-panel wide">
        <div class="modal-header">
          <div class="modal-title-group">
            <div class="modal-icon">
              <FileCode2 :size="18" />
            </div>
            <div>
              <h3 class="modal-title">
                {{ editingPeerId ? 'Edit BGP Peer Template & Re-Render' : 'BGP Peer Turn-Up Template Wizard' }}
              </h3>
              <p class="modal-subtitle">
                Assemble Junos BGP Peer <code>set</code> configuration with per-session Customer ASN and shared or ASN-dedicated IRR Policy
              </p>
            </div>
          </div>
          <button type="button" class="btn btn-icon" title="Close" @click="showWizard = false">
            <X :size="15" />
          </button>
        </div>

        <!-- HORIZONTAL STEPPER -->
        <div class="wizard-stepper">
          <button
            v-for="s in wizardStepsMeta"
            :key="s.step"
            type="button"
            class="wizard-step-btn"
            :class="{
              active: wizardStep === s.step,
              done: wizardStep > s.step,
            }"
            @click="s.step === 4 ? generatePreview() : (wizardStep = s.step)"
          >
            <span class="wizard-step-num">{{ s.step }}</span>
            <span class="wizard-step-label">{{ s.label }}</span>
          </button>
        </div>

        <div class="modal-body">
          <!-- STEP 1: CUSTOMER, PEER ASN, IRR POLICY & ROUTER SELECTION -->
          <template v-if="wizardStep === 1">
            <div class="form-section">
              <div class="form-section-head">
                <span class="form-section-title">1. Select Customer, Peer ASN &amp; IRR Policy</span>
                <div style="display: flex; gap: 12px">
                  <button
                    type="button"
                    class="label-link"
                    @click="showWizard = false; router.push('/customers')"
                  >
                    + Manage Customers &amp; ASNs
                  </button>
                  <button
                    type="button"
                    class="label-link"
                    @click="showWizard = false; router.push({ path: '/irr', query: form.customer_id ? { customer_id: form.customer_id } : {} })"
                  >
                    + Manage IRR Policies
                  </button>
                </div>
              </div>

              <div class="form-field">
                <label><span>Customer <span class="req">*</span></span></label>
                <SearchableSelect
                  v-model="form.customer_id"
                  :options="customerWizardOptions"
                  search-placeholder="Type customer code, name, ASN, or AS-SET..."
                  @change="onWizardCustomerChange"
                />
              </div>

              <div class="form-row-2">
                <div class="form-field">
                  <label><span>Customer Peer ASN <span class="req">*</span></span></label>
                  <select v-model.number="form.peer_asn" class="select mono" @change="onWizardPeerASNChange">
                    <option v-for="opt in wizardCustomerASNOptions" :key="opt.asn" :value="opt.asn">
                      {{ opt.label }}
                    </option>
                  </select>
                  <span class="field-hint">
                    Sets <code>peer-as</code>, BGP group, and inbound/outbound policy names for this BGP session.
                  </span>
                </div>

                <div class="form-field">
                  <label><span>Bound IRR Policy (AS-SET) <span class="req">*</span></span></label>
                  <select v-model.number="form.irr_policy_id" class="select mono" @change="onWizardPolicyChange">
                    <option v-if="!wizardCustomerPolicies.length" :value="0">
                      [AUTO] Default Origin AS{{ form.peer_asn }} Policy
                    </option>
                    <option v-for="pol in wizardCustomerPolicies" :key="pol.id" :value="pol.id">
                      {{ formatPolicyOptionLabel(pol) }}
                    </option>
                  </select>
                  <span class="field-hint">
                    Multiple ASNs under this customer can share one IRR policy or select separate ASN-dedicated policies.
                  </span>
                </div>
              </div>
            </div>

            <div class="form-section">
              <div class="form-section-head">
                <span class="form-section-title">
                  2. Target Border Router(s) (Optional &middot; {{ form.router_ids.length }} selected)
                </span>
                <button
                  type="button"
                  class="label-link"
                  @click="showWizard = false; router.push('/routers')"
                >
                  + Manage Border Routers
                </button>
              </div>
              <div style="display: flex; justify-content: space-between; align-items: center; gap: 10px; flex-wrap: wrap">
                <span class="field-hint">
                  Leave unchecked for standalone Web-only template generation, or bind router(s) to track subsequent <code>prefix-list</code> drift.
                </span>
                <div v-if="routers.length > 6" class="search-input-wrap" style="width: 240px">
                  <Search :size="13" class="search-icon" />
                  <input v-model="wizardRouterSearch" class="input input-sm" placeholder="Search routers..." />
                </div>
              </div>

              <div v-if="!routers.length" class="card" style="padding: 12px 14px; font-size: 12.5px; color: var(--text-muted)">
                No border routers registered yet — proceed directly to Step 2 to generate a standalone Junos BGP Peer template.
              </div>
              <div v-else class="choice-grid">
                <label
                  v-for="r in wizardPagedRouters"
                  :key="r.id"
                  class="choice-card"
                  :class="{ 'is-checked': form.router_ids.includes(r.id) }"
                >
                  <input v-if="!editingPeerId" v-model="form.router_ids" type="checkbox" :value="r.id" />
                  <input
                    v-else
                    type="radio"
                    :checked="form.router_ids[0] === r.id"
                    @change="form.router_ids = [r.id]"
                  />
                  <span class="choice-card-body">
                    <span class="choice-card-title mono">
                      {{ r.site_code ? `[${r.site_code}] ` : '' }}{{ r.name }}
                    </span>
                    <span class="choice-card-sub">
                      {{ r.ipt_summary || 'Standard border router' }}
                    </span>
                  </span>
                </label>
              </div>

              <PaginationBar
                v-if="wizardFilteredRouters.length > wizardRouterPageSize"
                v-model:page="wizardRouterPage"
                v-model:page-size="wizardRouterPageSize"
                :page-sizes="[12, 24, 48]"
                :total-items="wizardFilteredRouters.length"
                item-label="routers"
              />
            </div>
          </template>

          <!-- STEP 2: LSYS / VR & SESSION PARAMETERS -->
          <template v-if="wizardStep === 2">
            <div class="form-section">
              <div class="form-section-head">
                <span class="form-section-title">1. Product Profile &amp; Junos Routing Context</span>
                <span class="form-section-desc">Scoped under Border Routers dictionaries</span>
              </div>

              <div class="form-row-2">
                <div class="form-field">
                  <label>
                    <span>IPT Product Profile Preset</span>
                    <button
                      type="button"
                      class="label-link"
                      @click="showWizard = false; router.push('/routers/product-profiles')"
                    >
                      + Manage Profiles
                    </button>
                  </label>
                  <SearchableSelect
                    :model-value="form.product_profile_id || 0"
                    :options="profileSelectOptions"
                    search-placeholder="Search profile code or name..."
                    @change="applyProductProfile(Number($event) || null)"
                  />
                  <span class="field-hint">Optional quick-fill for LSYS, VR, DEST tag, and communities.</span>
                </div>

                <div class="form-field">
                  <label>
                    <span>{{ editingPeerId ? 'Address Family' : 'Session Stack Mode' }}</span>
                  </label>
                  <select
                    v-if="!editingPeerId"
                    v-model="sessionStackMode"
                    class="select"
                    @change="onSessionStackModeChange"
                  >
                    <option value="v4">IPv4 Unicast Only (inet)</option>
                    <option value="v6">IPv6 Unicast Only (inet6)</option>
                    <option value="dual">Dual-Stack: Both IPv4 + IPv6 Peers</option>
                  </select>
                  <select v-else v-model.number="form.address_family" class="select">
                    <option :value="4">IPv4 Unicast (inet)</option>
                    <option :value="6">IPv6 Unicast (inet6)</option>
                  </select>
                  <span class="field-hint">Dual-Stack renders both IPv4 and IPv6 sessions in one step.</span>
                </div>
              </div>

              <div class="form-row-2">
                <div class="form-field">
                  <label>
                    <span>Logical-System</span>
                    <button
                      type="button"
                      class="label-link"
                      @click="showWizard = false; router.push('/routers/logical-systems')"
                    >
                      + Manage Logical-Systems
                    </button>
                  </label>
                  <SearchableSelect
                    v-model="form.logical_system"
                    :options="wizardLSSelectOptions"
                    mono
                    search-placeholder="Search logical-systems..."
                    @change="onLogicalSystemChange"
                  />
                </div>

                <div class="form-field">
                  <label>
                    <span>Routing-Instance</span>
                    <button
                      type="button"
                      class="label-link"
                      @click="showWizard = false; router.push('/routers/routing-instances')"
                    >
                      + Manage Routing-Instances
                    </button>
                  </label>
                  <SearchableSelect
                    v-model="form.routing_instance"
                    :options="wizardVRSelectOptions"
                    mono
                    search-placeholder="Search routing-instances..."
                  />
                </div>
              </div>
            </div>

            <div class="form-section">
              <div class="form-section-head">
                <span class="form-section-title">2. Interface &amp; BGP Neighbor Addressing</span>
              </div>

              <div class="form-row-2">
                <div class="form-field">
                  <label>
                    <span>
                      {{
                        form.dual_stack
                          ? 'IPv4 Neighbor IP'
                          : form.address_family === 6
                            ? 'IPv6 Neighbor IP'
                            : 'Neighbor IP Address'
                      }}
                      <span class="req">*</span>
                    </span>
                  </label>
                  <input
                    v-model="form.neighbor_ip"
                    class="input mono"
                    :placeholder="form.address_family === 6 && !form.dual_stack ? '2001:db8:ffff::2' : '192.0.2.2'"
                    required
                  />
                </div>
                <div class="form-field">
                  <label>
                    <span>{{ form.dual_stack ? 'Local IPv4 Interface CIDR' : 'Local Interface CIDR' }}</span>
                  </label>
                  <input
                    v-model="form.local_ip_cidr"
                    class="input mono"
                    :placeholder="
                      form.address_family === 6 && !form.dual_stack ? '2001:db8:ffff::1/127' : '192.0.2.1/31'
                    "
                  />
                </div>
              </div>

              <div v-if="form.dual_stack" class="form-row-2">
                <div class="form-field">
                  <label><span>IPv6 Neighbor IP <span class="req">*</span></span></label>
                  <input v-model="form.neighbor_ip_v6" class="input mono" placeholder="2001:db8:ffff::2" required />
                </div>
                <div class="form-field">
                  <label><span>Local IPv6 Interface CIDR</span></label>
                  <input v-model="form.local_ip_cidr_v6" class="input mono" placeholder="2001:db8:ffff::1/127" />
                </div>
              </div>

              <div class="form-row-3">
                <div class="form-field">
                  <label><span>Interface Name (IFD)</span></label>
                  <input v-model="form.interface_name" class="input mono" placeholder="ae0" />
                </div>
                <div class="form-field">
                  <label><span>Sub-Interface Unit / VLAN</span></label>
                  <input v-model.number="form.vlan_unit" type="number" min="0" class="input mono" placeholder="100" />
                </div>
                <div class="form-field">
                  <label><span>BGP MD5 Authentication Key</span></label>
                  <input
                    v-model="form.md5_key"
                    type="password"
                    class="input mono"
                    placeholder="Optional (AES-256-GCM)"
                  />
                </div>
              </div>
            </div>

            <div class="form-section">
              <div class="form-section-head">
                <span class="form-section-title">3. Route Export, Prefix Limits &amp; Naming</span>
              </div>

              <div class="form-row-3">
                <div class="form-field">
                  <label><span>Outbound Export Route Mode</span></label>
                  <select v-model="form.export_route_mode" class="select">
                    <option value="full">Full Table (/8-/24 or /16-/48)</option>
                    <option value="default_only">Default Route Only (0.0.0.0/0 or ::/0)</option>
                    <option value="full_and_default">Full Table + Default Route</option>
                  </select>
                </div>
                <div class="form-field">
                  <label><span>Subsequent PL-* Sync Policy</span></label>
                  <select v-model="form.sync_mode" class="select">
                    <option value="observe_only">observe_only (Template &amp; Diff Only)</option>
                    <option value="manual_approve">manual_approve (Ticket Before PL-* Push)</option>
                    <option value="auto_apply">auto_apply (Autonomous PL-* Sync)</option>
                  </select>
                </div>
                <div class="form-field">
                  <label>
                    <span>{{ form.dual_stack ? 'IPv4 Prefix-Limit Max' : 'BGP Prefix-Limit Max' }}</span>
                  </label>
                  <input v-model.number="form.bgp_prefix_limit" type="number" min="0" class="input mono" />
                  <span class="field-hint"><code>0</code> = auto-calculate 1.5x IRR count.</span>
                </div>
              </div>

              <label class="choice-card" style="margin-bottom: 10px" :class="{ 'is-checked': form.shared_prefix_list }">
                <input v-model="form.shared_prefix_list" type="checkbox" />
                <span class="choice-card-body">
                  <span class="choice-card-title">Share Policy Prefix-List Across Customer ASNs on Same Router</span>
                  <span class="choice-card-sub">
                    When enabled, generates <code>PL-C-&lt;SCOPE&gt;-&lt;CUST&gt;-&lt;POLICY&gt;</code> instead of per-ASN <code>PL-C-...-AS{{ form.peer_asn }}</code> so multiple ASNs sharing this policy do not duplicate prefix-lists on the router.
                  </span>
                </span>
              </label>

              <div v-if="form.dual_stack" class="form-row-3">
                <div class="form-field">
                  <label><span>IPv6 Prefix-Limit Max</span></label>
                  <input v-model.number="form.bgp_prefix_limit_v6" type="number" min="0" class="input mono" />
                  <span class="field-hint"><code>0</code> = auto-calculate 1.5x IPv6 IRR count.</span>
                </div>
                <div class="form-field">
                  <label><span>Custom IPv6 Prefix-List Name</span></label>
                  <input v-model="form.prefix_list_name_v6" class="input mono" placeholder="Blank = auto (-V6)" />
                </div>
                <div class="form-field">
                  <label><span>Custom IPv6 BGP Group Name</span></label>
                  <input v-model="form.bgp_group_name_v6" class="input mono" placeholder="Blank = auto (-V6)" />
                </div>
              </div>

              <div class="form-row-2">
                <div class="form-field">
                  <label>
                    <span>{{ form.dual_stack ? 'Custom IPv4 Prefix-List Name' : 'Custom Prefix-List Name' }}</span>
                  </label>
                  <input v-model="form.prefix_list_name" class="input mono" placeholder="Blank = standard auto naming" />
                </div>
                <div class="form-field">
                  <label>
                    <span>{{ form.dual_stack ? 'Custom IPv4 BGP Group Name' : 'Custom BGP Group Name' }}</span>
                  </label>
                  <input v-model="form.bgp_group_name" class="input mono" placeholder="Blank = standard auto naming" />
                </div>
              </div>
            </div>
          </template>

          <!-- STEP 3: COMMUNITIES (WITH SEARCH & PAGINATION) -->
          <template v-if="wizardStep === 3">
            <div class="form-section">
              <div class="form-section-head">
                <span class="form-section-title">1. RTBH Blackhole Community</span>
              </div>
              <div class="form-field" style="max-width: 420px">
                <label><span>Blackhole Discard Community <span class="req">*</span></span></label>
                <select v-model="form.rtbh_community_name" class="select mono">
                  <option v-for="rc in rtbhOptions" :key="rc.id" :value="rc.policy_name">
                    {{ rc.policy_name }} ({{ rc.community_value }})
                  </option>
                </select>
                <span class="field-hint">Matched customer /32 or /128 host routes are set to <code>next-hop discard</code>.</span>
              </div>
            </div>

            <div class="form-section">
              <div class="form-section-head">
                <span class="form-section-title">
                  2. Inbound BGP Communities ({{ form.community_ids.length }} selected)
                </span>
                <button
                  type="button"
                  class="label-link"
                  @click="showWizard = false; router.push('/routers/communities')"
                >
                  + Manage BGP Communities
                </button>
              </div>

              <div style="display: flex; gap: 10px; align-items: center; flex-wrap: wrap">
                <div class="search-input-wrap" style="flex: 1; max-width: 320px">
                  <Search :size="14" class="search-icon" />
                  <input
                    v-model="wizardCommSearch"
                    class="input input-sm"
                    placeholder="Search policy name, value, description..."
                  />
                </div>
                <select v-model="wizardCommCategory" class="select select-sm" style="width: auto">
                  <option value="">All Categories</option>
                  <option value="ipt_advert">ipt_advert</option>
                  <option value="customer_tag">customer_tag</option>
                  <option value="other">other</option>
                </select>
              </div>

              <div v-if="!wizardPagedComms.length" class="field-hint">
                No BGP Communities match the current search filter.
              </div>
              <div v-else class="choice-grid">
                <label
                  v-for="c in wizardPagedComms"
                  :key="c.id"
                  class="choice-card"
                  :class="{ 'is-checked': form.community_ids.includes(c.id) }"
                >
                  <input v-model="form.community_ids" type="checkbox" :value="c.id" />
                  <span class="choice-card-body">
                    <span class="choice-card-title mono">{{ c.policy_name }}</span>
                    <span class="choice-card-sub">
                      {{ c.community_value ? `${c.community_value} · ` : '' }}{{ c.description }}
                    </span>
                  </span>
                </label>
              </div>

              <PaginationBar
                v-if="wizardFilteredComms.length > wizardCommPageSize"
                v-model:page="wizardCommPage"
                v-model:page-size="wizardCommPageSize"
                :page-sizes="[12, 24, 48]"
                :total-items="wizardFilteredComms.length"
                item-label="communities"
              />
            </div>
          </template>

          <!-- STEP 4: PREVIEW & VAULT -->
          <template v-if="wizardStep === 4">
            <div class="info-banner">
              <strong>Web Template Display Only:</strong> Generating or saving a BGP Peer only displays and archives this Junos
              <code>set</code> configuration on the Web UI for operator copy/paste — BGP Peer, interface, and policy stanzas are
              <strong>never</strong> pushed directly to routers.
            </div>

            <div class="filter-bar" style="justify-content: space-between; padding: 10px 14px">
              <div style="display: flex; gap: 8px; align-items: center; flex-wrap: wrap">
                <span class="badge badge-neutral mono">Peer AS{{ previewData?.peer_asn || form.peer_asn }}</span>
                <span v-if="previewData?.irr_policy_code" class="badge badge-info mono">
                  Policy: {{ previewData.irr_policy_code }}
                </span>
                <span v-if="previewData?.shared_prefix_list" class="badge badge-success">Shared PL</span>
                <span class="badge badge-info mono">
                  {{ form.dual_stack ? 'IPv4 IRR Prefixes' : 'IRR Prefixes' }}: {{ previewData?.irr_prefix_count ?? 0 }}
                </span>
                <span class="badge badge-success mono">
                  {{ form.dual_stack ? 'IPv4 Limit' : 'Recommended Limit' }}:
                  {{ previewData?.recommended_prefix_limit ?? 100 }}
                </span>
                <template v-if="form.dual_stack">
                  <span class="badge badge-info mono">
                    IPv6 IRR Prefixes: {{ previewData?.irr_prefix_count_v6 ?? 0 }}
                  </span>
                  <span class="badge badge-success mono">
                    IPv6 Limit: {{ previewData?.recommended_prefix_limit_v6 ?? 100 }}
                  </span>
                </template>
              </div>

              <div style="display: flex; gap: 8px; align-items: center; flex-wrap: wrap">
                <label style="display: flex; align-items: center; gap: 6px; font-size: 12.5px; cursor: pointer">
                  <input v-model="form.refresh_irr_first" type="checkbox" />
                  <span>Query live <code>bgpq4</code></span>
                </label>
                <button type="button" class="btn btn-sm" :disabled="previewLoading" @click="generatePreview">
                  <RefreshCw :size="13" />
                  <span>Re-Render</span>
                </button>
                <button
                  type="button"
                  class="btn btn-sm"
                  @click="copyText(previewData?.rendered_config_text || '')"
                >
                  <Copy :size="13" />
                  <span>Copy Set Commands</span>
                </button>
                <button type="button" class="btn btn-sm" @click="downloadPreviewConfig">
                  <Download :size="13" />
                  <span>Download .conf</span>
                </button>
              </div>
            </div>

            <pre class="code-block" style="max-height: 410px; overflow-y: auto">{{
              previewData?.rendered_config_text || 'Rendering Junos configuration...'
            }}</pre>
          </template>
        </div>

        <div class="modal-footer">
          <button v-if="wizardStep > 1" type="button" class="btn" @click="wizardStep = (wizardStep - 1) as any">
            Back
          </button>
          <button
            v-if="wizardStep < 3"
            type="button"
            class="btn btn-primary"
            @click="wizardStep = (wizardStep + 1) as any"
          >
            Next Step &rarr;
          </button>
          <button
            v-if="wizardStep === 3"
            type="button"
            class="btn btn-primary"
            :disabled="previewLoading"
            @click="generatePreview"
          >
            <Eye :size="14" />
            <span>{{ previewLoading ? 'Rendering...' : 'Render Junos Template' }}</span>
          </button>
          <button v-if="wizardStep === 4" type="button" class="btn btn-success" @click="submitPeerWizard">
            Save Template to Vault
          </button>
        </div>
      </div>
    </div>

    <!-- ARCHIVED BGP CONFIG VAULT & PAGINATED LOGS MODAL -->
    <div v-if="showVaultModal && activePeer" class="modal-backdrop" @click.self="showVaultModal = false">
      <div class="modal-panel wide">
        <div class="modal-header">
          <div class="modal-title-group">
            <div class="modal-icon">
              <FileCode2 :size="18" />
            </div>
            <div>
              <h3 class="modal-title">{{ activePeer.customer_code }} — {{ activePeer.bgp_group_name }}</h3>
              <p class="modal-subtitle mono">
                {{ activePeer.router_name || 'Template Only' }} ({{ activePeer.logical_system || 'Global' }}) &middot; AS{{ activePeer.customer_asn }} &middot; Policy: {{ activePeer.irr_policy_code || 'DEFAULT' }}
              </p>
            </div>
          </div>
          <div style="display: flex; gap: 8px; align-items: center">
            <div class="tabs">
              <button
                class="tab-btn"
                :class="{ active: vaultTab === 'config' }"
                @click="vaultTab = 'config'; ensurePeerConfigLoaded(activePeer)"
              >
                BGP Configuration Template
              </button>
              <button
                class="tab-btn"
                :class="{ active: vaultTab === 'logs' }"
                @click="vaultTab = 'logs'; loadPeerLogs(activePeer.id)"
              >
                Per-Peer Sync Logs
              </button>
            </div>
            <button type="button" class="btn btn-icon" title="Close" @click="showVaultModal = false">
              <X :size="15" />
            </button>
          </div>
        </div>

        <div class="modal-body">
          <div v-if="vaultTab === 'config'" style="display: flex; flex-direction: column; gap: 12px">
            <div style="display: flex; justify-content: space-between; align-items: center; flex-wrap: wrap; gap: 10px">
              <span style="font-size: 12.5px; color: var(--text-muted)">
                Archived Junos <code>set</code> turn-up configuration template for this BGP Peer
              </span>
              <div style="display: flex; gap: 8px">
                <button class="btn btn-sm" @click="copyText(activePeer.saved_bgp_config_text)">
                  <Copy :size="13" />
                  <span>Copy Full Config</span>
                </button>
                <button class="btn btn-sm" @click="downloadConfig(activePeer)">
                  <Download :size="13" />
                  <span>Download .conf</span>
                </button>
              </div>
            </div>
            <pre class="code-block" style="max-height: 500px; overflow-y: auto">{{
              loadingVaultConfig ? 'Loading archived Junos configuration...' : activePeer.saved_bgp_config_text
            }}</pre>
          </div>

          <div v-else style="display: flex; flex-direction: column; gap: 12px">
            <div class="filter-bar" style="padding: 10px 14px; background: var(--bg-subtle)">
              <div class="search-input-wrap" style="flex: 1; max-width: 340px">
                <Search :size="14" class="search-icon" />
                <input
                  v-model="peerLogSearch"
                  class="input input-sm"
                  placeholder="Search trace_id, event, detail..."
                />
              </div>
              <button class="btn btn-sm" @click="loadPeerLogs(activePeer.id)">
                <RefreshCw :size="13" />
                <span>Refresh</span>
              </button>
            </div>

            <div class="table-wrap">
              <table class="data-table">
                <thead>
                  <tr>
                    <th>Time</th>
                    <th>Trace ID</th>
                    <th>Event</th>
                    <th>Prefix-List</th>
                    <th>Detail</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-if="!pagedPeerLogs.length">
                    <td colspan="5" class="empty-cell">No matching <code>peer-sync.log</code> entries for this Peer.</td>
                  </tr>
                  <tr v-for="(entry, idx) in pagedPeerLogs" :key="idx">
                    <td class="mono" style="font-size: 12px">{{ entry.time }}</td>
                    <td class="mono" style="font-size: 12px">{{ entry.trace_id }}</td>
                    <td><span class="badge badge-info">{{ entry.msg }}</span></td>
                    <td class="mono" style="font-size: 12px">{{ entry.pl_name }}</td>
                    <td>{{ entry.detail || entry.error || '-' }}</td>
                  </tr>
                </tbody>
              </table>
            </div>

            <PaginationBar
              v-model:page="peerLogPage"
              v-model:page-size="peerLogPageSize"
              :total-items="filteredPeerLogs.length"
              item-label="log entries"
            />
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
