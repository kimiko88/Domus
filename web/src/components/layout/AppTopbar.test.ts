import { describe, it, expect, beforeEach, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { setActivePinia, createPinia } from 'pinia'
import AppTopbar from './AppTopbar.vue'
import GlobalSearchModal from '../modals/GlobalSearchModal.vue'
import { useAuthStore } from '../../stores/auth'
import { useWsStore } from '../../stores/ws'
import { i18n, setLanguage } from '@/locales'

describe('AppTopbar.vue', () => {
  let authStore: ReturnType<typeof useAuthStore>
  let wsStore: ReturnType<typeof useWsStore>

  beforeEach(() => {
    setLanguage('it')
    setActivePinia(createPinia())
    authStore = useAuthStore()
    wsStore = useWsStore()
  })

  it('renders page title', () => {
    const wrapper = mount(AppTopbar, {
      props: {
        title: 'Dispositivi'
      }
    })
    expect(wrapper.text()).toContain('Dispositivi')
  })

  it('shows WebSocket connection status indicator', () => {
    wsStore.setConnected(true)
    const wrapper = mount(AppTopbar)
    expect(wrapper.find('.ws-status').classes()).toContain('is-connected')
    expect(wrapper.text()).toContain('In diretta')
  })

  it('displays user profile info when logged in', () => {
    authStore.user = {
      id: 'u1',
      username: 'admin_master',
      role: 'admin',
      created_at: '2026-10-04T00:00:00Z',
      updated_at: '2026-10-04T00:00:00Z'
    }

    const wrapper = mount(AppTopbar)
    expect(wrapper.text()).toContain('admin_master')
    expect(wrapper.text()).toContain('admin')
  })

  it('calls authStore.logout when logout button is clicked', async () => {
    authStore.user = {
      id: 'u1',
      username: 'user1',
      role: 'viewer',
      created_at: '2026-10-04T00:00:00Z',
      updated_at: '2026-10-04T00:00:00Z'
    }
    const logoutSpy = vi.spyOn(authStore, 'logout').mockResolvedValue(undefined)

    const wrapper = mount(AppTopbar)
    const logoutBtn = wrapper.find('.btn-logout')
    expect(logoutBtn.exists()).toBe(true)

    await logoutBtn.trigger('click')
    expect(logoutSpy).toHaveBeenCalled()
  })

  it('emits toggle-menu when menu button is clicked', async () => {
    const wrapper = mount(AppTopbar)
    const menuBtn = wrapper.find('.btn-menu-toggle')
    expect(menuBtn.exists()).toBe(true)

    await menuBtn.trigger('click')
    expect(wrapper.emitted('toggle-menu')).toHaveLength(1)
  })

  it('opens language dropdown and switches language when selecting an option', async () => {
    setLanguage('it')
    const wrapper = mount(AppTopbar, {
      global: {
        plugins: [i18n]
      }
    })
    const langBtn = wrapper.find('.lang-quick-toggle')
    expect(langBtn.exists()).toBe(true)
    expect(langBtn.text()).toContain('IT')

    await langBtn.trigger('click')
    const langMenu = wrapper.find('.lang-menu')
    expect(langMenu.exists()).toBe(true)

    const enOption = wrapper.findAll('.lang-menu-item').find(btn => btn.text().includes('EN'))
    expect(enOption).toBeDefined()
    await enOption!.trigger('click')
    expect(langBtn.text()).toContain('EN')
  })

  it('provides a compact secondary-actions menu for narrow screens', async () => {
    const wrapper = mount(AppTopbar, {
      global: { plugins: [i18n] }
    })

    const toggle = wrapper.find('.quick-actions-toggle')
    expect(toggle.exists()).toBe(true)
    expect(toggle.attributes('aria-expanded')).toBe('false')

    await toggle.trigger('click')

    const menu = wrapper.find('[role="menu"]')
    expect(menu.exists()).toBe(true)
    expect(menu.text()).toContain(i18n.global.t('nav.guide'))
    expect(menu.text()).toContain(i18n.global.t('common.appTopbar.assistant'))
    expect(menu.text()).toContain(i18n.global.t('common.appTopbar.intercom'))
    expect(toggle.attributes('aria-expanded')).toBe('true')
  })

  it('exposes global search and opens it with the keyboard shortcut', async () => {
    const wrapper = mount(AppTopbar, {
      global: { plugins: [i18n] }
    })
    expect(wrapper.find('.global-search-toggle').exists()).toBe(true)
    expect(wrapper.getComponent(GlobalSearchModal).props('isOpen')).toBe(false)

    await wrapper.get('.global-search-toggle').trigger('click')
    expect(wrapper.getComponent(GlobalSearchModal).props('isOpen')).toBe(true)

    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    await wrapper.vm.$nextTick()
    expect(wrapper.getComponent(GlobalSearchModal).props('isOpen')).toBe(false)

    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'k', ctrlKey: true, bubbles: true }))
    await wrapper.vm.$nextTick()
    expect(wrapper.getComponent(GlobalSearchModal).props('isOpen')).toBe(true)
    wrapper.unmount()
  })

})
