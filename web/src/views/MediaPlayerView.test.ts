import { describe, it, expect, beforeEach, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { setActivePinia, createPinia } from 'pinia'
import MediaPlayerView from './MediaPlayerView.vue'
import { apiClient } from '../api/client'

describe('MediaPlayerView.vue', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.spyOn(apiClient, 'get').mockImplementation(async (url: string) => {
      if (url.includes('/api/v1/media/bluetooth')) {
        return {
          powered: false,
          discoverable: false,
          pairable: false,
          discovering: false,
          connected_devices: [],
          auto_power_off_minutes: 30,
          idle_seconds: 0
        } as any
      }
      if (url.includes('/api/v1/media/players')) {
        return [
          {
            id: 'media_living',
            name: 'Speaker Salotto',
            platform: 'dlna',
            endpoint: '192.168.1.25:1400/desc.xml',
            state: '',
            volume: 0,
            muted: false,
            capabilities: [],
            control_available: false,
            connection_error: 'AirPlay bridge returned no response'
          }
        ] as any
      }
      if (url.includes('/api/v1/areas')) return [] as any
      return null as any
    })
    vi.spyOn(apiClient, 'post').mockImplementation(async (url: string) => {
      if (url.includes('/api/v1/media/bluetooth/power')) {
        return {
          powered: true,
          discoverable: false,
          pairable: false,
          discovering: false,
          connected_devices: [],
          auto_power_off_minutes: 30,
          idle_seconds: 0
        } as any
      }
      return { success: true } as any
    })
  })

  it('renders registered devices without pretending they are connected', async () => {
    const wrapper = mount(MediaPlayerView)
    await flushPromises()

    expect(wrapper.text()).toContain('Audio Multi-room')
    expect(wrapper.text()).toContain('Speaker Salotto')
    expect(wrapper.text()).toContain('Solo registrato')
    expect(wrapper.text()).toContain('Renderer non raggiungibile')
    expect(wrapper.text()).toContain('AirPlay bridge returned no response')
    expect(wrapper.find('.player-play-submit').attributes()).toHaveProperty('disabled')
    expect(wrapper.find('.vol-slider').exists()).toBe(false)
  })

  it('does not send playback commands when no real transport is available', async () => {
    const wrapper = mount(MediaPlayerView)
    await flushPromises()

    expect(wrapper.find('.player-play-submit').attributes()).toHaveProperty('disabled')
    expect(apiClient.post).not.toHaveBeenCalled()
  })

  it('keeps voice announcements disabled because no TTS audio source is configured', async () => {
    const wrapper = mount(MediaPlayerView)
    await flushPromises()

    const broadcastBtn = wrapper.find('.broadcast-trigger-btn')
    expect(broadcastBtn.exists()).toBe(true)
    expect(broadcastBtn.attributes()).toHaveProperty('disabled')
    expect(broadcastBtn.attributes('title')).toContain('TTS')
  })

  it('opens the manual device registration modal', async () => {
    const wrapper = mount(MediaPlayerView)
    await flushPromises()

    const addBtn = wrapper.find('.add-player-btn')
    expect(addBtn.exists()).toBe(true)

    await addBtn.trigger('click')
    await wrapper.vm.$nextTick()

    expect(wrapper.find('.modal-backdrop').exists()).toBe(true)
    expect(wrapper.text()).toContain('Registra dispositivo audio')
    expect(wrapper.text()).toContain('endpoint')
  })

  it('shows Bluetooth power controls and sends the requested state', async () => {
    const wrapper = mount(MediaPlayerView)
    await flushPromises()

    expect(wrapper.text()).toContain('Bluetooth Raspberry Pi')
    expect(wrapper.text()).toContain('Attiva Bluetooth')

    await wrapper.find('.bluetooth-panel .bluetooth-power-btn').trigger('click')
    await flushPromises()

    expect(apiClient.post).toHaveBeenCalledWith('/api/v1/media/bluetooth/power', { powered: true })
    expect(wrapper.text()).toContain('Disattiva Bluetooth')
  })

  it('starts a real renderer discovery request', async () => {
    const wrapper = mount(MediaPlayerView)
    await flushPromises()

    await wrapper.find('.discover-btn').trigger('click')
    await flushPromises()

    expect(apiClient.post).toHaveBeenCalledWith('/api/v1/media/discover', {})
    expect(wrapper.text()).toContain('Nessun renderer trovato')
  })
})
