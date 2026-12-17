<template>
  <div class="settings">
    <section class="group">
      <h2 class="group-title">Output</h2>
      <label class="field">
        <span class="field-label">Format</span>
        <select v-model="options.format" class="select">
          <option v-for="f in formats" :key="f.id" :value="f.id">{{ f.label }}</option>
        </select>
      </label>
      <p class="hint">{{ formatHint }}</p>
    </section>

    <section class="group">
      <h2 class="group-title">Level</h2>
      <label class="switch-row">
        <span class="switch-text">
          <span class="switch-title">Normalize peak level</span>
          <span class="hint">One clean gain so the loudest point lands on the target. No compression.</span>
        </span>
        <input v-model="options.normalize" type="checkbox" class="switch" role="switch" aria-label="Normalize peak level" />
      </label>

      <div v-if="options.normalize" class="sub">
        <div class="field">
          <label class="field-label" for="target-db">Custom target</label>
          <div class="target-row">
            <input
              v-model.number="options.targetDb"
              type="range"
              class="range"
              min="-40"
              max="-1"
              step="0.5"
              aria-label="Custom target peak level"
            />
            <div class="db-box">
              <input
                id="target-db"
                class="input num db-input"
                type="number"
                min="-40"
                max="-1"
                step="0.5"
                :value="options.targetDb"
                @change="setTarget($event.target.value)"
              />
              <span class="db-unit">dB</span>
            </div>
          </div>
          <div class="chips" role="group" aria-label="Common levels">
            <button
              v-for="c in levelChips"
              :key="c.value"
              type="button"
              class="chip"
              :class="{ active: options.targetDb === c.value }"
              :aria-pressed="options.targetDb === c.value"
              @click="options.targetDb = c.value"
            >
              <span class="num">{{ c.value }}</span> {{ c.label }}
            </button>
          </div>
        </div>

        <details class="prefixes">
          <summary>Applies to files without a preset. Filename presets →</summary>
          <table>
            <tbody>
              <tr v-for="p in prefixes" :key="p.prefix">
                <td><code>{{ p.prefix }}</code></td>
                <td>{{ p.description }}</td>
                <td class="num">{{ p.targetDb }} dB</td>
              </tr>
            </tbody>
          </table>
          <p class="hint">Override any file's preset from its row.</p>
        </details>
      </div>
    </section>

    <section class="group">
      <h2 class="group-title">Filter</h2>
      <label class="switch-row">
        <span class="switch-text">
          <span class="switch-title">Telephone bandpass</span>
          <span class="hint">Cut rumble and hiss outside the phone voice band.</span>
        </span>
        <input v-model="options.bandpass" type="checkbox" class="switch" role="switch" aria-label="Telephone bandpass" />
      </label>
      <div v-if="options.bandpass" class="sub band">
        <label class="field">
          <span class="field-label">Low cut</span>
          <span class="unit-input">
            <input class="input num" type="number" min="20" max="2000" step="10" :value="options.bandpassLow" @change="setBand('bandpassLow', $event.target.value, 300)" />
            <span>Hz</span>
          </span>
        </label>
        <label class="field">
          <span class="field-label">High cut</span>
          <span class="unit-input">
            <input class="input num" type="number" min="1000" max="7900" step="10" :value="options.bandpassHigh" @change="setBand('bandpassHigh', $event.target.value, 3400)" />
            <span>Hz</span>
          </span>
        </label>
        <p class="hint band-hint">
          Standard telephony is 300–3400 Hz.
          <button v-if="options.bandpassLow !== 300 || options.bandpassHigh !== 3400" type="button" class="link" @click="resetBand">Reset</button>
        </p>
      </div>
    </section>

    <section class="group">
      <h2 class="group-title">File names</h2>
      <label class="switch-row">
        <span class="switch-title">Add timestamp</span>
        <input v-model="options.appendTimestamp" type="checkbox" class="switch" role="switch" aria-label="Add timestamp" />
      </label>
      <label class="switch-row">
        <span class="switch-title">Letters and numbers only</span>
        <input v-model="options.stripSpecialChars" type="checkbox" class="switch" role="switch" aria-label="Letters and numbers only" />
      </label>
      <p class="example" :title="sampleName"><span class="hint">Example</span> <span class="num">{{ sampleName }}</span></p>
    </section>
  </div>
</template>

<script setup>
import { computed } from 'vue'

const props = defineProps({
  options: { type: Object, required: true },
  formats: { type: Array, default: () => [] },
  prefixes: { type: Array, default: () => [] },
  sampleName: { type: String, default: '' },
})

const formatHints = {
  'wav-pcm': 'Plays almost everywhere. Best default for PBX prompts, Bicom and Yealink ringtones.',
  'wav-ulaw': 'G.711 µ-law, used in North America and Japan. Smallest files, no transcoding on the PBX.',
  'wav-alaw': 'G.711 A-law, used in Europe and most other regions.',
  g722: 'Wideband (HD voice) at 16 kHz. Only use it if your phones and trunks support G.722.',
}
const formatHint = computed(() => formatHints[props.options.format] || '')

const levelChips = computed(() => {
  const named = { '-6': 'Voice', '-12': 'Bicom', '-20': 'Hold music' }
  const values = [...new Set([-6, -12, -20, ...props.prefixes.map(p => p.targetDb)])].sort((a, b) => b - a)
  return values.map(v => ({ value: v, label: named[v] || '' }))
})

function setTarget(raw) {
  const v = parseFloat(raw)
  props.options.targetDb = Number.isNaN(v) ? -6 : Math.max(-40, Math.min(-1, Math.round(v * 2) / 2))
}

function setBand(key, raw, fallback) {
  const v = parseFloat(raw)
  props.options[key] = Number.isNaN(v) ? fallback : Math.max(20, Math.min(7900, v))
  if (props.options.bandpassLow >= props.options.bandpassHigh) resetBand()
}

function resetBand() {
  props.options.bandpassLow = 300
  props.options.bandpassHigh = 3400
}
</script>

<style scoped>
.settings {
  background: var(--bg-2);
  border: 1px solid var(--line);
  border-radius: var(--radius-lg);
}

.group {
  display: grid;
  gap: 12px;
  padding: 16px;
  border-bottom: 1px solid var(--line);
}

.group:last-child {
  border-bottom: 0;
}

.group-title {
  font-size: 13px;
  font-weight: 650;
  color: var(--text-1);
}

.sub {
  display: grid;
  gap: 12px;
  padding: 12px;
  border-radius: var(--radius-md);
  background: var(--bg-1);
  border: 1px solid var(--line);
}

.target-row {
  display: flex;
  align-items: center;
  gap: 12px;
}

.range {
  flex: 1;
  min-width: 0;
  height: 20px;
  cursor: pointer;
}

.db-box,
.unit-input {
  display: flex;
  align-items: center;
  gap: 6px;
  color: var(--text-3);
  font-size: 12px;
}

.db-input {
  width: 68px;
  text-align: right;
}

.chips {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.chip {
  height: 26px;
  padding: 0 9px;
  border: 1px solid var(--line);
  border-radius: 13px;
  background: transparent;
  color: var(--text-2);
  font-size: 12px;
  cursor: pointer;
  transition: border-color 150ms var(--ease-out), color 150ms var(--ease-out), background-color 150ms var(--ease-out);
}

.chip:hover {
  border-color: var(--line-strong);
  color: var(--text-1);
}

.chip.active {
  border-color: var(--accent);
  background: var(--accent-soft);
  color: var(--text-1);
}

.prefixes summary {
  font-size: 12px;
  color: var(--text-3);
  cursor: pointer;
  list-style: none;
}

.prefixes summary::-webkit-details-marker {
  display: none;
}

.prefixes summary:hover {
  color: var(--text-2);
}

.prefixes[open] summary {
  margin-bottom: 8px;
}

table {
  width: 100%;
  border-collapse: collapse;
  font-size: 12px;
  color: var(--text-2);
}

td {
  padding: 4px 0;
  border-top: 1px solid var(--line);
}

td:last-child {
  text-align: right;
  color: var(--text-1);
}

code {
  font-family: var(--font-num);
  font-size: 11.5px;
  color: var(--text-1);
}

.band {
  grid-template-columns: 1fr 1fr;
}

.band .input {
  width: 100%;
}

.band-hint {
  grid-column: 1 / -1;
}

.link {
  border: 0;
  background: none;
  color: var(--accent);
  font-size: 12px;
  cursor: pointer;
  text-decoration: underline;
  text-underline-offset: 3px;
}

.example {
  display: flex;
  gap: 8px;
  align-items: baseline;
  min-width: 0;
  font-size: 12px;
  color: var(--text-2);
}

.example .num {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
</style>
