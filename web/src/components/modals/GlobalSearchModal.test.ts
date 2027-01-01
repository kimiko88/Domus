import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { apiClient } from '../../api/client'
import { i18n } from '../../locales'
import GlobalSearchModal from './GlobalSearchModal.vue'

vi.mock('../../api/client', () => ({
  apiClient: { get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() }
}))

describe('GlobalSearchModal.vue', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
    vi.useRealTimers()
  })

  it('searches each household resource type and opens the selected section', async () => {
    vi.mocked(apiClient.get).mockImplementation(async (url: string) => {
      if (url === '/api/v1/devices') return [{ id: 'device-1', name: 'Lampada cucina', integration_id: 'mqtt', status: 'online' }]
      if (url === '/api/v1/recipes') return { items: [{ id: 'recipe-1', title: 'Pasta al pomodoro', category: 'first_course' }], total: 1, page: 1, page_size: 100, total_pages: 1 }
      if (url === '/api/v1/medicines') return { items: [{ id: 'medicine-1', name: 'Paracetamolo', active_ingredient: 'Paracetamolo' }], total: 1, page: 1, page_size: 100, total_pages: 1 }
      if (url === '/api/v1/chores') return { items: [{ id: 'chore-1', title: 'Pulire cucina', status: 'pending' }], total: 1, page: 1, page_size: 100, total_pages: 1 }
      if (url === '/api/v1/home-care/documents') return [{ id: 'manual-1', title: 'Manuale caldaia', filename: 'caldaia.pdf', category: 'manual' }]
      return []
    })

    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/devices', component: { template: '<div />' } },
        { path: '/pantry', component: { template: '<div />' } },
        { path: '/medicines', component: { template: '<div />' } },
        { path: '/chores', component: { template: '<div />' } },
        { path: '/manuals', component: { template: '<div />' } }
      ]
    })
    const wrapper = mount(GlobalSearchModal, {
      props: { isOpen: true },
      global: { plugins: [createPinia(), i18n, router], stubs: { teleport: true } }
    })
    await wrapper.get('input[type="search"]').setValue('cucina')
    await new Promise(resolve => setTimeout(resolve, 270))
    await flushPromises()

    expect(apiClient.get).toHaveBeenCalledWith('/api/v1/chores', { page: 1, page_size: 100, q: 'cucina' })
    expect(wrapper.text()).toContain('Lampada cucina')
    expect(wrapper.text()).toContain('Pulire cucina')

    await wrapper.get('.global-search-result').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/devices')
    wrapper.unmount()
  })

  it('requires at least two characters and does not search for one character', async () => {
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/', component: { template: '<div />' } }] })
    const wrapper = mount(GlobalSearchModal, {
      props: { isOpen: true },
      global: { plugins: [createPinia(), i18n, router], stubs: { teleport: true } }
    })
    await wrapper.get('input[type="search"]').setValue('a')
    expect(apiClient.get).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain(i18n.global.t('globalSearch.minimumChars'))
    wrapper.unmount()
  })
})
