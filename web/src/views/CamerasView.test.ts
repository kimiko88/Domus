import { describe, it, expect, beforeEach, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { setActivePinia, createPinia } from 'pinia'
import CamerasView from './CamerasView.vue'
import { i18n } from '../locales'
import { apiClient } from '../api/client'

describe('CamerasView.vue', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.spyOn(apiClient, 'get').mockImplementation(async (url: string) => {
      if (url.includes('/api/v1/cameras/events')) {
        return [
          {
            id: 'det_1',
            camera_id: 'cam_front',
            label: 'person',
            score: 0.95,
            detected_at: '14:22'
          }
        ] as any
      }
      if (url.includes('/api/v1/cameras/faces')) {
        return [
          {
            id: 'face_marco',
            name: 'Marco Rossi',
            role: 'Amministratore',
            embedding: [0.5, 0.5, 0.5, 0.5]
          }
        ] as any
      }
      if (url.includes('/api/v1/cameras/plates')) {
        return [
          {
            plate_number: 'AB123CD',
            owner_name: 'Marco Rossi',
            vehicle_model: 'Tesla Model Y',
            auto_open_gate: true
          }
        ] as any
      }
      if (url.includes('/api/v1/cameras')) {
        return [
          {
            id: 'cam_front',
            name: 'Ingresso Principale',
            stream_url: 'rtsp://192.168.1.50/live',
            stream_type: 'webrtc',
            detection_enabled: true
          }
        ] as any
      }
      return null as any
    })
  })

  it('renders cameras view title and feeds', async () => {
    const wrapper = mount(CamerasView)
    await flushPromises()

    expect(wrapper.text()).toContain('Videosorveglianza & Visione AI')
    expect(wrapper.text()).toContain('Ingresso Principale')
    expect(wrapper.text()).toContain('WEBRTC')
  })

  it('renders Frigate AI detection events timeline', async () => {
    const wrapper = mount(CamerasView)
    await flushPromises()

    expect(wrapper.text()).toContain('Timeline Eventi Riconoscimento Locale')
    expect(wrapper.text()).toContain(i18n.global.t('cameras.view.detectionLabels.person'))
    expect(wrapper.text()).toContain('95%')
  })

  it('switches to Biometria e targhe AI tab and displays registered faces and plates', async () => {
    const wrapper = mount(CamerasView)
    await flushPromises()

    const biometricsBtn = wrapper.findAll('.btn-view-toggle').find(btn => btn.text().includes('Biometria e targhe AI'))
    expect(biometricsBtn).toBeDefined()
    await biometricsBtn?.trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain('Profili biometrici familiari')
    expect(wrapper.text()).toContain('Marco Rossi')
    expect(wrapper.text()).toContain('Targhe dei veicoli autorizzati (ALPR / ANPR)')
    expect(wrapper.text()).toContain('AB123CD')
    expect(wrapper.text()).toContain('Tesla Model Y')
    expect(wrapper.text()).toContain(i18n.global.t('cameras.view.biometricVectorMissing'))
    expect(wrapper.text()).not.toContain('94%')
  })

  it('distinguishes camera API failure from an empty camera list', async () => {
    vi.mocked(apiClient.get).mockRejectedValue(new Error('camera service unavailable'))

    const wrapper = mount(CamerasView)
    await flushPromises()

    expect(wrapper.text()).toContain(i18n.global.t('cameras.view.cameraLoadFailed'))
    expect(wrapper.find('[role="alert"]').exists()).toBe(true)
  })
})
