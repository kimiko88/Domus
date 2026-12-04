import { describe, it, expect, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import AppTourModal from './AppTourModal.vue'
import { useTourStore } from '../../stores/tour'
import { i18n } from '../../locales'
import { createRouter, createMemoryHistory } from 'vue-router'

const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: { template: '<div />' } }] })

describe('AppTourModal.vue', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    localStorage.clear()
  })

  it('does not render when tour is closed', () => {
    const store = useTourStore()
    store.isOpen = false

    const wrapper = mount(AppTourModal, {
      global: {
        plugins: [i18n, router]
      }
    })

    expect(wrapper.find('.tour-backdrop').exists()).toBe(false)
  })

  it('renders modal content when tour is open', () => {
    const store = useTourStore()
    store.startTour()

    const wrapper = mount(AppTourModal, {
      global: {
        plugins: [i18n, router]
      }
    })

    expect(wrapper.find('.tour-backdrop').exists()).toBe(true)
    expect(wrapper.find('.step-title').exists()).toBe(true)
    expect(wrapper.find('.btn-skip').exists()).toBe(true)
    expect(wrapper.findAll('.dot-indicator')).toHaveLength(12)
  })

  it('navigates next and prev steps on button click', async () => {
    const store = useTourStore()
    store.startTour()

    const wrapper = mount(AppTourModal, {
      global: {
        plugins: [i18n, router]
      }
    })

    expect(store.currentStep).toBe(0)
    const nextBtn = wrapper.find('.btn-next')
    await nextBtn.trigger('click')
    expect(store.currentStep).toBe(1)

    const prevBtn = wrapper.find('.btn-prev')
    await prevBtn.trigger('click')
    expect(store.currentStep).toBe(0)
  })

  it('opens the current guide section without completing the tour', async () => {
    const store = useTourStore()
    store.startTour()
    store.goToStep(2)

    const wrapper = mount(AppTourModal, { global: { plugins: [i18n, router] } })
    expect(wrapper.find('.btn-open-section').exists()).toBe(true)
    await wrapper.find('.btn-open-section').trigger('click')
    await flushPromises()

    expect(router.currentRoute.value.path).toBe('/integrations')
    expect(store.isOpen).toBe(false)
    expect(store.isCompleted).toBe(false)
    expect(store.currentStep).toBe(2)
  })

  it('skips the tour when skip button is clicked', async () => {
    const store = useTourStore()
    store.startTour()

    const wrapper = mount(AppTourModal, {
      global: {
        plugins: [i18n, router]
      }
    })

    const skipBtn = wrapper.find('.btn-skip')
    await skipBtn.trigger('click')
    expect(store.isOpen).toBe(false)
    expect(store.isCompleted).toBe(true)
  })
})
