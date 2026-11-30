<!-- // Copyright (c) 2026 Alan <alan.xiao@cionsiu.com> -->
<script setup lang="ts">
// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>

import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Plus, RefreshCw, Save, ScanSearch, Shield, Trash2, Wifi } from 'lucide-vue-next'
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
  lsys: '/logical-systems',
  vrs: '/routing-instances',
  communities: '/communities',
  profiles: '/product-profiles',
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

function parseJSONArray(raw: string): any[] {
  try {
    const parsed = JSON.parse(raw || '[]')
    return Array.isArray(parsed) ? parsed : []
  } catch {
    return []
  }
}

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

const scopeDropdownOptions = computed(() => {
  const out: string[] = []
  for (const ls of logicalSystems.value) {
    if (ls.name && !out.includes(ls.name)) out.push(ls.name)
  }
  for (const vr of routingInstances.value) {
    if (vr.name && !out.includes(vr.name)) out.push(vr.name)
  }
  return out
})

const profileVROptions = computed(() => {
  const chosenLS = profileForm.value.default_logical_system
  return routingInstances.value.filter(
    (vr) => vr.enabled && (!vr.parent_logical_system || vr.parent_logical_system === chosenLS)
  )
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
    name: routerForm.value.name,
    site_code: routerForm.value.site_code,
    ipt_summary: routerForm.value.ipt_summary,
    vendor: routerForm.value.vendor,
    host: routerForm.value.host,
    netconf_port: Number(routerForm.value.netconf_port),
    source_ip: routerForm.value.source_ip.trim(),
    username: routerForm.value.username,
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
      notify('Router updated.', 'success')
    } else {
      await apiRequest('/routers', { method: 'POST', body: JSON.stringify(payload) })
      notify('Router created.', 'success')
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
  lsForm.value = { name: '', router_ids: [], description: '', sort_order: 100, enabled: true }
  showLSModal.value = true
}

function openEditLS(ls: any) {
  editingLSId.value = ls.id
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
  vrForm.value = {
    name: '',
    parent_logical_system: '',
    instance_type: 'virtual-router',
    router_ids: [],
    description: '',
    sort_order: 100,
    enabled: true,
  }
  showVRModal.value = true
}

function openEditVR(vr: any) {
  editingVRId.value = vr.id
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
  <div style="display: flex; flex-direction: column; gap: 18px">
    <div style="display: flex; justify-content: space-between; align-items: center; flex-wrap: wrap; gap: 12px">
      <div>
        <h2 style="margin: 0; font-size: 20px">Infrastructure &amp; Policy Dictionaries</h2>
        <p style="margin: 4px 0 0; color: var(--text-muted); font-size: 13px">
          Define Routers, custom <code>logical-systems</code>, custom <code>routing-instances</code>, BGP Communities, and IPT Product Profiles
        </p>
      </div>

      <div class="tabs" style="flex-wrap: wrap">
        <button class="tab-btn" :class="{ active: activeTab === 'routers' }" @click="switchTab('routers')">
          Routers ({{ routers.length }})
        </button>
        <button class="tab-btn" :class="{ active: activeTab === 'lsys' }" @click="switchTab('lsys')">
          Logical-Systems ({{ logicalSystems.length }})
        </button>
        <button class="tab-btn" :class="{ active: activeTab === 'vrs' }" @click="switchTab('vrs')">
          Routing-Instances ({{ routingInstances.length }})
        </button>
        <button class="tab-btn" :class="{ active: activeTab === 'communities' }" @click="switchTab('communities')">
          BGP Communities ({{ communities.length }})
        </button>
        <button class="tab-btn" :class="{ active: activeTab === 'profiles' }" @click="switchTab('profiles')">
          Product Profiles ({{ profiles.length }})
        </button>
      </div>
    </div>

    <!-- TAB 1: ROUTERS -->
    <div v-if="activeTab === 'routers'" class="card">
      <div style="display: flex; justify-content: space-between; align-items: center; margin-bottom: 14px; flex-wrap: wrap; gap: 12px">
        <div>
          <strong>Managed Border Routers</strong>
          <div style="font-size: 12px; color: var(--text-muted)">
            Configure target routers and optional server Loopback / Source IP whitelisted by router <code>lo0</code> firewall filters
          </div>
        </div>
        <div style="display: flex; gap: 8px; align-items: center; flex-wrap: wrap">
          <template v-if="isAdmin">
            <span style="font-size: 12px; color: var(--text-muted)">Default Source / Loopback IP:</span>
            <input
              v-model="globalDefaultSourceIP"
              class="input mono"
              style="width: 210px; padding: 5px 9px; font-size: 12.5px"
              placeholder="Auto (or e.g. 10.255.255.10)"
            />
            <button class="btn btn-sm" :disabled="savingGlobalSourceIP" @click="saveGlobalSourceIP">
              <Save :size="13" />
              <span>{{ savingGlobalSourceIP ? 'Saving...' : 'Save Source IP' }}</span>
            </button>
          </template>
          <button v-if="isAdmin" class="btn btn-primary btn-sm" @click="openNewRouter">
            <Plus :size="14" />
            <span>Add Border Router</span>
          </button>
        </div>
      </div>

      <table class="data-table">
        <thead>
          <tr>
            <th>Hostname</th>
            <th>Site</th>
            <th>IPT Upstream Summary</th>
            <th>Management Endpoint</th>
            <th>Bound LSYS / VRs</th>
            <th>Health</th>
            <th>Actions</th>
          </tr>
        </thead>
        <tbody>
          <tr v-if="!routers.length">
            <td colspan="7" style="text-align: center; padding: 24px; color: var(--text-muted)">
              No routers defined yet. Click "Add Border Router" to register your Juniper routers.
            </td>
          </tr>
          <tr v-for="r in routers" :key="r.id">
            <td>
              <strong class="mono">{{ r.name }}</strong>
              <div style="font-size: 11.5px; color: var(--text-muted)">
                {{ r.vendor.toUpperCase() }} · {{ r.commit_sync ? 'Commit Sync' : 'Single RE' }}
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
              <div><strong>LSYS:</strong> {{ parseJSONArray(r.available_lsys_json).join(', ') || 'Global / Dictionary' }}</div>
              <div><strong>VR:</strong> {{ parseJSONArray(r.available_vrs_json).join(', ') || 'Main / Dictionary' }}</div>
            </td>
            <td>
              <span v-if="!r.enabled" class="badge badge-neutral">Disabled</span>
              <span v-else-if="r.last_error" class="badge badge-danger" :title="r.last_error">Error</span>
              <span v-else-if="r.last_seen_at" class="badge badge-success">Online</span>
              <span v-else class="badge badge-neutral">Untested</span>
            </td>
            <td>
              <div style="display: flex; gap: 6px; flex-wrap: wrap">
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
                  <span>Scan Dict</span>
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
                <button v-if="isAdmin" class="btn btn-sm" @click="openEditRouter(r)">Edit</button>
                <button v-if="isAdmin" class="btn btn-danger btn-sm" @click="deleteRouter(r.id)">
                  <Trash2 :size="13" />
                </button>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- TAB 2: LOGICAL SYSTEMS -->
    <div v-if="activeTab === 'lsys'" class="card">
      <div style="display: flex; justify-content: space-between; align-items: center; margin-bottom: 14px">
        <div>
          <strong>Logical-Systems Dictionary (`set logical-systems &lt;NAME&gt;`)</strong>
          <div style="font-size: 12px; color: var(--text-muted)">
            Define your custom Junos <code>logical-systems</code> names here for dropdown selection across Routers, Profiles, and Peer Wizards
          </div>
        </div>
        <button v-if="canWrite" class="btn btn-primary btn-sm" @click="openNewLS">
          <Plus :size="14" />
          <span>Add Logical-System</span>
        </button>
      </div>

      <table class="data-table">
        <thead>
          <tr>
            <th>Order</th>
            <th>Logical-System Name</th>
            <th>Applicable Routers</th>
            <th>Description</th>
            <th>Status</th>
            <th v-if="canWrite">Actions</th>
          </tr>
        </thead>
        <tbody>
          <tr v-if="!logicalSystems.length">
            <td colspan="6" style="text-align: center; padding: 24px; color: var(--text-muted)">
              No custom <code>logical-systems</code> defined yet (Peers can still use Global/Root context, or click "Add Logical-System" / "Scan Dict" on a Router).
            </td>
          </tr>
          <tr v-for="ls in logicalSystems" :key="ls.id">
            <td class="mono">{{ ls.sort_order }}</td>
            <td><strong class="mono">{{ ls.name }}</strong></td>
            <td style="font-size: 12.5px">{{ formatRouterScope(ls.router_ids_json) }}</td>
            <td>{{ ls.description || '-' }}</td>
            <td>
              <span class="badge" :class="ls.enabled ? 'badge-success' : 'badge-neutral'">
                {{ ls.enabled ? 'Enabled' : 'Disabled' }}
              </span>
            </td>
            <td v-if="canWrite">
              <div style="display: flex; gap: 6px">
                <button class="btn btn-sm" @click="openEditLS(ls)">Edit</button>
                <button class="btn btn-danger btn-sm" @click="removeLS(ls.id)">
                  <Trash2 :size="13" />
                </button>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- TAB 3: ROUTING INSTANCES -->
    <div v-if="activeTab === 'vrs'" class="card">
      <div style="display: flex; justify-content: space-between; align-items: center; margin-bottom: 14px">
        <div>
          <strong>Routing-Instances Dictionary (`set routing-instances &lt;NAME&gt;`)</strong>
          <div style="font-size: 12px; color: var(--text-muted)">
            Define your custom Junos <code>routing-instances</code> (VR / VRF) names for point-and-click selection across Profiles and Peer Wizards
          </div>
        </div>
        <button v-if="canWrite" class="btn btn-primary btn-sm" @click="openNewVR">
          <Plus :size="14" />
          <span>Add Routing-Instance</span>
        </button>
      </div>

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
            <th v-if="canWrite">Actions</th>
          </tr>
        </thead>
        <tbody>
          <tr v-if="!routingInstances.length">
            <td colspan="8" style="text-align: center; padding: 24px; color: var(--text-muted)">
              No custom <code>routing-instances</code> defined yet (Peers can use the main routing table <code>inet.0</code>, or click "Add Routing-Instance" / "Scan Dict").
            </td>
          </tr>
          <tr v-for="vr in routingInstances" :key="vr.id">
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
            <td v-if="canWrite">
              <div style="display: flex; gap: 6px">
                <button class="btn btn-sm" @click="openEditVR(vr)">Edit</button>
                <button class="btn btn-danger btn-sm" @click="removeVR(vr.id)">
                  <Trash2 :size="13" />
                </button>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- TAB 4: BGP COMMUNITIES -->
    <div v-if="activeTab === 'communities'" class="card">
      <div style="display: flex; justify-content: space-between; align-items: center; margin-bottom: 14px">
        <strong>BGP Community Dictionary (Ordered by Sort Weight in Junos Policies)</strong>
        <button v-if="canWrite" class="btn btn-primary btn-sm" @click="openNewComm">
          <Plus :size="14" />
          <span>Add BGP Community</span>
        </button>
      </div>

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
            <th v-if="canWrite">Actions</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="c in communities" :key="c.id">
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
            <td>{{ c.description }}</td>
            <td>
              <span class="badge" :class="c.enabled ? 'badge-success' : 'badge-neutral'">
                {{ c.enabled ? 'Enabled' : 'Disabled' }}
              </span>
            </td>
            <td v-if="canWrite">
              <div style="display: flex; gap: 6px">
                <button class="btn btn-sm" @click="openEditComm(c)">Edit</button>
                <button class="btn btn-danger btn-sm" @click="removeCommunity(c.id)">
                  <Trash2 :size="13" />
                </button>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- TAB 5: PRODUCT PROFILES -->
    <div v-if="activeTab === 'profiles'" class="card">
      <div style="display: flex; justify-content: space-between; align-items: center; margin-bottom: 14px">
        <strong>Cross-Router IPT Product Line Presets</strong>
        <button v-if="canWrite" class="btn btn-primary btn-sm" @click="openNewProfile">
          <Plus :size="14" />
          <span>Add Product Profile</span>
        </button>
      </div>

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
            <th v-if="canWrite">Actions</th>
          </tr>
        </thead>
        <tbody>
          <tr v-if="!profiles.length">
            <td colspan="8" style="text-align: center; padding: 24px; color: var(--text-muted)">
              No product profiles defined yet. Create reusable presets combining your defined Logical-Systems, Routing-Instances, and BGP Communities.
            </td>
          </tr>
          <tr v-for="p in profiles" :key="p.id">
            <td><strong class="mono">{{ p.code }}</strong></td>
            <td>{{ p.display_name }}</td>
            <td class="mono">
              LS: {{ p.default_logical_system || 'Global' }} | VR: {{ p.default_routing_instance || 'Main' }}
            </td>
            <td class="mono">{{ p.dest_tag || '-' }}</td>
            <td class="mono">{{ p.local_pref_import }} / {{ p.local_pref_rtbh }}</td>
            <td class="mono">
              v4: /{{ p.allow_len_v4_min }}-/{{ p.allow_len_v4_max }} · v6: /{{ p.allow_len_v6_min }}-/{{
                p.allow_len_v6_max
              }}
            </td>
            <td>{{ parseJSONArray(p.default_community_ids_json).length }} selected</td>
            <td v-if="canWrite">
              <div style="display: flex; gap: 6px">
                <button class="btn btn-sm" @click="openEditProfile(p)">Edit</button>
                <button class="btn btn-danger btn-sm" @click="removeProfile(p.id)">
                  <Trash2 :size="13" />
                </button>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- MODAL: ROUTER -->
    <div v-if="showRouterModal" class="modal-backdrop" @click.self="showRouterModal = false">
      <div class="modal-panel">
        <div class="modal-header">
          <strong>{{ editingRouterId ? 'Edit Border Router' : 'Register Border Router' }}</strong>
          <button class="btn btn-sm" @click="showRouterModal = false">Close</button>
        </div>
        <form @submit.prevent="saveRouter">
          <div class="modal-body" style="display: flex; flex-direction: column; gap: 14px">
            <div class="form-grid">
              <div class="form-field">
                <label>Router Hostname *</label>
                <input v-model="routerForm.name" class="input mono" placeholder="e.g. edge-rtr-01" required />
              </div>
              <div class="form-field">
                <label>Site / POP Code</label>
                <input v-model="routerForm.site_code" class="input mono" placeholder="e.g. POP1" />
              </div>
              <div class="form-field">
                <label>Management IP / FQDN *</label>
                <input v-model="routerForm.host" class="input mono" placeholder="10.255.0.10" required />
              </div>
              <div class="form-field">
                <label>SSH NETCONF Port</label>
                <input v-model.number="routerForm.netconf_port" type="number" class="input mono" />
              </div>
              <div class="form-field">
                <label>Outbound Source / Loopback IP (Optional Override)</label>
                <input
                  v-model="routerForm.source_ip"
                  class="input mono"
                  :placeholder="globalDefaultSourceIP ? `Inherit global (${globalDefaultSourceIP})` : 'Blank = OS routing default, or e.g. 10.255.255.10'"
                />
              </div>
              <div class="form-field">
                <label>Restricted Username *</label>
                <input v-model="routerForm.username" class="input mono" required />
              </div>
              <div class="form-field">
                <label>Authentication Type</label>
                <select v-model="routerForm.auth_type" class="select">
                  <option value="ssh_key">SSH Private Key (Ed25519 Recommended)</option>
                  <option value="password">Password</option>
                </select>
              </div>
            </div>

            <div class="form-field">
              <label>Connected IPT Upstreams Summary</label>
              <input v-model="routerForm.ipt_summary" class="input" placeholder="Optional upstream transit notes for turn-up selection" />
            </div>

            <div class="form-field">
              <label>
                {{ routerForm.auth_type === 'ssh_key' ? 'SSH Private Key' : 'SSH Password' }}
                {{ editingRouterId ? '(Leave blank to keep existing encrypted credential)' : '*' }}
              </label>
              <textarea
                v-model="routerForm.credential"
                rows="3"
                class="textarea mono"
                :required="!editingRouterId"
                placeholder="Encrypted at rest using AES-256-GCM; never echoed back in API responses."
              />
            </div>

            <div class="form-grid">
              <div class="form-field">
                <label>Select Logical-Systems on This Router (From Dictionary)</label>
                <div class="card" style="padding: 10px; max-height: 130px; overflow-y: auto; display: flex; flex-direction: column; gap: 6px">
                  <span v-if="!logicalSystems.length" style="font-size: 12px; color: var(--text-muted)">
                    No Logical-Systems defined yet (define in Logical-Systems tab or use "Scan Dict" after saving).
                  </span>
                  <label
                    v-for="ls in logicalSystems"
                    :key="ls.id"
                    style="display: flex; align-items: center; gap: 8px; cursor: pointer; font-weight: 400"
                  >
                    <input v-model="routerForm.selected_lsys" type="checkbox" :value="ls.name" />
                    <span class="mono">{{ ls.name }}</span>
                  </label>
                </div>
              </div>

              <div class="form-field">
                <label>Select Routing-Instances on This Router (From Dictionary)</label>
                <div class="card" style="padding: 10px; max-height: 130px; overflow-y: auto; display: flex; flex-direction: column; gap: 6px">
                  <span v-if="!routingInstances.length" style="font-size: 12px; color: var(--text-muted)">
                    No Routing-Instances defined yet (define in Routing-Instances tab or use "Scan Dict" after saving).
                  </span>
                  <label
                    v-for="vr in routingInstances"
                    :key="vr.id"
                    style="display: flex; align-items: center; gap: 8px; cursor: pointer; font-weight: 400"
                  >
                    <input v-model="routerForm.selected_vrs" type="checkbox" :value="vr.name" />
                    <span class="mono">{{ vr.name }}</span>
                  </label>
                </div>
              </div>
            </div>

            <div style="display: flex; gap: 20px; align-items: center; flex-wrap: wrap">
              <div class="form-field" style="max-width: 200px">
                <label>Commit Timeout (Sec)</label>
                <input v-model.number="routerForm.commit_timeout_sec" type="number" class="input mono" />
              </div>
              <label style="display: flex; align-items: center; gap: 6px; cursor: pointer; margin-top: 18px">
                <input v-model="routerForm.commit_sync" type="checkbox" />
                <span>Enable Dual-RE <code>commit synchronize</code></span>
              </label>
              <label style="display: flex; align-items: center; gap: 6px; cursor: pointer; margin-top: 18px">
                <input v-model="routerForm.enabled" type="checkbox" />
                <span>Router Enabled</span>
              </label>
            </div>
          </div>
          <div class="modal-footer">
            <button type="button" class="btn" @click="showRouterModal = false">Cancel</button>
            <button type="submit" class="btn btn-primary">
              <Shield :size="14" />
              <span>Save Router</span>
            </button>
          </div>
        </form>
      </div>
    </div>

    <!-- MODAL: LOGICAL SYSTEM -->
    <div v-if="showLSModal" class="modal-backdrop" @click.self="showLSModal = false">
      <div class="modal-panel" style="max-width: 560px">
        <div class="modal-header">
          <strong>{{ editingLSId ? 'Edit Logical-System' : 'Define Logical-System' }}</strong>
          <button class="btn btn-sm" @click="showLSModal = false">Close</button>
        </div>
        <form @submit.prevent="saveLS">
          <div class="modal-body" style="display: flex; flex-direction: column; gap: 14px">
            <div class="form-grid">
              <div class="form-field">
                <label>Junos Logical-System Name *</label>
                <input v-model="lsForm.name" class="input mono" placeholder="e.g. LS-TRANSIT-01" required />
              </div>
              <div class="form-field">
                <label>Sort Order</label>
                <input v-model.number="lsForm.sort_order" type="number" class="input mono" />
              </div>
            </div>

            <div class="form-field">
              <label>Applicable Routers (Leave all unchecked = Available on All Routers)</label>
              <div class="card" style="padding: 10px; display: flex; flex-direction: column; gap: 6px; max-height: 150px; overflow-y: auto">
                <span v-if="!routers.length" style="font-size: 12px; color: var(--text-muted)">
                  Applies to all routers automatically.
                </span>
                <label
                  v-for="r in routers"
                  :key="r.id"
                  style="display: flex; align-items: center; gap: 8px; cursor: pointer; font-weight: 400"
                >
                  <input v-model="lsForm.router_ids" type="checkbox" :value="r.id" />
                  <span class="mono">{{ r.site_code ? `[${r.site_code}] ` : '' }}{{ r.name }}</span>
                </label>
              </div>
            </div>

            <div class="form-field">
              <label>Description</label>
              <input v-model="lsForm.description" class="input" placeholder="Purpose or upstream transit group description" />
            </div>

            <label style="display: flex; align-items: center; gap: 6px; cursor: pointer">
              <input v-model="lsForm.enabled" type="checkbox" />
              <span>Enabled for selection in Peer Wizard &amp; Profiles</span>
            </label>
          </div>
          <div class="modal-footer">
            <button type="button" class="btn" @click="showLSModal = false">Cancel</button>
            <button type="submit" class="btn btn-primary">Save Logical-System</button>
          </div>
        </form>
      </div>
    </div>

    <!-- MODAL: ROUTING INSTANCE -->
    <div v-if="showVRModal" class="modal-backdrop" @click.self="showVRModal = false">
      <div class="modal-panel" style="max-width: 600px">
        <div class="modal-header">
          <strong>{{ editingVRId ? 'Edit Routing-Instance' : 'Define Routing-Instance' }}</strong>
          <button class="btn btn-sm" @click="showVRModal = false">Close</button>
        </div>
        <form @submit.prevent="saveVR">
          <div class="modal-body" style="display: flex; flex-direction: column; gap: 14px">
            <div class="form-grid">
              <div class="form-field">
                <label>Junos Routing-Instance Name *</label>
                <input v-model="vrForm.name" class="input mono" placeholder="e.g. VR-GLOBAL-DIA" required />
              </div>
              <div class="form-field">
                <label>Instance Type</label>
                <select v-model="vrForm.instance_type" class="select">
                  <option value="virtual-router">virtual-router</option>
                  <option value="vrf">vrf</option>
                  <option value="forwarding">forwarding</option>
                </select>
              </div>
              <div class="form-field">
                <label>Parent Logical-System</label>
                <select v-model="vrForm.parent_logical_system" class="select mono">
                  <option value="">Global / Root (No Parent LSYS)</option>
                  <option v-for="ls in logicalSystems" :key="ls.id" :value="ls.name">
                    {{ ls.name }}
                  </option>
                </select>
              </div>
              <div class="form-field">
                <label>Sort Order</label>
                <input v-model.number="vrForm.sort_order" type="number" class="input mono" />
              </div>
            </div>

            <div class="form-field">
              <label>Applicable Routers (Leave all unchecked = Available on All Routers)</label>
              <div class="card" style="padding: 10px; display: flex; flex-direction: column; gap: 6px; max-height: 150px; overflow-y: auto">
                <span v-if="!routers.length" style="font-size: 12px; color: var(--text-muted)">
                  Applies to all routers automatically.
                </span>
                <label
                  v-for="r in routers"
                  :key="r.id"
                  style="display: flex; align-items: center; gap: 8px; cursor: pointer; font-weight: 400"
                >
                  <input v-model="vrForm.router_ids" type="checkbox" :value="r.id" />
                  <span class="mono">{{ r.site_code ? `[${r.site_code}] ` : '' }}{{ r.name }}</span>
                </label>
              </div>
            </div>

            <div class="form-field">
              <label>Description</label>
              <input v-model="vrForm.description" class="input" placeholder="Routing table / VRF service description" />
            </div>

            <label style="display: flex; align-items: center; gap: 6px; cursor: pointer">
              <input v-model="vrForm.enabled" type="checkbox" />
              <span>Enabled for selection in Peer Wizard &amp; Profiles</span>
            </label>
          </div>
          <div class="modal-footer">
            <button type="button" class="btn" @click="showVRModal = false">Cancel</button>
            <button type="submit" class="btn btn-primary">Save Routing-Instance</button>
          </div>
        </form>
      </div>
    </div>

    <!-- MODAL: COMMUNITY -->
    <div v-if="showCommModal" class="modal-backdrop" @click.self="showCommModal = false">
      <div class="modal-panel" style="max-width: 580px">
        <div class="modal-header">
          <strong>{{ editingCommId ? 'Edit BGP Community' : 'Define BGP Community' }}</strong>
          <button class="btn btn-sm" @click="showCommModal = false">Close</button>
        </div>
        <form @submit.prevent="saveCommunity">
          <div class="modal-body" style="display: flex; flex-direction: column; gap: 12px">
            <div class="form-grid">
              <div class="form-field">
                <label>Junos Policy Community Name *</label>
                <input v-model="commForm.policy_name" class="input mono" placeholder="e.g. COMM-UPSTREAM-01" required />
              </div>
              <div class="form-field">
                <label>Standard / Extended Value</label>
                <input v-model="commForm.community_value" class="input mono" placeholder="e.g. 65000:100" />
              </div>
              <div class="form-field">
                <label>Category</label>
                <select v-model="commForm.category" class="select">
                  <option value="ipt_advert">ipt_advert (Upstream IPT Advertise)</option>
                  <option value="customer_tag">customer_tag (Customer Classification)</option>
                  <option value="rtbh">rtbh (Blackhole Discard)</option>
                  <option value="other">other</option>
                </select>
              </div>
              <div class="form-field">
                <label>Sort Order Weight</label>
                <input v-model.number="commForm.sort_order" type="number" class="input mono" />
              </div>
            </div>
            <div class="form-field">
              <label>Applicable Scope (Select from Defined LSYS / VR or Global)</label>
              <select v-model="commForm.applicable_scope" class="select mono">
                <option value="">All Scopes (Global)</option>
                <option v-for="sc in scopeDropdownOptions" :key="sc" :value="sc">{{ sc }}</option>
              </select>
            </div>
            <div class="form-field">
              <label>Operational Description</label>
              <input v-model="commForm.description" class="input" placeholder="Advertise customer routes toward upstream peer" />
            </div>
            <label style="display: flex; align-items: center; gap: 6px; cursor: pointer">
              <input v-model="commForm.enabled" type="checkbox" />
              <span>Selectable in Peer Turn-Up Wizard</span>
            </label>
          </div>
          <div class="modal-footer">
            <button type="button" class="btn" @click="showCommModal = false">Cancel</button>
            <button type="submit" class="btn btn-primary">Save Community</button>
          </div>
        </form>
      </div>
    </div>

    <!-- MODAL: PRODUCT PROFILE -->
    <div v-if="showProfileModal" class="modal-backdrop" @click.self="showProfileModal = false">
      <div class="modal-panel">
        <div class="modal-header">
          <strong>{{ editingProfileId ? 'Edit Product Profile' : 'Create Product Profile' }}</strong>
          <button class="btn btn-sm" @click="showProfileModal = false">Close</button>
        </div>
        <form @submit.prevent="saveProfile">
          <div class="modal-body" style="display: flex; flex-direction: column; gap: 14px">
            <div class="form-grid">
              <div class="form-field">
                <label>Profile Code *</label>
                <input v-model="profileForm.code" class="input mono" placeholder="e.g. GLOBAL-DIA" required />
              </div>
              <div class="form-field">
                <label>Display Name *</label>
                <input v-model="profileForm.display_name" class="input" placeholder="e.g. International Blended Transit" required />
              </div>
              <div class="form-field">
                <label>Default Logical-System</label>
                <select v-model="profileForm.default_logical_system" class="select mono">
                  <option value="">Global / Root (No Logical-System)</option>
                  <option v-for="ls in logicalSystems" :key="ls.id" :value="ls.name">{{ ls.name }}</option>
                </select>
              </div>
              <div class="form-field">
                <label>Default Routing-Instance</label>
                <select v-model="profileForm.default_routing_instance" class="select mono">
                  <option value="">Main Routing Table (inet.0 / None)</option>
                  <option v-for="vr in profileVROptions" :key="vr.id" :value="vr.name">{{ vr.name }}</option>
                </select>
              </div>
              <div class="form-field">
                <label>Interface DEST= Tag</label>
                <input v-model="profileForm.dest_tag" class="input mono" placeholder="e.g. TRANSIT" />
              </div>
              <div class="form-field">
                <label>Default RTBH Community</label>
                <select v-model="profileForm.rtbh_community_id" class="select">
                  <option v-for="rc in rtbhCommunities" :key="rc.id" :value="rc.id">
                    {{ rc.policy_name }} ({{ rc.community_value }})
                  </option>
                </select>
              </div>
              <div class="form-field">
                <label>Inbound Local-Pref</label>
                <input v-model.number="profileForm.local_pref_import" type="number" class="input mono" />
              </div>
              <div class="form-field">
                <label>RTBH Local-Pref</label>
                <input v-model.number="profileForm.local_pref_rtbh" type="number" class="input mono" />
              </div>
            </div>

            <div class="form-field">
              <label>Default Pre-Selected BGP Communities</label>
              <div
                style="
                  display: grid;
                  grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
                  gap: 8px;
                  padding: 12px;
                  border: 1px solid var(--border-subtle);
                  border-radius: 8px;
                "
              >
                <label
                  v-for="c in selectableImportCommunities"
                  :key="c.id"
                  style="display: flex; align-items: flex-start; gap: 8px; cursor: pointer; font-weight: 400"
                >
                  <input v-model="profileForm.default_community_ids" type="checkbox" :value="c.id" />
                  <span>
                    <strong class="mono" style="font-size: 12px">{{ c.policy_name }}</strong>
                    <div style="font-size: 11px; color: var(--text-muted)">{{ c.description }}</div>
                  </span>
                </label>
              </div>
            </div>
          </div>
          <div class="modal-footer">
            <button type="button" class="btn" @click="showProfileModal = false">Cancel</button>
            <button type="submit" class="btn btn-primary">Save Profile</button>
          </div>
        </form>
      </div>
    </div>
  </div>
</template>
