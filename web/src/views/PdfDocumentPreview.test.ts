import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import PdfDocumentPreview from './PdfDocumentPreview.vue'

const mocks = vi.hoisted(() => {
  const page = {
    getViewport: vi.fn(({ scale }: { scale: number }) => ({ width: 600 * scale, height: 800 * scale })),
    render: vi.fn(() => ({ promise: Promise.resolve(), cancel: vi.fn() }))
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
    getDocument: vi.fn(() => loadingTask)
  }
})

vi.mock('pdfjs-dist', () => ({
  GlobalWorkerOptions: { workerSrc: '' },
  getDocument: mocks.getDocument
}))

vi.mock('pdfjs-dist/build/pdf.worker.min.mjs?url', () => ({ default: '/mock-pdf.worker.mjs' }))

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
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue({} as CanvasRenderingContext2D)
  })

  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it('renders PDF pages into canvases instead of embedding the native PDF viewer', async () => {
    const wrapper = mount(PdfDocumentPreview, { props: { src: 'blob:home-care-pdf-preview' } })
    await flushPromises()
    await flushPromises()

    expect(mocks.getDocument).toHaveBeenCalledWith({
      url: 'blob:home-care-pdf-preview',
      isEvalSupported: false
    })
    expect(wrapper.findAll('.pdf-preview-page')).toHaveLength(2)
    expect(wrapper.findAll('canvas')).toHaveLength(2)
    expect(mocks.page.render).toHaveBeenCalledTimes(2)
    expect(wrapper.find('iframe').exists()).toBe(false)
    expect(wrapper.text()).toContain('2 pagine')

    wrapper.unmount()
    expect(mocks.loadingTask.destroy).toHaveBeenCalled()
  })
})
