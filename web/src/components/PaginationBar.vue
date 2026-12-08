<!-- // Copyright (c) 2026 Alan <alan.xiao@cionsiu.com> -->
<!-- // SPDX-License-Identifier: AGPL-3.0-only -->
<script setup lang="ts">
// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

import { computed, ref, watch } from 'vue'
import { ChevronLeft, ChevronRight, ChevronsLeft, ChevronsRight } from 'lucide-vue-next'

const props = withDefaults(
  defineProps<{
    page: number
    pageSize: number
    totalItems: number
    pageSizes?: number[]
    itemLabel?: string
  }>(),
  {
    pageSizes: () => [10, 20, 50, 100],
    itemLabel: 'records',
  }
)

const emit = defineEmits<{
  (e: 'update:page', value: number): void
  (e: 'update:pageSize', value: number): void
}>()

const jumpInput = ref('')

const totalPages = computed(() => Math.max(1, Math.ceil(props.totalItems / Math.max(1, props.pageSize))))

const rangeStart = computed(() => {
  if (props.totalItems === 0) return 0
  return (props.page - 1) * props.pageSize + 1
})

const rangeEnd = computed(() => {
  if (props.totalItems === 0) return 0
  return Math.min(props.totalItems, props.page * props.pageSize)
})

watch(
  () => [props.totalItems, props.pageSize],
  () => {
    const maxP = totalPages.value
    if (props.page > maxP) {
      emit('update:page', maxP)
    } else if (props.page < 1) {
      emit('update:page', 1)
    }
  },
  { immediate: true }
)

const visiblePages = computed<(number | '...')[]>(() => {
  const total = totalPages.value
  const cur = props.page
  if (total <= 7) {
    return Array.from({ length: total }, (_, i) => i + 1)
  }
  const pages: (number | '...')[] = [1]
  const left = Math.max(2, cur - 1)
  const right = Math.min(total - 1, cur + 1)
  if (left > 2) pages.push('...')
  for (let p = left; p <= right; p++) {
    pages.push(p)
  }
  if (right < total - 1) pages.push('...')
  pages.push(total)
  return pages
})

function goToPage(p: number) {
  const clamped = Math.min(totalPages.value, Math.max(1, p))
  if (clamped !== props.page) {
    emit('update:page', clamped)
  }
}

function onPageSizeChange(ev: Event) {
  const nextSize = Number((ev.target as HTMLSelectElement).value) || 20
  emit('update:pageSize', nextSize)
  emit('update:page', 1)
}

function submitJump() {
  const parsed = Number(jumpInput.value)
  if (Number.isFinite(parsed) && parsed >= 1) {
    goToPage(Math.floor(parsed))
  }
  jumpInput.value = ''
}
</script>

<template>
  <div class="pagination-bar">
    <div class="pagination-meta">
      <span>
        Showing <strong>{{ rangeStart }}&ndash;{{ rangeEnd }}</strong> of <strong>{{ totalItems }}</strong>
        {{ itemLabel }}
      </span>
      <label class="pagination-size">
        <span>Rows:</span>
        <select :value="pageSize" class="select select-sm" style="width: auto; min-height: 28px; padding: 2px 8px" @change="onPageSizeChange">
          <option v-for="sz in pageSizes" :key="sz" :value="sz">{{ sz }} / page</option>
        </select>
      </label>
    </div>

    <div class="pagination-controls">
      <button
        type="button"
        class="btn btn-icon btn-xs"
        title="First Page"
        :disabled="page <= 1"
        @click="goToPage(1)"
      >
        <ChevronsLeft :size="14" />
      </button>
      <button
        type="button"
        class="btn btn-icon btn-xs"
        title="Previous Page"
        :disabled="page <= 1"
        @click="goToPage(page - 1)"
      >
        <ChevronLeft :size="14" />
      </button>

      <template v-for="(item, idx) in visiblePages" :key="idx">
        <span v-if="item === '...'" class="pagination-ellipsis">&hellip;</span>
        <button
          v-else
          type="button"
          class="btn btn-xs pagination-page-btn"
          :class="{ 'btn-primary': item === page }"
          @click="goToPage(item)"
        >
          {{ item }}
        </button>
      </template>

      <button
        type="button"
        class="btn btn-icon btn-xs"
        title="Next Page"
        :disabled="page >= totalPages"
        @click="goToPage(page + 1)"
      >
        <ChevronRight :size="14" />
      </button>
      <button
        type="button"
        class="btn btn-icon btn-xs"
        title="Last Page"
        :disabled="page >= totalPages"
        @click="goToPage(totalPages)"
      >
        <ChevronsRight :size="14" />
      </button>

      <form v-if="totalPages > 7" class="pagination-jump" @submit.prevent="submitJump">
        <input
          v-model="jumpInput"
          type="number"
          min="1"
          :max="totalPages"
          class="input input-sm mono"
          placeholder="Page #"
          style="width: 72px; min-height: 28px; padding: 2px 7px"
        />
      </form>
    </div>
  </div>
</template>
