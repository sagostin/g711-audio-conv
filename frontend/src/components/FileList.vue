<template>
  <!-- Empty state: the whole zone is one button -->
  <button v-if="!files.length" type="button" class="dropzone" @click="$emit('browse')">
    <svg class="dropzone-icon" width="28" height="28" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" aria-hidden="true">
      <path d="M12 15V3M7 8l5-5 5 5M4 15v4a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-4" />
    </svg>
    <span class="drop-title">Drop audio files or a ZIP anywhere</span>
    <span class="drop-sub">or <span class="drop-link">browse your computer</span> · MP3, WAV, FLAC, OGG, M4A, AAC, WMA · up to {{ maxUploadMB }} MB each</span>
    <span class="drop-tip">
      Name files <code>aa_</code>, <code>mbx_</code>, <code>moh_</code>… and they pick up the right level automatically.
    </span>
  </button>

  <div v-else class="panel">
    <div class="panel-head">
      <h2 class="panel-title">{{ files.length }} file{{ files.length === 1 ? '' : 's' }}</h2>
      <div class="panel-tools">
        <button class="btn btn-ghost" :disabled="busy" @click="$emit('browse')">
          <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.25" stroke-linecap="round" aria-hidden="true"><path d="M12 5v14M5 12h14" /></svg>
          Add files
        </button>
        <button class="btn btn-ghost" :disabled="busy" @click="$emit('clear')">Clear all</button>
      </div>
    </div>

    <ul class="rows">
      <li
        v-for="f in files"
        :key="f.id"
        class="row"
        :class="['is-' + f.status, { 'is-stale': isStale(f) }]"
      >
        <span class="status" :title="statusLabel(f)">
          <span v-if="f.status === 'converting'" class="spinner"></span>
          <svg v-else-if="f.status === 'done' && !isStale(f)" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round"><path d="M20 6 9 17l-5-5" /></svg>
          <svg v-else-if="f.status === 'error'" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.25" stroke-linecap="round"><circle cx="12" cy="12" r="9" /><path d="M12 8v4.5M12 16h.01" /></svg>
          <svg v-else-if="isStale(f)" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.25" stroke-linecap="round"><path d="M3 12a9 9 0 0 1 15.5-6.2L21 8M21 3v5h-5M21 12a9 9 0 0 1-15.5 6.2L3 16M3 21v-5h5" /></svg>
          <span v-else class="dot"></span>
          <span class="visually-hidden">{{ statusLabel(f) }}</span>
        </span>

        <div class="main">
          <div class="name-line">
            <span class="file-name" :title="f.name">{{ f.name }}</span>
          </div>
          <div class="meta">
            <span class="num">{{ formatSize(f.size) }}</span>
            <label class="preset-pick">
              <span class="visually-hidden">Level preset for {{ f.name }}</span>
              <select
                class="preset-select"
                :value="f.presetOverride || ''"
                :disabled="f.status === 'converting'"
                @change="$emit('set-preset', f.id, $event.target.value)"
              >
                <option value="">{{ autoLabel(f) }}</option>
                <option v-for="p in prefixes" :key="p.prefix" :value="p.prefix">{{ p.description }} · {{ p.targetDb }} dB</option>
                <option value="custom">Custom level (sidebar)</option>
              </select>
            </label>
            <span v-if="normalize" class="target num">→ {{ targetFor(f) }} dB</span>
          </div>

          <div v-if="f.status === 'converting'" class="progress">
            <div class="progress-track">
              <div class="progress-fill" :class="{ indeterminate: f.stage === 'processing' }" :style="{ width: f.stage === 'processing' ? '100%' : f.progress + '%' }"></div>
            </div>
            <span class="progress-label">{{ f.stage === 'processing' ? 'Converting…' : `Uploading ${f.progress}%` }}</span>
          </div>

          <p v-if="f.status === 'error'" class="error-text">{{ f.error }}</p>
          <p v-else-if="isStale(f)" class="stale-text">Settings changed since this was converted.</p>
        </div>

        <div v-if="f.status === 'done' && f.audioStats" class="levels" :title="levelsTitle(f)">
          <span class="lv-label">Peak</span>
          <span class="num lv-in">{{ fmt(f.audioStats.inputPeak) }}</span>
          <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.25" stroke-linecap="round" aria-hidden="true"><path d="M5 12h14M13 6l6 6-6 6" /></svg>
          <span class="num lv-out" :class="hitClass(f)">{{ fmt(f.audioStats.outputPeak) }}</span>
          <span class="lv-unit">dB</span>
        </div>

        <div class="actions">
          <button
            class="icon-btn play"
            :class="{ active: isPlaying(f, 'source') }"
            :aria-label="(isPlaying(f, 'source') ? 'Pause' : 'Play') + ' original'"
            :title="(isPlaying(f, 'source') ? 'Pause' : 'Play') + ' original'"
            @click="$emit('play', f.id, 'source')"
          >
            <span class="play-tag">IN</span>
            <svg v-if="isPlaying(f, 'source')" width="12" height="12" viewBox="0 0 24 24" fill="currentColor"><rect x="6" y="5" width="4" height="14" rx="1" /><rect x="14" y="5" width="4" height="14" rx="1" /></svg>
            <svg v-else width="12" height="12" viewBox="0 0 24 24" fill="currentColor"><path d="M7 4.5v15l12-7.5z" /></svg>
          </button>
          <button
            class="icon-btn play"
            :class="{ active: isPlaying(f, 'result') }"
            :disabled="f.status !== 'done'"
            :aria-label="(isPlaying(f, 'result') ? 'Pause' : 'Play') + ' converted'"
            :title="f.status === 'done' ? (isPlaying(f, 'result') ? 'Pause' : 'Play') + ' converted — hear it as callers will' : 'Convert to preview'"
            @click="$emit('play', f.id, 'result')"
          >
            <span class="play-tag">OUT</span>
            <svg v-if="isPlaying(f, 'result')" width="12" height="12" viewBox="0 0 24 24" fill="currentColor"><rect x="6" y="5" width="4" height="14" rx="1" /><rect x="14" y="5" width="4" height="14" rx="1" /></svg>
            <svg v-else width="12" height="12" viewBox="0 0 24 24" fill="currentColor"><path d="M7 4.5v15l12-7.5z" /></svg>
          </button>
          <button
            class="icon-btn"
            :disabled="f.status !== 'done'"
            :aria-label="'Download ' + (f.resultFilename || 'converted file')"
            :title="f.status === 'done' ? 'Download ' + f.resultFilename : 'Not converted yet'"
            @click="$emit('download', f.id)"
          >
            <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M12 3v12M7 10l5 5 5-5M4 21h16" /></svg>
          </button>
          <button class="icon-btn remove" :aria-label="'Remove ' + f.name" title="Remove" @click="$emit('remove', f.id)">
            <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M18 6 6 18M6 6l12 12" /></svg>
          </button>
        </div>

        <div v-if="player.id === f.id && player.duration" class="playhead" aria-hidden="true">
          <div class="playhead-fill" :style="{ width: (player.time / player.duration) * 100 + '%' }"></div>
        </div>
      </li>
    </ul>
  </div>
</template>

<script setup>
const props = defineProps({
  files: { type: Array, required: true },
  prefixes: { type: Array, default: () => [] },
  player: { type: Object, required: true },
  busy: { type: Boolean, default: false },
  maxUploadMB: { type: Number, default: 200 },
  normalize: { type: Boolean, default: true },
  effectivePreset: { type: Function, required: true },
  targetFor: { type: Function, required: true },
  settingsKeyFor: { type: Function, required: true },
})

defineEmits(['browse', 'remove', 'clear', 'download', 'play', 'set-preset'])

function isStale(f) {
  return f.status === 'done' && f.settingsKey !== props.settingsKeyFor(f)
}

function isPlaying(f, which) {
  return props.player.id === f.id && props.player.which === which && props.player.playing
}

function autoLabel(f) {
  return f.detected ? `Auto: ${f.detected.description}` : 'Auto: custom level'
}

function statusLabel(f) {
  if (isStale(f)) return 'Out of date'
  return { pending: 'Ready', converting: 'Converting', done: 'Converted', error: 'Failed' }[f.status]
}

function fmt(v) {
  return v === null || v === undefined || Number.isNaN(v) ? '—' : v.toFixed(1).replace('-', '−')
}

function hitClass(f) {
  const { outputPeak, targetDb } = f.audioStats
  if (targetDb === null || outputPeak === null) return ''
  return Math.abs(outputPeak - targetDb) <= 1 ? 'hit' : 'miss'
}

function levelsTitle(f) {
  const s = f.audioStats
  const lines = [`Peak in ${fmt(s.inputPeak)} dB → out ${fmt(s.outputPeak)} dB`]
  if (s.targetDb !== null) lines.push(`Target ${fmt(s.targetDb)} dB`)
  if (s.inputLoudness !== null) lines.push(`Loudness ${fmt(s.inputLoudness)} → ${fmt(s.outputLoudness)} LUFS`)
  return lines.join('\n')
}

function formatSize(bytes) {
  if (bytes < 1024) return bytes + ' B'
  if (bytes < 1024 * 1024) return (bytes / 1024).toFixed(0) + ' KB'
  return (bytes / (1024 * 1024)).toFixed(1) + ' MB'
}
</script>

<style scoped>
.dropzone {
  display: grid;
  justify-items: center;
  gap: 8px;
  width: 100%;
  padding: 72px 24px;
  border: 1.5px dashed var(--line-strong);
  border-radius: var(--radius-lg);
  background: var(--bg-2);
  text-align: center;
  cursor: pointer;
  transition: border-color 150ms var(--ease-out), background-color 150ms var(--ease-out);
}

.dropzone:hover {
  border-color: var(--accent);
  background: #172036;
}

.dropzone-icon {
  color: var(--accent);
  margin-bottom: 6px;
}

.drop-title {
  font-size: 17px;
  font-weight: 600;
}

.drop-sub {
  font-size: 13px;
  color: var(--text-2);
}

.drop-link {
  color: var(--accent);
  text-decoration: underline;
  text-underline-offset: 3px;
}

.drop-tip {
  max-width: 44ch;
  margin-top: 14px;
  font-size: 12px;
  color: var(--text-3);
}

code {
  font-family: var(--font-num);
  font-size: 11.5px;
  padding: 1px 5px;
  border-radius: 4px;
  background: var(--bg-3);
  color: var(--text-2);
}

.panel {
  background: var(--bg-2);
  border: 1px solid var(--line);
  border-radius: var(--radius-lg);
  overflow: hidden;
}

.panel-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 10px 10px 10px 16px;
  border-bottom: 1px solid var(--line);
}

.panel-title {
  font-size: 14px;
  font-weight: 600;
}

.panel-tools {
  display: flex;
  gap: 4px;
}

.rows {
  list-style: none;
}

.row {
  position: relative;
  display: grid;
  grid-template-columns: 20px minmax(0, 1fr) auto auto;
  align-items: center;
  gap: 4px 14px;
  padding: 12px 10px 12px 16px;
  border-bottom: 1px solid var(--line);
  transition: background-color 150ms var(--ease-out);
}

.row:last-child {
  border-bottom: 0;
}

.row:hover {
  background: rgba(255, 255, 255, 0.015);
}

.status {
  display: grid;
  place-items: center;
  width: 20px;
  height: 20px;
  color: var(--text-3);
  align-self: start;
  margin-top: 1px;
}

.is-converting .status {
  color: var(--accent);
}

.is-done .status {
  color: var(--ok);
}

.is-error .status {
  color: var(--bad);
}

.is-stale .status {
  color: var(--warn);
}

.dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  border: 1.5px solid currentColor;
}

.main {
  min-width: 0;
  display: grid;
  gap: 3px;
}

.file-name {
  display: block;
  font-size: 14px;
  font-weight: 550;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.meta {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px 10px;
  font-size: 12px;
  color: var(--text-3);
}

.preset-select {
  appearance: none;
  max-width: 100%;
  height: 24px;
  padding: 0 24px 0 8px;
  border: 1px solid var(--line);
  border-radius: var(--radius-sm);
  background: var(--bg-0) url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='10' height='10' viewBox='0 0 24 24' fill='none' stroke='%237a849a' stroke-width='3' stroke-linecap='round'%3E%3Cpolyline points='6 9 12 15 18 9'/%3E%3C/svg%3E") no-repeat right 8px center;
  color: var(--text-2);
  font-size: 12px;
  cursor: pointer;
}

.preset-select:hover:not(:disabled) {
  border-color: var(--line-strong);
  color: var(--text-1);
}

.preset-select:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

.target {
  color: var(--text-2);
}

.progress {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-top: 4px;
}

.progress-track {
  flex: 1;
  max-width: 240px;
  height: 3px;
  border-radius: 2px;
  background: var(--bg-3);
  overflow: hidden;
}

.progress-fill {
  height: 100%;
  background: var(--accent);
  transition: width 200ms var(--ease-out);
}

.progress-fill.indeterminate {
  background: linear-gradient(90deg, transparent, var(--accent), transparent);
  background-size: 50% 100%;
  background-repeat: no-repeat;
  animation: sweep 1.1s linear infinite;
}

@keyframes sweep {
  from {
    background-position: -100% 0;
  }

  to {
    background-position: 200% 0;
  }
}

.progress-label {
  font-size: 12px;
  color: var(--accent);
}

.error-text {
  margin-top: 2px;
  font-size: 12.5px;
  color: var(--bad);
  line-height: 1.45;
  white-space: pre-wrap;
  word-break: break-word;
  max-height: 7.5em;
  overflow: auto;
}

.stale-text {
  font-size: 12px;
  color: var(--warn);
}

.levels {
  display: flex;
  align-items: baseline;
  gap: 6px;
  padding: 4px 10px;
  border-radius: var(--radius-sm);
  background: var(--bg-0);
  color: var(--text-3);
  font-size: 12px;
  cursor: help;
}

.levels svg {
  align-self: center;
}

.lv-label {
  font-size: 11px;
}

.lv-in {
  color: var(--text-2);
}

.lv-out {
  color: var(--text-1);
  font-weight: 600;
}

.lv-out.hit {
  color: var(--ok);
}

.lv-out.miss {
  color: var(--warn);
}

.is-stale .lv-out {
  color: var(--text-2);
}

.actions {
  display: flex;
  align-items: center;
  gap: 2px;
}

.play {
  width: auto;
  padding: 0 7px;
  gap: 4px;
}

.play-tag {
  font-size: 9.5px;
  font-weight: 700;
  letter-spacing: 0.04em;
}

.play.active {
  background: var(--accent-soft);
  color: var(--accent);
}

.remove:hover:not(:disabled) {
  color: var(--bad);
  background: var(--bad-soft);
}

.playhead {
  position: absolute;
  left: 0;
  right: 0;
  bottom: -1px;
  height: 2px;
  z-index: 1;
}

.playhead-fill {
  height: 100%;
  background: var(--accent);
  transition: width 250ms linear;
}

@media (max-width: 720px) {
  .row {
    grid-template-columns: 20px minmax(0, 1fr);
    padding-right: 12px;
  }

  .levels,
  .actions {
    grid-column: 2;
    justify-self: start;
  }

  .actions {
    margin-left: -6px;
  }
}
</style>
