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
