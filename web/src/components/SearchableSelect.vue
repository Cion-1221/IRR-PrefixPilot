<!-- // Copyright (c) 2026 Alan <alan.xiao@cionsiu.com> -->
<!-- // SPDX-License-Identifier: AGPL-3.0-only -->
<script setup lang="ts">
// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import { Check, ChevronDown, Search, X } from 'lucide-vue-next'

export interface SelectOptionItem {
  value: string | number
  label: string
  sublabel?: string
  keywords?: string
}

const props = withDefaults(
  defineProps<{
    modelValue: string | number | null
    options: SelectOptionItem[]
    placeholder?: string
    searchPlaceholder?: string
    size?: 'default' | 'sm'
    minWidth?: string
    mono?: boolean
    disabled?: boolean
    maxRenderItems?: number
  }>(),
  {
    placeholder: 'Select option...',
    searchPlaceholder: 'Search by code, name, ASN, IP...',
    size: 'default',
    minWidth: '210px',
    mono: false,
    disabled: false,
    maxRenderItems: 150,
  }
)

const emit = defineEmits<{
  (e: 'update:modelValue', value: any): void
  (e: 'change', value: any): void
}>()

const rootRef = ref<HTMLElement | null>(null)
const popoverRef = ref<HTMLElement | null>(null)
const searchInputRef = ref<HTMLInputElement | null>(null)
const isOpen = ref(false)
const query = ref('')
const popoverStyle = ref<Record<string, string>>({})

const selectedOption = computed(() => props.options.find((o) => o.value === props.modelValue) || null)

const filteredOptions = computed(() => {
  const kw = query.value.trim().toLowerCase()
  if (!kw) return props.options
  return props.options.filter((o) => {
    const hay = `${o.label} ${o.sublabel || ''} ${o.keywords || ''}`.toLowerCase()
    return hay.includes(kw)
  })
})

const renderedOptions = computed(() => filteredOptions.value.slice(0, props.maxRenderItems))
const hiddenCount = computed(() => Math.max(0, filteredOptions.value.length - renderedOptions.value.length))

function updatePopoverPosition() {
  if (!rootRef.value) return
  const rect = rootRef.value.getBoundingClientRect()
  const spaceBelow = window.innerHeight - rect.bottom
  const estimatedHeight = 310
  const width = Math.max(rect.width, 260)
  const left = Math.min(rect.left, Math.max(8, window.innerWidth - width - 12))

  if (spaceBelow < estimatedHeight && rect.top > spaceBelow) {
    popoverStyle.value = {
      position: 'fixed',
      left: `${left}px`,
      width: `${width}px`,
      bottom: `${window.innerHeight - rect.top + 5}px`,
      top: 'auto',
      zIndex: '2500',
    }
  } else {
    popoverStyle.value = {
      position: 'fixed',
      left: `${left}px`,
      width: `${width}px`,
      top: `${rect.bottom + 5}px`,
      bottom: 'auto',
      zIndex: '2500',
    }
  }
}

async function toggleOpen() {
  if (props.disabled) return
  isOpen.value = !isOpen.value
  if (isOpen.value) {
    query.value = ''
    updatePopoverPosition()
    await nextTick()
    searchInputRef.value?.focus()
  }
}

function selectOption(opt: SelectOptionItem) {
  emit('update:modelValue', opt.value)
  emit('change', opt.value)
  isOpen.value = false
  query.value = ''
}

function handleEnterKey() {
  if (renderedOptions.value.length > 0) {
    selectOption(renderedOptions.value[0])
  }
}

function handleDocMouseDown(ev: MouseEvent) {
  if (!isOpen.value) return
  const target = ev.target as Node | null
  if (
    target &&
    !rootRef.value?.contains(target) &&
    !popoverRef.value?.contains(target)
  ) {
    isOpen.value = false
  }
}

function handleKeyDown(ev: KeyboardEvent) {
  if (ev.key === 'Escape' && isOpen.value) {
    isOpen.value = false
  }
}

function handleViewportChange() {
  if (isOpen.value) {
    updatePopoverPosition()
  }
}

onMounted(() => {
  document.addEventListener('mousedown', handleDocMouseDown)
  document.addEventListener('keydown', handleKeyDown)
  window.addEventListener('resize', handleViewportChange)
  window.addEventListener('scroll', handleViewportChange, true)
})

onBeforeUnmount(() => {
  document.removeEventListener('mousedown', handleDocMouseDown)
  document.removeEventListener('keydown', handleKeyDown)
  window.removeEventListener('resize', handleViewportChange)
  window.removeEventListener('scroll', handleViewportChange, true)
})
</script>

<template>
  <div ref="rootRef" class="sselect-wrap" :style="{ minWidth }">
    <button
      type="button"
      class="sselect-trigger"
      :class="{
        'sselect-sm': size === 'sm',
        mono: mono,
        'is-open': isOpen,
      }"
      :disabled="disabled"
      @click="toggleOpen"
    >
      <span class="sselect-trigger-text" :class="{ 'is-placeholder': !selectedOption }">
        {{ selectedOption ? selectedOption.label : placeholder }}
      </span>
      <ChevronDown :size="14" class="sselect-chevron" />
    </button>

    <Teleport to="body">
      <div v-if="isOpen" ref="popoverRef" class="sselect-popover" :style="popoverStyle">
        <div class="sselect-search-row">
          <Search :size="13" style="color: var(--text-muted); flex-shrink: 0" />
          <input
            ref="searchInputRef"
            v-model="query"
            type="text"
            class="sselect-search-input"
            :placeholder="searchPlaceholder"
            @keydown.enter.prevent="handleEnterKey"
          />
          <button
            v-if="query"
            type="button"
            class="sselect-clear-btn"
            title="Clear search"
            @click="query = ''; searchInputRef?.focus()"
          >
            <X :size="12" />
          </button>
        </div>

        <div class="sselect-list">
          <div v-if="!renderedOptions.length" class="sselect-empty">
            No matching options for "{{ query }}"
          </div>
          <button
            v-for="opt in renderedOptions"
            :key="String(opt.value)"
            type="button"
            class="sselect-option"
            :class="{ 'is-selected': opt.value === modelValue, mono: mono }"
            @click="selectOption(opt)"
          >
            <div style="min-width: 0; flex: 1">
              <div class="sselect-opt-label">{{ opt.label }}</div>
              <div v-if="opt.sublabel" class="sselect-opt-sub">{{ opt.sublabel }}</div>
            </div>
            <Check v-if="opt.value === modelValue" :size="14" style="color: var(--accent); flex-shrink: 0" />
          </button>
          <div v-if="hiddenCount > 0" class="sselect-more-hint">
            +{{ hiddenCount }} more matches &mdash; type keywords above to narrow results
          </div>
        </div>
      </div>
    </Teleport>
  </div>
</template>
