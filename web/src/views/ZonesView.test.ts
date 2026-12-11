import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import ZonesView from './ZonesView.vue'
import { useZonesStore } from '@/stores/zones'
import { apiClient } from '../api/client'

describe('ZonesView.vue', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
    vi.spyOn(apiClient, 'get').mockImplementation(async (url: string) => {
      if (url.endsWith('/api/v1/presence/vacation/actions')) return [] as any
      if (url.endsWith('/api/v1/presence/vacation')) {
        return { enabled: false, jitter_minutes: 15 } as any
      }
      return null as any
    })
    vi.spyOn(apiClient, 'post').mockResolvedValue({ enabled: true, jitter_minutes: 15 } as any)
    vi.spyOn(apiClient, 'delete').mockResolvedValue(undefined as any)
  })

  it('renders zones header, interactive map canvas, and zones list', async () => {
    const store = useZonesStore()
    vi.spyOn(store, 'fetchZones').mockResolvedValue([])
    vi.spyOn(store, 'fetchPersons').mockResolvedValue([])

    store.zones = [
      {
        id: 'zone-home',
        name: 'Casa',
        latitude: 41.9028,
        longitude: 12.4964,
        radius: 100,
        icon: '🏠',
        passive: false,
        created_at: new Date().toISOString(),
      },
    ]

    store.persons = [
      {
        id: 'person-mario',
        name: 'Mario Rossi',
        state: 'home',
        device_trackers: ['device_tracker.iphone_mario'],
        updated_at: new Date().toISOString(),
      },
    ]

    const wrapper = mount(ZonesView)
    await flushPromises()

    expect(wrapper.text()).toContain('Zone Geografiche & Presenza')
    expect(wrapper.find('svg.radar-svg').exists()).toBe(true)
    expect(wrapper.text()).toContain('Casa')
    expect(wrapper.text()).toContain('Mario Rossi')
    expect(wrapper.text()).toContain('device_tracker.iphone_mario')
  })

  it('opens create zone modal when button is clicked', async () => {
    const store = useZonesStore()
    vi.spyOn(store, 'fetchZones').mockResolvedValue([])
    vi.spyOn(store, 'fetchPersons').mockResolvedValue([])

    const wrapper = mount(ZonesView)
    await flushPromises()

    const btn = wrapper.find('button[aria-label="Crea una nuova zona"]')
    await btn.trigger('click')

    expect(wrapper.text()).toContain('Crea Nuova Zona Geografica')
  })

  it('renders Vacation Mode Simulator section', async () => {
    const store = useZonesStore()
    vi.spyOn(store, 'fetchZones').mockResolvedValue([])
    vi.spyOn(store, 'fetchPersons').mockResolvedValue([])

    const wrapper = mount(ZonesView)
    await flushPromises()

    expect(wrapper.text()).toContain('Simulatore di Presenza')
    expect(wrapper.text()).toContain('Modalità Vacanza')
    expect(wrapper.text()).toContain('variazione deterministica')
    expect(wrapper.text()).toContain('Azioni Simulate Registrate')
    expect(wrapper.find('.vacation-toggle').exists()).toBe(true)
    expect(wrapper.find('.vacation-toggle[aria-checked="false"]').exists()).toBe(true)
  })

  it('toggles Vacation Mode on button click', async () => {
    const store = useZonesStore()
    vi.spyOn(store, 'fetchZones').mockResolvedValue([])
    vi.spyOn(store, 'fetchPersons').mockResolvedValue([])

    const wrapper = mount(ZonesView)
    await flushPromises()

    const toggleBtn = wrapper.find('.vacation-toggle')
    expect(toggleBtn.exists()).toBe(true)

    await toggleBtn.trigger('click')
    await flushPromises()

    expect(apiClient.post).toHaveBeenCalledWith('/api/v1/presence/vacation', { enabled: true })
  })

  it('opens Add Simulated Action modal', async () => {
    const store = useZonesStore()
    vi.spyOn(store, 'fetchZones').mockResolvedValue([])
    vi.spyOn(store, 'fetchPersons').mockResolvedValue([])

    const wrapper = mount(ZonesView)
    await flushPromises()

    const addBtn = wrapper.find("button[aria-label=\"Aggiungi un'azione simulata\"]")
    expect(addBtn.exists()).toBe(true)
    await addBtn.trigger('click')

    expect(wrapper.text()).toContain('Aggiungi Azione Simulata')
    expect(wrapper.text()).toContain('Entity ID')
    expect(wrapper.text()).toContain('Orario Tipico')
  })
  it('restores saved vacation routines from the API', async () => {
    const store = useZonesStore()
    vi.spyOn(store, 'fetchZones').mockResolvedValue([])
    vi.spyOn(store, 'fetchPersons').mockResolvedValue([])
    const savedAction = {
      id: 'routine-1',
      entity_id: 'light.living_room',
      command: 'turn_on',
      typical_time: '20:30',
      time_of_day_s: 73800,
      days_of_week: [1, 3],
    }
    vi.spyOn(apiClient, 'get').mockImplementation(async (url: string) => {
      if (url.endsWith('/api/v1/presence/vacation/actions')) return [savedAction] as any
      if (url.endsWith('/api/v1/presence/vacation')) return { enabled: true, jitter_minutes: 15 } as any
      return null as any
    })

    const wrapper = mount(ZonesView)
    await flushPromises()

    expect(apiClient.get).toHaveBeenCalledWith('/api/v1/presence/vacation/actions')
    expect(wrapper.text()).toContain('light.living_room')
    expect(wrapper.text()).toContain('20:30')
    expect(wrapper.text()).toContain('Lunedì · Mercoledì')
    expect(wrapper.find('.vacation-toggle[aria-checked="true"]').exists()).toBe(true)
  })

  it('saves a vacation routine using the typical_time contract', async () => {
    const store = useZonesStore()
    vi.spyOn(store, 'fetchZones').mockResolvedValue([])
    vi.spyOn(store, 'fetchPersons').mockResolvedValue([])
    vi.spyOn(apiClient, 'post').mockResolvedValue({
      id: 'routine-new', entity_id: 'light.living_room',
      command: 'turn_on', typical_time: '20:30', time_of_day_s: 73800, days_of_week: [1, 3],
    } as any)

    const wrapper = mount(ZonesView)
    await flushPromises()
    await wrapper.find('button.va-add-btn').trigger('click')
    await wrapper.find('#va-entity').setValue('light.living_room')
    await wrapper.find('#va-command').setValue('turn_on')
    await wrapper.find('#va-time').setValue('20:30')
    await wrapper.find('form.modal-form').trigger('submit')
    await flushPromises()

    expect(apiClient.post).toHaveBeenCalledWith('/api/v1/presence/vacation/actions', {
      entity_id: 'light.living_room', command: 'turn_on', typical_time: '20:30', days_of_week: [],
    })
    expect(wrapper.text()).toContain('light.living_room')
    expect(wrapper.text()).toContain('20:30')
  })

  it('sends selected weekdays with a vacation routine', async () => {
    const store = useZonesStore()
    vi.spyOn(store, 'fetchZones').mockResolvedValue([])
    vi.spyOn(store, 'fetchPersons').mockResolvedValue([])
    vi.spyOn(apiClient, 'post').mockResolvedValue({
      id: 'routine-weekdays', entity_id: 'cover.living_room',
      command: 'open', typical_time: '07:30', time_of_day_s: 27000,
      days_of_week: [1, 3, 5],
    } as any)

    const wrapper = mount(ZonesView)
    await flushPromises()
    await wrapper.find('button.va-add-btn').trigger('click')
    await wrapper.find('#va-entity').setValue('cover.living_room')
    await wrapper.find('#va-command').setValue('open')
    await wrapper.find('#va-time').setValue('07:30')
    await wrapper.find('#va-days').setValue(['1', '3', '5'])
    await wrapper.find('form.modal-form').trigger('submit')
    await flushPromises()

    expect(apiClient.post).toHaveBeenCalledWith('/api/v1/presence/vacation/actions', {
      entity_id: 'cover.living_room', command: 'open', typical_time: '07:30',
      days_of_week: [1, 3, 5],
    })
  })

  it('deletes a saved vacation routine and updates the list', async () => {
    const store = useZonesStore()
    vi.spyOn(store, 'fetchZones').mockResolvedValue([])
    vi.spyOn(store, 'fetchPersons').mockResolvedValue([])
    const savedAction = {
      id: 'routine-1', entity_id: 'light.living_room',
      command: 'turn_on', typical_time: '20:30',
    }
    vi.spyOn(apiClient, 'get').mockImplementation(async (url: string) => {
      if (url.endsWith('/api/v1/presence/vacation/actions')) return [savedAction] as any
      if (url.endsWith('/api/v1/presence/vacation')) return { enabled: false, jitter_minutes: 15 } as any
      return null as any
    })
    vi.stubGlobal('confirm', vi.fn(() => true))

    const wrapper = mount(ZonesView)
    await flushPromises()
    await wrapper.find('.va-remove-btn').trigger('click')
    await flushPromises()

    expect(apiClient.delete).toHaveBeenCalledWith('/api/v1/presence/vacation/actions/routine-1')
    expect(wrapper.text()).not.toContain('light.living_room')
  })

  it('shows a localized error when a vacation routine cannot be deleted', async () => {
    const store = useZonesStore()
    vi.spyOn(store, 'fetchZones').mockResolvedValue([])
    vi.spyOn(store, 'fetchPersons').mockResolvedValue([])
    const savedAction = {
      id: 'routine-1', entity_id: 'light.living_room',
      command: 'turn_on', typical_time: '20:30',
    }
    vi.spyOn(apiClient, 'get').mockImplementation(async (url: string) => {
      if (url.endsWith('/api/v1/presence/vacation/actions')) return [savedAction] as any
      if (url.endsWith('/api/v1/presence/vacation')) return { enabled: false, jitter_minutes: 15 } as any
      return null as any
    })
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    vi.mocked(apiClient.delete).mockRejectedValue(new Error('network unavailable'))

    const wrapper = mount(ZonesView)
    await flushPromises()
    await wrapper.find('.va-remove-btn').trigger('click')
    await flushPromises()

    expect(wrapper.find('[role="alert"]').exists()).toBe(true)
    expect(wrapper.text()).toContain("Impossibile eliminare l'azione simulata.")
  })

})


