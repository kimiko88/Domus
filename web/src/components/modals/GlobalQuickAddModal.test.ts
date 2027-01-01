import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { apiClient } from '../../api/client'
import { i18n } from '../../locales'
import GlobalQuickAddModal from './GlobalQuickAddModal.vue'

vi.mock('../../api/client', () => ({
  apiClient: { get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() }
}))

describe('GlobalQuickAddModal.vue', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
  })

  function mountModal() {
    return mount(GlobalQuickAddModal, {
      props: { isOpen: true },
      global: { plugins: [createPinia(), i18n], stubs: { teleport: true } }
    })
  }

  it('creates a shopping item without navigating away', async () => {
    vi.mocked(apiClient.post).mockResolvedValue({ id: 'item-1' })
    const wrapper = mountModal()
    await wrapper.get('input[placeholder="Es. Latte"]').setValue('Latte')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(apiClient.post).toHaveBeenCalledWith('/api/v1/shopping', expect.objectContaining({
      name: 'Latte',
      category: 'alimentari'
    }))
    expect(wrapper.emitted('created')?.[0]).toEqual(['shopping'])
    expect(wrapper.emitted('close')).toHaveLength(1)
    wrapper.unmount()
  })

  it('creates a maintenance record with planned status', async () => {
    vi.mocked(apiClient.post).mockResolvedValue({ id: 'maintenance-1' })
    const wrapper = mountModal()
    await wrapper.get('[data-testid="quick-add-type-maintenance"]').trigger('click')
    expect(wrapper.get('[data-testid="quick-add-type-maintenance"]').attributes('aria-pressed')).toBe('true')
    await wrapper.get('[data-testid="quick-add-maintenance-title"]').setValue('Controllo caldaia')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(apiClient.post).toHaveBeenCalledWith('/api/v1/home-care/maintenance', expect.objectContaining({
      title: 'Controllo caldaia',
      status: 'planned',
      recurrence: 'none'
    }))
    wrapper.unmount()
  })
})
