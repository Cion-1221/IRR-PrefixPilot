<!-- // Copyright (c) 2026 Alan <alan.xiao@cionsiu.com> -->
<script setup lang="ts">
// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>

import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { Copy, Download, Eye, FileCode2, GitCompare, History, Plus, RefreshCw, Trash2 } from 'lucide-vue-next'
import { apiRequest } from '../api/client'
import { useAuth } from '../composables/useAuth'
import { useToast } from '../composables/useToast'

const router = useRouter()
const { canWrite } = useAuth()
const { notify } = useToast()

const peers = ref<any[]>([])
const routers = ref<any[]>([])
const logicalSystems = ref<any[]>([])
const routingInstances = ref<any[]>([])
const customers = ref<any[]>([])
const communities = ref<any[]>([])
const profiles = ref<any[]>([])

// Filters
const filterRouterId = ref<number>(0)
const filterLSYS = ref<string>('__ALL__')
const filterVR = ref<string>('__ALL__')
const filterSyncMode = ref('')
const filterSyncStatus = ref('')
const searchKeyword = ref('')

// Turn-Up Wizard Modal
const showWizard = ref(false)
const wizardStep = ref<1 | 2 | 3 | 4>(1)
const editingPeerId = ref<number | null>(null)
const previewLoading = ref(false)
const previewData = ref<any>(null)

const sessionStackMode = ref<'v4' | 'v6' | 'dual'>('v4')

const form = ref({
  customer_id: 0,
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

// Config Vault & Logs Modal
const showVaultModal = ref(false)
const vaultTab = ref<'config' | 'logs'>('config')
const activePeer = ref<any>(null)
const peerLogs = ref<any[]>([])

function parseJSONArr(raw: string): any[] {
  try {
    const arr = JSON.parse(raw || '[]')
    return Array.isArray(arr) ? arr : []
  } catch {
    return []
  }
}

function matchesSelectedRouters(routerIDsJSON: string, selectedRouterIDs: number[]): boolean {
  const bound: number[] = parseJSONArr(routerIDsJSON)
  if (!bound.length) return true // Empty array = Global / Available on all routers
  if (!selectedRouterIDs.length) return true
  return selectedRouterIDs.some((id) => bound.includes(id))
}

const filterLSYSOptions = computed(() => {
  const set = new Set<string>()
  for (const ls of logicalSystems.value) if (ls.name) set.add(ls.name)
  for (const p of peers.value) if (p.logical_system) set.add(p.logical_system)
  return Array.from(set).sort()
})

const filterVROptions = computed(() => {
  const set = new Set<string>()
  for (const vr of routingInstances.value) if (vr.name) set.add(vr.name)
  for (const p of peers.value) if (p.routing_instance) set.add(p.routing_instance)
  return Array.from(set).sort()
})

const filteredPeers = computed(() => {
  const kw = searchKeyword.value.trim().toLowerCase()
  return peers.value.filter((p) => {
    if (filterRouterId.value && p.router_id !== filterRouterId.value) return false
    if (filterLSYS.value !== '__ALL__' && (p.logical_system || '') !== filterLSYS.value) return false
    if (filterVR.value !== '__ALL__' && (p.routing_instance || '') !== filterVR.value) return false
    if (filterSyncMode.value && p.sync_mode !== filterSyncMode.value) return false
    if (filterSyncStatus.value && p.sync_status !== filterSyncStatus.value) return false
    if (kw) {
      const hay = `${p.customer_code} ${p.bgp_group_name} ${p.prefix_list_name} ${p.neighbor_ip} ${p.router_name} ${p.logical_system} ${p.routing_instance}`.toLowerCase()
      if (!hay.includes(kw)) return false
    }
    return true
  })
})

// Selectable Logical-Systems in Step 2 (unions Web dictionary + Router's bound list + current editing value)
const selectableLSYSOptions = computed(() => {
  const names = new Set<string>()
  for (const ls of logicalSystems.value) {
    if (ls.enabled && matchesSelectedRouters(ls.router_ids_json, form.value.router_ids)) {
      names.add(ls.name)
    }
  }
  for (const rId of form.value.router_ids) {
    const r = routers.value.find((x) => x.id === rId)
    if (r) {
      for (const lsName of parseJSONArr(r.available_lsys_json)) {
        if (lsName) names.add(lsName)
      }
    }
  }
  if (form.value.logical_system) {
    names.add(form.value.logical_system)
  }
  return Array.from(names)
})

// Selectable Routing-Instances in Step 2 (filtered by selected Routers and selected Logical-System)
const selectableVROptions = computed(() => {
  const names = new Set<string>()
  const curLS = form.value.logical_system || ''
  for (const vr of routingInstances.value) {
    if (!vr.enabled) continue
    if (!matchesSelectedRouters(vr.router_ids_json, form.value.router_ids)) continue
    if (vr.parent_logical_system && vr.parent_logical_system !== curLS) continue
    names.add(vr.name)
  }
  for (const rId of form.value.router_ids) {
    const r = routers.value.find((x) => x.id === rId)
    if (r) {
      for (const vrName of parseJSONArr(r.available_vrs_json)) {
        if (vrName) names.add(vrName)
      }
    }
  }
  if (form.value.routing_instance) {
    names.add(form.value.routing_instance)
  }
  return Array.from(names)
})

function onLogicalSystemChange() {
  const curVR = form.value.routing_instance
  if (!curVR) return
  const vrDef = routingInstances.value.find((v) => v.name === curVR)
  if (vrDef && vrDef.parent_logical_system && vrDef.parent_logical_system !== form.value.logical_system) {
    form.value.routing_instance = ''
  }
}

const rtbhOptions = computed(() => communities.value.filter((c) => c.category === 'rtbh' && c.enabled))
const importCommunities = computed(() => communities.value.filter((c) => c.category !== 'rtbh' && c.enabled))

async function loadAll() {
  const [p, r, ls, vr, c, comm, prof] = await Promise.all([
    apiRequest<any[]>('/peers'),
    apiRequest<any[]>('/routers'),
    apiRequest<any[]>('/logical-systems'),
    apiRequest<any[]>('/routing-instances'),
    apiRequest<any[]>('/customers'),
    apiRequest<any[]>('/communities'),
    apiRequest<any[]>('/product-profiles'),
  ])
  peers.value = p || []
  routers.value = r || []
  logicalSystems.value = ls || []
  routingInstances.value = vr || []
  customers.value = c || []
  communities.value = comm || []
  profiles.value = prof || []
}

function applyProductProfile(profileId: number | null) {
  form.value.product_profile_id = profileId
  if (!profileId) return
  const prof = profiles.value.find((p) => p.id === profileId)
  if (!prof) return
  form.value.logical_system = prof.default_logical_system || ''
  form.value.routing_instance = prof.default_routing_instance || ''
  form.value.dest_tag = prof.dest_tag || ''
  form.value.community_ids = parseJSONArr(prof.default_community_ids_json)
  if (prof.rtbh_community_id) {
    const rc = communities.value.find((c) => c.id === prof.rtbh_community_id)
    if (rc) form.value.rtbh_community_name = rc.policy_name
  }
}

function openNewPeerWizard() {
  editingPeerId.value = null
  wizardStep.value = 1
  previewData.value = null
  sessionStackMode.value = 'v4'
  form.value = {
    customer_id: customers.value[0]?.id || 0,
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
  const savedComms = parseJSONArr(p.selected_communities_json)
  form.value = {
    customer_id: p.customer_id,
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

async function openVault(p: any, tab: 'config' | 'logs' = 'config') {
  activePeer.value = p
  vaultTab.value = tab
  showVaultModal.value = true
  if (tab === 'logs') {
    await loadPeerLogs(p.id)
  }
}

async function loadPeerLogs(peerId: number) {
  peerLogs.value = (await apiRequest<any[]>(`/peers/${peerId}/logs?limit=150`)) || []
}

async function copyText(text: string) {
  await navigator.clipboard.writeText(text || '')
  notify('Junos configuration copied to clipboard.', 'success')
}

function downloadConfig(p: any) {
  const blob = new Blob([p.saved_bgp_config_text || ''], { type: 'text/plain;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = `${p.bgp_group_name}.junos.set.conf`
  a.click()
  URL.revokeObjectURL(url)
}

async function deletePeer(id: number) {
  if (!confirm('Delete this BGP Peer binding and archived config?')) return
  try {
    await apiRequest(`/peers/${id}`, { method: 'DELETE' })
    notify('Peer deleted.', 'success')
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
  <div style="display: flex; flex-direction: column; gap: 18px">
    <div style="display: flex; justify-content: space-between; align-items: center; flex-wrap: wrap; gap: 12px">
      <div>
        <h2 style="margin: 0; font-size: 20px">BGP Peer Templates &amp; Configuration Vault</h2>
        <p style="margin: 4px 0 0; color: var(--text-muted); font-size: 13px">
          Generate, preview, copy, and archive hardened Junos BGP Peer <code>set</code> templates on the Web UI — BGP Peer configurations are never pushed directly to routers
        </p>
      </div>
      <button v-if="canWrite" class="btn btn-primary btn-sm" @click="openNewPeerWizard">
        <Plus :size="14" />
        <span>New BGP Peer Template</span>
      </button>
    </div>

    <!-- FILTER BAR -->
    <div class="card" style="display: flex; gap: 10px; flex-wrap: wrap; align-items: center; padding: 14px 18px">
      <input
        v-model="searchKeyword"
        class="input"
        style="max-width: 220px"
        placeholder="Search customer, IP, PL..."
      />
      <select v-model.number="filterRouterId" class="select" style="width: auto">
        <option :value="0">All Routers</option>
        <option v-for="r in routers" :key="r.id" :value="r.id">
          {{ r.site_code ? `${r.site_code} · ` : '' }}{{ r.name }}
        </option>
      </select>
      <select v-model="filterLSYS" class="select mono" style="width: auto">
        <option value="__ALL__">All Logical-Systems</option>
        <option value="">Global (Root)</option>
        <option v-for="ls in filterLSYSOptions" :key="ls" :value="ls">{{ ls }}</option>
      </select>
      <select v-model="filterVR" class="select mono" style="width: auto">
        <option value="__ALL__">All Routing-Instances</option>
        <option value="">Main Table (inet.0)</option>
        <option v-for="vr in filterVROptions" :key="vr" :value="vr">{{ vr }}</option>
      </select>
      <select v-model="filterSyncMode" class="select" style="width: auto">
        <option value="">All Sync Modes</option>
        <option value="observe_only">observe_only</option>
        <option value="manual_approve">manual_approve</option>
        <option value="auto_apply">auto_apply</option>
      </select>
      <select v-model="filterSyncStatus" class="select" style="width: auto">
        <option value="">All Statuses</option>
        <option value="in_sync">in_sync</option>
        <option value="drifted">drifted</option>
        <option value="pending_approval">pending_approval</option>
        <option value="error">error</option>
      </select>
      <button class="btn btn-sm" @click="loadAll">
        <RefreshCw :size="13" />
        <span>Refresh</span>
      </button>
    </div>

    <!-- PEERS TABLE -->
    <div class="card">
      <table class="data-table">
        <thead>
          <tr>
            <th>Customer</th>
            <th>Target Router</th>
            <th>LSYS / VR</th>
            <th>Neighbor IP</th>
            <th>Target Prefix-List</th>
            <th>Sync Mode</th>
            <th>Sync Status</th>
            <th>Actions</th>
          </tr>
        </thead>
        <tbody>
          <tr v-if="!filteredPeers.length">
            <td colspan="8" style="text-align: center; padding: 28px; color: var(--text-muted)">
              No BGP Peers match the current filters.
            </td>
          </tr>
          <tr v-for="p in filteredPeers" :key="p.id">
            <td>
              <strong class="mono">{{ p.customer_code }}</strong>
              <div class="mono" style="font-size: 11.5px; color: var(--text-muted)">AS{{ p.customer_asn }}</div>
            </td>
            <td class="mono">
              <template v-if="p.router_id">
                <span v-if="p.site_code" class="badge badge-neutral" style="margin-right: 4px">{{ p.site_code }}</span>
                {{ p.router_name }}
              </template>
              <span v-else class="badge badge-neutral">Template Only</span>
            </td>
            <td class="mono" style="font-size: 12px">
              <div>LS: {{ p.logical_system || 'Global' }}</div>
              <div>VR: {{ p.routing_instance || 'inet.0' }}</div>
            </td>
            <td class="mono">
              {{ p.neighbor_ip }}
              <span class="badge badge-neutral">IPv{{ p.address_family }}</span>
            </td>
            <td class="mono" style="font-size: 12px">{{ p.prefix_list_name }}</td>
            <td><span class="badge badge-neutral">{{ p.sync_mode }}</span></td>
            <td>
              <span v-if="!p.router_id" class="badge badge-neutral">template_only</span>
              <span v-else class="badge" :class="syncBadgeClass(p.sync_status)">{{ p.sync_status }}</span>
            </td>
            <td>
              <div style="display: flex; gap: 6px; flex-wrap: wrap">
                <button class="btn btn-sm" title="View Archived BGP Config & Logs" @click="openVault(p, 'config')">
                  <FileCode2 :size="13" />
                  <span>BGP Config</span>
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
                  class="btn btn-sm"
                  title="Router Oxidized History"
                  @click="router.push({ path: '/router-history', query: { peer_id: p.id } })"
                >
                  <History :size="13" />
                </button>
                <button v-if="canWrite" class="btn btn-sm" @click="openEditPeer(p)">Edit</button>
                <button v-if="canWrite" class="btn btn-danger btn-sm" @click="deletePeer(p.id)">
                  <Trash2 :size="13" />
                </button>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- 4-STEP PEER TURN-UP WIZARD -->
    <div v-if="showWizard" class="modal-backdrop" @click.self="showWizard = false">
      <div class="modal-panel wide">
        <div class="modal-header">
          <div>
            <strong>{{ editingPeerId ? 'Edit BGP Peer & Re-Render Config' : '4-Step BGP Peer Turn-Up Wizard' }}</strong>
          </div>
          <div style="display: flex; gap: 8px; align-items: center">
            <div class="tabs">
              <button type="button" class="tab-btn" :class="{ active: wizardStep === 1 }" @click="wizardStep = 1">
                1. Router &amp; Customer
              </button>
              <button type="button" class="tab-btn" :class="{ active: wizardStep === 2 }" @click="wizardStep = 2">
                2. LSYS / VR &amp; Session
              </button>
              <button type="button" class="tab-btn" :class="{ active: wizardStep === 3 }" @click="wizardStep = 3">
                3. Communities
              </button>
              <button type="button" class="tab-btn" :class="{ active: wizardStep === 4 }" @click="generatePreview">
                4. Preview &amp; Save
              </button>
            </div>
            <button class="btn btn-sm" @click="showWizard = false">Close</button>
          </div>
        </div>

        <div class="modal-body" style="display: flex; flex-direction: column; gap: 16px">
          <!-- STEP 1 -->
          <div v-if="wizardStep === 1" style="display: flex; flex-direction: column; gap: 16px">
            <div class="form-field">
              <label>Select Downstream Customer *</label>
              <select v-model.number="form.customer_id" class="select">
                <option v-for="c in customers" :key="c.id" :value="c.id">
                  {{ c.customer_code }} — {{ c.customer_name }} ({{
                    c.asn_v6 && c.asn_v6 !== c.asn ? `v4 AS${c.asn} / v6 AS${c.asn_v6}` : `AS${c.asn}`
                  }}
                  · {{ c.as_set_v4 || `AS${c.asn}` }}{{
                    c.as_set_v6 && c.as_set_v6 !== c.as_set_v4 ? ` / ${c.as_set_v6}` : ''
                  }})
                </option>
              </select>
            </div>

            <div class="form-field">
              <label style="display: flex; justify-content: space-between; align-items: center; gap: 8px">
                <span>
                  Select Target Border Router(s) (Optional — leave unchecked for Web-only template generation, or bind router(s) for future prefix-list sync)
                </span>
                <button
                  type="button"
                  class="btn btn-sm"
                  style="padding: 2px 8px; font-size: 11.5px"
                  @click="showWizard = false; router.push('/routers')"
                >
                  + Manage Routers
                </button>
              </label>
              <div v-if="!routers.length" class="card" style="padding: 14px; font-size: 12.5px; color: var(--text-muted)">
                No border routers registered yet — you can proceed directly to Step 2 to generate and save BGP Peer templates in the Web UI.
              </div>
              <div v-else style="display: grid; grid-template-columns: repeat(auto-fill, minmax(320px, 1fr)); gap: 10px">
                <label
                  v-for="r in routers"
                  :key="r.id"
                  class="card"
                  style="padding: 12px; display: flex; gap: 10px; align-items: flex-start; cursor: pointer"
                >
                  <input v-if="!editingPeerId" v-model="form.router_ids" type="checkbox" :value="r.id" />
                  <input
                    v-else
                    type="radio"
                    :checked="form.router_ids[0] === r.id"
                    @change="form.router_ids = [r.id]"
                  />
                  <div>
                    <div>
                      <span v-if="r.site_code" class="badge badge-info" style="margin-right: 6px">{{ r.site_code }}</span>
                      <strong class="mono">{{ r.name }}</strong>
                    </div>
                    <div style="font-size: 12px; color: var(--text-muted); margin-top: 3px">
                      IPT: {{ r.ipt_summary || 'Standard border router' }}
                    </div>
                  </div>
                </label>
              </div>
            </div>
          </div>

          <!-- STEP 2 -->
          <div v-if="wizardStep === 2" style="display: flex; flex-direction: column; gap: 14px">
            <div class="form-grid">
              <div class="form-field">
                <label style="display: flex; justify-content: space-between; align-items: center; gap: 6px">
                  <span>Apply IPT Product Profile Preset (Optional Quick Fill)</span>
                  <button
                    type="button"
                    class="btn btn-sm"
                    style="padding: 1px 7px; font-size: 11px"
                    @click="showWizard = false; router.push('/product-profiles')"
                  >
                    + Manage Profiles
                  </button>
                </label>
                <select
                  :value="form.product_profile_id || ''"
                  class="select"
                  @change="applyProductProfile(($event.target as HTMLSelectElement).value ? Number(($event.target as HTMLSelectElement).value) : null)"
                >
                  <option value="">-- Custom Selection --</option>
                  <option v-for="prof in profiles" :key="prof.id" :value="prof.id">
                    {{ prof.code }} — {{ prof.display_name }}
                  </option>
                </select>
              </div>
              <div class="form-field">
                <label>{{ editingPeerId ? 'Address Family' : 'Session Stack Mode (IPv4 / IPv6 / Dual-Stack)' }}</label>
                <select
                  v-if="!editingPeerId"
                  v-model="sessionStackMode"
                  class="select"
                  @change="onSessionStackModeChange"
                >
                  <option value="v4">IPv4 Unicast Only (inet)</option>
                  <option value="v6">IPv6 Unicast Only (inet6)</option>
                  <option value="dual">Dual-Stack: Both IPv4 + IPv6 Peers (Shared AS-SET)</option>
                </select>
                <select v-else v-model.number="form.address_family" class="select">
                  <option :value="4">IPv4 Unicast (inet)</option>
                  <option :value="6">IPv6 Unicast (inet6)</option>
                </select>
              </div>
              <div class="form-field">
                <label style="display: flex; justify-content: space-between; align-items: center; gap: 6px">
                  <span>Select Logical-System</span>
                  <button
                    type="button"
                    class="btn btn-sm"
                    style="padding: 1px 7px; font-size: 11px"
                    @click="showWizard = false; router.push('/logical-systems')"
                  >
                    + Manage Logical-Systems
                  </button>
                </label>
                <select v-model="form.logical_system" class="select mono" @change="onLogicalSystemChange">
                  <option value="">Global / Root (No Logical-System)</option>
                  <option v-for="lsName in selectableLSYSOptions" :key="lsName" :value="lsName">
                    {{ lsName }}
                  </option>
                </select>
              </div>
              <div class="form-field">
                <label style="display: flex; justify-content: space-between; align-items: center; gap: 6px">
                  <span>Select Routing-Instance</span>
                  <button
                    type="button"
                    class="btn btn-sm"
                    style="padding: 1px 7px; font-size: 11px"
                    @click="showWizard = false; router.push('/routing-instances')"
                  >
                    + Manage Routing-Instances
                  </button>
                </label>
                <select v-model="form.routing_instance" class="select mono">
                  <option value="">Main Routing Table (inet.0 / inet6.0 — None)</option>
                  <option v-for="vrName in selectableVROptions" :key="vrName" :value="vrName">
                    {{ vrName }}
                  </option>
                </select>
              </div>
            </div>

            <div class="form-grid">
              <div class="form-field">
                <label>{{ form.dual_stack ? 'IPv4 Neighbor IP Address *' : form.address_family === 6 ? 'IPv6 Neighbor IP Address *' : 'Neighbor IP Address *' }}</label>
                <input
                  v-model="form.neighbor_ip"
                  class="input mono"
                  :placeholder="form.address_family === 6 && !form.dual_stack ? '2001:db8:ffff::2' : '192.0.2.2'"
                  required
                />
              </div>
              <div class="form-field">
                <label>{{ form.dual_stack ? 'Local IPv4 Interface CIDR' : 'Local Interface CIDR' }}</label>
                <input
                  v-model="form.local_ip_cidr"
                  class="input mono"
                  :placeholder="form.address_family === 6 && !form.dual_stack ? '2001:db8:ffff::1/127' : '192.0.2.1/31'"
                />
              </div>
              <template v-if="form.dual_stack">
                <div class="form-field">
                  <label>IPv6 Neighbor IP Address *</label>
                  <input v-model="form.neighbor_ip_v6" class="input mono" placeholder="2001:db8:ffff::2" required />
                </div>
                <div class="form-field">
                  <label>Local IPv6 Interface CIDR</label>
                  <input v-model="form.local_ip_cidr_v6" class="input mono" placeholder="2001:db8:ffff::1/127" />
                </div>
              </template>
              <div class="form-field">
                <label>Interface Name (IFD)</label>
                <input v-model="form.interface_name" class="input mono" placeholder="ae0" />
              </div>
              <div class="form-field">
                <label>Sub-Interface Unit / VLAN ID</label>
                <input v-model.number="form.vlan_unit" type="number" class="input mono" placeholder="100" />
              </div>
              <div class="form-field">
                <label>Outbound Export Route Mode</label>
                <select v-model="form.export_route_mode" class="select">
                  <option value="full">Full Table (/8-/24 or /16-/48)</option>
                  <option value="default_only">Default Route Only (0.0.0.0/0 or ::/0)</option>
                  <option value="full_and_default">Full Table + Default Route</option>
                </select>
              </div>
              <div class="form-field">
                <label>Prefix-List Sync Policy (Subsequent PL-* Only)</label>
                <select v-model="form.sync_mode" class="select">
                  <option value="observe_only">1. observe_only (Web Template &amp; Diff Only — No Router Push)</option>
                  <option value="manual_approve">2. manual_approve (Confirm Before Pushing PL-*)</option>
                  <option value="auto_apply">3. auto_apply (Autonomous PL-* Sync Only)</option>
                </select>
              </div>
              <div class="form-field">
                <label>{{ form.dual_stack ? 'IPv4 BGP Prefix-Limit (0 = Auto 1.5x v4 IRR)' : 'BGP Prefix-Limit Max (0 = Auto 1.5x IRR)' }}</label>
                <input v-model.number="form.bgp_prefix_limit" type="number" class="input mono" />
              </div>
              <div v-if="form.dual_stack" class="form-field">
                <label>IPv6 BGP Prefix-Limit (0 = Auto 1.5x v6 IRR)</label>
                <input v-model.number="form.bgp_prefix_limit_v6" type="number" class="input mono" />
              </div>
              <div class="form-field">
                <label>Optional BGP MD5 Password</label>
                <input v-model="form.md5_key" type="password" class="input mono" placeholder="Encrypted via AES-256-GCM" />
              </div>
            </div>

            <div class="form-grid">
              <div class="form-field">
                <label>{{ form.dual_stack ? 'Custom IPv4 Prefix-List Name (Blank = Auto)' : 'Custom Prefix-List Name (Blank = Auto Standard Name)' }}</label>
                <input v-model="form.prefix_list_name" class="input mono" placeholder="Auto-generated" />
              </div>
              <div class="form-field">
                <label>{{ form.dual_stack ? 'Custom IPv4 BGP Group Name (Blank = Auto)' : 'Custom BGP Group Name (Blank = Auto)' }}</label>
                <input v-model="form.bgp_group_name" class="input mono" placeholder="Auto-generated" />
              </div>
              <template v-if="form.dual_stack">
                <div class="form-field">
                  <label>Custom IPv6 Prefix-List Name (Blank = Auto -V6)</label>
                  <input v-model="form.prefix_list_name_v6" class="input mono" placeholder="Auto-generated (-V6)" />
                </div>
                <div class="form-field">
                  <label>Custom IPv6 BGP Group Name (Blank = Auto -V6)</label>
                  <input v-model="form.bgp_group_name_v6" class="input mono" placeholder="Auto-generated (-V6)" />
                </div>
              </template>
            </div>
          </div>

          <!-- STEP 3 -->
          <div v-if="wizardStep === 3" style="display: flex; flex-direction: column; gap: 14px">
            <div class="form-field" style="max-width: 360px">
              <label>RTBH Blackhole Community *</label>
              <select v-model="form.rtbh_community_name" class="select mono">
                <option v-for="rc in rtbhOptions" :key="rc.id" :value="rc.policy_name">
                  {{ rc.policy_name }} ({{ rc.community_value }})
                </option>
              </select>
            </div>

            <div class="form-field">
              <label style="display: flex; justify-content: space-between; align-items: center; gap: 8px">
                <span>Point-and-Click Inbound BGP Communities (`then community + &lt;NAME&gt;`)</span>
                <button
                  type="button"
                  class="btn btn-sm"
                  style="padding: 2px 8px; font-size: 11.5px"
                  @click="showWizard = false; router.push('/communities')"
                >
                  + Manage BGP Communities
                </button>
              </label>
              <div style="display: grid; grid-template-columns: repeat(auto-fill, minmax(290px, 1fr)); gap: 10px">
                <label
                  v-for="c in importCommunities"
                  :key="c.id"
                  class="card"
                  style="padding: 10px 12px; display: flex; gap: 9px; align-items: flex-start; cursor: pointer"
                >
                  <input v-model="form.community_ids" type="checkbox" :value="c.id" />
                  <div>
                    <div class="mono" style="font-weight: 600; font-size: 12.5px">{{ c.policy_name }}</div>
                    <div style="font-size: 11.5px; color: var(--text-muted)">
                      {{ c.community_value }} · {{ c.description }}
                    </div>
                  </div>
                </label>
              </div>
            </div>
          </div>

          <!-- STEP 4 -->
          <div v-if="wizardStep === 4" style="display: flex; flex-direction: column; gap: 12px">
            <div
              style="
                padding: 10px 14px;
                border-radius: 8px;
                background: var(--accent-soft);
                color: var(--text-primary);
                font-size: 12.5px;
              "
            >
              <strong>Web Template Display Only:</strong> Generating or saving a BGP Peer only displays and archives this Junos
              <code>set</code> template on the Web UI for operator copy/paste — BGP Peer, interface, and policy configurations are
              <strong>never</strong> pushed directly to routers.
            </div>

            <div style="display: flex; justify-content: space-between; align-items: center; flex-wrap: wrap; gap: 10px">
              <div style="display: flex; gap: 10px; align-items: center; flex-wrap: wrap">
                <span class="badge badge-info mono">
                  {{ form.dual_stack ? 'IPv4 IRR Prefixes' : 'IRR Prefixes Loaded' }}: {{ previewData?.irr_prefix_count ?? 0 }}
                </span>
                <span class="badge badge-success mono">
                  {{ form.dual_stack ? 'IPv4 Limit' : 'Recommended Limit' }}: {{ previewData?.recommended_prefix_limit ?? 100 }}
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
              <div style="display: flex; gap: 8px; flex-wrap: wrap">
                <label style="display: flex; align-items: center; gap: 6px; font-size: 12.5px">
                  <input v-model="form.refresh_irr_first" type="checkbox" />
                  <span>Query live bgpq4 on render</span>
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

            <pre class="code-block" style="max-height: 400px; overflow-y: auto">{{
              previewData?.rendered_config_text || 'Rendering Junos configuration...'
            }}</pre>
          </div>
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
            Next Step →
          </button>
          <button
            v-if="wizardStep === 3"
            type="button"
            class="btn btn-primary"
            :disabled="previewLoading"
            @click="generatePreview"
          >
            <Eye :size="14" />
            <span>{{ previewLoading ? 'Rendering...' : 'Render Junos Template →' }}</span>
          </button>
          <button v-if="wizardStep === 4" type="button" class="btn btn-success" @click="submitPeerWizard">
            Save Template to Vault
          </button>
        </div>
      </div>
    </div>

    <!-- ARCHIVED BGP CONFIG VAULT & LOGS MODAL -->
    <div v-if="showVaultModal && activePeer" class="modal-backdrop" @click.self="showVaultModal = false">
      <div class="modal-panel wide">
        <div class="modal-header">
          <div>
            <strong>{{ activePeer.customer_code }} — {{ activePeer.bgp_group_name }}</strong>
            <span class="mono" style="margin-left: 10px; font-size: 12px; color: var(--text-muted)">
              {{ activePeer.router_name }} ({{ activePeer.logical_system || 'Global' }})
            </span>
          </div>
          <div style="display: flex; gap: 8px; align-items: center">
            <div class="tabs">
              <button class="tab-btn" :class="{ active: vaultTab === 'config' }" @click="vaultTab = 'config'">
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
            <button class="btn btn-sm" @click="showVaultModal = false">Close</button>
          </div>
        </div>

        <div class="modal-body">
          <div v-if="vaultTab === 'config'" style="display: flex; flex-direction: column; gap: 12px">
            <div style="display: flex; justify-content: space-between; align-items: center">
              <span style="font-size: 12.5px; color: var(--text-muted)">
                Permanently archived Junos <code>set</code> turn-up configuration for this Peer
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
              activePeer.saved_bgp_config_text
            }}</pre>
          </div>

          <div v-else>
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
                <tr v-if="!peerLogs.length">
                  <td colspan="5" style="text-align: center; padding: 24px; color: var(--text-muted)">
                    No peer-sync.log entries recorded for this Peer yet.
                  </td>
                </tr>
                <tr v-for="(entry, idx) in peerLogs" :key="idx">
                  <td class="mono" style="font-size: 12px">{{ entry.time }}</td>
                  <td class="mono" style="font-size: 12px">{{ entry.trace_id }}</td>
                  <td><span class="badge badge-info">{{ entry.msg }}</span></td>
                  <td class="mono" style="font-size: 12px">{{ entry.pl_name }}</td>
                  <td>{{ entry.detail || entry.error || '-' }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
