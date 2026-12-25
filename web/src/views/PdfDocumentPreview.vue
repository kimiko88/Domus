<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
const props = defineProps<{ blob: Blob }>()

type PdfModule = typeof import('pdfjs-dist/legacy/build/pdf.mjs')
type PdfLoadingTask = ReturnType<PdfModule['getDocument']>
type PdfDocument = Awaited<PdfLoadingTask['promise']>
type PdfPage = Awaited<ReturnType<PdfDocument['getPage']>>
type PdfRenderTask = ReturnType<PdfPage['render']>

interface PdfPageEntry {
  number: number
  width: number
  height: number
  page: PdfPage
}

const scrollElement = ref<HTMLDivElement | null>(null)
// PDF.js page proxies contain native JavaScript private fields. Vue's deep
// ref() would wrap them in reactive Proxy objects and break private-field
// access in methods/getters such as PDFPageProxy.render()/modifiedIds.
const pages = shallowRef<PdfPageEntry[]>([])
const loading = ref(false)
const error = ref('')
const pageElements = new Map<number, HTMLElement>()
const renderTasks = new Map<number, PdfRenderTask>()
const renderedPages = new Set<number>()

let loadingTask: PdfLoadingTask | null = null
let intersectionObserver: IntersectionObserver | null = null
let resizeObserver: ResizeObserver | null = null
let generation = 0
let lastRenderWidth = 0

function isCancellationError(reason: unknown): boolean {
  return !!reason && typeof reason === 'object' &&
    ['RenderingCancelledException', 'AbortException'].includes(String((reason as { name?: string }).name || ''))
}

function clearCurrentDocument() {
  intersectionObserver?.disconnect()
  intersectionObserver = null
  for (const task of renderTasks.values()) task.cancel()
  renderTasks.clear()
  renderedPages.clear()
  pageElements.clear()
  pages.value = []

  const previousTask = loadingTask
  loadingTask = null
  if (previousTask) void previousTask.destroy().catch(() => undefined)
}

function setPageElement(pageNumber: number, element: Element | null) {
  if (!element || element.nodeType !== 1) {
    pageElements.delete(pageNumber)
    return
  }
  const pageElement = element as HTMLElement
  pageElements.set(pageNumber, pageElement)
  if (intersectionObserver) intersectionObserver.observe(pageElement)
}

function visiblePageNumbers(): number[] {
  const root = scrollElement.value
  if (!root) return []
  const rootRect = root.getBoundingClientRect()
  return pages.value
    .filter(page => {
      const rect = pageElements.get(page.number)?.getBoundingClientRect()
      return !!rect && rect.bottom >= rootRect.top - 600 && rect.top <= rootRect.bottom + 600
    })
    .map(page => page.number)
}

async function renderPage(pageNumber: number) {
  if (renderedPages.has(pageNumber) || renderTasks.has(pageNumber)) return
  const entry = pages.value.find(page => page.number === pageNumber)
  const element = pageElements.get(pageNumber)
  const canvas = element?.querySelector('canvas')
  const root = scrollElement.value
  if (!entry || !canvas || !root) return

  const availableWidth = Math.max(1, Math.min(860, (root.clientWidth || 640) - 24))
  lastRenderWidth = availableWidth
  const scale = availableWidth / entry.width
  const viewport = entry.page.getViewport({ scale })
  const pixelRatio = Math.min(window.devicePixelRatio || 1, 2)
  canvas.width = Math.ceil(viewport.width * pixelRatio)
  canvas.height = Math.ceil(viewport.height * pixelRatio)
  // Keep the CSS canvas aspect ratio equal to the backing bitmap. A 100%
  // height inside an auto-sized article can collapse or stretch on iOS Safari.
  canvas.style.width = '100%'
  canvas.style.height = 'auto'
  canvas.style.aspectRatio = viewport.width + ' / ' + viewport.height

  // PDF.js 6.x prefers owning the canvas and creating its own 2D context.
  // Do not pass canvas and canvasContext together: canvasContext is retained
  // only for backwards compatibility and must be used with canvas: null.
  const task = entry.page.render({
    canvas,
    viewport,
    transform: pixelRatio === 1 ? undefined : [pixelRatio, 0, 0, pixelRatio, 0, 0] as [number, number, number, number, number, number],
    background: 'rgb(255, 255, 255)'
  })
  renderTasks.set(pageNumber, task)
  try {
    await task.promise
    renderedPages.add(pageNumber)
  } catch (reason) {
    if (!isCancellationError(reason)) {
      const detail = reason instanceof Error ? reason.message : String(reason)
      console.error('[Domus PDF preview] page render failed:', pageNumber, reason)
      error.value = `Errore nel rendering della pagina ${pageNumber}: ${detail.slice(0, 180)}. Puoi comunque aprire o scaricare il PDF.`
    }
  } finally {
    if (renderTasks.get(pageNumber) === task) renderTasks.delete(pageNumber)
  }
}

async function observePages() {
  // Ensure Vue has committed page refs and canvases before starting PDF.js tasks.
  await nextTick()
  const root = scrollElement.value
  if (!root) return
  intersectionObserver?.disconnect()
  if (typeof IntersectionObserver === 'undefined') {
    for (const page of pages.value) void renderPage(page.number)
    return
  }

  intersectionObserver = new IntersectionObserver(entries => {
    for (const entry of entries) {
      if (!entry.isIntersecting) continue
      const pageNumber = Number((entry.target as HTMLElement).dataset.pageNumber)
      if (Number.isInteger(pageNumber) && pageNumber > 0) void renderPage(pageNumber)
    }
  }, { root, rootMargin: '600px 0px', threshold: 0.01 })

  // Render the first pages immediately: this avoids an empty initial preview
  // while IntersectionObserver delivers its first callback (notably in iOS PWA).
  for (const page of pages.value.slice(0, 2)) void renderPage(page.number)
  for (const element of pageElements.values()) intersectionObserver.observe(element)
}

function rerenderVisiblePages() {
  const root = scrollElement.value
  if (!root) return
  const nextWidth = Math.max(1, Math.min(860, (root.clientWidth || 640) - 24))
  if (nextWidth === lastRenderWidth) return
  lastRenderWidth = nextWidth
  for (const [pageNumber, task] of renderTasks) {
    task.cancel()
    renderTasks.delete(pageNumber)
  }
  renderedPages.clear()
  if (intersectionObserver) {
    intersectionObserver.disconnect()
    void observePages()
  } else {
    for (const pageNumber of visiblePageNumbers()) void renderPage(pageNumber)
  }
}

async function loadPdf(blob: Blob) {
  const currentGeneration = ++generation
  clearCurrentDocument()
  loading.value = !!blob
  error.value = ''
  if (!blob) return

  try {
    const [pdfjs, worker] = await Promise.all([
      import('pdfjs-dist/legacy/build/pdf.mjs'),
      import('pdfjs-dist/legacy/build/pdf.worker.mjs?url')
    ])
    if (currentGeneration !== generation) return
    pdfjs.GlobalWorkerOptions.workerSrc = worker.default
    // Safari/WebKit is supported through PDF.js's legacy distribution.
    // Pass verified bytes rather than a Blob URL: the worker must not re-fetch
    // a temporary URL, which is unreliable in some installed iOS PWAs.
    const data = new Uint8Array(await blob.arrayBuffer())
    if (currentGeneration !== generation) return
    const task = pdfjs.getDocument({
      data,
      useWasm: false,
      isOffscreenCanvasSupported: false,
      isImageDecoderSupported: false
    })
    loadingTask = task
    const document = await task.promise
    if (currentGeneration !== generation) return

    const pageEntries: PdfPageEntry[] = []
    for (let pageNumber = 1; pageNumber <= document.numPages; pageNumber += 1) {
      const page = await document.getPage(pageNumber)
      if (currentGeneration !== generation) return
      const viewport = page.getViewport({ scale: 1 })
      pageEntries.push({
        number: pageNumber,
        width: viewport.width,
        height: viewport.height,
        page
      })
    }

    pages.value = pageEntries
    // The template keeps page canvases behind v-if="loading"; release that
    // branch before waiting for Vue to mount the page elements and render them.
    loading.value = false
    await nextTick()
    if (currentGeneration === generation) await observePages()
  } catch (reason) {
    if (currentGeneration === generation && !isCancellationError(reason)) {
      const detail = reason instanceof Error ? reason.message : String(reason)
      console.warn('[Domus PDF preview] PDF.js legacy load failed:', detail)
      error.value = `Il PDF non può essere visualizzato su questo dispositivo. ${detail.slice(0, 180)} Aprilo in una nuova scheda o scaricalo.`
    }
  } finally {
    if (currentGeneration === generation) loading.value = false
  }
}

watch(() => props.blob, blob => { void loadPdf(blob) }, { immediate: true })

onMounted(() => {
  const root = scrollElement.value
  if (root && typeof ResizeObserver !== 'undefined') {
    resizeObserver = new ResizeObserver(rerenderVisiblePages)
    resizeObserver.observe(root)
  } else {
    window.addEventListener('resize', rerenderVisiblePages)
  }
})

onBeforeUnmount(() => {
  generation += 1
  resizeObserver?.disconnect()
  resizeObserver = null
  window.removeEventListener('resize', rerenderVisiblePages)
  clearCurrentDocument()
})
</script>

<template>
  <div ref="scrollElement" class="pdf-preview-scroll" aria-label="Anteprima PDF">
    <p v-if="loading" class="pdf-preview-state" role="status">Preparazione delle pagine PDF…</p>
    <p v-else-if="error" class="pdf-preview-state pdf-preview-error" role="alert">{{ error }}</p>
    <div v-else-if="pages.length" class="pdf-preview-pages">
      <article
        v-for="page in pages"
        :key="page.number"
        :ref="element => setPageElement(page.number, element as Element | null)"
        class="pdf-preview-page"
        :data-page-number="page.number"
        :style="{ aspectRatio: page.width + ' / ' + page.height }"
      >
        <canvas role="img" :aria-label="'Pagina PDF ' + page.number" />
      </article>
      <p class="pdf-preview-count">{{ pages.length }} {{ pages.length === 1 ? 'pagina' : 'pagine' }}</p>
    </div>
    <p v-else class="pdf-preview-state">Nessuna pagina PDF da visualizzare.</p>
  </div>
</template>

<style scoped>
.pdf-preview-scroll {
  width: 100%;
  height: 100%;
  min-height: 0;
  overflow: auto;
  overscroll-behavior: contain;
  -webkit-overflow-scrolling: touch;
  padding: .85rem;
  box-sizing: border-box;
  background: #e9edf2;
}
.pdf-preview-pages {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: .85rem;
  width: 100%;
}
.pdf-preview-page {
  display: block;
  width: min(100%, 860px);
  min-width: 0;
  overflow: hidden;
  flex: 0 0 auto;
  background: #fff;
  box-shadow: 0 2px 9px rgba(15, 23, 42, .18);
}
.pdf-preview-page canvas {
  display: block;
  width: 100%;
  height: auto;
  max-width: 100%;
}
.pdf-preview-state {
  margin: 0;
  padding: 1.5rem 1rem;
  color: #475569;
  text-align: center;
  font-size: .88rem;
}
.pdf-preview-error {
  color: #b91c1c;
}
.pdf-preview-count {
  margin: 0;
  padding: .2rem .5rem .5rem;
  color: #475569;
  font-size: .75rem;
}
</style>
