import { describe, it, expect, beforeEach, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { setActivePinia, createPinia } from 'pinia'
import MediaPlayerView from './MediaPlayerView.vue'
import { apiClient } from '../api/client'

describe('MediaPlayerView.vue', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.spyOn(apiClient, 'get').mockImplementation(async (url: string) => {
      if (url.includes('/api/v1/media/players')) {
        return [
          {
            id: 'media_living',
            name: 'Speaker Salotto',
            platform: 'dlna',
            state: 'idle',
            volume: 0.5,
            muted: false,
            control_available: false
          }
        ] as any
      }
      return null as any
    })
    vi.spyOn(apiClient, 'post').mockResolvedValue({ success: true } as any)
  })

  it('renders registered devices without pretending they are connected', async () => {
    const wrapper = mount(MediaPlayerView)
    await flushPromises()

    expect(wrapper.text()).toContain('Audio Multi-room')
    expect(wrapper.text()).toContain('Speaker Salotto')
    expect(wrapper.text()).toContain('Solo registrato')
    expect(wrapper.text()).toContain('Driver audio non configurato')
    expect(wrapper.find('.play-btn').attributes()).toHaveProperty('disabled')
    expect(wrapper.find('.vol-slider').attributes()).toHaveProperty('disabled')
  })

  it('does not send playback commands when no real transport is available', async () => {
    const wrapper = mount(MediaPlayerView)
    await flushPromises()

    expect(wrapper.find('.play-btn').attributes()).toHaveProperty('disabled')
    expect(apiClient.post).not.toHaveBeenCalled()
  })

  it('keeps voice announcements disabled without a controllable speaker', async () => {
    const wrapper = mount(MediaPlayerView)
    await flushPromises()

    const broadcastBtn = wrapper.find('.broadcast-trigger-btn')
    expect(broadcastBtn.exists()).toBe(true)
    expect(broadcastBtn.attributes()).toHaveProperty('disabled')
    expect(wrapper.find('.modal-backdrop').exists()).toBe(false)
  })

  it('opens the device registration modal', async () => {
    const wrapper = mount(MediaPlayerView)
    await flushPromises()

    const addBtn = wrapper.find('.add-player-btn')
    expect(addBtn.exists()).toBe(true)

    await addBtn.trigger('click')
    await wrapper.vm.$nextTick()

    expect(wrapper.find('.modal-backdrop').exists()).toBe(true)
    expect(wrapper.text()).toContain('Registra dispositivo audio')
    expect(wrapper.text()).toContain('non abilita la riproduzione')
  })
})
