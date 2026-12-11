import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { apiClient } from '../api/client'
import { useAuthStore } from '../stores/auth'
import MedicineRegimensView from './MedicineRegimensView.vue'

vi.mock('../api/client', () => ({
  apiClient: { get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() }
}))

vi.mock('vue-router', () => ({
  useRouter: () => ({ push: vi.fn() })
}))

describe('MedicineRegimensView.vue permissions', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
    vi.mocked(apiClient.get).mockImplementation(async (url: string) => {
      if (url === '/api/v1/family/members') return { members: [], total: 0 }
      return []
    })
  })

  it('does not expose medication plan creation to a viewer', async () => {
    const auth = useAuthStore()
    auth.user = { id: 'viewer-1', username: 'viewer', role: 'viewer' } as any

    const wrapper = mount(MedicineRegimensView)
    await flushPromises()

    expect(wrapper.find('form.regimen-form').exists()).toBe(false)
    expect(apiClient.get).not.toHaveBeenCalledWith('/api/v1/medicines')
    expect(apiClient.get).not.toHaveBeenCalledWith('/api/v1/family/members')
  })

  it.each(['admin', 'operator'])('exposes medication plan creation to %s', async role => {
    const auth = useAuthStore()
    auth.user = { id: role + '-1', username: role, role } as any

    const wrapper = mount(MedicineRegimensView)
    await flushPromises()

    expect(wrapper.find('form.regimen-form').exists()).toBe(true)
    expect(apiClient.get).toHaveBeenCalledWith('/api/v1/medicines')
    expect(apiClient.get).toHaveBeenCalledWith('/api/v1/family/members')
  })
})
