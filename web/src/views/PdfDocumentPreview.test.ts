import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import PdfDocumentPreview from './PdfDocumentPreview.vue'

const mocks = vi.hoisted(() => {
  const page = {
    getViewport: vi.fn(({ scale }: { scale: number }) => ({ width: 600 * scale, height: 800 * scale })),
    render: vi.fn((_params: Record<string, unknown>) => ({ promise: Promise.resolve(), cancel: vi.fn() }))
  }
  const document = {
    numPages: 2,
    getPage: vi.fn(async () => page)
  }
  const loadingTask = {
    promise: Promise.resolve(document),
    destroy: vi.fn(async () => undefined)
  }
  return {
    page,
    document,
    loadingTask,
    getDocument: vi.fn((_options: Record<string, unknown>) => loadingTask)
  }
})

vi.mock('pdfjs-dist/legacy/build/pdf.mjs', () => ({
  GlobalWorkerOptions: { workerSrc: '' },
  getDocument: mocks.getDocument
}))

vi.mock('pdfjs-dist/legacy/build/pdf.worker.mjs?url', () => ({ default: '/mock-pdf.worker.mjs' }))

describe('PdfDocumentPreview', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mocks.getDocument.mockReturnValue(mocks.loadingTask)
    mocks.page.getViewport.mockImplementation(({ scale }: { scale: number }) => ({
      width: 600 * scale,
      height: 800 * scale
    }))
    mocks.page.render.mockImplementation(() => ({ promise: Promise.resolve(), cancel: vi.fn() }))
    mocks.document.getPage.mockImplementation(async () => mocks.page)
    vi.stubGlobal('IntersectionObserver', undefined)
  })

  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it('renders PDF pages into canvases instead of embedding the native PDF viewer', async () => {
    const pdfBlob = new Blob([new Uint8Array([0x25, 0x50, 0x44, 0x46, 0x2d, 0x31, 0x2e, 0x37])], { type: 'application/pdf' })
    const wrapper = mount(PdfDocumentPreview, { props: { blob: pdfBlob } })
    await flushPromises()
    await flushPromises()

    const documentOptions = mocks.getDocument.mock.calls[0][0] as Record<string, any>
    expect(documentOptions).toMatchObject({
      useWasm: false,
      isOffscreenCanvasSupported: false,
      isImageDecoderSupported: false
    })
    expect(documentOptions.data).toBeInstanceOf(Uint8Array)
    expect(Array.from(documentOptions.data as Uint8Array)).toEqual([0x25, 0x50, 0x44, 0x46, 0x2d, 0x31, 0x2e, 0x37])
    expect(wrapper.findAll('.pdf-preview-page')).toHaveLength(2)
    expect(wrapper.findAll('canvas')).toHaveLength(2)
    expect(mocks.page.render).toHaveBeenCalledTimes(2)
    for (const [renderArgs] of mocks.page.render.mock.calls) {
      expect(renderArgs.canvas).toBeInstanceOf(HTMLCanvasElement)
      expect(renderArgs.canvasContext).toBeUndefined()
      expect(renderArgs.viewport).toBeDefined()
    }
    const renderedCanvas = wrapper.find('canvas').element as HTMLCanvasElement
    expect(renderedCanvas.style.width).toBe('100%')
    expect(renderedCanvas.style.height).toBe('auto')
    expect(renderedCanvas.style.aspectRatio).toBe('600 / 800')
    expect(wrapper.find('iframe').exists()).toBe(false)
    expect(wrapper.text()).toContain('2 pagine')

    wrapper.unmount()
    expect(mocks.loadingTask.destroy).toHaveBeenCalled()
  })
})
