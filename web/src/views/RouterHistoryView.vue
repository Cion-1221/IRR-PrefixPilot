<!-- // Copyright (c) 2026 Alan <alan.xiao@cionsiu.com> -->
<script setup lang="ts">
// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>

import { onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { RotateCcw } from 'lucide-vue-next'
import MonacoDiffViewer from '../components/MonacoDiffViewer.vue'
import { apiRequest } from '../api/client'
import { useAuth } from '../composables/useAuth'
import { useToast } from '../composables/useToast'

const route = useRoute()
const { canWrite } = useAuth()
const { notify } = useToast()

const peers = ref<any[]>([])
const selectedPeerId = ref<number>(0)
const revisions = ref<any[]>([])
const fromVer = ref<number>(0)
const toVer = ref<number>(0)
const diffData = ref<any>(null)
const displayMode = ref<'stanza' | 'cidr'>('stanza')
const rollingBack = ref(false)

async function loadPeers() {
  peers.value = (await apiRequest<any[]>('/peers')) || []
  const qId = Number(route.query.peer_id || 0)
  if (qId > 0) {
    selectedPeerId.value = qId
  } else if (peers.value.length > 0) {
    selectedPeerId.value = peers.value[0].id
  }
  if (selectedPeerId.value > 0) {
    await loadRevisions()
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

onMounted(loadPeers)
</script>

<template>
  <div style="display: flex; flex-direction: column; gap: 18px">
    <div style="display: flex; justify-content: space-between; align-items: center; flex-wrap: wrap; gap: 12px">
      <div>
        <h2 style="margin: 0; font-size: 20px">Router Oxidized-Style Configuration History</h2>
        <p style="margin: 4px 0 0; color: var(--text-muted); font-size: 13px">
          Track live router <code>prefix-list</code> revisions (auto-apply, manual approval, CLI external drift) and perform 1-click NETCONF rollbacks
        </p>
      </div>

      <select v-model.number="selectedPeerId" class="select" style="min-width: 340px" @change="loadRevisions">
        <option v-for="p in peers" :key="p.id" :value="p.id">
          {{ p.router_name }} ({{ p.logical_system || 'Global' }}) · {{ p.prefix_list_name }}
        </option>
      </select>
    </div>

    <div class="card">
      <div v-if="!revisions.length" style="padding: 32px; text-align: center; color: var(--text-muted)">
        No historical router revisions collected for this Peer yet. Trigger router collection or sync first.
      </div>

      <template v-else>
        <div style="display: flex; justify-content: space-between; align-items: center; flex-wrap: wrap; gap: 12px; margin-bottom: 14px">
          <div style="display: flex; gap: 10px; align-items: center; flex-wrap: wrap">
            <label>From:</label>
            <select v-model.number="fromVer" class="select" style="width: auto" @change="loadVersionDiff">
              <option v-for="r in revisions" :key="r.id" :value="r.version_no">
                v{{ r.version_no }} ({{ r.change_source }} · {{ r.prefix_count }} pfxs)
              </option>
            </select>
            <label>To:</label>
            <select v-model.number="toVer" class="select" style="width: auto" @change="loadVersionDiff">
              <option v-for="r in revisions" :key="r.id" :value="r.version_no">
                v{{ r.version_no }} ({{ r.change_source }} · {{ r.prefix_count }} pfxs)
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

        <table class="data-table" style="margin-top: 18px">
          <thead>
            <tr>
              <th>Revision</th>
              <th>Change Source</th>
              <th>Operator</th>
              <th>Prefixes</th>
              <th>Delta</th>
              <th>Archived At</th>
              <th v-if="canWrite">Rollback</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="r in revisions" :key="r.id">
              <td class="mono"><strong>v{{ r.version_no }}</strong></td>
              <td><span class="badge" :class="sourceBadge(r.change_source)">{{ r.change_source }}</span></td>
              <td class="mono">{{ r.operator }}</td>
              <td class="mono">{{ r.prefix_count }}</td>
              <td class="mono">
                <span style="color: var(--success)">+{{ r.added_count }}</span> /
                <span style="color: var(--danger)">-{{ r.removed_count }}</span>
              </td>
              <td style="font-size: 12px; color: var(--text-muted)">
                {{ new Date(r.created_at).toLocaleString() }}
              </td>
              <td v-if="canWrite">
                <button class="btn btn-sm" :disabled="rollingBack" @click="rollbackTo(r.version_no)">
                  <RotateCcw :size="13" />
                  <span>Rollback to v{{ r.version_no }}</span>
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </template>
    </div>
  </div>
</template>
