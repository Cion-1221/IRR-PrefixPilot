<!-- // Copyright (c) 2026 Alan <alan.xiao@cionsiu.com> -->
<!-- // SPDX-License-Identifier: AGPL-3.0-only -->
<script setup lang="ts">
// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  ChevronRight,
  GitBranch,
  Layers,
  Pencil,
  Plus,
  RefreshCw,
  Save,
  ScanSearch,
  Search,
  Server,
  Shield,
  Sliders,
  Tags,
  Trash2,
  Wifi,
  X,
} from 'lucide-vue-next'
import PaginationBar from '../components/PaginationBar.vue'
import SearchableSelect from '../components/SearchableSelect.vue'
import { apiRequest } from '../api/client'
import { useAuth } from '../composables/useAuth'
import { useToast } from '../composables/useToast'

const route = useRoute()
const router = useRouter()
const { canWrite, isAdmin } = useAuth()
const { notify } = useToast()

type InfraTab = 'routers' | 'lsys' | 'vrs' | 'communities' | 'profiles'
const tabRouteMap: Record<InfraTab, string> = {
  routers: '/routers',
  lsys: '/routers/logical-systems',
  vrs: '/routers/routing-instances',
  communities: '/routers/communities',
  profiles: '/routers/product-profiles',
}

const activeTab = ref<InfraTab>((route.meta.tab as InfraTab) || 'routers')
watch(
  () => route.meta.tab,
  (newTab) => {
    if (newTab) activeTab.value = newTab as InfraTab
  }
)

function switchTab(tab: InfraTab) {
  activeTab.value = tab
  if (route.path !== tabRouteMap[tab]) {
    router.push(tabRouteMap[tab])
  }
}

const routers = ref<any[]>([])
const logicalSystems = ref<any[]>([])
const routingInstances = ref<any[]>([])
const communities = ref<any[]>([])
const profiles = ref<any[]>([])
const busyRouterId = ref<number | null>(null)
const globalDefaultSourceIP = ref('')
const savingGlobalSourceIP = ref(false)

// Search & Filter states per tab
const routerSearch = ref('')
const routerHealthFilter = ref('')
const routerPage = ref(1)
const routerPageSize = ref(20)

const lsysSearch = ref('')
const filterRouterScopeId = ref<number>(0)
const lsysStatusFilter = ref('')
const lsysPage = ref(1)
const lsysPageSize = ref(20)

const vrSearch = ref('')
const vrTypeFilter = ref('')
const vrStatusFilter = ref('')
const vrPage = ref(1)
const vrPageSize = ref(20)

const commSearch = ref('')
const filterCommCategory = ref<string>('')
const commStatusFilter = ref('')
const commPage = ref(1)
const commPageSize = ref(20)

const profileSearch = ref('')
const profilePage = ref(1)
const profilePageSize = ref(20)

// Modal internal filter states for large dictionaries
const modalRouterFilter = ref('')
const modalLSFilter = ref('')
const modalVRFilter = ref('')
const modalCommFilter = ref('')
const modalCommPage = ref(1)
const modalCommPageSize = ref(12)

watch([routerSearch, routerHealthFilter], () => (routerPage.value = 1))
watch([lsysSearch, filterRouterScopeId, lsysStatusFilter], () => (lsysPage.value = 1))
watch([vrSearch, filterRouterScopeId, vrTypeFilter, vrStatusFilter], () => (vrPage.value = 1))
watch([commSearch, filterCommCategory, commStatusFilter], () => (commPage.value = 1))
watch(profileSearch, () => (profilePage.value = 1))
watch(modalCommFilter, () => (modalCommPage.value = 1))

function parseJSONArray(raw: string): any[] {
  try {
    const parsed = JSON.parse(raw || '[]')
    return Array.isArray(parsed) ? parsed : []
  } catch {
    return []
  }
}

function slicePage<T>(list: T[], page: number, size: number): T[] {
  const start = (Math.max(1, page) - 1) * size
  return list.slice(start, start + size)
}

function routerHealthState(r: any): string {
  if (!r.enabled) return 'disabled'
  if (r.last_error) return 'error'
  if (r.last_seen_at) return 'online'
  return 'untested'
}

const pageMeta = computed(() => {
  switch (activeTab.value) {
    case 'lsys':
      return {
        crumb: 'Logical-Systems',
        title: 'Logical-Systems Dictionary',
        subtitle:
          'Define custom Junos logical-systems under Border Routers for dropdown selection across Product Profiles and BGP Peer Templates',
      }
    case 'vrs':
      return {
        crumb: 'Routing-Instances',
        title: 'Routing-Instances Dictionary',
        subtitle:
          'Define custom Junos virtual-router / VRF instances scoped to Global or parent Logical-Systems across Border Routers',
      }
    case 'communities':
      return {
        crumb: 'BGP Communities',
        title: 'BGP Communities Dictionary',
        subtitle:
          'Manage ordered Junos policy community definitions (upstream transit advertise, customer tags, and RTBH blackhole)',
      }
    case 'profiles':
      return {
        crumb: 'Product Profiles',
        title: 'IPT Product Profiles',
        subtitle:
          'Create reusable presets combining Logical-System, Routing-Instance, Local-Preference, mask bounds, and default BGP Communities',
      }
    default:
      return {
        crumb: '',
        title: 'Border Routers',
        subtitle:
          'Register Juniper Junos border routers, configure SSH NETCONF credentials & Loopback Source IP bindings, or scan live router dictionaries',
      }
  }
})

const routerScopeSelectOptions = computed(() => [
  { value: 0, label: `All Routers (${routers.value.length})` },
  ...routers.value.map((r) => ({
    value: r.id,
    label: `${r.site_code ? `[${r.site_code}] ` : ''}${r.name}`,
    sublabel: r.host,
    keywords: `${r.ipt_summary || ''}`,
  })),
])

// Filtered & Paginated Lists
const filteredRouters = computed(() => {
  const kw = routerSearch.value.trim().toLowerCase()
  return routers.value.filter((r) => {
    if (routerHealthFilter.value && routerHealthState(r) !== routerHealthFilter.value) return false
    if (kw) {
      const hay = `${r.name} ${r.site_code || ''} ${r.host} ${r.source_ip || ''} ${r.username} ${r.ipt_summary || ''}`.toLowerCase()
      if (!hay.includes(kw)) return false
    }
    return true
  })
})
const pagedRouters = computed(() => slicePage(filteredRouters.value, routerPage.value, routerPageSize.value))

const filteredLogicalSystems = computed(() => {
  const kw = lsysSearch.value.trim().toLowerCase()
  return logicalSystems.value.filter((ls) => {
    if (filterRouterScopeId.value) {
      const ids: number[] = parseJSONArray(ls.router_ids_json)
      if (ids.length > 0 && !ids.includes(filterRouterScopeId.value)) return false
    }
    if (lsysStatusFilter.value === 'enabled' && !ls.enabled) return false
    if (lsysStatusFilter.value === 'disabled' && ls.enabled) return false
    if (kw) {
      const hay = `${ls.name} ${ls.description || ''} ${formatRouterScope(ls.router_ids_json)}`.toLowerCase()
      if (!hay.includes(kw)) return false
    }
    return true
  })
})
const pagedLogicalSystems = computed(() =>
  slicePage(filteredLogicalSystems.value, lsysPage.value, lsysPageSize.value)
)

const filteredRoutingInstances = computed(() => {
  const kw = vrSearch.value.trim().toLowerCase()
  return routingInstances.value.filter((vr) => {
    if (filterRouterScopeId.value) {
      const ids: number[] = parseJSONArray(vr.router_ids_json)
      if (ids.length > 0 && !ids.includes(filterRouterScopeId.value)) return false
    }
    if (vrTypeFilter.value && vr.instance_type !== vrTypeFilter.value) return false
    if (vrStatusFilter.value === 'enabled' && !vr.enabled) return false
    if (vrStatusFilter.value === 'disabled' && vr.enabled) return false
    if (kw) {
      const hay = `${vr.name} ${vr.parent_logical_system || 'global'} ${vr.instance_type} ${vr.description || ''} ${formatRouterScope(vr.router_ids_json)}`.toLowerCase()
      if (!hay.includes(kw)) return false
    }
    return true
  })
})
const pagedRoutingInstances = computed(() =>
  slicePage(filteredRoutingInstances.value, vrPage.value, vrPageSize.value)
)

const filteredCommunities = computed(() => {
  const kw = commSearch.value.trim().toLowerCase()
  return communities.value.filter((c) => {
    if (filterCommCategory.value && c.category !== filterCommCategory.value) return false
    if (commStatusFilter.value === 'enabled' && !c.enabled) return false
    if (commStatusFilter.value === 'disabled' && c.enabled) return false
    if (kw) {
      const hay = `${c.policy_name} ${c.community_value || ''} ${c.category} ${c.applicable_scope || ''} ${c.description || ''}`.toLowerCase()
      if (!hay.includes(kw)) return false
    }
    return true
  })
})
const pagedCommunities = computed(() => slicePage(filteredCommunities.value, commPage.value, commPageSize.value))

const filteredProfiles = computed(() => {
  const kw = profileSearch.value.trim().toLowerCase()
  if (!kw) return profiles.value
  return profiles.value.filter((p) => {
    const hay = `${p.code} ${p.display_name} ${p.default_logical_system || ''} ${p.default_routing_instance || ''} ${p.dest_tag || ''}`.toLowerCase()
    return hay.includes(kw)
  })
})
const pagedProfiles = computed(() => slicePage(filteredProfiles.value, profilePage.value, profilePageSize.value))

// Router modal state
const showRouterModal = ref(false)
const editingRouterId = ref<number | null>(null)
const routerForm = ref({
  name: '',
  site_code: '',
  ipt_summary: '',
  vendor: 'junos',
  host: '',
  netconf_port: 830,
  source_ip: '',
  username: 'irr-bot',
  auth_type: 'ssh_key',
  credential: '',
  selected_lsys: [] as string[],
  selected_vrs: [] as string[],
  commit_sync: true,
  commit_timeout_sec: 150,
  enabled: true,
})

// Logical-System modal state
const showLSModal = ref(false)
const editingLSId = ref<number | null>(null)
const lsForm = ref({
  name: '',
  router_ids: [] as number[],
  description: '',
  sort_order: 100,
  enabled: true,
})

// Routing-Instance modal state
const showVRModal = ref(false)
const editingVRId = ref<number | null>(null)
const vrForm = ref({
  name: '',
  parent_logical_system: '',
  instance_type: 'virtual-router',
  router_ids: [] as number[],
  description: '',
  sort_order: 100,
  enabled: true,
})

// Community modal state
const showCommModal = ref(false)
const editingCommId = ref<number | null>(null)
const commForm = ref({
  policy_name: '',
  community_value: '',
  category: 'ipt_advert',
  applicable_scope: '',
  description: '',
  sort_order: 100,
  enabled: true,
})

// Product profile modal state
const showProfileModal = ref(false)
const editingProfileId = ref<number | null>(null)
const profileForm = ref({
  code: '',
  display_name: '',
  default_logical_system: '',
  default_routing_instance: '',
  dest_tag: '',
  default_community_ids: [] as number[],
  rtbh_community_id: null as number | null,
  illegal_rfl_name: 'ILLEGAL-ROUTE',
  local_pref_import: 500,
  local_pref_rtbh: 600,
  allow_len_v4_min: 8,
  allow_len_v4_max: 24,
  allow_len_v6_min: 16,
  allow_len_v6_max: 48,
})

const rtbhCommunities = computed(() => communities.value.filter((c) => c.category === 'rtbh'))
const selectableImportCommunities = computed(() => communities.value.filter((c) => c.category !== 'rtbh'))

const modalFilteredRouters = computed(() => {
  const kw = modalRouterFilter.value.trim().toLowerCase()
  if (!kw) return routers.value
  return routers.value.filter((r) => `${r.name} ${r.site_code || ''} ${r.host}`.toLowerCase().includes(kw))
})

const modalFilteredLS = computed(() => {
  const kw = modalLSFilter.value.trim().toLowerCase()
  if (!kw) return logicalSystems.value
  return logicalSystems.value.filter((ls) => `${ls.name} ${ls.description || ''}`.toLowerCase().includes(kw))
})

const modalFilteredVR = computed(() => {
  const kw = modalVRFilter.value.trim().toLowerCase()
  if (!kw) return routingInstances.value
  return routingInstances.value.filter((vr) => `${vr.name} ${vr.description || ''}`.toLowerCase().includes(kw))
})

const modalFilteredImportComms = computed(() => {
  const kw = modalCommFilter.value.trim().toLowerCase()
  if (!kw) return selectableImportCommunities.value
  return selectableImportCommunities.value.filter((c) =>
    `${c.policy_name} ${c.community_value || ''} ${c.description || ''}`.toLowerCase().includes(kw)
  )
})
const modalPagedImportComms = computed(() =>
  slicePage(modalFilteredImportComms.value, modalCommPage.value, modalCommPageSize.value)
)

const scopeSelectOptions = computed(() => {
  const out = [{ value: '', label: 'All Scopes (Global)' }]
  const seen = new Set<string>()
  for (const ls of logicalSystems.value) {
    if (ls.name && !seen.has(ls.name)) {
      seen.add(ls.name)
      out.push({ value: ls.name, label: `${ls.name} (LSYS)` })
    }
  }
  for (const vr of routingInstances.value) {
    if (vr.name && !seen.has(vr.name)) {
      seen.add(vr.name)
      out.push({ value: vr.name, label: `${vr.name} (VR)` })
    }
  }
  return out
})

const lsysSelectOptions = computed(() => [
  { value: '', label: 'Global / Root (No Logical-System)' },
  ...logicalSystems.value.map((ls) => ({
    value: ls.name,
    label: ls.name,
    sublabel: ls.description || undefined,
  })),
])

const profileVRSelectOptions = computed(() => {
  const chosenLS = profileForm.value.default_logical_system
  const list = routingInstances.value.filter(
    (vr) => vr.enabled && (!vr.parent_logical_system || vr.parent_logical_system === chosenLS)
  )
  return [
    { value: '', label: 'Main Table (inet.0 / None)' },
    ...list.map((vr) => ({
      value: vr.name,
      label: vr.name,
      sublabel: vr.parent_logical_system ? `Parent: ${vr.parent_logical_system}` : vr.instance_type,
    })),
  ]
})

function formatRouterScope(routerIDsJSON: string): string {
  const ids: number[] = parseJSONArray(routerIDsJSON)
  if (!ids.length) return 'All Routers (Global)'
  return ids
    .map((id) => routers.value.find((r) => r.id === id)?.name || `Router #${id}`)
    .join(', ')
}

async function loadAll() {
  const [r, ls, vr, c, p, st] = await Promise.all([
    apiRequest<any[]>('/routers'),
    apiRequest<any[]>('/logical-systems'),
    apiRequest<any[]>('/routing-instances'),
    apiRequest<any[]>('/communities'),
    apiRequest<any[]>('/product-profiles'),
    apiRequest<{ settings: any[] }>('/settings'),
  ])
  routers.value = r || []
  logicalSystems.value = ls || []
  routingInstances.value = vr || []
  communities.value = c || []
  profiles.value = p || []
  const srcSetting = (st?.settings || []).find((x: any) => x.setting_key === 'router_default_source_ip')
  globalDefaultSourceIP.value = srcSetting?.setting_value || ''
}

async function saveGlobalSourceIP() {
  savingGlobalSourceIP.value = true
  try {
    await apiRequest('/settings', {
      method: 'PUT',
      body: JSON.stringify({ router_default_source_ip: globalDefaultSourceIP.value.trim() }),
    })
    notify('Global outbound Loopback / Source IP saved.', 'success')
    await loadAll()
  } catch (err: any) {
    notify(err.message, 'error')
  } finally {
    savingGlobalSourceIP.value = false
  }
}

// --- Routers ---
function openNewRouter() {
  editingRouterId.value = null
  modalLSFilter.value = ''
  modalVRFilter.value = ''
  routerForm.value = {
    name: '',
    site_code: '',
    ipt_summary: '',
    vendor: 'junos',
    host: '',
    netconf_port: 830,
    source_ip: '',
    username: 'irr-bot',
    auth_type: 'ssh_key',
    credential: '',
    selected_lsys: [],
    selected_vrs: [],
    commit_sync: true,
    commit_timeout_sec: 150,
    enabled: true,
  }
  showRouterModal.value = true
}

function openEditRouter(r: any) {
  editingRouterId.value = r.id
  modalLSFilter.value = ''
  modalVRFilter.value = ''
  routerForm.value = {
    name: r.name,
    site_code: r.site_code,
    ipt_summary: r.ipt_summary,
    vendor: r.vendor,
    host: r.host,
    netconf_port: r.netconf_port,
    source_ip: r.source_ip || '',
    username: r.username,
    auth_type: r.auth_type,
    credential: '',
    selected_lsys: parseJSONArray(r.available_lsys_json),
    selected_vrs: parseJSONArray(r.available_vrs_json),
    commit_sync: r.commit_sync,
    commit_timeout_sec: r.commit_timeout_sec,
    enabled: r.enabled,
  }
  showRouterModal.value = true
}

async function saveRouter() {
  const payload = {
    name: routerForm.value.name.trim(),
    site_code: routerForm.value.site_code.trim(),
    ipt_summary: routerForm.value.ipt_summary.trim(),
    vendor: routerForm.value.vendor,
    host: routerForm.value.host.trim(),
    netconf_port: Number(routerForm.value.netconf_port),
    source_ip: routerForm.value.source_ip.trim(),
    username: routerForm.value.username.trim(),
    auth_type: routerForm.value.auth_type,
    credential: routerForm.value.credential,
    available_lsys: routerForm.value.selected_lsys,
    available_vrs: routerForm.value.selected_vrs,
    commit_sync: routerForm.value.commit_sync,
    commit_timeout_sec: Number(routerForm.value.commit_timeout_sec),
    enabled: routerForm.value.enabled,
  }

  try {
    if (editingRouterId.value) {
      await apiRequest(`/routers/${editingRouterId.value}`, { method: 'PUT', body: JSON.stringify(payload) })
      notify('Border router updated.', 'success')
    } else {
      await apiRequest('/routers', { method: 'POST', body: JSON.stringify(payload) })
      notify('Border router created.', 'success')
    }
    showRouterModal.value = false
    await loadAll()
  } catch (err: any) {
    notify(err.message, 'error')
  }
}

async function deleteRouter(id: number) {
  if (!confirm('Delete this border router?')) return
  try {
    await apiRequest(`/routers/${id}`, { method: 'DELETE' })
    notify('Router deleted.', 'success')
    await loadAll()
  } catch (err: any) {
    notify(err.message, 'error')
  }
}

async function testNetconf(id: number) {
  busyRouterId.value = id
  try {
    const res = await apiRequest<{ message: string }>(`/routers/${id}/test-netconf`, { method: 'POST' })
    notify(res.message, 'success')
    await loadAll()
  } catch (err: any) {
    notify(err.message, 'error')
    await loadAll()
  } finally {
    busyRouterId.value = null
  }
}

async function syncMetadata(id: number) {
  busyRouterId.value = id
  try {
    const res = await apiRequest<any>(`/routers/${id}/sync-metadata`, { method: 'POST' })
    notify(
      `Synced dictionaries from router: ${res.logical_systems.length} Logical-Systems, ${res.routing_instances.length} Routing-Instances, ${res.communities_imported} new Communities.`,
      'success'
    )
    await loadAll()
  } catch (err: any) {
    notify(err.message, 'error')
  } finally {
    busyRouterId.value = null
  }
}

async function collectRouterNow(id: number) {
  busyRouterId.value = id
  try {
    const res = await apiRequest<{ collected_prefix_lists: number }>(`/routers/${id}/collect`, { method: 'POST' })
    notify(`Collected ${res.collected_prefix_lists} prefix-list(s) from router.`, 'success')
    await loadAll()
  } catch (err: any) {
    notify(err.message, 'error')
  } finally {
    busyRouterId.value = null
  }
}

// --- Logical Systems CRUD ---
function openNewLS() {
  editingLSId.value = null
  modalRouterFilter.value = ''
  lsForm.value = {
    name: '',
    router_ids: filterRouterScopeId.value ? [filterRouterScopeId.value] : [],
    description: '',
    sort_order: 100,
    enabled: true,
  }
  showLSModal.value = true
}

function openEditLS(ls: any) {
  editingLSId.value = ls.id
  modalRouterFilter.value = ''
  lsForm.value = {
    name: ls.name,
    router_ids: parseJSONArray(ls.router_ids_json),
    description: ls.description,
    sort_order: ls.sort_order,
    enabled: ls.enabled,
  }
  showLSModal.value = true
}

async function saveLS() {
  try {
    if (editingLSId.value) {
      await apiRequest(`/logical-systems/${editingLSId.value}`, { method: 'PUT', body: JSON.stringify(lsForm.value) })
    } else {
      await apiRequest('/logical-systems', { method: 'POST', body: JSON.stringify(lsForm.value) })
    }
    notify('Logical-System saved.', 'success')
    showLSModal.value = false
    await loadAll()
  } catch (err: any) {
    notify(err.message, 'error')
  }
}

async function removeLS(id: number) {
  if (!confirm('Delete this Logical-System definition?')) return
  try {
    await apiRequest(`/logical-systems/${id}`, { method: 'DELETE' })
    notify('Logical-System deleted.', 'success')
    await loadAll()
  } catch (err: any) {
    notify(err.message, 'error')
  }
}

// --- Routing Instances CRUD ---
function openNewVR() {
  editingVRId.value = null
  modalRouterFilter.value = ''
  vrForm.value = {
    name: '',
    parent_logical_system: '',
    instance_type: 'virtual-router',
    router_ids: filterRouterScopeId.value ? [filterRouterScopeId.value] : [],
    description: '',
    sort_order: 100,
    enabled: true,
  }
  showVRModal.value = true
}

function openEditVR(vr: any) {
  editingVRId.value = vr.id
  modalRouterFilter.value = ''
  vrForm.value = {
    name: vr.name,
    parent_logical_system: vr.parent_logical_system || '',
    instance_type: vr.instance_type || 'virtual-router',
    router_ids: parseJSONArray(vr.router_ids_json),
    description: vr.description,
    sort_order: vr.sort_order,
    enabled: vr.enabled,
  }
  showVRModal.value = true
}

async function saveVR() {
  try {
    if (editingVRId.value) {
      await apiRequest(`/routing-instances/${editingVRId.value}`, { method: 'PUT', body: JSON.stringify(vrForm.value) })
    } else {
      await apiRequest('/routing-instances', { method: 'POST', body: JSON.stringify(vrForm.value) })
    }
    notify('Routing-Instance saved.', 'success')
    showVRModal.value = false
    await loadAll()
  } catch (err: any) {
    notify(err.message, 'error')
  }
}

async function removeVR(id: number) {
  if (!confirm('Delete this Routing-Instance definition?')) return
  try {
    await apiRequest(`/routing-instances/${id}`, { method: 'DELETE' })
    notify('Routing-Instance deleted.', 'success')
    await loadAll()
  } catch (err: any) {
    notify(err.message, 'error')
  }
}

// --- Communities CRUD ---
function openNewComm() {
  editingCommId.value = null
  commForm.value = {
    policy_name: '',
    community_value: '',
    category: 'ipt_advert',
    applicable_scope: '',
    description: '',
    sort_order: 100,
    enabled: true,
  }
  showCommModal.value = true
}

function openEditComm(c: any) {
  editingCommId.value = c.id
  commForm.value = { ...c }
  showCommModal.value = true
}

async function saveCommunity() {
  try {
    if (editingCommId.value) {
      await apiRequest(`/communities/${editingCommId.value}`, { method: 'PUT', body: JSON.stringify(commForm.value) })
    } else {
      await apiRequest('/communities', { method: 'POST', body: JSON.stringify(commForm.value) })
    }
    notify('BGP Community saved.', 'success')
    showCommModal.value = false
    await loadAll()
  } catch (err: any) {
    notify(err.message, 'error')
  }
}

async function removeCommunity(id: number) {
  if (!confirm('Delete this BGP Community definition?')) return
  try {
    await apiRequest(`/communities/${id}`, { method: 'DELETE' })
    notify('Community deleted.', 'success')
    await loadAll()
  } catch (err: any) {
    notify(err.message, 'error')
  }
}

// --- Product Profiles CRUD ---
function openNewProfile() {
  editingProfileId.value = null
  modalCommFilter.value = ''
  modalCommPage.value = 1
  profileForm.value = {
    code: '',
    display_name: '',
    default_logical_system: '',
    default_routing_instance: '',
    dest_tag: '',
    default_community_ids: [],
    rtbh_community_id: rtbhCommunities.value[0]?.id || null,
    illegal_rfl_name: 'ILLEGAL-ROUTE',
    local_pref_import: 500,
    local_pref_rtbh: 600,
    allow_len_v4_min: 8,
    allow_len_v4_max: 24,
    allow_len_v6_min: 16,
    allow_len_v6_max: 48,
  }
  showProfileModal.value = true
}

function openEditProfile(p: any) {
  editingProfileId.value = p.id
  modalCommFilter.value = ''
  modalCommPage.value = 1
  profileForm.value = {
    code: p.code,
    display_name: p.display_name,
    default_logical_system: p.default_logical_system,
    default_routing_instance: p.default_routing_instance,
    dest_tag: p.dest_tag,
    default_community_ids: parseJSONArray(p.default_community_ids_json),
    rtbh_community_id: p.rtbh_community_id,
    illegal_rfl_name: p.illegal_rfl_name,
    local_pref_import: p.local_pref_import,
    local_pref_rtbh: p.local_pref_rtbh,
    allow_len_v4_min: p.allow_len_v4_min,
    allow_len_v4_max: p.allow_len_v4_max,
    allow_len_v6_min: p.allow_len_v6_min,
    allow_len_v6_max: p.allow_len_v6_max,
  }
  showProfileModal.value = true
}

async function saveProfile() {
  const payload = {
    ...profileForm.value,
    default_community_ids_json: JSON.stringify(profileForm.value.default_community_ids),
  }
  try {
    if (editingProfileId.value) {
      await apiRequest(`/product-profiles/${editingProfileId.value}`, { method: 'PUT', body: JSON.stringify(payload) })
    } else {
      await apiRequest('/product-profiles', { method: 'POST', body: JSON.stringify(payload) })
    }
    notify('IPT Product Profile saved.', 'success')
    showProfileModal.value = false
    await loadAll()
  } catch (err: any) {
    notify(err.message, 'error')
  }
}

async function removeProfile(id: number) {
  if (!confirm('Delete this IPT Product Profile?')) return
  try {
    await apiRequest(`/product-profiles/${id}`, { method: 'DELETE' })
    notify('Product Profile deleted.', 'success')
    await loadAll()
  } catch (err: any) {
    notify(err.message, 'error')
  }
}

onMounted(loadAll)
</script>

<template>
  <div class="page-stack">
    <div class="page-header">
      <div>
        <div v-if="pageMeta.crumb" class="breadcrumb">
          <router-link to="/routers">Border Routers</router-link>
          <ChevronRight :size="13" />
          <span>{{ pageMeta.crumb }}</span>
        </div>
        <h2 class="page-title">{{ pageMeta.title }}</h2>
        <p class="page-subtitle">{{ pageMeta.subtitle }}</p>
      </div>

      <div style="display: flex; gap: 8px; align-items: center; flex-wrap: wrap">
        <button v-if="activeTab === 'routers' && isAdmin" class="btn btn-primary" @click="openNewRouter">
          <Plus :size="15" />
          <span>New Border Router</span>
        </button>
        <button v-else-if="activeTab === 'lsys' && canWrite" class="btn btn-primary" @click="openNewLS">
          <Plus :size="15" />
          <span>New Logical-System</span>
        </button>
        <button v-else-if="activeTab === 'vrs' && canWrite" class="btn btn-primary" @click="openNewVR">
          <Plus :size="15" />
          <span>New Routing-Instance</span>
        </button>
        <button v-else-if="activeTab === 'communities' && canWrite" class="btn btn-primary" @click="openNewComm">
          <Plus :size="15" />
          <span>New BGP Community</span>
        </button>
        <button v-else-if="activeTab === 'profiles' && canWrite" class="btn btn-primary" @click="openNewProfile">
          <Plus :size="15" />
          <span>New Product Profile</span>
        </button>
      </div>
    </div>

    <!-- SUB-NAVIGATION BAR -->
    <div class="filter-bar" style="justify-content: space-between">
      <div class="tabs" style="flex-wrap: wrap">
        <button class="tab-btn" :class="{ active: activeTab === 'routers' }" @click="switchTab('routers')">
          <Server :size="14" />
          <span>Border Routers ({{ routers.length }})</span>
        </button>
        <button class="tab-btn" :class="{ active: activeTab === 'lsys' }" @click="switchTab('lsys')">
          <Layers :size="14" />
          <span>Logical-Systems ({{ logicalSystems.length }})</span>
        </button>
        <button class="tab-btn" :class="{ active: activeTab === 'vrs' }" @click="switchTab('vrs')">
          <GitBranch :size="14" />
          <span>Routing-Instances ({{ routingInstances.length }})</span>
        </button>
        <button class="tab-btn" :class="{ active: activeTab === 'communities' }" @click="switchTab('communities')">
          <Tags :size="14" />
          <span>BGP Communities ({{ communities.length }})</span>
        </button>
        <button class="tab-btn" :class="{ active: activeTab === 'profiles' }" @click="switchTab('profiles')">
          <Sliders :size="14" />
          <span>Product Profiles ({{ profiles.length }})</span>
        </button>
      </div>

      <div v-if="activeTab === 'routers' && isAdmin" style="display: flex; gap: 8px; align-items: center; flex-wrap: wrap">
        <span class="filter-label">Default Source IP:</span>
        <input
          v-model="globalDefaultSourceIP"
          class="input input-sm mono"
          style="width: 195px"
          placeholder="Auto (or e.g. 10.255.255.10)"
        />
        <button class="btn btn-sm" :disabled="savingGlobalSourceIP" @click="saveGlobalSourceIP">
          <Save :size="13" />
          <span>{{ savingGlobalSourceIP ? 'Saving...' : 'Save' }}</span>
        </button>
      </div>
    </div>

    <!-- PER-TAB SEARCH & FILTER TOOLBAR -->
    <div class="filter-bar">
      <!-- Routers filters -->
      <template v-if="activeTab === 'routers'">
        <div class="search-input-wrap" style="flex: 1; max-width: 320px">
          <Search :size="14" class="search-icon" />
          <input
            v-model="routerSearch"
            class="input input-sm"
            placeholder="Search hostname, site, IP, source IP, IPT..."
          />
        </div>
        <div class="filter-group">
          <span class="filter-label">Health:</span>
          <select v-model="routerHealthFilter" class="select select-sm" style="width: auto">
            <option value="">All Routers</option>
            <option value="online">Online</option>
            <option value="error">Error</option>
            <option value="untested">Untested</option>
            <option value="disabled">Disabled</option>
          </select>
        </div>
      </template>

      <!-- Logical-Systems filters -->
      <template v-else-if="activeTab === 'lsys'">
        <div class="search-input-wrap" style="flex: 1; max-width: 320px">
          <Search :size="14" class="search-icon" />
          <input v-model="lsysSearch" class="input input-sm" placeholder="Search logical-system name or description..." />
        </div>
        <div class="filter-group">
          <span class="filter-label">Router Scope:</span>
          <SearchableSelect
            v-model="filterRouterScopeId"
            :options="routerScopeSelectOptions"
            size="sm"
            min-width="210px"
            search-placeholder="Search router..."
          />
        </div>
        <select v-model="lsysStatusFilter" class="select select-sm" style="width: auto">
          <option value="">All Statuses</option>
          <option value="enabled">Enabled</option>
          <option value="disabled">Disabled</option>
        </select>
      </template>

      <!-- Routing-Instances filters -->
      <template v-else-if="activeTab === 'vrs'">
        <div class="search-input-wrap" style="flex: 1; max-width: 300px">
          <Search :size="14" class="search-icon" />
          <input
            v-model="vrSearch"
            class="input input-sm"
            placeholder="Search routing-instance, parent LSYS, description..."
          />
        </div>
        <div class="filter-group">
          <span class="filter-label">Router Scope:</span>
          <SearchableSelect
            v-model="filterRouterScopeId"
            :options="routerScopeSelectOptions"
            size="sm"
            min-width="210px"
            search-placeholder="Search router..."
          />
        </div>
        <select v-model="vrTypeFilter" class="select select-sm mono" style="width: auto">
          <option value="">All Instance Types</option>
          <option value="virtual-router">virtual-router</option>
          <option value="vrf">vrf</option>
          <option value="forwarding">forwarding</option>
        </select>
        <select v-model="vrStatusFilter" class="select select-sm" style="width: auto">
          <option value="">All Statuses</option>
          <option value="enabled">Enabled</option>
          <option value="disabled">Disabled</option>
        </select>
      </template>

      <!-- Communities filters -->
      <template v-else-if="activeTab === 'communities'">
        <div class="search-input-wrap" style="flex: 1; max-width: 340px">
          <Search :size="14" class="search-icon" />
          <input
            v-model="commSearch"
            class="input input-sm"
            placeholder="Search policy name, 65000:100, scope, description..."
          />
        </div>
        <div class="filter-group">
          <span class="filter-label">Category:</span>
          <select v-model="filterCommCategory" class="select select-sm" style="width: auto">
            <option value="">All Categories</option>
            <option value="ipt_advert">ipt_advert</option>
            <option value="customer_tag">customer_tag</option>
            <option value="rtbh">rtbh</option>
            <option value="other">other</option>
          </select>
        </div>
        <select v-model="commStatusFilter" class="select select-sm" style="width: auto">
          <option value="">All Statuses</option>
          <option value="enabled">Enabled</option>
          <option value="disabled">Disabled</option>
        </select>
      </template>

      <!-- Product Profiles filters -->
      <template v-else-if="activeTab === 'profiles'">
        <div class="search-input-wrap" style="flex: 1; max-width: 340px">
          <Search :size="14" class="search-icon" />
          <input
            v-model="profileSearch"
            class="input input-sm"
            placeholder="Search profile code, display name, LSYS, VR, DEST..."
          />
        </div>
      </template>

      <button class="btn btn-sm" @click="loadAll">
        <RefreshCw :size="13" />
        <span>Refresh</span>
      </button>
    </div>

    <!-- TAB 1: BORDER ROUTERS -->
    <div v-if="activeTab === 'routers'" class="card">
      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th>Hostname</th>
              <th>Site</th>
              <th>IPT Upstream Summary</th>
              <th>Management Endpoint</th>
              <th>Bound LSYS / VRs</th>
              <th>Health</th>
              <th class="col-actions">Actions</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="!pagedRouters.length">
              <td colspan="7" class="empty-cell">
                No border routers match your filter. Click <strong>New Border Router</strong> to register one.
              </td>
            </tr>
            <tr v-for="r in pagedRouters" :key="r.id">
              <td>
                <strong class="mono">{{ r.name }}</strong>
                <div style="font-size: 11.5px; color: var(--text-muted)">
                  {{ r.vendor.toUpperCase() }} &middot; {{ r.commit_sync ? 'Commit Sync' : 'Single RE' }}
                </div>
              </td>
              <td><span class="badge badge-info">{{ r.site_code || 'GLOBAL' }}</span></td>
              <td>{{ r.ipt_summary || '-' }}</td>
              <td class="mono">
                <div>{{ r.username }}@{{ r.host }}:{{ r.netconf_port }}</div>
                <div style="font-size: 11.5px; color: var(--text-muted)">
                  <template v-if="r.source_ip">Src IP: {{ r.source_ip }}</template>
                  <template v-else-if="globalDefaultSourceIP">Src IP: {{ globalDefaultSourceIP }} (Global)</template>
                  <template v-else>Src IP: Auto (OS Route)</template>
                </div>
              </td>
              <td style="font-size: 12px">
                <div>
                  <strong>LSYS:</strong> {{ parseJSONArray(r.available_lsys_json).join(', ') || 'Global / Dictionary' }}
                </div>
                <div>
                  <strong>VR:</strong> {{ parseJSONArray(r.available_vrs_json).join(', ') || 'Main / Dictionary' }}
                </div>
              </td>
              <td>
                <span v-if="!r.enabled" class="badge badge-neutral">Disabled</span>
                <span v-else-if="r.last_error" class="badge badge-danger" :title="r.last_error">Error</span>
                <span v-else-if="r.last_seen_at" class="badge badge-success">Online</span>
                <span v-else class="badge badge-neutral">Untested</span>
              </td>
              <td class="col-actions">
                <div class="table-actions">
                  <button
                    v-if="canWrite"
                    class="btn btn-sm"
                    :disabled="busyRouterId === r.id"
                    title="Test SSH NETCONF Connectivity"
                    @click="testNetconf(r.id)"
                  >
                    <Wifi :size="13" />
                    <span>Test</span>
                  </button>
                  <button
                    v-if="canWrite"
                    class="btn btn-sm"
                    :disabled="busyRouterId === r.id"
                    title="Scan & Auto-Import Logical-Systems, Routing-Instances, and BGP Communities from Router"
                    @click="syncMetadata(r.id)"
                  >
                    <ScanSearch :size="13" />
                    <span>Scan</span>
                  </button>
                  <button
                    v-if="canWrite"
                    class="btn btn-sm"
                    :disabled="busyRouterId === r.id"
                    title="Collect Live Prefix-Lists Now"
                    @click="collectRouterNow(r.id)"
                  >
                    <RefreshCw :size="13" />
                    <span>Collect</span>
                  </button>
                  <button
                    v-if="isAdmin"
                    class="btn btn-sm btn-icon-sm"
                    title="Edit Border Router"
                    @click="openEditRouter(r)"
                  >
                    <Pencil :size="13" />
                  </button>
                  <button
                    v-if="isAdmin"
                    class="btn btn-danger btn-sm btn-icon-sm"
                    title="Delete Border Router"
                    @click="deleteRouter(r.id)"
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
        v-model:page="routerPage"
        v-model:page-size="routerPageSize"
        :total-items="filteredRouters.length"
        item-label="border routers"
      />
    </div>

    <!-- TAB 2: LOGICAL SYSTEMS -->
    <div v-if="activeTab === 'lsys'" class="card">
      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th>Order</th>
              <th>Logical-System Name</th>
              <th>Applicable Routers</th>
              <th>Description</th>
              <th>Status</th>
              <th v-if="canWrite" class="col-actions">Actions</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="!pagedLogicalSystems.length">
              <td colspan="6" class="empty-cell">
                No custom <code>logical-systems</code> match your filter. Click <strong>New Logical-System</strong> or use
                <strong>Scan</strong> on a Border Router.
              </td>
            </tr>
            <tr v-for="ls in pagedLogicalSystems" :key="ls.id">
              <td class="mono">{{ ls.sort_order }}</td>
              <td><strong class="mono">{{ ls.name }}</strong></td>
              <td style="font-size: 12.5px">{{ formatRouterScope(ls.router_ids_json) }}</td>
              <td>{{ ls.description || '-' }}</td>
              <td>
                <span class="badge" :class="ls.enabled ? 'badge-success' : 'badge-neutral'">
                  {{ ls.enabled ? 'Enabled' : 'Disabled' }}
                </span>
              </td>
              <td v-if="canWrite" class="col-actions">
                <div class="table-actions">
                  <button class="btn btn-sm btn-icon-sm" title="Edit Logical-System" @click="openEditLS(ls)">
                    <Pencil :size="13" />
                  </button>
                  <button class="btn btn-danger btn-sm btn-icon-sm" title="Delete Logical-System" @click="removeLS(ls.id)">
                    <Trash2 :size="13" />
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <PaginationBar
        v-model:page="lsysPage"
        v-model:page-size="lsysPageSize"
        :total-items="filteredLogicalSystems.length"
        item-label="logical-systems"
      />
    </div>

    <!-- TAB 3: ROUTING INSTANCES -->
    <div v-if="activeTab === 'vrs'" class="card">
      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th>Order</th>
              <th>Routing-Instance Name</th>
              <th>Instance Type</th>
              <th>Parent Logical-System</th>
              <th>Applicable Routers</th>
              <th>Description</th>
              <th>Status</th>
              <th v-if="canWrite" class="col-actions">Actions</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="!pagedRoutingInstances.length">
              <td colspan="8" class="empty-cell">
                No custom <code>routing-instances</code> match your filter. Click <strong>New Routing-Instance</strong> or use
                <strong>Scan</strong> on a Border Router.
              </td>
            </tr>
            <tr v-for="vr in pagedRoutingInstances" :key="vr.id">
              <td class="mono">{{ vr.sort_order }}</td>
              <td><strong class="mono">{{ vr.name }}</strong></td>
              <td><span class="badge badge-info mono">{{ vr.instance_type }}</span></td>
              <td class="mono">{{ vr.parent_logical_system || 'Global (Root)' }}</td>
              <td style="font-size: 12.5px">{{ formatRouterScope(vr.router_ids_json) }}</td>
              <td>{{ vr.description || '-' }}</td>
              <td>
                <span class="badge" :class="vr.enabled ? 'badge-success' : 'badge-neutral'">
                  {{ vr.enabled ? 'Enabled' : 'Disabled' }}
                </span>
              </td>
              <td v-if="canWrite" class="col-actions">
                <div class="table-actions">
                  <button class="btn btn-sm btn-icon-sm" title="Edit Routing-Instance" @click="openEditVR(vr)">
                    <Pencil :size="13" />
                  </button>
                  <button class="btn btn-danger btn-sm btn-icon-sm" title="Delete Routing-Instance" @click="removeVR(vr.id)">
                    <Trash2 :size="13" />
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <PaginationBar
        v-model:page="vrPage"
        v-model:page-size="vrPageSize"
        :total-items="filteredRoutingInstances.length"
        item-label="routing-instances"
      />
    </div>

    <!-- TAB 4: BGP COMMUNITIES -->
    <div v-if="activeTab === 'communities'" class="card">
      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th>Order</th>
              <th>Junos Policy Name</th>
              <th>Community Value</th>
              <th>Category</th>
              <th>Applicable Scope</th>
              <th>Description</th>
              <th>Status</th>
              <th v-if="canWrite" class="col-actions">Actions</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="!pagedCommunities.length">
              <td colspan="8" class="empty-cell">
                No BGP Communities match your filter. Click <strong>New BGP Community</strong> to add one.
              </td>
            </tr>
            <tr v-for="c in pagedCommunities" :key="c.id">
              <td class="mono">{{ c.sort_order }}</td>
              <td><strong class="mono">{{ c.policy_name }}</strong></td>
              <td class="mono">{{ c.community_value || '-' }}</td>
              <td>
                <span
                  class="badge"
                  :class="
                    c.category === 'rtbh'
                      ? 'badge-danger'
                      : c.category === 'ipt_advert'
                        ? 'badge-info'
                        : 'badge-neutral'
                  "
                >
                  {{ c.category }}
                </span>
              </td>
              <td class="mono">{{ c.applicable_scope || 'All (Global)' }}</td>
              <td>{{ c.description || '-' }}</td>
              <td>
                <span class="badge" :class="c.enabled ? 'badge-success' : 'badge-neutral'">
                  {{ c.enabled ? 'Enabled' : 'Disabled' }}
                </span>
              </td>
              <td v-if="canWrite" class="col-actions">
                <div class="table-actions">
                  <button class="btn btn-sm btn-icon-sm" title="Edit BGP Community" @click="openEditComm(c)">
                    <Pencil :size="13" />
                  </button>
                  <button class="btn btn-danger btn-sm btn-icon-sm" title="Delete BGP Community" @click="removeCommunity(c.id)">
                    <Trash2 :size="13" />
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <PaginationBar
        v-model:page="commPage"
        v-model:page-size="commPageSize"
        :total-items="filteredCommunities.length"
        item-label="BGP communities"
      />
    </div>

    <!-- TAB 5: PRODUCT PROFILES -->
    <div v-if="activeTab === 'profiles'" class="card">
      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th>Profile Code</th>
              <th>Display Name</th>
              <th>Default LSYS / VR</th>
              <th>DEST Tag</th>
              <th>Local-Pref (In / RTBH)</th>
              <th>Mask Bounds</th>
              <th>Preset Communities</th>
              <th v-if="canWrite" class="col-actions">Actions</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="!pagedProfiles.length">
              <td colspan="8" class="empty-cell">
                No product profiles match your filter. Click <strong>New Product Profile</strong> to create a quick-fill preset.
              </td>
            </tr>
            <tr v-for="p in pagedProfiles" :key="p.id">
              <td><strong class="mono">{{ p.code }}</strong></td>
              <td>{{ p.display_name }}</td>
              <td class="mono">
                LS: {{ p.default_logical_system || 'Global' }} | VR: {{ p.default_routing_instance || 'Main' }}
              </td>
              <td class="mono">{{ p.dest_tag || '-' }}</td>
              <td class="mono">{{ p.local_pref_import }} / {{ p.local_pref_rtbh }}</td>
              <td class="mono" style="white-space: nowrap">
                v4: /{{ p.allow_len_v4_min }}-/{{ p.allow_len_v4_max }} &middot; v6: /{{ p.allow_len_v6_min }}-/{{
                  p.allow_len_v6_max
                }}
              </td>
              <td>
                <span class="badge badge-neutral">
                  {{ parseJSONArray(p.default_community_ids_json).length }} selected
                </span>
              </td>
              <td v-if="canWrite" class="col-actions">
                <div class="table-actions">
                  <button class="btn btn-sm btn-icon-sm" title="Edit Product Profile" @click="openEditProfile(p)">
                    <Pencil :size="13" />
                  </button>
                  <button class="btn btn-danger btn-sm btn-icon-sm" title="Delete Product Profile" @click="removeProfile(p.id)">
                    <Trash2 :size="13" />
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <PaginationBar
        v-model:page="profilePage"
        v-model:page-size="profilePageSize"
        :total-items="filteredProfiles.length"
        item-label="product profiles"
      />
    </div>

    <!-- ==================== MODAL 1: BORDER ROUTER ==================== -->
    <div v-if="showRouterModal" class="modal-backdrop" @click.self="showRouterModal = false">
      <div class="modal-panel modal-lg">
        <div class="modal-header">
          <div class="modal-title-group">
            <div class="modal-icon">
              <Server :size="18" />
            </div>
            <div>
              <h3 class="modal-title">{{ editingRouterId ? 'Edit Border Router' : 'Register Border Router' }}</h3>
              <p class="modal-subtitle">Configure Junos SSH NETCONF transport, Loopback Source IP, and bound dictionaries</p>
            </div>
          </div>
          <button type="button" class="btn btn-icon" title="Close" @click="showRouterModal = false">
            <X :size="15" />
          </button>
        </div>

        <form @submit.prevent="saveRouter">
          <div class="modal-body">
            <div class="form-section">
              <div class="form-section-head">
                <span class="form-section-title">1. Router Identity &amp; Management Endpoint</span>
                <span class="form-section-desc">Hostname, site POP, and NETCONF TCP endpoint</span>
              </div>

              <div class="form-row-3">
                <div class="form-field">
                  <label><span>Router Hostname <span class="req">*</span></span></label>
                  <input v-model="routerForm.name" class="input mono" placeholder="e.g. edge-rtr-01" required />
                  <span class="field-hint">Display hostname in templates &amp; audit logs.</span>
                </div>
                <div class="form-field">
                  <label><span>Site / POP Code</span></label>
                  <input v-model="routerForm.site_code" class="input mono" placeholder="e.g. POP1" />
                  <span class="field-hint">Optional metro or data center tag.</span>
                </div>
                <div class="form-field">
                  <label><span>IPT Upstream Summary</span></label>
                  <input v-model="routerForm.ipt_summary" class="input" placeholder="e.g. Blended Transit Border" />
                  <span class="field-hint">Shown during Peer Turn-Up router selection.</span>
                </div>
              </div>

              <div class="form-row-3">
                <div class="form-field">
                  <label><span>Management IP / FQDN <span class="req">*</span></span></label>
                  <input v-model="routerForm.host" class="input mono" placeholder="10.255.0.10" required />
                  <span class="field-hint">Reachable IPv4/IPv6 address or hostname.</span>
                </div>
                <div class="form-field">
                  <label><span>SSH NETCONF Port</span></label>
                  <input v-model.number="routerForm.netconf_port" type="number" min="1" max="65535" class="input mono" />
                  <span class="field-hint">Standard Junos NETCONF port is <code>830</code>.</span>
                </div>
                <div class="form-field">
                  <label><span>Outbound Source / Loopback IP</span></label>
                  <input
                    v-model="routerForm.source_ip"
                    class="input mono"
                    :placeholder="globalDefaultSourceIP ? `Global (${globalDefaultSourceIP})` : 'Auto (OS Route)'"
                  />
                  <span class="field-hint">Local server IP bound for router <code>lo0</code> ACLs.</span>
                </div>
              </div>
            </div>

            <div class="form-section">
              <div class="form-section-head">
                <span class="form-section-title">2. SSH NETCONF Authentication</span>
                <span class="form-section-desc">Encrypted at rest via AES-256-GCM; never echoed back</span>
              </div>

              <div class="form-row-2">
                <div class="form-field">
                  <label><span>Restricted Junos Username <span class="req">*</span></span></label>
                  <input v-model="routerForm.username" class="input mono" required />
                  <span class="field-hint">Login account restricted to <code>policy-options</code>.</span>
                </div>
                <div class="form-field">
                  <label><span>Authentication Method</span></label>
                  <select v-model="routerForm.auth_type" class="select">
                    <option value="ssh_key">SSH Private Key (Ed25519 / RSA Recommended)</option>
                    <option value="password">Username &amp; Password</option>
                  </select>
                  <span class="field-hint">Supports SSH key or password over NETCONF SSH.</span>
                </div>
              </div>

              <div class="form-field">
                <label>
                  <span>
                    {{ routerForm.auth_type === 'ssh_key' ? 'SSH Private Key PEM' : 'SSH Account Password' }}
                    <span v-if="!editingRouterId" class="req">*</span>
                  </span>
                </label>
                <textarea
                  v-if="routerForm.auth_type === 'ssh_key'"
                  v-model="routerForm.credential"
                  rows="3"
                  class="textarea mono"
                  :required="!editingRouterId"
                  :placeholder="
                    editingRouterId
                      ? 'Leave blank to retain existing encrypted private key'
                      : '-----BEGIN OPENSSH PRIVATE KEY-----'
                  "
                />
                <input
                  v-else
                  v-model="routerForm.credential"
                  type="password"
                  class="input mono"
                  autocomplete="new-password"
                  :required="!editingRouterId"
                  :placeholder="
                    editingRouterId
                      ? 'Leave blank to retain existing encrypted password'
                      : 'Enter SSH / NETCONF password'
                  "
                />
              </div>
            </div>

            <div class="form-section">
              <div class="form-section-head">
                <span class="form-section-title">3. Bound Dictionaries &amp; Commit Behavior</span>
                <span class="form-section-desc">Optional router-level LSYS / VR scoping and Dual-RE commit</span>
              </div>

              <div class="form-row-2">
                <div class="form-field">
                  <label><span>Logical-Systems ({{ routerForm.selected_lsys.length }} selected)</span></label>
                  <input
                    v-if="logicalSystems.length > 5"
                    v-model="modalLSFilter"
                    class="input input-sm"
                    placeholder="Filter logical-systems..."
                  />
                  <div
                    class="card"
                    style="padding: 10px 12px; max-height: 140px; overflow-y: auto; display: flex; flex-direction: column; gap: 6px"
                  >
                    <span v-if="!modalFilteredLS.length" class="field-hint">
                      No matching Logical-Systems (use <strong>Scan Dict</strong> after saving or add under Logical-Systems).
                    </span>
                    <label
                      v-for="ls in modalFilteredLS"
                      :key="ls.id"
                      style="display: flex; align-items: center; gap: 8px; cursor: pointer"
                    >
                      <input v-model="routerForm.selected_lsys" type="checkbox" :value="ls.name" />
                      <span class="mono" style="font-size: 12.5px">{{ ls.name }}</span>
                    </label>
                  </div>
                </div>

                <div class="form-field">
                  <label><span>Routing-Instances ({{ routerForm.selected_vrs.length }} selected)</span></label>
                  <input
                    v-if="routingInstances.length > 5"
                    v-model="modalVRFilter"
                    class="input input-sm"
                    placeholder="Filter routing-instances..."
                  />
                  <div
                    class="card"
                    style="padding: 10px 12px; max-height: 140px; overflow-y: auto; display: flex; flex-direction: column; gap: 6px"
                  >
                    <span v-if="!modalFilteredVR.length" class="field-hint">
                      No matching Routing-Instances (use <strong>Scan Dict</strong> after saving or add under Routing-Instances).
                    </span>
                    <label
                      v-for="vr in modalFilteredVR"
                      :key="vr.id"
                      style="display: flex; align-items: center; gap: 8px; cursor: pointer"
                    >
                      <input v-model="routerForm.selected_vrs" type="checkbox" :value="vr.name" />
                      <span class="mono" style="font-size: 12.5px">{{ vr.name }}</span>
                    </label>
                  </div>
                </div>
              </div>

              <div class="form-row-3">
                <div class="form-field">
                  <label><span>Commit Timeout (Seconds)</span></label>
                  <input v-model.number="routerForm.commit_timeout_sec" type="number" min="15" class="input mono" />
                  <span class="field-hint">Recommended 120–180s for Dual-RE MX routers.</span>
                </div>

                <label class="choice-card" :class="{ 'is-checked': routerForm.commit_sync }">
                  <input v-model="routerForm.commit_sync" type="checkbox" />
                  <span class="choice-card-body">
                    <span class="choice-card-title">Dual-RE <code>commit synchronize</code></span>
                    <span class="choice-card-sub">Synchronize candidate commit across both Routing Engines.</span>
                  </span>
                </label>

                <label class="choice-card" :class="{ 'is-checked': routerForm.enabled }">
                  <input v-model="routerForm.enabled" type="checkbox" />
                  <span class="choice-card-body">
                    <span class="choice-card-title">Router Enabled</span>
                    <span class="choice-card-sub">Include in scheduled collection and sync pipelines.</span>
                  </span>
                </label>
              </div>
            </div>
          </div>

          <div class="modal-footer">
            <button type="button" class="btn" @click="showRouterModal = false">Cancel</button>
            <button type="submit" class="btn btn-primary">
              <Shield :size="14" />
              <span>{{ editingRouterId ? 'Update Router' : 'Save Border Router' }}</span>
            </button>
          </div>
        </form>
      </div>
    </div>

    <!-- ==================== MODAL 2: LOGICAL-SYSTEM ==================== -->
    <div v-if="showLSModal" class="modal-backdrop" @click.self="showLSModal = false">
      <div class="modal-panel modal-md">
        <div class="modal-header">
          <div class="modal-title-group">
            <div class="modal-icon">
              <Layers :size="18" />
            </div>
            <div>
              <h3 class="modal-title">{{ editingLSId ? 'Edit Logical-System' : 'New Logical-System' }}</h3>
              <p class="modal-subtitle">Define Junos <code>logical-systems &lt;NAME&gt;</code> under Border Routers</p>
            </div>
          </div>
          <button type="button" class="btn btn-icon" title="Close" @click="showLSModal = false">
            <X :size="15" />
          </button>
        </div>

        <form @submit.prevent="saveLS">
          <div class="modal-body">
            <div class="form-section">
              <div class="form-section-head">
                <span class="form-section-title">1. Identifier &amp; Description</span>
              </div>
              <div class="form-row-2">
                <div class="form-field">
                  <label><span>Junos Logical-System Name <span class="req">*</span></span></label>
                  <input v-model="lsForm.name" class="input mono" placeholder="e.g. LS-TRANSIT-01" required />
                  <span class="field-hint">Exact Junos <code>logical-systems</code> stanza identifier.</span>
                </div>
                <div class="form-field">
                  <label><span>Display Sort Order</span></label>
                  <input v-model.number="lsForm.sort_order" type="number" class="input mono" />
                  <span class="field-hint">Lower numbers appear first in dropdown lists.</span>
                </div>
              </div>
              <div class="form-field">
                <label><span>Operational Description</span></label>
                <input v-model="lsForm.description" class="input" placeholder="Purpose or upstream transit partition note" />
              </div>
            </div>

            <div class="form-section">
              <div class="form-section-head">
                <span class="form-section-title">2. Applicable Border Routers</span>
                <span class="form-section-desc">Leave unchecked for all routers</span>
              </div>
              <input
                v-if="routers.length > 6"
                v-model="modalRouterFilter"
                class="input input-sm"
                placeholder="Search border routers..."
              />
              <div v-if="!routers.length" class="field-hint">
                No border routers registered yet — this Logical-System will apply globally across all templates.
              </div>
              <div v-else class="choice-grid" style="max-height: 200px; overflow-y: auto">
                <label
                  v-for="r in modalFilteredRouters"
                  :key="r.id"
                  class="choice-card"
                  :class="{ 'is-checked': lsForm.router_ids.includes(r.id) }"
                >
                  <input v-model="lsForm.router_ids" type="checkbox" :value="r.id" />
                  <span class="choice-card-body">
                    <span class="choice-card-title mono">{{ r.name }}</span>
                    <span class="choice-card-sub">{{ r.site_code || 'GLOBAL' }} &middot; {{ r.host }}</span>
                  </span>
                </label>
              </div>

              <label class="choice-card" :class="{ 'is-checked': lsForm.enabled }">
                <input v-model="lsForm.enabled" type="checkbox" />
                <span class="choice-card-body">
                  <span class="choice-card-title">Enabled for Selection</span>
                  <span class="choice-card-sub">Available in Product Profiles and BGP Peer Turn-Up Wizard.</span>
                </span>
              </label>
            </div>
          </div>

          <div class="modal-footer">
            <button type="button" class="btn" @click="showLSModal = false">Cancel</button>
            <button type="submit" class="btn btn-primary">Save Logical-System</button>
          </div>
        </form>
      </div>
    </div>

    <!-- ==================== MODAL 3: ROUTING-INSTANCE ==================== -->
    <div v-if="showVRModal" class="modal-backdrop" @click.self="showVRModal = false">
      <div class="modal-panel modal-md">
        <div class="modal-header">
          <div class="modal-title-group">
            <div class="modal-icon">
              <GitBranch :size="18" />
            </div>
            <div>
              <h3 class="modal-title">{{ editingVRId ? 'Edit Routing-Instance' : 'New Routing-Instance' }}</h3>
              <p class="modal-subtitle">Define Junos <code>routing-instances &lt;NAME&gt;</code> under Border Routers</p>
            </div>
          </div>
          <button type="button" class="btn btn-icon" title="Close" @click="showVRModal = false">
            <X :size="15" />
          </button>
        </div>

        <form @submit.prevent="saveVR">
          <div class="modal-body">
            <div class="form-section">
              <div class="form-section-head">
                <span class="form-section-title">1. Instance Identifier &amp; Hierarchy</span>
              </div>
              <div class="form-row-2">
                <div class="form-field">
                  <label><span>Routing-Instance Name <span class="req">*</span></span></label>
                  <input v-model="vrForm.name" class="input mono" placeholder="e.g. VR-GLOBAL-DIA" required />
                  <span class="field-hint">Exact Junos <code>routing-instances</code> stanza name.</span>
                </div>
                <div class="form-field">
                  <label><span>Instance Type</span></label>
                  <select v-model="vrForm.instance_type" class="select mono">
                    <option value="virtual-router">virtual-router</option>
                    <option value="vrf">vrf</option>
                    <option value="forwarding">forwarding</option>
                  </select>
                  <span class="field-hint">Junos routing-instance type attribute.</span>
                </div>
              </div>

              <div class="form-row-2">
                <div class="form-field">
                  <label><span>Parent Logical-System</span></label>
                  <SearchableSelect
                    v-model="vrForm.parent_logical_system"
                    :options="lsysSelectOptions"
                    mono
                    search-placeholder="Search logical-systems..."
                  />
                  <span class="field-hint">Filters VR list when a Logical-System is chosen.</span>
                </div>
                <div class="form-field">
                  <label><span>Display Sort Order</span></label>
                  <input v-model.number="vrForm.sort_order" type="number" class="input mono" />
                  <span class="field-hint">Lower numbers appear first in dropdown lists.</span>
                </div>
              </div>

              <div class="form-field">
                <label><span>Operational Description</span></label>
                <input v-model="vrForm.description" class="input" placeholder="Routing table or service tier description" />
              </div>
            </div>

            <div class="form-section">
              <div class="form-section-head">
                <span class="form-section-title">2. Applicable Border Routers</span>
                <span class="form-section-desc">Leave unchecked for all routers</span>
              </div>
              <input
                v-if="routers.length > 6"
                v-model="modalRouterFilter"
                class="input input-sm"
                placeholder="Search border routers..."
              />
              <div v-if="!routers.length" class="field-hint">
                No border routers registered yet — this Routing-Instance will apply globally across all templates.
              </div>
              <div v-else class="choice-grid" style="max-height: 200px; overflow-y: auto">
                <label
                  v-for="r in modalFilteredRouters"
                  :key="r.id"
                  class="choice-card"
                  :class="{ 'is-checked': vrForm.router_ids.includes(r.id) }"
                >
                  <input v-model="vrForm.router_ids" type="checkbox" :value="r.id" />
                  <span class="choice-card-body">
                    <span class="choice-card-title mono">{{ r.name }}</span>
                    <span class="choice-card-sub">{{ r.site_code || 'GLOBAL' }} &middot; {{ r.host }}</span>
                  </span>
                </label>
              </div>

              <label class="choice-card" :class="{ 'is-checked': vrForm.enabled }">
                <input v-model="vrForm.enabled" type="checkbox" />
                <span class="choice-card-body">
                  <span class="choice-card-title">Enabled for Selection</span>
                  <span class="choice-card-sub">Available in Product Profiles and BGP Peer Turn-Up Wizard.</span>
                </span>
              </label>
            </div>
          </div>

          <div class="modal-footer">
            <button type="button" class="btn" @click="showVRModal = false">Cancel</button>
            <button type="submit" class="btn btn-primary">Save Routing-Instance</button>
          </div>
        </form>
      </div>
    </div>

    <!-- ==================== MODAL 4: BGP COMMUNITY ==================== -->
    <div v-if="showCommModal" class="modal-backdrop" @click.self="showCommModal = false">
      <div class="modal-panel modal-md">
        <div class="modal-header">
          <div class="modal-title-group">
            <div class="modal-icon">
              <Tags :size="18" />
            </div>
            <div>
              <h3 class="modal-title">{{ editingCommId ? 'Edit BGP Community' : 'New BGP Community' }}</h3>
              <p class="modal-subtitle">Define Junos <code>policy-options community</code> tag and sort priority</p>
            </div>
          </div>
          <button type="button" class="btn btn-icon" title="Close" @click="showCommModal = false">
            <X :size="15" />
          </button>
        </div>

        <form @submit.prevent="saveCommunity">
          <div class="modal-body">
            <div class="form-section">
              <div class="form-section-head">
                <span class="form-section-title">1. Junos Community Definition</span>
              </div>
              <div class="form-row-2">
                <div class="form-field">
                  <label><span>Junos Policy Name <span class="req">*</span></span></label>
                  <input v-model="commForm.policy_name" class="input mono" placeholder="e.g. COMM-UPSTREAM-01" required />
                  <span class="field-hint">Referenced in <code>then community + &lt;NAME&gt;</code>.</span>
                </div>
                <div class="form-field">
                  <label><span>Community Members Value</span></label>
                  <input v-model="commForm.community_value" class="input mono" placeholder="e.g. 65000:100" />
                  <span class="field-hint">Standard, large, or extended BGP community string.</span>
                </div>
              </div>
            </div>

            <div class="form-section">
              <div class="form-section-head">
                <span class="form-section-title">2. Category, Scope &amp; Ordering</span>
              </div>
              <div class="form-row-3">
                <div class="form-field">
                  <label><span>Category</span></label>
                  <select v-model="commForm.category" class="select">
                    <option value="ipt_advert">ipt_advert (Upstream Advertise)</option>
                    <option value="customer_tag">customer_tag (Origin Tag)</option>
                    <option value="rtbh">rtbh (Blackhole Discard)</option>
                    <option value="other">other</option>
                  </select>
                </div>
                <div class="form-field">
                  <label><span>Applicable Scope</span></label>
                  <SearchableSelect
                    v-model="commForm.applicable_scope"
                    :options="scopeSelectOptions"
                    mono
                    min-width="160px"
                    search-placeholder="Search LSYS or VR..."
                  />
                </div>
                <div class="form-field">
                  <label><span>Sort Weight</span></label>
                  <input v-model.number="commForm.sort_order" type="number" class="input mono" />
                </div>
              </div>

              <div class="form-field">
                <label><span>Operational Description</span></label>
                <input v-model="commForm.description" class="input" placeholder="Describe upstream routing or traffic engineering action" />
              </div>

              <label class="choice-card" :class="{ 'is-checked': commForm.enabled }">
                <input v-model="commForm.enabled" type="checkbox" />
                <span class="choice-card-body">
                  <span class="choice-card-title">Selectable in Peer Turn-Up Wizard</span>
                  <span class="choice-card-sub">Show this community in Product Profiles and Peer Turn-Up Step 3.</span>
                </span>
              </label>
            </div>
          </div>

          <div class="modal-footer">
            <button type="button" class="btn" @click="showCommModal = false">Cancel</button>
            <button type="submit" class="btn btn-primary">Save Community</button>
          </div>
        </form>
      </div>
    </div>

    <!-- ==================== MODAL 5: PRODUCT PROFILE ==================== -->
    <div v-if="showProfileModal" class="modal-backdrop" @click.self="showProfileModal = false">
      <div class="modal-panel modal-lg">
        <div class="modal-header">
          <div class="modal-title-group">
            <div class="modal-icon">
              <Sliders :size="18" />
            </div>
            <div>
              <h3 class="modal-title">{{ editingProfileId ? 'Edit Product Profile' : 'New Product Profile' }}</h3>
              <p class="modal-subtitle">Reusable quick-fill template for Logical-System, Routing-Instance, Local-Pref, and BGP Communities</p>
            </div>
          </div>
          <button type="button" class="btn btn-icon" title="Close" @click="showProfileModal = false">
            <X :size="15" />
          </button>
        </div>

        <form @submit.prevent="saveProfile">
          <div class="modal-body">
            <div class="form-section">
              <div class="form-section-head">
                <span class="form-section-title">1. Profile Identity &amp; Default Routing Context</span>
              </div>
              <div class="form-row-2">
                <div class="form-field">
                  <label><span>Profile Code <span class="req">*</span></span></label>
                  <input v-model="profileForm.code" class="input mono" placeholder="e.g. GLOBAL-DIA" required />
                  <span class="field-hint">Short preset code shown in Peer Turn-Up Wizard.</span>
                </div>
                <div class="form-field">
                  <label><span>Display Name <span class="req">*</span></span></label>
                  <input v-model="profileForm.display_name" class="input" placeholder="e.g. Blended International Transit" required />
                  <span class="field-hint">Descriptive product tier name for operators.</span>
                </div>
              </div>

              <div class="form-row-3">
                <div class="form-field">
                  <label><span>Default Logical-System</span></label>
                  <SearchableSelect
                    v-model="profileForm.default_logical_system"
                    :options="lsysSelectOptions"
                    mono
                    min-width="160px"
                    search-placeholder="Search logical-systems..."
                  />
                </div>
                <div class="form-field">
                  <label><span>Default Routing-Instance</span></label>
                  <SearchableSelect
                    v-model="profileForm.default_routing_instance"
                    :options="profileVRSelectOptions"
                    mono
                    min-width="160px"
                    search-placeholder="Search routing-instances..."
                  />
                </div>
                <div class="form-field">
                  <label><span>Interface DEST= Tag</span></label>
                  <input v-model="profileForm.dest_tag" class="input mono" placeholder="e.g. TRANSIT" />
                </div>
              </div>
            </div>

            <div class="form-section">
              <div class="form-section-head">
                <span class="form-section-title">2. Policy Attributes &amp; Prefix Length Bounds</span>
              </div>
              <div class="form-row-3">
                <div class="form-field">
                  <label><span>Default RTBH Community</span></label>
                  <select v-model="profileForm.rtbh_community_id" class="select mono">
                    <option :value="null">-- None --</option>
                    <option v-for="rc in rtbhCommunities" :key="rc.id" :value="rc.id">
                      {{ rc.policy_name }} ({{ rc.community_value }})
                    </option>
                  </select>
                </div>
                <div class="form-field">
                  <label><span>Inbound Local-Preference</span></label>
                  <input v-model.number="profileForm.local_pref_import" type="number" class="input mono" />
                </div>
                <div class="form-field">
                  <label><span>RTBH Local-Preference</span></label>
                  <input v-model.number="profileForm.local_pref_rtbh" type="number" class="input mono" />
                </div>
              </div>

              <div class="form-row-4">
                <div class="form-field">
                  <label><span>IPv4 Min Mask</span></label>
                  <input v-model.number="profileForm.allow_len_v4_min" type="number" min="1" max="32" class="input mono" />
                </div>
                <div class="form-field">
                  <label><span>IPv4 Max Mask</span></label>
                  <input v-model.number="profileForm.allow_len_v4_max" type="number" min="1" max="32" class="input mono" />
                </div>
                <div class="form-field">
                  <label><span>IPv6 Min Mask</span></label>
                  <input v-model.number="profileForm.allow_len_v6_min" type="number" min="1" max="128" class="input mono" />
                </div>
                <div class="form-field">
                  <label><span>IPv6 Max Mask</span></label>
                  <input v-model.number="profileForm.allow_len_v6_max" type="number" min="1" max="128" class="input mono" />
                </div>
              </div>
            </div>

            <div class="form-section">
              <div class="form-section-head">
                <span class="form-section-title">3. Pre-Selected Inbound BGP Communities</span>
                <span class="form-section-desc">{{ profileForm.default_community_ids.length }} selected</span>
              </div>
              <div class="search-input-wrap" style="max-width: 340px">
                <Search :size="14" class="search-icon" />
                <input
                  v-model="modalCommFilter"
                  class="input input-sm"
                  placeholder="Search communities by name, value, description..."
                />
              </div>
              <div v-if="!modalPagedImportComms.length" class="field-hint">
                No matching inbound BGP Communities.
              </div>
              <div v-else class="choice-grid">
                <label
                  v-for="c in modalPagedImportComms"
                  :key="c.id"
                  class="choice-card"
                  :class="{ 'is-checked': profileForm.default_community_ids.includes(c.id) }"
                >
                  <input v-model="profileForm.default_community_ids" type="checkbox" :value="c.id" />
                  <span class="choice-card-body">
                    <span class="choice-card-title mono">{{ c.policy_name }}</span>
                    <span class="choice-card-sub">
                      {{ c.community_value ? `${c.community_value} · ` : '' }}{{ c.description || c.category }}
                    </span>
                  </span>
                </label>
              </div>
              <PaginationBar
                v-if="modalFilteredImportComms.length > modalCommPageSize"
                v-model:page="modalCommPage"
                v-model:page-size="modalCommPageSize"
                :page-sizes="[12, 24, 48]"
                :total-items="modalFilteredImportComms.length"
                item-label="communities"
              />
            </div>
          </div>

          <div class="modal-footer">
            <button type="button" class="btn" @click="showProfileModal = false">Cancel</button>
            <button type="submit" class="btn btn-primary">Save Product Profile</button>
          </div>
        </form>
      </div>
    </div>
  </div>
</template>
