<!-- // Copyright (c) 2026 Alan <alan.xiao@cionsiu.com> -->
<script setup lang="ts">
// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>

import { onMounted, ref } from 'vue'
import { History, Plus, RefreshCw, Trash2 } from 'lucide-vue-next'
import MonacoDiffViewer from '../components/MonacoDiffViewer.vue'
import { apiRequest } from '../api/client'
import { useAuth } from '../composables/useAuth'
import { useToast } from '../composables/useToast'

const { canWrite } = useAuth()
const { notify } = useToast()

const customers = ref<any[]>([])
const busyCustId = ref<number | null>(null)
const globalMaxMaskV4 = ref<number>(24)
const globalMaxMaskV6 = ref<number>(48)

// Customer modal
const showCustModal = ref(false)
const editingCustId = ref<number | null>(null)
const custForm = ref({
  customer_code: '',
  customer_name: '',
  asn: 136038,
  asn_v6: '' as string | number,
  as_set_v4: '',
  as_set_v6: '',
  irr_server: '',
  aggregate_enabled: true,
  max_mask_v4: '' as string | number,
  max_mask_v6: '' as string | number,
  max_prefixes_v4: 2000,
  max_prefixes_v6: 2000,
  drop_guard_pct: 80,
  extra_v4_lines: '',
  extra_v6_lines: '',
  enabled: true,
  remark: '',
})

// IRR History & Diff Drawer
const showHistoryModal = ref(false)
const selectedCustomer = ref<any>(null)
const historyAF = ref<4 | 6>(4)
const revisions = ref<any[]>([])
const fromVer = ref<number>(0)
const toVer = ref<number>(0)
const diffResult = ref<any>(null)

async function loadCustomers() {
  const [custs, st] = await Promise.all([
    apiRequest<any[]>('/customers'),
    apiRequest<{ settings: any[] }>('/settings'),
  ])
  customers.value = custs || []
  const m4 = Number((st?.settings || []).find((x: any) => x.setting_key === 'irr_max_mask_v4')?.setting_value)
  const m6 = Number((st?.settings || []).find((x: any) => x.setting_key === 'irr_max_mask_v6')?.setting_value)
  globalMaxMaskV4.value = m4 >= 1 && m4 <= 32 ? m4 : 24
  globalMaxMaskV6.value = m6 >= 1 && m6 <= 128 ? m6 : 48
}

function parseLinesJSON(raw: string): string {
  try {
    const arr = JSON.parse(raw || '[]')
    return Array.isArray(arr) ? arr.join('\n') : ''
  } catch {
    return ''
  }
}

function openNewCustomer() {
  editingCustId.value = null
  custForm.value = {
    customer_code: '',
    customer_name: '',
    asn: 65001,
    asn_v6: '',
    as_set_v4: '',
    as_set_v6: '',
    irr_server: '',
    aggregate_enabled: true,
    max_mask_v4: '',
    max_mask_v6: '',
    max_prefixes_v4: 2000,
    max_prefixes_v6: 2000,
    drop_guard_pct: 80,
    extra_v4_lines: '',
    extra_v6_lines: '',
    enabled: true,
    remark: '',
  }
  showCustModal.value = true
}

function openEditCustomer(c: any) {
  editingCustId.value = c.id
  custForm.value = {
    customer_code: c.customer_code,
    customer_name: c.customer_name,
    asn: c.asn,
    asn_v6: c.asn_v6 && c.asn_v6 > 0 ? c.asn_v6 : '',
    as_set_v4: c.as_set_v4,
    as_set_v6: c.as_set_v6,
    irr_server: c.irr_server || '',
    aggregate_enabled: c.aggregate_enabled,
    max_mask_v4: c.max_mask_v4 && c.max_mask_v4 > 0 ? c.max_mask_v4 : '',
    max_mask_v6: c.max_mask_v6 && c.max_mask_v6 > 0 ? c.max_mask_v6 : '',
    max_prefixes_v4: c.max_prefixes_v4,
    max_prefixes_v6: c.max_prefixes_v6,
    drop_guard_pct: c.drop_guard_pct,
    extra_v4_lines: parseLinesJSON(c.extra_prefixes_v4_json),
    extra_v6_lines: parseLinesJSON(c.extra_prefixes_v6_json),
    enabled: c.enabled,
    remark: c.remark,
  }
  showCustModal.value = true
}

async function saveCustomer() {
  const splitLines = (s: string) =>
    s
      .split(/\r?\n|,/)
      .map((x) => x.trim())
      .filter(Boolean)

  const parsedV6ASN = Number(custForm.value.asn_v6)
  const parsedMaskV4 = Number(custForm.value.max_mask_v4)
  const parsedMaskV6 = Number(custForm.value.max_mask_v6)
  const payload = {
    customer_code: custForm.value.customer_code,
    customer_name: custForm.value.customer_name,
    asn: Number(custForm.value.asn),
    asn_v6: Number.isFinite(parsedV6ASN) && parsedV6ASN > 0 ? parsedV6ASN : 0,
    as_set_v4: custForm.value.as_set_v4.trim(),
    as_set_v6: custForm.value.as_set_v6.trim(),
    irr_server: custForm.value.irr_server.trim(),
    aggregate_enabled: custForm.value.aggregate_enabled,
    max_mask_v4: Number.isFinite(parsedMaskV4) && parsedMaskV4 > 0 ? parsedMaskV4 : 0,
    max_mask_v6: Number.isFinite(parsedMaskV6) && parsedMaskV6 > 0 ? parsedMaskV6 : 0,
    max_prefixes_v4: Number(custForm.value.max_prefixes_v4),
    max_prefixes_v6: Number(custForm.value.max_prefixes_v6),
    drop_guard_pct: Number(custForm.value.drop_guard_pct),
    extra_prefixes_v4_json: JSON.stringify(splitLines(custForm.value.extra_v4_lines)),
    extra_prefixes_v6_json: JSON.stringify(splitLines(custForm.value.extra_v6_lines)),
    enabled: custForm.value.enabled,
    remark: custForm.value.remark,
  }

  try {
    if (editingCustId.value) {
      await apiRequest(`/customers/${editingCustId.value}`, { method: 'PUT', body: JSON.stringify(payload) })
    } else {
      await apiRequest('/customers', { method: 'POST', body: JSON.stringify(payload) })
    }
    notify('Customer saved.', 'success')
    showCustModal.value = false
    await loadCustomers()
  } catch (err: any) {
    notify(err.message, 'error')
  }
}

async function deleteCustomer(id: number) {
  if (!confirm('Delete this customer?')) return
  try {
    await apiRequest(`/customers/${id}`, { method: 'DELETE' })
    notify('Customer deleted.', 'success')
    await loadCustomers()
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
    await loadCustomers()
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

onMounted(loadCustomers)
</script>

<template>
  <div style="display: flex; flex-direction: column; gap: 18px">
    <div style="display: flex; justify-content: space-between; align-items: center">
      <div>
        <h2 style="margin: 0; font-size: 20px">Customers &amp; IRR (`bgpq4`) History</h2>
        <p style="margin: 4px 0 0; color: var(--text-muted); font-size: 13px">
          Supports single Dual-Stack ASN or separate IPv4/IPv6 ASNs, shared or independent IPv4/IPv6
          <code>AS-SET</code> objects, per-AF ceilings, and historical <code>bgpq4</code> revisions
        </p>
      </div>
      <button v-if="canWrite" class="btn btn-primary btn-sm" @click="openNewCustomer">
        <Plus :size="14" />
        <span>Add Customer</span>
      </button>
    </div>

    <div class="card">
      <table class="data-table">
        <thead>
          <tr>
            <th>Customer Code</th>
            <th>ASN</th>
            <th>IRR Query Target (v4 &amp; v6)</th>
            <th>Latest IPv4 (`bgpq4 -4`)</th>
            <th>Latest IPv6 (`bgpq4 -6`)</th>
            <th>Safeguards</th>
            <th>Status</th>
            <th>Actions</th>
          </tr>
        </thead>
        <tbody>
          <tr v-if="!customers.length">
            <td colspan="8" style="text-align: center; padding: 26px; color: var(--text-muted)">
              No customers registered yet. Click "Add Customer" to onboard a downstream BGP customer.
            </td>
          </tr>
          <tr v-for="c in customers" :key="c.id">
            <td>
              <strong class="mono">{{ c.customer_code }}</strong>
              <div style="font-size: 12px; color: var(--text-muted)">{{ c.customer_name }}</div>
            </td>
            <td class="mono">
              <template v-if="c.asn_v6 && c.asn_v6 !== c.asn">
                <div>v4: AS{{ c.asn }}</div>
                <div style="font-size: 11.5px; color: var(--text-muted)">v6: AS{{ c.asn_v6 }}</div>
              </template>
              <template v-else>
                <span>AS{{ c.asn }}</span>
                <span class="badge badge-neutral" style="margin-left: 5px">v4+v6</span>
              </template>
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
                <template v-if="getSnap(c, 4).latest_version_no === 0 && getSnap(c, 4).fetch_status === 'empty_blocked'">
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
              </template>
              <span v-else style="color: var(--text-muted)">Not queried yet</span>
            </td>
            <td>
              <template v-if="getSnap(c, 6)">
                <template v-if="getSnap(c, 6).latest_version_no === 0 && getSnap(c, 6).fetch_status === 'empty_blocked'">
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
              </template>
              <span v-else style="color: var(--text-muted)">Not queried yet</span>
            </td>
            <td class="mono" style="font-size: 12px">
              <div>v4 Max: {{ c.max_prefixes_v4 }} · v6 Max: {{ c.max_prefixes_v6 }}</div>
              <div style="color: var(--text-muted)">
                -m: /{{ c.max_mask_v4 || globalMaxMaskV4 }} &amp; /{{ c.max_mask_v6 || globalMaxMaskV6 }} · Drop:
                {{ c.drop_guard_pct }}%
              </div>
            </td>
            <td>
              <span class="badge" :class="c.enabled ? 'badge-success' : 'badge-neutral'">
                {{ c.enabled ? 'Enabled' : 'Disabled' }}
              </span>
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
                <button v-if="canWrite" class="btn btn-sm" @click="openEditCustomer(c)">Edit</button>
                <button v-if="canWrite" class="btn btn-danger btn-sm" @click="deleteCustomer(c.id)">
                  <Trash2 :size="13" />
                </button>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- MODAL: CUSTOMER UPSERT -->
    <div v-if="showCustModal" class="modal-backdrop" @click.self="showCustModal = false">
      <div class="modal-panel">
        <div class="modal-header">
          <strong>{{ editingCustId ? 'Edit Customer & IRR Policy' : 'Onboard BGP Customer' }}</strong>
          <button class="btn btn-sm" @click="showCustModal = false">Close</button>
        </div>
        <form @submit.prevent="saveCustomer">
          <div class="modal-body" style="display: flex; flex-direction: column; gap: 14px">
            <div class="form-grid">
              <div class="form-field">
                <label>Customer Short Code *</label>
                <input v-model="custForm.customer_code" class="input mono" placeholder="ALLCLOUD" required />
              </div>
              <div class="form-field">
                <label>Customer Full Name *</label>
                <input v-model="custForm.customer_name" class="input" placeholder="AllCloud Network Ltd." required />
              </div>
              <div class="form-field">
                <label>IPv4 / Primary ASN * (Covers v4+v6 if IPv6 ASN is blank)</label>
                <input v-model.number="custForm.asn" type="number" min="1" class="input mono" required />
              </div>
              <div class="form-field">
                <label>IPv6 ASN (Optional — enter only if v6 uses a different ASN)</label>
                <input
                  v-model="custForm.asn_v6"
                  type="number"
                  min="1"
                  class="input mono"
                  placeholder="Blank = same ASN as IPv4"
                />
              </div>
              <div class="form-field">
                <label>IPv4 AS-SET (Optional — blank queries AS&lt;IPv4 ASN&gt;)</label>
                <input v-model="custForm.as_set_v4" class="input mono" placeholder="e.g. AS-ALLCLOUD or APNIC::AS-ALLCLOUD" />
              </div>
              <div class="form-field">
                <label style="display: flex; justify-content: space-between; align-items: center; gap: 6px">
                  <span>IPv6 AS-SET (Optional — same as v4 if shared, or separate)</span>
                  <button
                    v-if="custForm.as_set_v4"
                    type="button"
                    class="btn btn-sm"
                    style="padding: 1px 7px; font-size: 11px"
                    @click="custForm.as_set_v6 = custForm.as_set_v4"
                  >
                    Same as IPv4
                  </button>
                </label>
                <input
                  v-model="custForm.as_set_v6"
                  class="input mono"
                  placeholder="Same AS-SET, separate v6 AS-SET, or blank"
                />
              </div>
              <div class="form-field">
                <label>Custom IRRd Server (-h Override, Optional)</label>
                <input
                  v-model="custForm.irr_server"
                  class="input mono"
                  placeholder="Blank = inherit global IRRd (or e.g. 10.20.1.50:43)"
                />
              </div>
              <div class="form-field">
                <label>IPv4 Max Mask (`bgpq4 -4 -m`, Optional 1–32)</label>
                <input
                  v-model="custForm.max_mask_v4"
                  type="number"
                  min="1"
                  max="32"
                  class="input mono"
                  :placeholder="`Blank = inherit global (-m ${globalMaxMaskV4})`"
                />
              </div>
              <div class="form-field">
                <label>IPv6 Max Mask (`bgpq4 -6 -m`, Optional 1–128)</label>
                <input
                  v-model="custForm.max_mask_v6"
                  type="number"
                  min="1"
                  max="128"
                  class="input mono"
                  :placeholder="`Blank = inherit global (-m ${globalMaxMaskV6})`"
                />
              </div>
              <div class="form-field">
                <label>Max IPv4 Prefixes Ceiling (1K–15K+ supported)</label>
                <input v-model.number="custForm.max_prefixes_v4" type="number" class="input mono" />
              </div>
              <div class="form-field">
                <label>Max IPv6 Prefixes Ceiling</label>
                <input v-model.number="custForm.max_prefixes_v6" type="number" class="input mono" />
              </div>
              <div class="form-field">
                <label>Sudden Drop Guard (%)</label>
                <input v-model.number="custForm.drop_guard_pct" type="number" min="1" max="100" class="input mono" />
              </div>
            </div>

            <div class="form-grid">
              <div class="form-field">
                <label>Static Extra IPv4 Prefixes (One CIDR per line, merged with bgpq4)</label>
                <textarea v-model="custForm.extra_v4_lines" rows="3" class="textarea mono" placeholder="203.0.113.0/24" />
              </div>
              <div class="form-field">
                <label>Static Extra IPv6 Prefixes (One CIDR per line)</label>
                <textarea v-model="custForm.extra_v6_lines" rows="3" class="textarea mono" placeholder="2001:db8::/32" />
              </div>
            </div>

            <div class="form-field">
              <label>Remark</label>
              <input v-model="custForm.remark" class="input" />
            </div>

            <div style="display: flex; gap: 20px">
              <label style="display: flex; align-items: center; gap: 6px; cursor: pointer">
                <input v-model="custForm.aggregate_enabled" type="checkbox" />
                <span>Enable <code>bgpq4 -A</code> Contiguous Subnet Aggregation</span>
              </label>
              <label style="display: flex; align-items: center; gap: 6px; cursor: pointer">
                <input v-model="custForm.enabled" type="checkbox" />
                <span>Customer Enabled</span>
              </label>
            </div>
          </div>
          <div class="modal-footer">
            <button type="button" class="btn" @click="showCustModal = false">Cancel</button>
            <button type="submit" class="btn btn-primary">Save Customer</button>
          </div>
        </form>
      </div>
    </div>

    <!-- MODAL: IRR REVISION HISTORY & DIFF -->
    <div v-if="showHistoryModal" class="modal-backdrop" @click.self="showHistoryModal = false">
      <div class="modal-panel wide">
        <div class="modal-header">
          <div>
            <strong>
              bgpq4 Revision History — {{ selectedCustomer?.customer_code }} (AS{{ selectedCustomer?.asn
              }}{{
                selectedCustomer?.asn_v6 && selectedCustomer?.asn_v6 !== selectedCustomer?.asn
                  ? ` / v6 AS${selectedCustomer.asn_v6}`
                  : ''
              }})
            </strong>
          </div>
          <div style="display: flex; gap: 8px; align-items: center">
            <div class="tabs">
              <button class="tab-btn" :class="{ active: historyAF === 4 }" @click="historyAF = 4; loadCustomerRevisions()">
                IPv4
              </button>
              <button class="tab-btn" :class="{ active: historyAF === 6 }" @click="historyAF = 6; loadCustomerRevisions()">
                IPv6
              </button>
            </div>
            <button class="btn btn-sm" @click="showHistoryModal = false">Close</button>
          </div>
        </div>
        <div class="modal-body" style="display: flex; flex-direction: column; gap: 14px">
          <div v-if="!revisions.length" style="padding: 32px; text-align: center; color: var(--text-muted)">
            No historical bgpq4 revisions recorded for IPv{{ historyAF }} yet.
          </div>
          <template v-else>
            <div style="display: flex; gap: 12px; align-items: center; flex-wrap: wrap">
              <label>Compare From:</label>
              <select v-model.number="fromVer" class="select" style="width: auto" @change="compareRevisions">
                <option v-for="r in revisions" :key="r.id" :value="r.version_no">
                  v{{ r.version_no }} ({{ r.prefix_count }} pfxs · {{ new Date(r.created_at).toLocaleString() }})
                </option>
              </select>
              <label>To:</label>
              <select v-model.number="toVer" class="select" style="width: auto" @change="compareRevisions">
                <option v-for="r in revisions" :key="r.id" :value="r.version_no">
                  v{{ r.version_no }} ({{ r.prefix_count }} pfxs · +{{ r.added_count }}/-{{ r.removed_count }})
                </option>
              </select>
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
              height="440px"
            />
          </template>
        </div>
      </div>
    </div>
  </div>
</template>
