<template>
  <div class="app" @dragenter.prevent="onDragEnter" @dragover.prevent @dragleave="onDragLeave" @drop.prevent="onDrop">
    <header class="topbar">
      <div class="brand">
        <svg class="brand-mark" width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true">
          <path d="M2 12h2M6 8v8M10 4v16M14 7v10M18 10v4M22 12h0" />
        </svg>
        <h1>Audio Converter</h1>
        <span class="brand-sub">Telephony-ready WAV, G.711 and G.722</span>
      </div>
      <span class="topbar-meta">Up to {{ maxUploadMB }} MB per file</span>
    </header>

    <main class="workspace">
      <section class="files-col" aria-label="Files">
        <FileList
          :files="files"
          :prefixes="prefixes"
          :player="player"
          :busy="isProcessing"
          :max-upload-m-b="maxUploadMB"
          :effective-preset="effectivePreset"
          :target-for="targetFor"
          :settings-key-for="settingsKeyFor"
          :normalize="options.normalize"
          @browse="openPicker"
          @remove="removeFile"
          @clear="clearFiles"
          @download="downloadFile"
          @play="togglePlay"
          @set-preset="setFilePreset"
        />

        <div v-if="files.length" class="actionbar">
          <div class="actionbar-status" aria-live="polite">
            <template v-if="isProcessing">
              <span class="num">{{ overallProgress }}%</span>
              <div class="bar"><div class="bar-fill" :style="{ width: overallProgress + '%' }"></div></div>
            </template>
            <span v-else class="summary">{{ summary }}</span>
          </div>
          <div class="actionbar-buttons">
            <button v-if="isProcessing" class="btn btn-secondary btn-lg" @click="cancelAll">Cancel</button>
            <button
              v-else-if="toConvert.length"
              class="btn btn-primary btn-lg"
              @click="convertAll"
            >{{ convertLabel }}</button>
            <button
              v-if="doneFiles.length && !isProcessing"
              class="btn btn-lg"
              :class="toConvert.length ? 'btn-secondary' : 'btn-primary'"
              @click="downloadAllAsZip"
            >
              <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><path d="M12 3v12M7 10l5 5 5-5M4 21h16" /></svg>
              {{ doneFiles.length > 1 ? `Download all (${doneFiles.length}) as ZIP` : 'Download' }}
            </button>
          </div>
        </div>
      </section>

      <aside class="settings-col" aria-label="Conversion settings">
        <SettingsPanel :options="options" :formats="formats" :prefixes="prefixes" :sample-name="sampleName" />
      </aside>
    </main>

    <input
      ref="picker"
      class="visually-hidden"
      type="file"
      multiple
      :accept="accept"
      tabindex="-1"
      aria-hidden="true"
      @change="onPick"
    />

    <div v-if="dragging" class="drop-overlay" aria-hidden="true">
      <div class="drop-overlay-inner">Drop to add audio files or a ZIP</div>
    </div>

    <div class="notices" role="status" aria-live="polite">
      <TransitionGroup name="notice">
        <div v-for="n in notices" :key="n.id" class="notice" :class="'notice-' + n.kind">
          <span>{{ n.text }}</span>
          <button class="icon-btn" aria-label="Dismiss" @click="dismissNotice(n.id)">
            <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M18 6 6 18M6 6l12 12" /></svg>
          </button>
        </div>
      </TransitionGroup>
    </div>

    <CelebrationOverlay v-if="showCelebration" :visible="showCelebration" @dismiss="dismissCelebration" />
  </div>
</template>

<script setup>
import { computed, onMounted, ref } from 'vue'
import FileList from './components/FileList.vue'
import SettingsPanel from './components/SettingsPanel.vue'
import CelebrationOverlay from './components/CelebrationOverlay.vue'
import { useConverter, AUDIO_EXTENSIONS } from './composables/useConverter.js'

const {
  files, notices, options, formats, prefixes, maxUploadMB,
  isProcessing, doneFiles, errorFiles, staleFiles, toConvert, overallProgress,
  player, showCelebration,
  effectivePreset, targetFor, settingsKeyFor, outputNameFor,
  addFiles, removeFile, clearFiles, setFilePreset, dismissNotice,
  convertAll, cancelAll, togglePlay,
  downloadFile, downloadAllAsZip, dismissCelebration, loadConfig,
} = useConverter()

const accept = [...AUDIO_EXTENSIONS, 'zip'].map(e => '.' + e).join(',')
const picker = ref(null)
const dragging = ref(false)
let dragDepth = 0

function openPicker() {
  picker.value?.click()
}
function onPick(e) {
  if (e.target.files.length) addFiles(e.target.files)
  e.target.value = ''
}
function onDragEnter(e) {
  if (!e.dataTransfer?.types?.includes('Files')) return
  dragDepth++
  dragging.value = true
}
function onDragLeave() {
  dragDepth = Math.max(0, dragDepth - 1)
  if (!dragDepth) dragging.value = false
}
function onDrop(e) {
  dragDepth = 0
  dragging.value = false
  if (e.dataTransfer?.files?.length) addFiles(e.dataTransfer.files)
}

const convertLabel = computed(() => {
  const n = toConvert.value.length
  const s = n === 1 ? '' : 's'
  if (doneFiles.value.length && n === staleFiles.value.length) return `Re-convert ${n} file${s}`
  if (errorFiles.value.length && n === errorFiles.value.length) return `Retry ${n} file${s}`
  return `Convert ${n} file${s}`
})

const summary = computed(() => {
  const parts = []
  const fresh = doneFiles.value.length - staleFiles.value.length
  if (fresh) parts.push(`${fresh} converted`)
  if (staleFiles.value.length) parts.push(`${staleFiles.value.length} need re-converting after settings changed`)
  if (errorFiles.value.length) parts.push(`${errorFiles.value.length} failed`)
  const pending = files.value.length - doneFiles.value.length - errorFiles.value.length
  if (pending) parts.push(`${pending} ready`)
  return parts.join(' · ')
})

const sampleName = computed(() => {
  const f = files.value[0]
  return outputNameFor(f || { name: 'aa_Main Menu (v2).mp3', detected: prefixes.value.find(p => p.prefix === 'aa_') })
})

onMounted(async () => {
  loadConfig()
  try {
    const res = await fetch('/api/session')
    if (res.ok && (await res.json()).easterEgg) document.body.classList.add('easter-egg')
  } catch { /* ignore */ }
})
</script>

<style scoped>
.app {
  min-height: 100vh;
  display: flex;
  flex-direction: column;
}

.topbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  height: 56px;
  padding: 0 24px;
  border-bottom: 1px solid var(--line);
  background: var(--bg-1);
}

.brand {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}

.brand-mark {
  color: var(--accent);
  flex-shrink: 0;
}

.brand h1 {
  font-size: 15px;
  font-weight: 650;
  letter-spacing: -0.01em;
}

.brand-sub {
  color: var(--text-3);
  font-size: 13px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.brand-sub::before {
  content: '';
  display: inline-block;
  width: 1px;
  height: 14px;
  margin: 0 10px -2px 0;
  background: var(--line-strong);
}

.topbar-meta {
  font-size: 12px;
  color: var(--text-3);
  white-space: nowrap;
}

.workspace {
  flex: 1;
  display: grid;
  grid-template-columns: minmax(0, 1fr) 340px;
  align-items: start;
  gap: 24px;
  width: 100%;
  max-width: 1240px;
  margin: 0 auto;
  padding: 24px;
}

.files-col {
  display: flex;
  flex-direction: column;
  gap: 12px;
  min-width: 0;
}

.settings-col {
  position: sticky;
  top: 24px;
}

/* Action bar sits under the list and sticks to the viewport bottom on long lists */
.actionbar {
  position: sticky;
  bottom: 16px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 10px 10px 10px 16px;
  background: var(--bg-2);
  border: 1px solid var(--line);
  border-radius: var(--radius-lg);
  box-shadow: var(--shadow-pop);
}

.actionbar-status {
  display: flex;
  align-items: center;
  gap: 12px;
  flex: 1;
  min-width: 0;
  color: var(--text-2);
  font-size: 13px;
}

.summary {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.bar {
  flex: 1;
  max-width: 280px;
  height: 4px;
  border-radius: 2px;
  background: var(--bg-3);
  overflow: hidden;
}

.bar-fill {
  height: 100%;
  background: var(--accent);
  transition: width 250ms var(--ease-out);
}

.actionbar-buttons {
  display: flex;
  gap: 8px;
}

.drop-overlay {
  position: fixed;
  inset: 0;
  z-index: 50;
  display: grid;
  place-items: center;
  padding: 24px;
  background: rgba(10, 13, 20, 0.72);
  backdrop-filter: blur(3px);
  pointer-events: none;
}

.drop-overlay-inner {
  display: grid;
  place-items: center;
  width: 100%;
  height: 100%;
  border: 2px dashed var(--accent);
  border-radius: 16px;
  font-size: 18px;
  font-weight: 600;
}

.notices {
  position: fixed;
  right: 20px;
  bottom: 20px;
  z-index: 60;
  display: grid;
  gap: 8px;
  width: min(420px, calc(100vw - 40px));
}

.notice {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 8px;
  padding: 10px 6px 10px 14px;
  background: var(--bg-3);
  border: 1px solid var(--line-strong);
  border-radius: var(--radius-md);
  box-shadow: var(--shadow-pop);
  font-size: 13px;
  line-height: 1.45;
}

.notice span {
  padding-top: 5px;
}

.notice-warn {
  border-color: rgba(232, 168, 58, 0.45);
}

.notice-error {
  border-color: rgba(240, 99, 99, 0.5);
}

.notice-enter-active,
.notice-leave-active {
  transition: opacity 200ms var(--ease-out), transform 200ms var(--ease-out);
}

.notice-enter-from,
.notice-leave-to {
  opacity: 0;
  transform: translateY(8px);
}

@media (max-width: 900px) {
  .workspace {
    grid-template-columns: 1fr;
    padding: 16px;
  }

  .settings-col {
    position: static;
  }

  .brand-sub,
  .topbar-meta {
    display: none;
  }
}

@media (max-width: 560px) {
  .actionbar {
    flex-direction: column;
    align-items: stretch;
  }

  .actionbar-buttons {
    flex-direction: column;
  }
}
</style>
