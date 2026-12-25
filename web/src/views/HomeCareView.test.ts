import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import HomeCareView from './HomeCareView.vue'
import { useAuthStore } from '../stores/auth'
import { useNotificationsStore } from '../stores/notifications'
import { apiClient } from '../api/client'

describe('HomeCareView maintenance automation', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.restoreAllMocks()

    const auth = useAuthStore()
    auth.user = {
      id: 'admin-1',
      username: 'admin',
      role: 'admin',
      created_at: '',
      updated_at: '',
    }
    vi.spyOn(apiClient, 'get').mockResolvedValue(null as any)
  })

  async function mountMaintenanceForm() {
    const notifications = useNotificationsStore()
    const success = vi.spyOn(notifications, 'success')
    const error = vi.spyOn(notifications, 'error')
    const wrapper = mount(HomeCareView, {
      global: { stubs: { RouterLink: true } },
    })
    await flushPromises()

    const openButton = wrapper.findAll('button').find(button => button.text().includes('Pianifica intervento'))
    expect(openButton, 'maintenance create button should be visible to administrators').toBeDefined()
    await openButton!.trigger('click')
    await flushPromises()
    return { wrapper, success, error }
  }

  async function fillMaintenanceForm(wrapper: VueWrapper) {
    const form = wrapper.get('[data-testid="maintenance-form"]')
    await form.get('input[placeholder="Es. Revisione annuale caldaia"]').setValue('Revisione caldaia')
    const dates = form.findAll('input[type="datetime-local"]')
    await dates[0].setValue('2027-01-20T09:00')
    await dates[1].setValue('2027-01-19T10:00')
    await form.get('input[placeholder="Es. filtro caldaia modello XYZ"]').setValue('Filtro caldaia')
    return form
  }

  it('creates no linked tasks, events or shopping items unless explicitly selected', async () => {
    const requests: string[] = []
    vi.spyOn(apiClient, 'post').mockImplementation(async (url: string) => {
      requests.push(url)
      return { id: 'maintenance-opt-in' } as any
    })

    const { wrapper, success } = await mountMaintenanceForm()
    const form = await fillMaintenanceForm(wrapper)
    await form.trigger('submit')
    await flushPromises()

    expect(requests).toEqual(['/api/v1/home-care/maintenance'])
    expect(success).toHaveBeenCalledWith(
      'Manutenzione pianificata',
      'I collegamenti automatici selezionati sono stati creati.',
    )
  })

  it('requires a due date before automatically creating a family chore', async () => {
    const post = vi.spyOn(apiClient, 'post')
    const { wrapper, error } = await mountMaintenanceForm()
    const form = await fillMaintenanceForm(wrapper)
    await form.get('input[name="auto_create_chore"]').setValue(true)
    const dueDate = form.findAll('input[type="datetime-local"]')[0]
    await dueDate.setValue('')
    await form.trigger('submit')
    await flushPromises()

    expect(post).not.toHaveBeenCalled()
    expect(error).toHaveBeenCalledWith(
      'Scadenza necessaria',
      'Imposta una scadenza per creare la faccenda familiare.',
    )
  })

  it('creates only the explicitly selected family, calendar and shopping links', async () => {
    const requests: string[] = []
    vi.spyOn(apiClient, 'post').mockImplementation(async (url: string) => {
      requests.push(url)
      if (url === '/api/v1/home-care/maintenance') return { id: 'maintenance-1' } as any
      return { id: 'linked-1', task_id: 'task-1', created: true } as any
    })

    const { wrapper, success } = await mountMaintenanceForm()
    const form = await fillMaintenanceForm(wrapper)
    await form.get('input[name="auto_create_chore"]').setValue(true)
    await form.get('input[name="auto_create_appointment"]').setValue(true)
    // Shopping-list linking is deliberately left unchecked.

    await form.trigger('submit')
    await flushPromises()

    expect(requests).toEqual([
      '/api/v1/home-care/maintenance',
      '/api/v1/home-care/maintenance/maintenance-1/task',
      '/api/v1/home-care/maintenance/maintenance-1/appointment',
    ])
    expect(success).toHaveBeenCalledWith(
      'Manutenzione pianificata',
      'I collegamenti automatici selezionati sono stati creati.',
    )
    expect(wrapper.find('[data-testid="maintenance-form"]').exists()).toBe(false)
  })

  it('keeps the maintenance record when one optional link fails and reports the failed link', async () => {
    const requests: string[] = []
    vi.spyOn(apiClient, 'post').mockImplementation(async (url: string) => {
      requests.push(url)
      if (url === '/api/v1/home-care/maintenance') return { id: 'maintenance-2' } as any
      if (url.endsWith('/task')) throw new Error('task service unavailable')
      return { id: 'calendar-1', created: true } as any
    })

    const { wrapper, error } = await mountMaintenanceForm()
    const form = await fillMaintenanceForm(wrapper)
    await form.get('input[name="auto_create_chore"]').setValue(true)
    await form.get('input[name="auto_create_appointment"]').setValue(true)

    await form.trigger('submit')
    await flushPromises()

    expect(requests).toContain('/api/v1/home-care/maintenance')
    expect(requests).toContain('/api/v1/home-care/maintenance/maintenance-2/task')
    expect(requests).toContain('/api/v1/home-care/maintenance/maintenance-2/appointment')
    expect(error).toHaveBeenCalledWith(
      'Manutenzione salvata con collegamenti parziali',
      expect.stringContaining('faccenda familiare'),
    )
    expect(wrapper.find('[data-testid="maintenance-form"]').exists()).toBe(false)
  })

  it('does not send automatic-link options as maintenance-domain fields', async () => {
    let maintenancePayload: Record<string, unknown> | undefined
    vi.spyOn(apiClient, 'post').mockImplementation(async (url: string, payload?: any) => {
      if (url === '/api/v1/home-care/maintenance') {
        maintenancePayload = payload
        return { id: 'maintenance-3' } as any
      }
      return { id: 'linked-1', created: true } as any
    })

    const { wrapper } = await mountMaintenanceForm()
    const form = await fillMaintenanceForm(wrapper)
    await form.get('input[name="auto_create_chore"]').setValue(true)
    await form.trigger('submit')
    await flushPromises()

    expect(maintenancePayload).toBeDefined()
    expect(maintenancePayload).not.toHaveProperty('auto_create_chore')
    expect(maintenancePayload).not.toHaveProperty('auto_create_appointment')
    expect(maintenancePayload).not.toHaveProperty('auto_add_shopping_item')
  })
})


describe('HomeCareView asset management', () => {
  const savedAsset = {
    id: 'asset-1',
    name: 'Caldaia piano terra',
    category: 'boiler' as const,
    manufacturer: 'Example',
    model: 'B-100',
    serial_number: 'SN-001',
    location: 'Locale tecnico',
    area_id: '',
    device_id: '',
    installer: 'Tecnico',
    installed_at: '2025-03-10T11:00:00Z',
    purchased_at: '2025-03-11T11:00:00Z',
    warranty_until: '2027-03-10T11:00:00Z',
    expected_life_years: 15,
    notes: 'Controllo annuale',
    active: true,
    created_at: '2025-03-10T10:00:00Z',
    updated_at: '2025-03-10T10:00:00Z'
  }

  beforeEach(() => {
    setActivePinia(createPinia())
    vi.restoreAllMocks()
    // happy-dom does not implement window.confirm by default; provide a real spy target.
    Object.defineProperty(window, 'confirm', {
      configurable: true,
      writable: true,
      value: vi.fn(),
    })
    const auth = useAuthStore()
    auth.user = {
      id: 'admin-1',
      username: 'admin',
      role: 'admin',
      created_at: '',
      updated_at: '',
    }
    vi.spyOn(apiClient, 'get').mockImplementation(async (url: string) => {
      if (url === '/api/v1/home-care/assets') return [savedAsset] as any
      if (url === '/api/v1/home-care/maintenance') return [] as any
      return null as any
    })
  })

  it('opens a saved asset, preserves its details and updates it with PUT', async () => {
    const put = vi.spyOn(apiClient, 'put').mockResolvedValue(savedAsset as any)
    const post = vi.spyOn(apiClient, 'post')
    const notifications = useNotificationsStore()
    const success = vi.spyOn(notifications, 'success')
    const wrapper = mount(HomeCareView, { global: { stubs: { RouterLink: true } } })
    await flushPromises()

    await wrapper.get('button[aria-label="Modifica impianto Caldaia piano terra"]').trigger('click')
    const form = wrapper.get('[data-testid="asset-form"]')
    expect(form.text()).toContain('Modifica impianto')
    expect((form.get('input[placeholder="Es. Caldaia piano terra o detergente superfici"]').element as HTMLInputElement).value)
      .toBe('Caldaia piano terra')
    expect((form.get('input[type="checkbox"]').element as HTMLInputElement).checked).toBe(true)

    await form.get('input[placeholder="Es. Caldaia piano terra o detergente superfici"]').setValue('Caldaia aggiornata')
    await form.trigger('submit')
    await flushPromises()

    expect(put).toHaveBeenCalledWith(
      '/api/v1/home-care/assets/asset-1',
      expect.objectContaining({ name: 'Caldaia aggiornata', active: true, manufacturer: 'Example', model: 'B-100' })
    )
    expect(post).not.toHaveBeenCalled()
    expect(success).toHaveBeenCalledWith('Impianto aggiornato', 'Le modifiche sono state salvate.')
    expect(wrapper.find('[data-testid="asset-form"]').exists()).toBe(false)
  })

  it('deletes a saved asset only after confirmation', async () => {
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(true)
    const remove = vi.spyOn(apiClient, 'delete').mockResolvedValue({} as any)
    const notifications = useNotificationsStore()
    const success = vi.spyOn(notifications, 'success')
    const wrapper = mount(HomeCareView, { global: { stubs: { RouterLink: true } } })
    await flushPromises()

    await wrapper.get('button[aria-label="Elimina impianto Caldaia piano terra"]').trigger('click')
    await flushPromises()

    expect(confirm).toHaveBeenCalledWith(expect.stringContaining('I documenti e lo storico collegati saranno mantenuti'))
    expect(remove).toHaveBeenCalledWith('/api/v1/home-care/assets/asset-1')
    expect(success).toHaveBeenCalledWith('Impianto eliminato', 'Caldaia piano terra')
  })

  it('does not delete an asset when confirmation is declined', async () => {
    vi.spyOn(window, 'confirm').mockReturnValue(false)
    const remove = vi.spyOn(apiClient, 'delete')
    const wrapper = mount(HomeCareView, { global: { stubs: { RouterLink: true } } })
    await flushPromises()

    await wrapper.get('button[aria-label="Elimina impianto Caldaia piano terra"]').trigger('click')
    await flushPromises()

    expect(remove).not.toHaveBeenCalled()
  })

  it('opens the documents associated with an asset, including maintenance-linked documents', async () => {
    const linkedMaintenance = {
      id: 'maintenance-1',
      asset_id: 'asset-1',
      title: 'Revisione annuale',
      description: '',
      kind: 'inspection',
      cost_eur: 0,
      status: 'planned',
      recurrence: 'none',
      created_at: '',
      updated_at: ''
    }
    const linkedDocument = {
      id: 'document-1',
      maintenance_id: 'maintenance-1',
      title: 'Verbale revisione caldaia',
      category: 'certificate' as const,
      filename: 'verbale.pdf',
      content_type: 'application/pdf',
      size_bytes: 2048,
      stored_size_bytes: 2048,
      sha256: '',
      created_at: '2025-03-12T10:00:00Z'
    }
    const unrelatedDocument = {
      id: 'document-2',
      asset_id: 'asset-2',
      title: 'Manuale frigorifero',
      category: 'manual' as const,
      filename: 'frigorifero.pdf',
      content_type: 'application/pdf',
      size_bytes: 1024,
      stored_size_bytes: 1024,
      sha256: '',
      created_at: '2025-03-12T10:00:00Z'
    }
    vi.spyOn(apiClient, 'get').mockImplementation(async (url: string) => {
      if (url === '/api/v1/home-care/assets') return [savedAsset] as any
      if (url === '/api/v1/home-care/maintenance') return [linkedMaintenance] as any
      if (url === '/api/v1/home-care/documents') return [linkedDocument, unrelatedDocument] as any
      return null as any
    })

    const wrapper = mount(HomeCareView, { global: { stubs: { RouterLink: true } } })
    await flushPromises()

    await wrapper.get('button[aria-label="Apri documenti di Caldaia piano terra"]').trigger('click')
    await flushPromises()

    expect(wrapper.find('.document-filter-context').text()).toContain('Caldaia piano terra')
    expect(wrapper.findAll('.document-card')).toHaveLength(1)
    expect(wrapper.text()).toContain('Verbale revisione caldaia')
  })

  it('previews browser-supported documents inline and keeps Office files download-only', async () => {
    const pdfDocument = {
      id: 'document-pdf',
      asset_id: 'asset-1',
      title: 'Manuale caldaia',
      category: 'manual' as const,
      filename: 'manuale.pdf',
      content_type: 'application/pdf',
      size_bytes: 4096,
      stored_size_bytes: 4096,
      sha256: '',
      created_at: '2025-03-12T10:00:00Z'
    }
    const officeDocument = {
      id: 'document-docx',
      asset_id: 'asset-1',
      title: 'Scheda tecnica',
      category: 'other' as const,
      filename: 'scheda.docx',
      content_type: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
      size_bytes: 8192,
      stored_size_bytes: 8192,
      sha256: '',
      created_at: '2025-03-12T10:00:00Z'
    }
    vi.spyOn(apiClient, 'get').mockImplementation(async (url: string) => {
      if (url === '/api/v1/home-care/assets') return [savedAsset] as any
      if (url === '/api/v1/home-care/maintenance') return [] as any
      if (url === '/api/v1/home-care/documents') return [pdfDocument, officeDocument] as any
      return null as any
    })

    const wrapper = mount(HomeCareView, {
      props: { initialTab: 'documents' },
      global: {
        stubs: {
          RouterLink: true,
          PdfDocumentPreview: {
            props: ['blob'],
            template: '<div class="pdf-preview-test-double" :data-size="blob?.size" />'
          }
        }
      }
    })
    await flushPromises()

    expect(wrapper.find('button[aria-label="Anteprima Manuale caldaia"]').exists()).toBe(true)
    expect(wrapper.find('button[aria-label="Anteprima Scheda tecnica"]').exists()).toBe(false)
    expect(wrapper.find('.preview-unavailable').text()).toBe('Solo download')

    const pdfBytes = new Uint8Array([0x25, 0x50, 0x44, 0x46, 0x2d, 0x31, 0x2e, 0x37])
    const fetchMock = vi.fn().mockResolvedValue({
      ok: true,
      status: 200,
      headers: new Headers({ 'content-type': 'application/pdf' }),
      blob: async () => new Blob([pdfBytes], { type: 'application/pdf' }),
      text: async () => ''
    })
    vi.stubGlobal('fetch', fetchMock)
    const createObjectURL = vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:home-care-pdf-preview')
    const revokeObjectURL = vi.spyOn(URL, 'revokeObjectURL')

    await wrapper.get('button[aria-label="Anteprima Manuale caldaia"]').trigger('click')
    await flushPromises()

    expect(wrapper.find('.document-preview-modal').exists()).toBe(true)
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/home-care/documents/document-pdf/preview',
      expect.objectContaining({ method: 'GET', credentials: 'include', cache: 'no-store' })
    )
    expect(createObjectURL).toHaveBeenCalledOnce()
    expect(wrapper.get('.document-preview-frame .pdf-preview-test-double').attributes('data-size'))
      .toBe(String(pdfBytes.length))
    expect(wrapper.find('.document-preview-frame iframe').exists()).toBe(false)
    await wrapper.get('button[aria-label="Chiudi anteprima"]').trigger('click')
    expect(wrapper.find('.document-preview-modal').exists()).toBe(false)
    expect(revokeObjectURL).toHaveBeenCalledWith('blob:home-care-pdf-preview')
    vi.unstubAllGlobals()
  })

  it('keeps maintenance automation options tappable before their details are filled', async () => {
    const wrapper = mount(HomeCareView, { global: { stubs: { RouterLink: true } } })
    await flushPromises()
    const openButton = wrapper.findAll('button').find(button => button.text().includes('Pianifica intervento'))
    expect(openButton).toBeDefined()
    await openButton!.trigger('click')
    await flushPromises()
    const form = wrapper.get('[data-testid="maintenance-form"]')
    const options = form.findAll('.maintenance-auto-link-option input[type="checkbox"]')
    expect(options).toHaveLength(3)
    for (const option of options) {
      expect((option.element as HTMLInputElement).disabled).toBe(false)
    }
    await options[0].setValue(true)
    expect((options[0].element as HTMLInputElement).checked).toBe(true)
  })

  it('edits a manual without requiring a replacement file and sends the update to the existing document', async () => {
    const manual = {
      id: 'manual-1',
      asset_id: 'asset-1',
      title: 'Manuale caldaia',
      category: 'manual' as const,
      filename: 'manuale.pdf',
      content_type: 'application/pdf',
      size_bytes: 4096,
      stored_size_bytes: 4096,
      sha256: 'a'.repeat(64),
      created_at: '2026-12-25T10:00:00Z'
    }
    vi.spyOn(apiClient, 'get').mockImplementation(async (url: string) => {
      if (url === '/api/v1/home-care/assets') return [savedAsset] as any
      if (url === '/api/v1/home-care/maintenance') return [] as any
      if (url === '/api/v1/home-care/documents') return [manual] as any
      return null as any
    })
    const request = vi.spyOn(apiClient, 'request').mockResolvedValue(manual as any)
    const wrapper = mount(HomeCareView, {
      props: { initialTab: 'documents', manualsOnly: true },
      global: { stubs: { RouterLink: true } }
    })
    await flushPromises()

    await wrapper.get('button[aria-label="Modifica Manuale caldaia"]').trigger('click')
    const modal = wrapper.get('.document-modal-card')
    expect(modal.text()).toContain('Se non selezioni un nuovo file, quello attualmente associato viene mantenuto.')
    expect(modal.get('input[type="file"]').attributes('required')).toBeUndefined()
    expect(modal.get('button[type="submit"]').attributes('disabled')).toBeUndefined()
    await modal.get('input[placeholder="Es. Manuale lavatrice"]').setValue('Manuale caldaia aggiornato')
    await modal.trigger('submit')
    await flushPromises()

    expect(request).toHaveBeenCalledOnce()
    const [url, options] = request.mock.calls[0] as any
    expect(url).toBe('/api/v1/home-care/documents/manual-1')
    expect(options.method).toBe('PUT')
    expect(options.body.get('title')).toBe('Manuale caldaia aggiornato')
    expect(options.body.get('file')).toBeNull()
  })

})
