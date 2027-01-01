import { describe, it, expect, beforeEach, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { setActivePinia, createPinia } from 'pinia'
import MedicinesView from './MedicinesView.vue'
import { apiClient } from '../api/client'
import { useFamilyStore } from '../stores/family'
import { useAuthStore } from '../stores/auth'

vi.mock('../api/client', () => ({
  apiClient: {
    get: vi.fn(),
    post: vi.fn(),
    put: vi.fn(),
    delete: vi.fn()
  }
}))

describe('MedicinesView.vue', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
  })

  const mockMedicines = [
    {
      id: 'med-1',
      name: 'Tachipirina 1000 mg',
      active_ingredient: 'Paracetamolo',
      dosage: '1000 mg',
      form: 'compresse',
      aic: '034234035',
      expiration_date: '2028-10-31',
      pao_days: 0,
      effective_expiration_date: '2028-10-31',
      location: 'armadietto_bagno',
      requires_cold_chain: false,
      quantity: 16,
      unit: 'compresse',
      min_threshold: 4,
      prescription_required: false,
      created_at: '2026-10-18T00:00:00Z',
      updated_at: '2026-10-18T00:00:00Z'
    },
    {
      id: 'med-2',
      name: 'Tobral Collirio 5ml',
      active_ingredient: 'Tobramicina',
      dosage: '0.3%',
      form: 'collirio',
      expiration_date: '2028-12-31',
      pao_days: 28,
      opened_at: '2026-10-01',
      effective_expiration_date: '2026-10-29',
      location: 'frigo',
      requires_cold_chain: true,
      quantity: 1,
      unit: 'ml',
      min_threshold: 0,
      prescription_required: true,
      created_at: '2026-10-18T00:00:00Z',
      updated_at: '2026-10-18T00:00:00Z'
    }
  ]

  const pagedMedicines = () => ({
    items: mockMedicines,
    total: mockMedicines.length,
    page: 1,
    page_size: 25,
    total_pages: 1
  })

  it('renders page header and medicine cards', async () => {
    vi.mocked(apiClient.get).mockImplementation((url: string) => {
      if (url === '/api/v1/medicines') return Promise.resolve(pagedMedicines())
      if (url === '/api/v1/medicines/alerts') return Promise.resolve([])
      return Promise.resolve([])
    })

    const wrapper = mount(MedicinesView)
    await flushPromises()

    expect(wrapper.find('h1.page-title').text()).toBe('Armadietto Farmaci & Scadenze')
    expect(wrapper.find('.search-input-wrap').exists()).toBe(true)
    expect(wrapper.findAll('.filters-row .filter-group')).toHaveLength(2)
    expect(wrapper.text()).toContain('Tachipirina 1000 mg')
    expect(wrapper.text()).toContain('Tobral Collirio 5ml')
    expect(wrapper.text()).toContain('Frigo 2-8°C')
  })

  it('opens quick add modal and fills Datamatrix code', async () => {
    vi.mocked(apiClient.get).mockResolvedValue([])
    vi.mocked(apiClient.post).mockImplementation((url: string) => {
      if (url === '/api/v1/medicines/parse-code') {
        return Promise.resolve({
          aic: '034234035',
          expiration_date: '2028-04-30',
          lot_number: 'LOT789',
          raw_code: 'sample'
        })
      }
      return Promise.resolve({})
    })

    const wrapper = mount(MedicinesView)
    await wrapper.vm.$nextTick()

    // Click Inserimento Rapido button
    const addBtn = wrapper.find('.btn-primary-add')
    await addBtn.trigger('click')
    await wrapper.vm.$nextTick()

    expect(wrapper.find('.modal-card').exists()).toBe(true)
    expect(wrapper.find('#medicine-expiration-date').classes()).toContain('date-form-input')
    expect(wrapper.find('.quick-mode-toggle').exists()).toBe(true)
    expect(wrapper.find('#medicine-opening-date').exists()).toBe(false)
    expect(wrapper.text()).toContain('Scansione Datamatrix GS1 o Codice AIC')

    // Trigger decodifica
    const codeInput = wrapper.find('.input-code')
    await codeInput.setValue('034234035')
    const parseBtn = wrapper.find('.btn-parse-code')
    await parseBtn.trigger('click')
    await wrapper.vm.$nextTick()
    await wrapper.vm.$nextTick()

    expect(apiClient.post).toHaveBeenCalledWith('/api/v1/medicines/parse-code', { code: '034234035' })
  })

  it('keeps opening date blank, creates separate packages and reuses the saved PAO', async () => {
    vi.mocked(apiClient.get).mockImplementation((url: string) => {
      if (url === '/api/v1/medicines') return Promise.resolve([])
      if (url === '/api/v1/medicines/alerts') return Promise.resolve([])
      if (url === '/api/v1/medicines/pao-default') {
        return Promise.resolve({ found: true, pao_days: 28 })
      }
      return Promise.resolve([])
    })
    vi.mocked(apiClient.post).mockImplementation((url: string) => {
      if (url === '/api/v1/medicines/batch') return Promise.resolve([])
      return Promise.resolve({})
    })

    const wrapper = mount(MedicinesView)
    await flushPromises()
    await wrapper.find('.btn-primary-add').trigger('click')
    await wrapper.find('#medicine-name').setValue('Tobral Collirio 5ml')
    await flushPromises()
    await wrapper.find('.quick-mode-toggle').trigger('click')
    await flushPromises()

    expect((wrapper.find('#medicine-pao-days').element as HTMLInputElement).value).toBe('28')
    expect((wrapper.find('#medicine-opening-date').element as HTMLInputElement).value).toBe('')

    await wrapper.find('#medicine-expiration-date').setValue('2028-12-31')
    const quantityField = wrapper.find('#medicine-quantity')
    const quantityInput = quantityField.element as HTMLInputElement
    expect(quantityInput.min).toBe('0')
    expect(quantityInput.step).toBe('any')
    await quantityField.setValue('0')
    expect(quantityInput.validity.rangeUnderflow).toBe(false)
    expect(quantityInput.validity.stepMismatch).toBe(false)
    expect(quantityInput.checkValidity()).toBe(true)
    await quantityField.setValue('1')
    expect(quantityInput.validity.stepMismatch).toBe(false)
    expect(quantityInput.valueAsNumber).toBe(1)
    expect(quantityInput.checkValidity()).toBe(true)
    await quantityField.setValue('1.25')
    expect(quantityInput.valueAsNumber).toBe(1.25)
    expect(quantityInput.checkValidity()).toBe(true)
    await quantityField.setValue('1')
    await wrapper.find('#medicine-package-count').setValue('3')
    await wrapper.find('.med-form').trigger('submit')
    await flushPromises()

    expect(apiClient.post).toHaveBeenCalledWith('/api/v1/medicines/batch', expect.objectContaining({
      package_count: 3,
      medicine: expect.objectContaining({
        name: 'Tobral Collirio 5ml',
        pao_days: 28,
        pao_days_explicit: true,
        expiration_date: '2028-12-31',
        quantity: 1
      })
    }))
    const request = vi.mocked(apiClient.post).mock.calls.find(call => call[0] === '/api/v1/medicines/batch')?.[1] as any
    expect(request.medicine.opened_at).toBeUndefined()
  })

  it('allows consuming a dose and calls apiClient.post', async () => {
    vi.mocked(apiClient.get).mockImplementation((url: string) => {
      if (url === '/api/v1/medicines') return Promise.resolve(pagedMedicines())
      return Promise.resolve([])
    })
    vi.mocked(apiClient.post).mockResolvedValue({
      ...mockMedicines[0],
      quantity: 15
    })

    const wrapper = mount(MedicinesView)
    await flushPromises()

    const consumeBtn = wrapper.find('.btn-consume-dose')
    expect(consumeBtn.exists()).toBe(true)
    await consumeBtn.trigger('click')
    await wrapper.vm.$nextTick()

    expect(apiClient.post).toHaveBeenCalledWith('/api/v1/medicines/med-1/consume', { amount: 1 })
  })

  it('creates a therapy for a selected family member with times and a date range', async () => {
    const member = { id: 'member-anna', username: 'Anna', role: 'viewer', enabled: true, created_at: '2026-01-01T00:00:00Z' }
    vi.mocked(apiClient.get).mockImplementation((url: string) => {
      if (url === '/api/v1/medicines') return Promise.resolve(pagedMedicines())
      if (url === '/api/v1/medicines/alerts') return Promise.resolve([])
      if (url === '/api/v1/medicines/therapies') return Promise.resolve([])
      if (url === '/api/v1/family/members') return Promise.resolve({ members: [member], total: 1 })
      return Promise.resolve([])
    })
    const savedTherapy = {
      id: 'therapy-anna', medicine_id: 'med-1', medicine_name: mockMedicines[0].name,
      assigned_user_id: member.id, assigned_name: member.username, dose: '1 compressa',
      instructions: 'Dopo colazione', times: ['08:00', '20:00'], start_date: '2026-12-11',
      end_date: '2026-12-18', notify_family: true, active: true,
      created_at: '2026-12-11T00:00:00Z', updated_at: '2026-12-11T00:00:00Z'
    }
    vi.mocked(apiClient.post).mockImplementation((url: string) => {
      if (url === '/api/v1/medicines/therapies') return Promise.resolve(savedTherapy)
      return Promise.resolve({})
    })
    const authStore = useAuthStore()
    authStore.user = { id: 'parent', username: 'parent', role: 'admin', enabled: true } as any

    const wrapper = mount(MedicinesView)
    await flushPromises()
    expect(wrapper.find('.btn-therapy-plan').exists()).toBe(true)
    await wrapper.find('.btn-therapy-plan').trigger('click')
    await flushPromises()

    expect(wrapper.find('.therapy-modal-card').exists()).toBe(true)
    await wrapper.find('#therapy-assignee').setValue(member.id)
    await wrapper.find('#therapy-dose').setValue('1 compressa')
    await wrapper.findAll('.therapy-time-row input[type="time"]')[0].setValue('08:00')
    await wrapper.find('.btn-add-therapy-time').trigger('click')
    const times = wrapper.findAll('.therapy-time-row input[type="time"]')
    await times[1].setValue('20:00')
    await wrapper.find('#therapy-start-date').setValue('2026-12-11')
    await wrapper.find('#therapy-end-date').setValue('2026-12-18')
    await wrapper.find('#therapy-instructions').setValue('Dopo colazione')
    await wrapper.find('.therapy-modal-card input[type="checkbox"]').setValue(true)
    await wrapper.find('.therapy-modal-card form').trigger('submit')
    await flushPromises()

    expect(apiClient.post).toHaveBeenCalledWith('/api/v1/medicines/therapies', expect.objectContaining({
      medicine_id: 'med-1',
      assigned_user_id: 'member-anna',
      dose: '1 compressa',
      times: ['08:00', '20:00'],
      start_date: '2026-12-11',
      end_date: '2026-12-18',
      notify_family: true,
      active: true
    }))
    expect(wrapper.text()).toContain('Anna')
  })


  it('opens the therapy planner from the cabinet header and lets an administrator select the medicine', async () => {
    const member = { id: 'member-anna', username: 'Anna', role: 'viewer', enabled: true, created_at: '2026-01-01T00:00:00Z' }
    vi.mocked(apiClient.get).mockImplementation((url: string) => {
      if (url === '/api/v1/medicines') return Promise.resolve(pagedMedicines())
      if (url === '/api/v1/medicines/alerts') return Promise.resolve([])
      if (url === '/api/v1/medicines/therapies') return Promise.resolve([])
      if (url === '/api/v1/family/members') return Promise.resolve({ members: [member], total: 1 })
      return Promise.resolve([])
    })
    vi.mocked(apiClient.post).mockResolvedValue({
      id: 'therapy-header', medicine_id: 'med-1', medicine_name: mockMedicines[0].name,
      assigned_user_id: member.id, assigned_name: member.username, dose: '1 compressa',
      instructions: '', times: ['08:00'], start_date: '2026-12-11', end_date: '2026-12-18',
      notify_family: true, active: true,
      created_at: '2026-12-11T00:00:00Z', updated_at: '2026-12-11T00:00:00Z'
    })
    const authStore = useAuthStore()
    authStore.user = { id: 'parent', username: 'parent', role: 'admin', enabled: true } as any

    const wrapper = mount(MedicinesView)
    await flushPromises()
    expect(wrapper.find('.btn-therapy-plan-header').exists()).toBe(true)
    await wrapper.find('.btn-therapy-plan-header').trigger('click')
    await flushPromises()

    expect(wrapper.find('#therapy-medicine').exists()).toBe(true)
    await wrapper.find('#therapy-medicine').setValue('med-1')
    await wrapper.find('#therapy-assignee').setValue(member.id)
    await wrapper.find('#therapy-dose').setValue('1 compressa')
    await wrapper.find('#therapy-start-date').setValue('2026-12-11')
    await wrapper.find('#therapy-end-date').setValue('2026-12-18')
    await wrapper.find('.therapy-modal-card form').trigger('submit')
    await flushPromises()

    expect(apiClient.post).toHaveBeenCalledWith('/api/v1/medicines/therapies', expect.objectContaining({
      medicine_id: 'med-1',
      assigned_user_id: 'member-anna',
      times: ['08:00'],
      start_date: '2026-12-11',
      end_date: '2026-12-18',
      notify_family: true
    }))
  })

  it('shows intake action buttons only to the assigned family member', async () => {
    const todayDate = new Date()
    const today = `${todayDate.getFullYear()}-${String(todayDate.getMonth() + 1).padStart(2, '0')}-${String(todayDate.getDate()).padStart(2, '0')}`
    const therapy = {
      id: 'therapy-anna', medicine_id: 'med-1', medicine_name: mockMedicines[0].name,
      assigned_user_id: 'member-anna', assigned_name: 'Anna', dose: '1 compressa',
      times: ['08:00'], start_date: today, end_date: today,
      notify_family: true, active: true,
      created_at: new Date().toISOString(), updated_at: new Date().toISOString()
    }
    const intake = {
      id: 'intake-anna', therapy_id: therapy.id, scheduled_date: today,
      scheduled_time: '08:00', status: 'pending', created_at: new Date().toISOString()
    }
    vi.mocked(apiClient.get).mockImplementation((url: string) => {
      if (url === '/api/v1/medicines') return Promise.resolve(pagedMedicines())
      if (url === '/api/v1/medicines/alerts') return Promise.resolve([])
      if (url === '/api/v1/medicines/therapies') return Promise.resolve([therapy])
      if (url === `/api/v1/medicines/therapies/${therapy.id}/intakes`) return Promise.resolve([intake])
      if (url === '/api/v1/family/members') return Promise.resolve({ members: [], total: 0 })
      return Promise.resolve([])
    })
    const authStore = useAuthStore()
    authStore.user = { id: 'member-anna', username: 'anna', role: 'viewer', enabled: true } as any

    const wrapper = mount(MedicinesView)
    await flushPromises()

    expect(apiClient.get).toHaveBeenCalledWith(`/api/v1/medicines/therapies/${therapy.id}/intakes`)
    expect(wrapper.find('.btn-intake-taken').exists()).toBe(true)
    expect(wrapper.find('.btn-intake-not-taken').exists()).toBe(true)
  })

  it('does not load or show intake action buttons for a family member who is not assigned', async () => {
    const todayDate = new Date()
    const today = `${todayDate.getFullYear()}-${String(todayDate.getMonth() + 1).padStart(2, '0')}-${String(todayDate.getDate()).padStart(2, '0')}`
    const therapy = {
      id: 'therapy-anna', medicine_id: 'med-1', medicine_name: mockMedicines[0].name,
      assigned_user_id: 'member-anna', assigned_name: 'Anna', dose: '1 compressa',
      times: ['08:00'], start_date: today, end_date: today,
      notify_family: true, active: true,
      created_at: new Date().toISOString(), updated_at: new Date().toISOString()
    }
    vi.mocked(apiClient.get).mockImplementation((url: string) => {
      if (url === '/api/v1/medicines') return Promise.resolve(pagedMedicines())
      if (url === '/api/v1/medicines/alerts') return Promise.resolve([])
      if (url === '/api/v1/medicines/therapies') return Promise.resolve([therapy])
      if (url === '/api/v1/family/members') return Promise.resolve({ members: [], total: 0 })
      return Promise.resolve([])
    })
    const authStore = useAuthStore()
    authStore.user = { id: 'member-luca', username: 'luca', role: 'viewer', enabled: true } as any

    const wrapper = mount(MedicinesView)
    await flushPromises()

    expect(apiClient.get).not.toHaveBeenCalledWith(`/api/v1/medicines/therapies/${therapy.id}/intakes`)
    expect(wrapper.find('.btn-intake-taken').exists()).toBe(false)
    expect(wrapper.find('.btn-intake-not-taken').exists()).toBe(false)
  })

  it('requires an explicit end date before saving a therapy', async () => {
    const member = { id: 'member-anna', username: 'Anna', role: 'viewer', enabled: true, created_at: '2026-01-01T00:00:00Z' }
    vi.mocked(apiClient.get).mockImplementation((url: string) => {
      if (url === '/api/v1/medicines') return Promise.resolve(pagedMedicines())
      if (url === '/api/v1/medicines/alerts') return Promise.resolve([])
      if (url === '/api/v1/medicines/therapies') return Promise.resolve([])
      if (url === '/api/v1/family/members') return Promise.resolve({ members: [member], total: 1 })
      return Promise.resolve([])
    })
    const authStore = useAuthStore()
    authStore.user = { id: 'parent', username: 'parent', role: 'admin', enabled: true } as any

    const wrapper = mount(MedicinesView)
    await flushPromises()
    await wrapper.find('.btn-therapy-plan').trigger('click')
    await flushPromises()
    await wrapper.find('#therapy-assignee').setValue(member.id)
    await wrapper.find('#therapy-dose').setValue('1 compressa')
    await wrapper.find('#therapy-start-date').setValue('2026-12-11')
    await wrapper.find('.therapy-modal-card form').trigger('submit')
    await flushPromises()

    expect(apiClient.post).not.toHaveBeenCalledWith(
      '/api/v1/medicines/therapies',
      expect.anything()
    )
    expect(wrapper.text()).toContain('Completa destinatario, descrizione, quantità numerica, orari e periodo.')
  })

  it('handles a medication action returned by a push notification and clears its URL payload', async () => {
    vi.mocked(apiClient.get).mockImplementation((url: string) => {
      if (url === '/api/v1/medicines') return Promise.resolve([])
      if (url === '/api/v1/medicines/alerts') return Promise.resolve([])
      if (url === '/api/v1/medicines/therapies') return Promise.resolve([])
      return Promise.resolve({ members: [], total: 0 })
    })
    vi.mocked(apiClient.post).mockResolvedValue({
      id: 'intake-1', therapy_id: 'therapy-1', scheduled_date: '2026-12-11',
      scheduled_time: '08:00', status: 'taken', handled_by_user_id: 'assigned-user',
      created_at: '2026-12-11T08:00:00Z'
    })
    window.history.replaceState({}, '', '/medicines?intake_action=taken&therapy_id=therapy-1&intake_id=intake-1')

    const wrapper = mount(MedicinesView)
    await flushPromises()

    expect(apiClient.post).toHaveBeenCalledWith(
      '/api/v1/medicines/therapies/therapy-1/intakes/intake-1/action',
      { action: 'taken' }
    )
    expect(wrapper.text()).toContain('Assunzione registrata come effettuata.')
    expect(window.location.search).toBe('')
    window.history.replaceState({}, '', '/medicines')
  })

  it('does not expose therapy administration controls to read-only members', async () => {
    vi.mocked(apiClient.get).mockResolvedValue([])
    const authStore = useAuthStore()
    authStore.user = { id: 'viewer', username: 'viewer', role: 'viewer', enabled: true } as any
    const wrapper = mount(MedicinesView)
    await flushPromises()
    expect(wrapper.find('.btn-therapy-plan').exists()).toBe(false)
  })

})
