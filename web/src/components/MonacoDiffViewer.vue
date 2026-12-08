<!-- // Copyright (c) 2026 Alan <alan.xiao@cionsiu.com> -->
<!-- // SPDX-License-Identifier: AGPL-3.0-only -->
<script setup lang="ts">
// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import * as monaco from 'monaco-editor'
import editorWorker from 'monaco-editor/esm/vs/editor/editor.worker?worker'
import { useTheme } from '../composables/useTheme'

// Configure offline WebWorker for fast 10,000+ line prefix-list diff calculation.
const globalScope = self as unknown as {
  MonacoEnvironment?: { getWorker: () => Worker }
}
if (!globalScope.MonacoEnvironment) {
  globalScope.MonacoEnvironment = {
    getWorker() {
      return new editorWorker()
    },
  }
}

const props = withDefaults(
  defineProps<{
    originalText: string
    modifiedText: string
    originalLabel?: string
    modifiedLabel?: string
    sideBySide?: boolean
    collapseUnchanged?: boolean
    height?: string
  }>(),
  {
    originalLabel: 'Router Live Prefix-List',
    modifiedLabel: 'bgpq4 Latest Prefix-List',
    sideBySide: true,
    collapseUnchanged: true,
    height: '540px',
  }
)

const { resolvedTheme } = useTheme()
const containerRef = ref<HTMLElement | null>(null)

let diffEditor: monaco.editor.IStandaloneDiffEditor | null = null
let originalModel: monaco.editor.ITextModel | null = null
let modifiedModel: monaco.editor.ITextModel | null = null

onMounted(() => {
  if (!containerRef.value) return
  monaco.editor.setTheme(resolvedTheme.value === 'dark' ? 'vs-dark' : 'vs')

  originalModel = monaco.editor.createModel(props.originalText || '', 'plaintext')
  modifiedModel = monaco.editor.createModel(props.modifiedText || '', 'plaintext')

  diffEditor = monaco.editor.createDiffEditor(containerRef.value, {
    readOnly: true,
    automaticLayout: true,
    renderSideBySide: props.sideBySide,
    minimap: { enabled: false },
    scrollBeyondLastLine: false,
    fontSize: 12.5,
    fontFamily: "'JetBrains Mono', 'IBM Plex Mono', Consolas, monospace",
    renderOverviewRuler: true,
    hideUnchangedRegions: {
      enabled: props.collapseUnchanged,
      contextLineCount: 3,
      minimumLineCount: 6,
      revealLineCount: 20,
    },
  })

  diffEditor.setModel({
    original: originalModel,
    modified: modifiedModel,
  })
})

watch(resolvedTheme, (theme) => {
  monaco.editor.setTheme(theme === 'dark' ? 'vs-dark' : 'vs')
})

watch(
  () => [props.originalText, props.modifiedText],
  ([orig, mod]) => {
    if (originalModel && originalModel.getValue() !== (orig || '')) {
      originalModel.setValue(orig || '')
    }
    if (modifiedModel && modifiedModel.getValue() !== (mod || '')) {
      modifiedModel.setValue(mod || '')
    }
  }
)

watch(
  () => [props.sideBySide, props.collapseUnchanged],
  ([sbs, collapse]) => {
    diffEditor?.updateOptions({
      renderSideBySide: Boolean(sbs),
      hideUnchangedRegions: {
        enabled: Boolean(collapse),
        contextLineCount: 3,
        minimumLineCount: 6,
        revealLineCount: 20,
      },
    })
  }
)

onBeforeUnmount(() => {
  diffEditor?.dispose()
  originalModel?.dispose()
  modifiedModel?.dispose()
})
</script>

<template>
  <div class="diff-wrapper">
    <div v-if="sideBySide" class="diff-headers">
      <div class="diff-col-title">{{ originalLabel }}</div>
      <div class="diff-col-title">{{ modifiedLabel }}</div>
    </div>
    <div v-else class="diff-headers single">
      <div class="diff-col-title">{{ originalLabel }} → {{ modifiedLabel }}</div>
    </div>
    <div ref="containerRef" class="diff-editor-box" :style="{ height }" />
  </div>
</template>

<style scoped>
.diff-wrapper {
  border: 1px solid var(--border-subtle);
  border-radius: 8px;
  overflow: hidden;
  background: var(--bg-surface);
}
.diff-headers {
  display: grid;
  grid-template-columns: 1fr 1fr;
  background: var(--bg-elevated);
  border-bottom: 1px solid var(--border-subtle);
}
.diff-headers.single {
  grid-template-columns: 1fr;
}
.diff-col-title {
  padding: 7px 14px;
  font-size: 12px;
  font-weight: 600;
  color: var(--text-secondary);
  border-right: 1px solid var(--border-subtle);
}
.diff-col-title:last-child {
  border-right: none;
}
.diff-editor-box {
  width: 100%;
}
</style>
