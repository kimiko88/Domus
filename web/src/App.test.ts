import { describe, it, expect, beforeEach } from 'vitest'
import { mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { setActivePinia, createPinia } from 'pinia'
import App from './App.vue'
import { useAuthStore } from './stores/auth'

describe('App.vue', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
  })

  it('renders router view and toast container', async () => {
    const authStore = useAuthStore()
    authStore.user = {
      id: 'u1',
      username: 'admin',
      role: 'admin',
      created_at: '',
      updated_at: ''
    }

    const testRouter = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/', component: { template: '<div />' } },
        { path: '/shopping', component: { template: '<div />' } },
        { path: '/medicines', component: { template: '<div />' } },
        { path: '/chores', component: { template: '<div />' } },
        { path: '/devices', component: { template: '<div />' } }
      ]
    })
    await testRouter.push('/')
    await testRouter.isReady()

    const wrapper = mount(App, {
      global: {
        plugins: [testRouter],
        stubs: {
          RouterView: { template: '<div class="routed-view">Home Content</div>' },
          AppSidebar: true,
          AppTopbar: true,
          BaseToast: true,
          PwaUpdatePrompt: true,
          AppTourModal: true
        }
      }
    })

    expect(wrapper.find('.routed-view').text()).toBe('Home Content')
    expect(wrapper.find('.mobile-bottom-nav a[href="/shopping"]').exists()).toBe(true)
    expect(wrapper.find('.mobile-bottom-nav a[href="/devices"]').exists()).toBe(false)
  })
})
