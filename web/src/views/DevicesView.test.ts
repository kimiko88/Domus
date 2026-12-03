import { describe, it, expect, beforeEach, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { setActivePinia, createPinia } from 'pinia'
import DevicesView from './DevicesView.vue'
import { apiClient } from '../api/client'
import { useDevicesStore } from '../stores/devices'
import { useEntitiesStore } from '../stores/entities'
import { useAreasStore } from '../stores/areas'
import { useAuthStore } from '../stores/auth'
import { useNotificationsStore } from '../stores/notifications'
import type { Entity } from '../api/types'
import { i18n } from '../locales'

describe('DevicesView.vue', () => {
  let devicesStore: ReturnType<typeof useDevicesStore>
  let entitiesStore: ReturnType<typeof useEntitiesStore>

  beforeEach(() => {
    setActivePinia(createPinia())
    devicesStore = useDevicesStore()
    entitiesStore = useEntitiesStore()
    vi.spyOn(entitiesStore, 'fetchEntities').mockResolvedValue(entitiesStore.allEntities)
    vi.spyOn(apiClient, 'get').mockImplementation(async (url: string) => {
      if (url === '/api/v1/integrations/tuya-cloud/config') return { configured: false }
      if (url === '/api/v1/network/discovered') return []
      throw new Error(`No API fixture for ${url}`)
    })
  })

  it('renders device list with status and integration info', async () => {
    devicesStore.devices = [
      {
        id: 'dev_1',
        name: 'Aqara Motion Sensor',
        integration_id: 'zigbee2mqtt',
        manufacturer: 'Xiaomi',
        model: 'RTCGQ11LM',
        status: 'online',
        created_at: '',
        updated_at: ''
      },
      {
        id: 'dev_2',
        name: 'Sonoff Smart Plug',
        integration_id: 'mqtt_generic',
        manufacturer: 'Sonoff',
        model: 'S26',
        status: 'offline',
        created_at: '',
        updated_at: ''
      }
    ]

    vi.spyOn(devicesStore, 'fetchDevices').mockResolvedValue(devicesStore.devices)

    const wrapper = mount(DevicesView, {
      global: { plugins: [i18n] }
    })
    await wrapper.vm.$nextTick()

    expect(wrapper.text()).toContain('Aqara Motion Sensor')
    expect(wrapper.text()).toContain('Sonoff Smart Plug')
    expect(wrapper.text()).toContain('Xiaomi')
    expect(wrapper.text()).toContain('zigbee2mqtt')
  })

  it('filters devices by status', async () => {
    devicesStore.devices = [
      {
        id: 'dev_1',
        name: 'Online Bulb',
        integration_id: 'mqtt_generic',
        status: 'online',
        created_at: '',
        updated_at: ''
      },
      {
        id: 'dev_2',
        name: 'Offline Switch',
        integration_id: 'mqtt_generic',
        status: 'offline',
        created_at: '',
        updated_at: ''
      }
    ]

    const wrapper = mount(DevicesView, {
      global: { plugins: [i18n] }
    })
    await wrapper.vm.$nextTick()

    const onlineLabel = i18n.global.t('devices.filterOnline', { count: 1 })
    const onlineFilter = wrapper.findAll('.filter-pill').find((p) => p.text().includes(onlineLabel))
    expect(onlineFilter).toBeDefined()
    await onlineFilter!.trigger('click')

    expect(wrapper.text()).toContain('Online Bulb')
    expect(wrapper.text()).not.toContain('Offline Switch')
  })

  it('shows registry and Tuya Cloud devices together without duplicating LocalTuya devices', async () => {
    devicesStore.devices = [
      {
        id: 'tuya_device-1',
        external_id: 'device-1',
        name: 'Lampada soggiorno',
        integration_id: 'tuya_local',
        manufacturer: 'Tuya',
        status: 'offline',
        created_at: '',
        updated_at: ''
      },
      {
        id: 'zigbee-1',
        name: 'Sensore ingresso',
        integration_id: 'zigbee2mqtt',
        manufacturer: 'Aqara',
        status: 'online',
        created_at: '',
        updated_at: ''
      }
    ]
    vi.spyOn(devicesStore, 'fetchDevices').mockResolvedValue(devicesStore.devices)
    vi.mocked(apiClient.get).mockImplementation(async (url: string) => {
      if (url === '/api/v1/integrations/tuya-cloud/config') return { configured: true }
      if (url === '/api/v1/integrations/tuya-cloud/devices') {
        return {
          devices: [
            {
              id: 'device-1',
              name: 'Lampada soggiorno',
              product_name: 'Smart Bulb',
              online: true,
              local_configured: true,
              local_active: true,
              local_ip: '192.168.1.31'
            },
            {
              id: 'device-2',
              name: 'Presa studio',
              product_name: 'Smart Plug',
              online: false,
              local_configured: false
            }
          ]
        }
      }
      return []
    })

    const wrapper = mount(DevicesView, { global: { plugins: [i18n] } })
    await wrapper.vm.$nextTick()
    await new Promise(resolve => setTimeout(resolve, 10))

    expect(wrapper.findAll('.device-card')).toHaveLength(3)
    expect(wrapper.text()).toContain('Lampada soggiorno')
    expect(wrapper.text()).toContain('Presa studio')
    expect(wrapper.text()).toContain('Sensore ingresso')
    expect(wrapper.text()).toContain('Tuya Cloud · LocalTuya')
    expect(wrapper.text()).toContain('192.168.1.31')

    await wrapper.find('#devices-search').setValue('Presa studio')
    expect(wrapper.findAll('.device-card')).toHaveLength(1)
    expect(wrapper.text()).toContain('Presa studio')
    expect(wrapper.text()).not.toContain('Sensore ingresso')

    await wrapper.find('#devices-search').setValue('')
    await wrapper.find('#devices-integration-filter').setValue('tuya_cloud')
    expect(wrapper.findAll('.device-card')).toHaveLength(1)
    expect(wrapper.text()).toContain('Presa studio')
    expect(wrapper.text()).not.toContain('Lampada soggiorno')
  })

  it('shows integration-backed entities as devices when the registry has no device row', async () => {
    const integratedEntity: Entity = {
      id: 'sensor.shelly_temperature',
      entity_key: 'sensor.shelly_temperature',
      device_id: 'shelly-plus-1',
      domain: 'sensor',
      name: 'Temperatura salotto',
      state: '21.4',
      attributes: {
        integration_id: 'shelly',
        manufacturer: 'Shelly',
        model: 'Plus 1'
      },
      last_changed: '',
      last_updated: ''
    }
    entitiesStore.entities[integratedEntity.id] = integratedEntity
    vi.spyOn(devicesStore, 'fetchDevices').mockResolvedValue([])

    const wrapper = mount(DevicesView, { global: { plugins: [i18n] } })
    await wrapper.vm.$nextTick()

    expect(wrapper.text()).toContain('Temperatura salotto')
    expect(wrapper.text()).toContain('Shelly')
    expect(wrapper.text()).toContain('Integrato · shelly')
    expect(wrapper.findAll('.device-card')).toHaveLength(1)
  })

  it('lets administrators assign a registered device to a room and clear the assignment', async () => {
    const areasStore = useAreasStore()
    const authStore = useAuthStore()
    areasStore.areas = [{ id: 'living-room', name: 'Salotto' }]
    authStore.user = {
      id: 'admin-1',
      username: 'admin',
      role: 'admin',
      created_at: '',
      updated_at: ''
    }

    devicesStore.devices = [{
      id: 'device-room-1',
      name: 'Sensore temperatura',
      integration_id: 'mqtt_generic',
      area_id: '',
      status: 'online',
      created_at: '',
      updated_at: ''
    }]
    vi.spyOn(devicesStore, 'fetchDevices').mockResolvedValue(devicesStore.devices)
    const putSpy = vi.spyOn(apiClient, 'put').mockResolvedValue({
      device_id: 'device-room-1',
      area_id: 'living-room',
      device_updated: true,
      updated_entities: 1
    })

    const wrapper = mount(DevicesView, { global: { plugins: [i18n] } })
    await wrapper.vm.$nextTick()
    const roomSelect = wrapper.find('#device-room-device-room-1')
    expect(roomSelect.exists()).toBe(true)
    expect(roomSelect.findAll('option').map(option => option.text())).toContain('Salotto')

    await roomSelect.setValue('living-room')
    await new Promise(resolve => setTimeout(resolve, 0))
    expect(putSpy).toHaveBeenCalledWith('/api/v1/devices/device-room-1/area', {
      area_id: 'living-room'
    })
    await wrapper.vm.$nextTick()
    expect(wrapper.text()).toContain('Sensore temperatura')
    expect((roomSelect.element as HTMLSelectElement).value).toBe('living-room')

    putSpy.mockResolvedValueOnce({
      device_id: 'device-room-1',
      area_id: '',
      device_updated: true,
      updated_entities: 1
    })
    await roomSelect.setValue('')
    await new Promise(resolve => setTimeout(resolve, 0))
    expect(putSpy).toHaveBeenLastCalledWith('/api/v1/devices/device-room-1/area', {
      area_id: null
    })
  })

  it('lets administrators assign a legacy LocalTuya entity to a room when device_id is absent', async () => {
    const areasStore = useAreasStore()
    const authStore = useAuthStore()
    areasStore.areas = [{ id: 'bedroom', name: 'Camera' }]
    authStore.user = {
      id: 'admin-legacy',
      username: 'admin',
      role: 'admin',
      created_at: '',
      updated_at: ''
    }
    entitiesStore.entities['sensor.tuya_legacy_thermo'] = {
      id: 'sensor.tuya_legacy_thermo',
      entity_key: 'sensor.tuya_legacy_thermo',
      domain: 'sensor',
      name: 'Termoigrometro Tuya',
      state: 'active',
      attributes: { integration_id: 'tuya_local' },
      last_changed: '',
      last_updated: ''
    }
    vi.spyOn(devicesStore, 'fetchDevices').mockResolvedValue([])
    const putSpy = vi.spyOn(apiClient, 'put').mockResolvedValue({
      device_id: 'tuya_legacy_thermo',
      area_id: 'bedroom',
      device_updated: true,
      device_created: true,
      updated_entities: 1
    })

    const wrapper = mount(DevicesView, { global: { plugins: [i18n] } })
    await wrapper.vm.$nextTick()

    const roomSelect = wrapper.find('#device-room-tuya_legacy_thermo')
    expect(roomSelect.exists()).toBe(true)
    await roomSelect.setValue('bedroom')
    await new Promise(resolve => setTimeout(resolve, 0))

    expect(putSpy).toHaveBeenCalledWith('/api/v1/devices/tuya_legacy_thermo/area', {
      area_id: 'bedroom',
      external_id: 'legacy_thermo',
      name: 'Termoigrometro Tuya',
      integration_id: 'tuya_local',
      online: true,
      manufacturer: 'Tuya',
      model: undefined
    })
    expect(wrapper.text()).toContain('Termoigrometro Tuya')
    expect((roomSelect.element as HTMLSelectElement).value).toBe('bedroom')
  })

  it('allows administrators to assign Smart Life OAuth devices that are not yet in the registry', async () => {
    const areasStore = useAreasStore()
    const authStore = useAuthStore()
    areasStore.areas = [{ id: 'living-room', name: 'Salotto' }]
    authStore.user = {
      id: 'admin-oauth',
      username: 'admin',
      role: 'admin',
      created_at: '',
      updated_at: ''
    }
    vi.spyOn(areasStore, 'fetchAreas').mockResolvedValue(areasStore.areas)
    vi.spyOn(devicesStore, 'fetchDevices').mockResolvedValue([])
    vi.mocked(apiClient.get).mockImplementation(async (url: string) => {
      if (url === '/api/v1/integrations/tuya-cloud/config') return { configured: false }
      if (url === '/api/v1/integrations/tuya-oauth/status') return { connected: true }
      if (url === '/api/v1/integrations/tuya-oauth/devices') {
        return {
          devices: [{
            id: 'oauth-sensor-1',
            name: 'Sensore Smart Life',
            product_name: 'Temperature sensor',
            category: 'temperature_sensor',
            online: true
          }]
        }
      }
      if (url === '/api/v1/network/discovered') return []
      throw new Error(`Unexpected API GET: ${url}`)
    })
    const putSpy = vi.spyOn(apiClient, 'put').mockResolvedValue({
      device_id: 'tuya_oauth-sensor-1',
      area_id: 'living-room',
      device_updated: true,
      device_created: true,
      updated_entities: 0
    })

    const wrapper = mount(DevicesView, { global: { plugins: [i18n] } })
    await new Promise(resolve => setTimeout(resolve, 0))

    expect(wrapper.text()).toContain('Sensore Smart Life')
    const roomSelect = wrapper.find('#device-room-tuya_oauth-sensor-1')
    expect(roomSelect.exists()).toBe(true)
    expect(roomSelect.findAll('option').map(option => option.text())).toContain('Salotto')

    await roomSelect.setValue('living-room')
    await new Promise(resolve => setTimeout(resolve, 0))

    expect(putSpy).toHaveBeenCalledWith('/api/v1/devices/tuya_oauth-sensor-1/area', {
      area_id: 'living-room',
      external_id: 'oauth-sensor-1',
      name: 'Sensore Smart Life',
      integration_id: 'tuya_oauth',
      online: true,
      manufacturer: 'Tuya',
      model: 'Temperature sensor'
    })
  })

  it('lists and assigns a configured LocalTuya device when the central device registry has no row', async () => {
    const areasStore = useAreasStore()
    const authStore = useAuthStore()
    areasStore.areas = [{ id: 'office', name: 'Studio' }]
    authStore.user = {
      id: 'admin-local',
      username: 'admin',
      role: 'admin',
      created_at: '',
      updated_at: ''
    }
    vi.spyOn(areasStore, 'fetchAreas').mockResolvedValue(areasStore.areas)
    vi.spyOn(devicesStore, 'fetchDevices').mockResolvedValue([])
    vi.mocked(apiClient.get).mockImplementation(async (url: string) => {
      if (url === '/api/v1/integrations/tuya-cloud/config') return { configured: false }
      if (url === '/api/v1/integrations/tuya-oauth/status') return { connected: false }
      if (url === '/api/v1/integrations/tuya-local/devices') {
        return {
          devices: [{
            device_id: 'local-only-sensor',
            name: 'Sensore Tuya LAN',
            category: 'sensor',
            connected: true,
            ip: '192.168.1.55'
          }]
        }
      }
      if (url === '/api/v1/network/discovered') return []
      throw new Error(`Unexpected API GET: ${url}`)
    })
    const putSpy = vi.spyOn(apiClient, 'put').mockResolvedValue({
      device_id: 'tuya_local-only-sensor',
      area_id: 'office',
      device_updated: true,
      device_created: true,
      updated_entities: 0
    })

    const wrapper = mount(DevicesView, { global: { plugins: [i18n] } })
    await new Promise(resolve => setTimeout(resolve, 0))

    expect(wrapper.text()).toContain('Sensore Tuya LAN')
    const roomSelect = wrapper.find('#device-room-tuya_local-only-sensor')
    expect(roomSelect.exists()).toBe(true)
    expect(wrapper.text()).toContain('192.168.1.55')

    await roomSelect.setValue('office')
    await new Promise(resolve => setTimeout(resolve, 0))

    expect(putSpy).toHaveBeenCalledWith('/api/v1/devices/tuya_local-only-sensor/area', {
      area_id: 'office',
      external_id: 'local-only-sensor',
      name: 'Sensore Tuya LAN',
      integration_id: 'tuya_local',
      online: true,
      manufacturer: 'Tuya',
      model: 'sensor'
    })
  })

  it('does not expose room editing to non-administrator accounts', async () => {
    const authStore = useAuthStore()
    authStore.user = {
      id: 'operator-1',
      username: 'operator',
      role: 'operator',
      created_at: '',
      updated_at: ''
    }
    devicesStore.devices = [{
      id: 'device-room-2',
      name: 'Presa studio',
      integration_id: 'mqtt_generic',
      status: 'online',
      created_at: '',
      updated_at: ''
    }]
    vi.spyOn(devicesStore, 'fetchDevices').mockResolvedValue(devicesStore.devices)

    const wrapper = mount(DevicesView, { global: { plugins: [i18n] } })
    await wrapper.vm.$nextTick()
    expect(wrapper.find('#device-room-device-room-2').exists()).toBe(false)
  })

  it('renders empty state without crashing when devices list is empty or null', async () => {
    devicesStore.devices = [] as any
    vi.spyOn(devicesStore, 'fetchDevices').mockResolvedValue([])

    const wrapper = mount(DevicesView, {
      global: { plugins: [i18n] }
    })
    await wrapper.vm.$nextTick()

    expect(wrapper.find('.empty-state').exists()).toBe(true)
  })
})

  it('does not report Matter as paired when the commissioning service is unavailable', async () => {
    vi.spyOn(devicesStore, 'fetchDevices').mockResolvedValue([])
    const notifications = useNotificationsStore()
    const notificationError = vi.spyOn(notifications, 'error')
    const postSpy = vi.spyOn(apiClient, 'post').mockRejectedValue({
      response: { data: { message: 'Matter stack unavailable' } }
    })

    const wrapper = mount(DevicesView, { global: { plugins: [i18n] } })
    await wrapper.vm.$nextTick()

    await wrapper.find('.header-actions .btn-action-primary').trigger('click')
    const pairingInput = wrapper.find('input[maxlength="25"]')
    await pairingInput.setValue('3497012345')
    await wrapper.find('.modal-footer .btn-primary').trigger('click')

    await new Promise(resolve => setTimeout(resolve, 0))

    expect(postSpy).toHaveBeenCalledWith('/api/v1/hardware/matter/commission', { code: '3497012345' })
    expect(notificationError).toHaveBeenCalled()
    expect(wrapper.find('input[maxlength="25"]').exists()).toBe(true)
    expect(wrapper.text()).not.toContain('Matter device paired successfully')
  })
