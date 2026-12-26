<script setup lang="ts">
import { onUnmounted, ref, watch } from 'vue'

const emit = defineEmits<{
  (event: 'code', value: string): void
}>()

interface DetectedCode {
  rawValue: string
}
interface BarcodeDetectorInstance {
  detect(source: CanvasImageSource): Promise<DetectedCode[]>
}
interface BarcodeDetectorConstructor {
  new (options?: { formats?: string[] }): BarcodeDetectorInstance
  getSupportedFormats?: () => Promise<string[]>
}
interface NdefRecordLike {
  recordType: string
  data?: DataView | null
}
interface NdefReadingEventLike {
  message: { records: NdefRecordLike[] }
}
interface NdefReaderLike {
  scan(options?: { signal?: AbortSignal }): Promise<void>
  addEventListener(type: 'reading', listener: (event: NdefReadingEventLike) => void): void
}
interface ScannerWindow extends Window {
  BarcodeDetector?: BarcodeDetectorConstructor
  NDEFReader?: new () => NdefReaderLike
}

const isOpen = ref(false)
const manualCode = ref('')
const videoElement = ref<HTMLVideoElement | null>(null)
const cameraActive = ref(false)
const nfcActive = ref(false)
const cameraMessage = ref('')
const nfcMessage = ref('')
const scannerMessage = ref('')
let cameraStream: MediaStream | null = null
let scanTimer: ReturnType<typeof setTimeout> | null = null
let nfcAbort: AbortController | null = null
let detector: BarcodeDetectorInstance | null = null

const scannerWindow = () => window as ScannerWindow
const supportsCameraScan = () => Boolean(scannerWindow().BarcodeDetector && navigator.mediaDevices?.getUserMedia)
const supportsNfcScan = () => Boolean(scannerWindow().NDEFReader)

function openScanner() {
  isOpen.value = true
  scannerMessage.value = ''
  cameraMessage.value = ''
  nfcMessage.value = ''
}

function closeScanner() {
  isOpen.value = false
  stopCamera()
  stopNfc()
}

function emitCode(value: string) {
  const cleaned = normalizeNdefPayload(value)
  if (!cleaned) return
  closeScanner()
  emit('code', cleaned)
}

function decodeNdefRecord(record: NdefRecordLike): string {
  if (!record.data) return ''
  const bytes = new Uint8Array(record.data.buffer, record.data.byteOffset, record.data.byteLength)
  if (record.recordType === 'text' && bytes.length > 1) {
    const languageLength = bytes[0] & 0x3f
    return new TextDecoder().decode(bytes.slice(1 + languageLength)).trim()
  }
  if (record.recordType === 'url' && bytes.length > 0) {
    const prefixes = ['', 'http://www.', 'https://www.', 'http://', 'https://']
    const prefix = prefixes[bytes[0]] ?? ''
    return (prefix + new TextDecoder().decode(bytes.slice(1))).trim()
  }
  return new TextDecoder().decode(bytes).trim()
}

function normalizeNdefPayload(value: string): string {
  const cleaned = value.trim()
  if (cleaned.startsWith('DOMUS-PANTRY:')) return cleaned.slice('DOMUS-PANTRY:'.length).trim()
  try {
    const url = new URL(cleaned)
    if (url.protocol === 'domus:' && url.hostname === 'pantry') {
      return decodeURIComponent(url.pathname.replace(/^\//, ''))
    }
    const match = url.pathname.match(/\/pantry\/([^/]+)/i)
    if (match) return decodeURIComponent(match[1])
  } catch {
    // A plain NDEF text payload is a valid scan identifier.
  }
  return cleaned
}

async function startCamera() {
  const Detector = scannerWindow().BarcodeDetector
  if (!Detector || !navigator.mediaDevices?.getUserMedia) {
    cameraMessage.value = 'La scansione tramite fotocamera non è supportata da questo browser. Usa il lettore USB/Bluetooth o inserisci il codice manualmente.'
    return
  }
  stopCamera()
  try {
    cameraStream = await navigator.mediaDevices.getUserMedia({
      audio: false,
      video: { facingMode: { ideal: 'environment' } }
    })
    if (!videoElement.value) throw new Error('Anteprima fotocamera non disponibile')
    videoElement.value.srcObject = cameraStream
    await videoElement.value.play()
    const supported = await Detector.getSupportedFormats?.()
    const wanted = ['qr_code', 'ean_13', 'ean_8', 'upc_a', 'upc_e', 'code_128', 'code_39', 'itf']
    const formats = supported ? wanted.filter(format => supported.includes(format)) : wanted
    detector = new Detector({ formats })
    cameraActive.value = true
    cameraMessage.value = 'Inquadra un QR code o un codice a barre.'
    void detectFrame()
  } catch (error) {
    stopCamera()
    cameraMessage.value = error instanceof Error ? error.message : 'Impossibile avviare la fotocamera.'
  }
}

async function detectFrame() {
  if (!cameraActive.value || !detector || !videoElement.value) return
  try {
    if (videoElement.value.readyState >= HTMLMediaElement.HAVE_CURRENT_DATA) {
      const results = await detector.detect(videoElement.value)
      const value = results.find(result => result.rawValue.trim())?.rawValue
      if (value) {
        emitCode(value)
        return
      }
    }
  } catch {
    // A transient frame that cannot be decoded is not a scanner failure.
  }
  scanTimer = setTimeout(() => { void detectFrame() }, 220)
}

function stopCamera() {
  cameraActive.value = false
  if (scanTimer) clearTimeout(scanTimer)
  scanTimer = null
  detector = null
  if (cameraStream) {
    for (const track of cameraStream.getTracks()) track.stop()
    cameraStream = null
  }
  if (videoElement.value) videoElement.value.srcObject = null
}

async function startNfc() {
  const Reader = scannerWindow().NDEFReader
  if (!Reader) {
    nfcMessage.value = 'Web NFC non è disponibile. Per RFID con UID grezzo usa un lettore che digita il codice come tastiera.'
    return
  }
  stopNfc()
  try {
    const reader = new Reader()
    nfcAbort = new AbortController()
    reader.addEventListener('reading', event => {
      for (const record of event.message.records) {
        const value = normalizeNdefPayload(decodeNdefRecord(record))
        if (value) {
          emitCode(value)
          return
        }
      }
      nfcMessage.value = 'Tag NFC letto ma senza un identificativo testuale utilizzabile.'
    })
    await reader.scan({ signal: nfcAbort.signal })
    nfcActive.value = true
    nfcMessage.value = 'Avvicina un tag NFC NDEF al retro del dispositivo.'
  } catch (error) {
    nfcActive.value = false
    nfcMessage.value = error instanceof Error ? error.message : 'Impossibile avviare la lettura NFC.'
  }
}

function stopNfc() {
  nfcAbort?.abort()
  nfcAbort = null
  nfcActive.value = false
}

function submitManualCode() {
  emitCode(manualCode.value)
}

watch(isOpen, opened => {
  if (!opened) {
    stopCamera()
    stopNfc()
  }
})

onUnmounted(() => {
  stopCamera()
  stopNfc()
})
</script>

<template>
  <div class="pantry-code-scanner">
    <button class="scanner-open-button" type="button" @click="openScanner">
      <span aria-hidden="true">▦</span>
      Leggi QR / codice / RFID
    </button>

    <div v-if="isOpen" class="scanner-backdrop" role="dialog" aria-modal="true" aria-labelledby="pantry-scanner-title" @click.self="closeScanner">
      <section class="scanner-dialog">
        <header class="scanner-header">
          <div>
            <h3 id="pantry-scanner-title">Aggiungi tramite codice</h3>
            <p>Scansiona il codice del prodotto oppure usa un tag NFC o un lettore RFID esterno.</p>
          </div>
          <button type="button" class="scanner-close" aria-label="Chiudi" @click="closeScanner">×</button>
        </header>

        <div class="scanner-options">
          <div class="scanner-option">
            <h4>Fotocamera QR / barcode</h4>
            <video ref="videoElement" v-show="cameraActive" class="scanner-video" playsinline muted></video>
            <button type="button" class="scanner-action" :disabled="cameraActive" @click="startCamera">
              {{ cameraActive ? 'Scansione attiva…' : 'Avvia fotocamera' }}
            </button>
            <button v-if="cameraActive" type="button" class="scanner-secondary" @click="stopCamera">Ferma fotocamera</button>
            <p v-if="cameraMessage" class="scanner-hint" role="status">{{ cameraMessage }}</p>
          </div>

          <div class="scanner-option">
            <h4>Tag NFC / RFID NDEF</h4>
            <button type="button" class="scanner-action" :disabled="nfcActive || !supportsNfcScan()" @click="startNfc">
              {{ nfcActive ? 'In attesa del tag…' : 'Leggi tag NFC' }}
            </button>
            <button v-if="nfcActive" type="button" class="scanner-secondary" @click="stopNfc">Ferma NFC</button>
            <p v-if="nfcMessage" class="scanner-hint" role="status">{{ nfcMessage }}</p>
            <p class="scanner-hint">Il browser legge il contenuto NDEF, non l’UID radio grezzo. I lettori RFID USB/Bluetooth che inviano testo funzionano nel campo manuale qui sotto.</p>
          </div>
        </div>

        <form class="scanner-manual" @submit.prevent="submitManualCode">
          <label for="pantry-scan-code">Codice manuale o da lettore esterno</label>
          <div class="scanner-manual-row">
            <input id="pantry-scan-code" v-model="manualCode" type="text" autocomplete="off" placeholder="EAN, QR, UID RFID o DOMUS-PANTRY:…" autofocus />
            <button type="submit" class="scanner-action" :disabled="!manualCode.trim()">Usa codice</button>
          </div>
        </form>
        <p v-if="scannerMessage" class="scanner-hint" role="status">{{ scannerMessage }}</p>
      </section>
    </div>
  </div>
</template>

<style scoped>
.scanner-open-button { display: inline-flex; align-items: center; gap: .45rem; min-height: 38px; padding: .5rem .75rem; border: 1px solid var(--border-card); border-radius: var(--radius-md); background: var(--bg-surface-hover); color: var(--text-main); font-size: .78rem; font-weight: 650; cursor: pointer; }
.scanner-backdrop { position: fixed; inset: 0; z-index: 1200; display: flex; align-items: center; justify-content: center; padding: 1rem; background: rgba(0,0,0,.7); }
.scanner-dialog { width: min(100%, 680px); max-height: 90dvh; overflow: auto; padding: 1.15rem; border: 1px solid var(--border-card); border-radius: 14px; background: var(--bg-surface); color: var(--text-main); }
.scanner-header { display: flex; gap: 1rem; justify-content: space-between; align-items: flex-start; margin-bottom: 1rem; }
.scanner-header h3 { margin: 0 0 .25rem; font-size: 1.05rem; }
.scanner-header p, .scanner-hint { margin: .25rem 0 0; color: var(--text-muted); font-size: .76rem; line-height: 1.45; }
.scanner-close { width: 36px; height: 36px; border: 0; border-radius: 8px; background: var(--bg-surface-hover); color: var(--text-main); font-size: 1.4rem; cursor: pointer; }
.scanner-options { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: .85rem; }
.scanner-option { min-width: 0; padding: .85rem; border: 1px solid var(--border-card); border-radius: 10px; }
.scanner-option h4 { margin: 0 0 .6rem; font-size: .85rem; }
.scanner-video { display: block; width: 100%; max-height: 240px; margin-bottom: .6rem; border-radius: 8px; background: #090909; object-fit: cover; }
.scanner-action, .scanner-secondary { min-height: 40px; margin: .25rem .25rem .25rem 0; padding: .5rem .75rem; border: 0; border-radius: 8px; background: var(--primary); color: white; font-size: .78rem; font-weight: 650; cursor: pointer; }
.scanner-secondary { background: var(--bg-surface-hover); color: var(--text-main); border: 1px solid var(--border-card); }
.scanner-action:disabled { opacity: .5; cursor: not-allowed; }
.scanner-manual { display: grid; gap: .45rem; margin-top: 1rem; }
.scanner-manual label { font-size: .8rem; font-weight: 650; }
.scanner-manual-row { display: flex; gap: .5rem; }
.scanner-manual-row input { flex: 1; min-width: 0; min-height: 42px; padding: .6rem .7rem; border: 1px solid var(--border-card); border-radius: 8px; background: var(--bg-surface); color: var(--text-main); }
@media (max-width: 560px) { .scanner-options { grid-template-columns: 1fr; } .scanner-manual-row { flex-direction: column; } }
</style>
