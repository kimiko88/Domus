import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { apiClient } from '../../api/client'
import { useNotificationsStore } from '../../stores/notifications'
import { i18n } from '../../locales'
import ActionableNotificationsModal from './ActionableNotificationsModal.vue'

vi.mock('../../api/client', () => ({
  apiClient: { get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() }
}))

describe('ActionableNotificationsModal.vue', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
  })

  it('opens the internal resource linked by an actionable notification', async () => {
    const pinia = createPinia()
    setActivePinia(pinia)
    const store = useNotificationsStore()
    store.actionableNotifications = [{
      id: 'notif-doorbell',
      title: 'Campanello',
      message: 'Qualcuno è alla porta',
      resource_route: '/cameras',
      critical: true,
      actions: [],
      created_at: '2027-01-01T10:00:00Z'
    }]
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [{ path: '/cameras', component: { template: '<div />' } }]
    })
    const wrapper = mount(ActionableNotificationsModal, {
      props: { isOpen: true },
      global: { plugins: [pinia, i18n, router], stubs: { teleport: true } }
    })

    expect(wrapper.find('.btn-open-resource').exists()).toBe(true)
    await wrapper.get('.btn-open-resource').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/cameras')
    expect(wrapper.emitted('close')).toHaveLength(1)
    wrapper.unmount()
  })

  it('does not render a resource link for external URLs', async () => {
    const pinia = createPinia()
    setActivePinia(pinia)
    useNotificationsStore().actionableNotifications = [{
      id: 'notif-external',
      title: 'Avviso',
      message: 'Dettagli',
      resource_route: 'https://example.com',
      actions: [],
      created_at: '2027-01-01T10:00:00Z'
    }]
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/', component: { template: '<div />' } }] })
    const wrapper = mount(ActionableNotificationsModal, {
      props: { isOpen: true },
      global: { plugins: [pinia, i18n, router], stubs: { teleport: true } }
    })
    expect(wrapper.find('.btn-open-resource').exists()).toBe(false)
    wrapper.unmount()
  })

  it('disables an action while its request is pending', async () => {
    const pinia = createPinia()
    setActivePinia(pinia)
    useNotificationsStore().actionableNotifications = [{
      id: 'notif-action',
      title: 'Avviso',
      message: 'Esegui azione',
      actions: [{ id: 'ack', title: 'Conferma' }],
      created_at: '2027-01-01T10:00:00Z'
    }]
    let resolveRequest!: (value: unknown) => void
    vi.mocked(apiClient.post).mockReturnValue(new Promise(resolve => { resolveRequest = resolve }) as never)
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/', component: { template: '<div />' } }] })
    const wrapper = mount(ActionableNotificationsModal, {
      props: { isOpen: true },
      global: { plugins: [pinia, i18n, router], stubs: { teleport: true } }
    })
    const action = wrapper.get('.btn-action')
    const click = action.trigger('click')
    await wrapper.vm.$nextTick()
    expect(action.attributes('disabled')).toBeDefined()
    resolveRequest({})
    await click
    await flushPromises()
    wrapper.unmount()
  })
})
