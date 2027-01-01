import { describe, it, expect, beforeEach } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import GuideView from './GuideView.vue'
import { useTourStore } from '../stores/tour'
import { i18n } from '../locales'
import { createRouter, createMemoryHistory } from 'vue-router'

const router = createRouter({
  history: createMemoryHistory(),
  routes: [{ path: '/guide', component: GuideView }]
})

describe('GuideView.vue', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    localStorage.clear()
  })

  it('renders hero title and subtitle', () => {
    const wrapper = mount(GuideView, {
      global: {
        plugins: [createPinia(), i18n, router]
      }
    })

    expect(wrapper.find('.hero-title').exists()).toBe(true)
    expect(wrapper.find('.hero-subtitle').exists()).toBe(true)
    expect(wrapper.find('.btn-tour-hero').exists()).toBe(true)
  })

  it('triggers tour store when start tour button is clicked', async () => {
    const pinia = createPinia()
    setActivePinia(pinia)
    const tourStore = useTourStore()

    const wrapper = mount(GuideView, {
      global: {
        plugins: [pinia, i18n, router]
      }
    })

    expect(tourStore.isOpen).toBe(false)
    const tourBtn = wrapper.find('.btn-tour-hero')
    await tourBtn.trigger('click')
    expect(tourStore.isOpen).toBe(true)
    expect(tourStore.currentStep).toBe(0)
  })

  it('filters topics by search query', async () => {
    const wrapper = mount(GuideView, {
      global: {
        plugins: [createPinia(), i18n, router]
      }
    })

    const initialCards = wrapper.findAll('.topic-card').length
    expect(initialCards).toBe(20)

    const searchInput = wrapper.find('.search-input')
    await searchInput.setValue('nonexistent_random_xyz')
    expect(wrapper.findAll('.topic-card').length).toBe(0)
    expect(wrapper.find('.empty-state').exists()).toBe(true)
  })

  it('searches inside topic highlights, not only titles and summaries', async () => {
    const wrapper = mount(GuideView, { global: { plugins: [createPinia(), i18n, router] } })
    await wrapper.find('.search-input').setValue('AIFA')
    const cards = wrapper.findAll('.topic-card')
    expect(cards).toHaveLength(1)
    await cards[0].find('.topic-header').trigger('click')
    expect(cards[0].text()).toContain('AIFA')
  })

  it('expands and collapses all guide sections', async () => {
    const wrapper = mount(GuideView, { global: { plugins: [createPinia(), i18n, router] } })
    await wrapper.findAll('.guide-utility-btn')[0].trigger('click')
    expect(wrapper.findAll('.topic-details')).toHaveLength(20)
    await wrapper.findAll('.guide-utility-btn')[1].trigger('click')
    expect(wrapper.findAll('.topic-details')).toHaveLength(0)
  })

  it('filters topics by category tab', async () => {
    const wrapper = mount(GuideView, {
      global: {
        plugins: [createPinia(), i18n, router]
      }
    })

    const tabs = wrapper.findAll('.tab-btn')
    const energyTab = tabs.find(t => t.text().includes('Energia') || t.text().includes('Energy'))
    if (energyTab) {
      await energyTab.trigger('click')
      const cards = wrapper.findAll('.topic-card')
      expect(cards.length).toBeGreaterThan(0)
    }
  })
  
  it('documents weekly climate scheduling and links to the schedule editor', async () => {
    const wrapper = mount(GuideView, { global: { plugins: [createPinia(), i18n, router] } })
    await wrapper.find('.search-input').setValue('Programmazione settimanale del clima')
    const cards = wrapper.findAll('.topic-card')
    expect(cards).toHaveLength(1)
    await cards[0].find('.topic-header').trigger('click')
    expect(cards[0].text()).toContain('fasce')
    expect(cards[0].text()).toContain('Programmazione settimanale')
    wrapper.unmount()
  })
  it('documents global quick add and global search', async () => {
    const wrapper = mount(GuideView, { global: { plugins: [createPinia(), i18n, router] } })
    await wrapper.find('.search-input').setValue('Ricerca globale e aggiunta rapida')
    const cards = wrapper.findAll('.topic-card')
    expect(cards).toHaveLength(1)
    await cards[0].find('.topic-header').trigger('click')
    expect(cards[0].text()).toContain('Ctrl+K')
    expect(cards[0].text()).toContain('Aggiungi')
    wrapper.unmount()
  })
})
