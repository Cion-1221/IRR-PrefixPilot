// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

import { ref } from 'vue'
import { apiRequest } from '../api/client'

const systemTimezone = ref<string>('Asia/Hong_Kong')
let loadedOnce = false

export function useTimezone() {
  function setSystemTimezone(tz?: string | null) {
    const trimmed = (tz || '').trim()
    if (!trimmed) return
    try {
      new Intl.DateTimeFormat('en-US', { timeZone: trimmed })
      systemTimezone.value = trimmed
      loadedOnce = true
    } catch {
      // Retain previous valid IANA timezone if unrecognized
    }
  }

  async function ensureTimezoneLoaded(force = false) {
    if (loadedOnce && !force) return
    try {
      const res = await apiRequest<{ settings: any[]; scheduler?: any }>('/settings')
      const tz =
        res?.scheduler?.timezone ||
        (res?.settings || []).find((x: any) => x.setting_key === 'sync_timezone')?.setting_value
      if (tz) {
        setSystemTimezone(tz)
      }
    } catch {
      // Ignore if called prior to authentication
    }
  }

  function formatDateTime(ts?: string | number | Date | null): string {
    if (!ts) return 'Never'
    const d = ts instanceof Date ? ts : new Date(ts)
    if (Number.isNaN(d.getTime())) return String(ts)

    const tz = systemTimezone.value || 'UTC'
    try {
      const parts = new Intl.DateTimeFormat('en-CA', {
        timeZone: tz,
        year: 'numeric',
        month: '2-digit',
        day: '2-digit',
        hour: '2-digit',
        minute: '2-digit',
        second: '2-digit',
        hour12: false,
        timeZoneName: 'shortOffset',
      }).formatToParts(d)

      const get = (type: string) => parts.find((p) => p.type === type)?.value || ''
      const yr = get('year')
      const mo = get('month')
      const da = get('day')
      let hr = get('hour')
      if (hr === '24') hr = '00'
      const mi = get('minute')
      const se = get('second')
      const offset = get('timeZoneName').replace('GMT', 'UTC')

      return offset ? `${yr}-${mo}-${da} ${hr}:${mi}:${se} (${offset})` : `${yr}-${mo}-${da} ${hr}:${mi}:${se}`
    } catch {
      return d.toISOString()
    }
  }

  return {
    systemTimezone,
    setSystemTimezone,
    ensureTimezoneLoaded,
    formatDateTime,
  }
}
