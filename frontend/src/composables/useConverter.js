import { ref, reactive, computed, watch } from 'vue'
import JSZip from 'jszip'

const API_BASE = '/api'
const STORAGE_KEY = 'audio-converter:options:v2'

export const AUDIO_EXTENSIONS = ['mp3', 'wav', 'ogg', 'flac', 'm4a', 'wma', 'aac', 'gsm', 'raw', 'opus', 'aiff', 'aif']

// Fallbacks used until /api/config answers (and if it never does).
const defaultPrefixes = [
    { prefix: 'aa_', label: 'auto_attendant', targetDb: -6, description: 'Auto Attendant' },
    { prefix: 'mbx_', label: 'mailbox_greeting', targetDb: -6, description: 'Mailbox Greeting' },
    { prefix: 'moh_', label: 'hold_music', targetDb: -20, description: 'Hold Music' },
    { prefix: 'bicom_', label: 'bicom_greeting', targetDb: -12, description: 'Bicom Greeting' },
    { prefix: 'yealink_', label: 'yealink_ringtone', targetDb: -6, description: 'Yealink Ringtone' },
]

const defaultFormats = [
    { id: 'wav-pcm', label: 'Standard WAV (8kHz, 16-bit PCM)', sampleRate: 8000 },
    { id: 'wav-ulaw', label: 'G.711 µ-law WAV (8kHz)', sampleRate: 8000 },
    { id: 'wav-alaw', label: 'G.711 A-law WAV (8kHz)', sampleRate: 8000 },
    { id: 'g722', label: 'G.722 (16kHz)', sampleRate: 16000 },
]

const defaultOptions = {
    format: 'wav-pcm',
    normalize: true,
    targetDb: -6,
    bandpass: false,
    bandpassLow: 300,
    bandpassHigh: 3400,
    appendTimestamp: true,
    stripSpecialChars: false,
}

function loadSavedOptions() {
    try {
        const saved = JSON.parse(localStorage.getItem(STORAGE_KEY) || '{}')
        return { ...defaultOptions, ...saved }
    } catch {
        return { ...defaultOptions }
    }
}

function timestamp(d = new Date()) {
    const p = (n) => String(n).padStart(2, '0')
    return `${d.getFullYear()}${p(d.getMonth() + 1)}${p(d.getDate())}-${p(d.getHours())}${p(d.getMinutes())}${p(d.getSeconds())}`
}

function extOf(name) {
    const i = name.lastIndexOf('.')
    return i === -1 ? '' : name.slice(i + 1).toLowerCase()
}

export function useConverter() {
    const files = ref([])
    const notices = ref([]) // { id, kind: 'warn' | 'error', text }
    const showCelebration = ref(false)
    const maxUploadMB = ref(200)
    const formats = ref(defaultFormats)
    const prefixes = ref(defaultPrefixes)
    const options = reactive(loadSavedOptions())

    watch(options, (v) => {
        try { localStorage.setItem(STORAGE_KEY, JSON.stringify(v)) } catch { /* private mode */ }
    }, { deep: true })

    // ---------- Derived state ----------
    const isProcessing = computed(() => files.value.some(f => f.status === 'converting'))
    const doneFiles = computed(() => files.value.filter(f => f.status === 'done'))
    const errorFiles = computed(() => files.value.filter(f => f.status === 'error'))
    const pendingFiles = computed(() => files.value.filter(f => f.status === 'pending'))
    const staleFiles = computed(() => doneFiles.value.filter(f => f.settingsKey !== settingsKeyFor(f)))
    const toConvert = computed(() => [...pendingFiles.value, ...errorFiles.value, ...staleFiles.value])

    const overallProgress = computed(() => {
        const active = files.value.filter(f => f.batch && f.batch === currentBatch.value)
        if (!active.length) return 0
        const sum = active.reduce((acc, f) => {
            if (f.status === 'done' || f.status === 'error') return acc + 100
            if (f.status === 'converting') return acc + (f.stage === 'processing' ? 90 : f.progress * 0.9)
            return acc
        }, 0)
        return Math.round(sum / active.length)
    })
    const currentBatch = ref(0)

    // ---------- Presets ----------
    function detectPrefix(filename) {
        const lower = filename.toLowerCase()
        return prefixes.value.find(p => lower.startsWith(p.prefix)) || null
    }

    /** The preset that will apply to a file: manual override, else filename prefix, else none (custom level). */
    function effectivePreset(f) {
        if (f.presetOverride === 'custom') return null
        if (f.presetOverride) return prefixes.value.find(p => p.prefix === f.presetOverride) || null
        return f.detected
    }

    function targetFor(f) {
        const p = effectivePreset(f)
        return p ? p.targetDb : options.targetDb
    }

    /** Everything that affects the converted audio for a file; used to flag outdated results. */
    function settingsKeyFor(f) {
        return JSON.stringify([
            options.format, options.normalize, options.normalize ? targetFor(f) : null,
            options.bandpass, options.bandpass ? [options.bandpassLow, options.bandpassHigh] : null,
        ])
    }

    function outputNameFor(f) {
        let base = f.name.replace(/\.[^.]+$/, '')
        const strip = (f.presetOverride && f.presetOverride !== 'custom') ? f.presetOverride : f.detected?.prefix
        if (strip && base.toLowerCase().startsWith(strip)) base = base.slice(strip.length)
        if (options.stripSpecialChars) base = base.replace(/[^a-zA-Z0-9]/g, '') || 'audio'
        return options.appendTimestamp ? `${base}_c-${timestamp()}.wav` : `${base}.wav`
    }

    function setFilePreset(id, value) {
        const f = files.value.find(x => x.id === id)
        if (f) f.presetOverride = value || null
    }

    // ---------- Adding / removing ----------
    function notify(kind, text) {
        const id = crypto.randomUUID()
        notices.value = [...notices.value, { id, kind, text }]
        setTimeout(() => dismissNotice(id), 8000)
    }
    function dismissNotice(id) {
        notices.value = notices.value.filter(n => n.id !== id)
    }

    function makeEntry(file) {
        return {
            id: crypto.randomUUID(),
            file,
            name: file.name,
            size: file.size,
            detected: detectPrefix(file.name),
            presetOverride: null,
            status: 'pending', // pending | converting | done | error
            stage: '', // uploading | processing
            progress: 0,
            error: '',
            resultBlob: null,
            resultUrl: null,
            sourceUrl: null,
            resultFilename: '',
            settingsKey: null,
            audioStats: null,
            batch: 0,
            xhr: null,
        }
    }

    async function addFiles(fileList) {
        const incoming = []
        const skipped = []
        const tooBig = []
        const limit = maxUploadMB.value * 1024 * 1024

        for (const file of Array.from(fileList)) {
            const ext = extOf(file.name)
            if (ext === 'zip') {
                try {
                    incoming.push(...await filesFromZip(file, skipped))
                } catch {
                    notify('error', `Couldn't open ${file.name} — is it a valid ZIP?`)
                }
            } else if (AUDIO_EXTENSIONS.includes(ext)) {
                incoming.push(file)
            } else {
                skipped.push(file.name)
            }
        }

        const existing = new Set(files.value.map(f => `${f.name}:${f.size}`))
        const fresh = []
        let dupes = 0
        for (const file of incoming) {
            const key = `${file.name}:${file.size}`
            if (existing.has(key)) { dupes++; continue }
            if (file.size > limit) { tooBig.push(file.name); continue }
            existing.add(key)
            fresh.push(makeEntry(file))
        }
        files.value = [...files.value, ...fresh]

        if (skipped.length) notify('warn', `Skipped ${skipped.length} non-audio file${skipped.length > 1 ? 's' : ''}: ${listNames(skipped)}`)
        if (tooBig.length) notify('warn', `Over the ${maxUploadMB.value} MB limit: ${listNames(tooBig)}`)
        if (dupes) notify('warn', `${dupes} file${dupes > 1 ? 's were' : ' was'} already in the list`)
    }

    function listNames(names) {
        return names.length > 3 ? `${names.slice(0, 3).join(', ')} and ${names.length - 3} more` : names.join(', ')
    }

    async function filesFromZip(zipFile, skipped) {
        const zip = await JSZip.loadAsync(zipFile)
        const out = []
        const entries = Object.values(zip.files).filter(e => !e.dir && !e.name.includes('__MACOSX'))
        for (const entry of entries) {
            const name = entry.name.split('/').pop()
            if (!name || name.startsWith('.')) continue
            if (!AUDIO_EXTENSIONS.includes(extOf(name))) { skipped.push(name); continue }
            const blob = await entry.async('blob')
            out.push(new File([blob], name, { lastModified: entry.date?.getTime() }))
        }
        if (!out.length) notify('warn', `${zipFile.name} has no audio files in it`)
        return out
    }

    function releaseUrls(f) {
        if (f.resultUrl) URL.revokeObjectURL(f.resultUrl)
        if (f.sourceUrl) URL.revokeObjectURL(f.sourceUrl)
    }

    function removeFile(id) {
        const f = files.value.find(x => x.id === id)
        if (!f) return
        f.xhr?.abort()
        if (player.id === id) stopPlayback()
        releaseUrls(f)
        files.value = files.value.filter(x => x.id !== id)
    }

    function clearFiles() {
        stopPlayback()
        for (const f of files.value) { f.xhr?.abort(); releaseUrls(f) }
        files.value = []
    }

    // ---------- Converting ----------
    async function convertAll() {
        const queue = toConvert.value.slice()
        if (!queue.length) return
        const batch = ++currentBatch.value
        for (const f of queue) {
            f.status = 'converting'
            f.stage = 'uploading'
            f.progress = 0
            f.error = ''
            f.batch = batch
        }
        // The server caps ffmpeg concurrency itself; 4 keeps uploads flowing without hogging the connection pool.
        const workers = Array.from({ length: Math.min(4, queue.length) }, async () => {
            while (queue.length) {
                const f = queue.shift()
                if (f.status === 'converting') await convertSingleFile(f)
            }
        })
        await Promise.all(workers)
    }

    function cancelAll() {
        for (const f of files.value) {
            if (f.status === 'converting') {
                f.xhr?.abort()
                f.status = 'pending'
                f.stage = ''
                f.progress = 0
            }
        }
    }

    async function convertSingleFile(f) {
        const preset = effectivePreset(f)
        const fd = new FormData()
        fd.append('file', f.file)
        fd.append('format', options.format)
        fd.append('normalize', String(options.normalize))
        fd.append('preset', preset ? preset.prefix : 'custom')
        fd.append('target_db', String(targetFor(f)))
        fd.append('bandpass', String(options.bandpass))
        fd.append('bandpass_low', String(options.bandpassLow))
        fd.append('bandpass_high', String(options.bandpassHigh))
        const key = settingsKeyFor(f)

        try {
            const { blob, headers } = await upload(`${API_BASE}/convert`, fd, f)
            const num = (h) => { const v = headers(h); return v === null || v === '' ? null : parseFloat(v) }
            if (f.resultUrl) URL.revokeObjectURL(f.resultUrl)
            if (player.id === f.id && player.which === 'result') stopPlayback()
            f.resultBlob = blob
            f.resultUrl = null
            f.resultFilename = outputNameFor(f)
            f.settingsKey = key
            f.audioStats = {
                inputLoudness: num('X-Input-Loudness'),
                inputPeak: num('X-Input-Peak'),
                outputLoudness: num('X-Output-Loudness'),
                outputPeak: num('X-Output-Peak'),
                targetDb: num('X-Normalization-DB'),
            }
            f.status = 'done'
        } catch (err) {
            if (err.name === 'AbortError') return
            f.status = 'error'
            f.error = err.message || 'Conversion failed'
        } finally {
            f.stage = ''
            f.xhr = null
        }
    }

    function upload(url, formData, f) {
        return new Promise((resolve, reject) => {
            const xhr = new XMLHttpRequest()
            f.xhr = xhr
            xhr.open('POST', url)
            xhr.responseType = 'blob'
            xhr.upload.addEventListener('progress', (e) => {
                if (e.lengthComputable) f.progress = Math.round((e.loaded / e.total) * 100)
            })
            xhr.upload.addEventListener('load', () => { f.stage = 'processing'; f.progress = 100 })
            xhr.addEventListener('load', async () => {
                if (xhr.status >= 200 && xhr.status < 300) {
                    resolve({ blob: xhr.response, headers: (n) => xhr.getResponseHeader(n) })
                } else {
                    const text = xhr.response ? (await xhr.response.text()).trim() : ''
                    reject(new Error(text || `Server error (${xhr.status})`))
                }
            })
            xhr.addEventListener('error', () => reject(new Error("Couldn't reach the server. Check your connection and try again.")))
            xhr.addEventListener('abort', () => { const e = new Error('Cancelled'); e.name = 'AbortError'; reject(e) })
            xhr.send(formData)
        })
    }

    // ---------- Preview playback ----------
    const audio = typeof Audio !== 'undefined' ? new Audio() : null
    const player = reactive({ id: null, which: null, playing: false, time: 0, duration: 0 })
    if (audio) {
        audio.addEventListener('ended', () => { player.playing = false; player.time = 0 })
        audio.addEventListener('pause', () => { player.playing = false })
        audio.addEventListener('play', () => { player.playing = true })
        audio.addEventListener('timeupdate', () => { player.time = audio.currentTime })
        audio.addEventListener('loadedmetadata', () => { player.duration = audio.duration })
    }

    function togglePlay(id, which) {
        if (!audio) return
        const f = files.value.find(x => x.id === id)
        if (!f) return
        if (player.id === id && player.which === which) {
            player.playing ? audio.pause() : audio.play()
            return
        }
        let src
        if (which === 'result') {
            if (!f.resultBlob) return
            f.resultUrl ||= URL.createObjectURL(f.resultBlob)
            src = f.resultUrl
        } else {
            f.sourceUrl ||= URL.createObjectURL(f.file)
            src = f.sourceUrl
        }
        // Keep the playhead when A/B-switching between original and converted.
        const keepTime = player.id === id ? audio.currentTime : 0
        player.id = id
        player.which = which
        player.time = keepTime
        audio.src = src
        audio.currentTime = keepTime
        audio.play().catch(() => {
            player.playing = false
            notify('warn', `Your browser can't preview ${which === 'result' ? 'this output format' : extOf(f.name).toUpperCase() + ' files'}.`)
        })
    }

    function stopPlayback() {
        if (!audio) return
        audio.pause()
        audio.removeAttribute('src')
        Object.assign(player, { id: null, which: null, playing: false, time: 0, duration: 0 })
    }

    // ---------- Downloads ----------
    function saveBlob(blob, name) {
        const url = URL.createObjectURL(blob)
        const a = document.createElement('a')
        a.href = url
        a.download = name
        document.body.appendChild(a)
        a.click()
        a.remove()
        setTimeout(() => URL.revokeObjectURL(url), 1000)
    }

    function downloadFile(id) {
        const f = files.value.find(x => x.id === id)
        if (!f?.resultBlob) return
        saveBlob(f.resultBlob, f.resultFilename)
        triggerCelebration()
    }

    async function downloadAllAsZip() {
        const done = doneFiles.value
        if (!done.length) return
        if (done.length === 1) return downloadFile(done[0].id)
        const zip = new JSZip()
        const used = new Set()
        for (const f of done) {
            let name = f.resultFilename
            for (let n = 2; used.has(name.toLowerCase()); n++) name = f.resultFilename.replace(/\.wav$/, `_${n}.wav`)
            used.add(name.toLowerCase())
            zip.file(name, f.resultBlob)
        }
        saveBlob(await zip.generateAsync({ type: 'blob' }), `converted_audio_${timestamp()}.zip`)
        triggerCelebration()
    }

    // ---------- Easter egg ----------
    function triggerCelebration() {
        if (document.body.classList.contains('easter-egg')) showCelebration.value = true
    }
    function dismissCelebration() {
        showCelebration.value = false
    }

    // ---------- Server config ----------
    async function loadConfig() {
        try {
            const res = await fetch(`${API_BASE}/config`)
            if (!res.ok) return
            const cfg = await res.json()
            if (cfg.maxUploadMB) maxUploadMB.value = cfg.maxUploadMB
            if (cfg.formats?.length) formats.value = cfg.formats
            if (cfg.prefixes?.length) {
                prefixes.value = cfg.prefixes
                for (const f of files.value) f.detected = detectPrefix(f.name)
            }
            if (!formats.value.some(f => f.id === options.format)) options.format = 'wav-pcm'
        } catch {
            // Keep built-in defaults
        }
    }

    return {
        files, notices, options, formats, prefixes, maxUploadMB,
        isProcessing, doneFiles, errorFiles, pendingFiles, staleFiles, toConvert, overallProgress,
        player, showCelebration,
        effectivePreset, targetFor, settingsKeyFor, outputNameFor,
        addFiles, removeFile, clearFiles, setFilePreset, dismissNotice,
        convertAll, cancelAll, togglePlay, stopPlayback,
        downloadFile, downloadAllAsZip, dismissCelebration, loadConfig,
    }
}
