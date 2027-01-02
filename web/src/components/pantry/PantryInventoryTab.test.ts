import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import PantryInventoryTab from './PantryInventoryTab.vue'
import { i18n } from '../../locales'
import { apiClient } from '../../api/client'
import type { PantryItem } from '../../api/types'

const lowStockItem: PantryItem = {
  id: 'pantry-rice',
  name: 'Riso',
  category: 'pantry',
  quantity: 1,
  unit: 'kg',
  min_threshold: 2,
  location: 'pantry',
  created_at: '2026-12-01T00:00:00Z',
  updated_at: '2026-12-01T00:00:00Z'
}

function mountInventoryTab(props: Record<string, unknown> = {}) {
  return mount(PantryInventoryTab, {
    props: {
      items: [lowStockItem],
      itemsTotal: 1,
      itemsPage: 1,
      itemsPageSize: 25,
      filters: { category: 'all', location: 'all', search: '' },
      ...props
    },
    global: { plugins: [i18n] }
  })
}

describe('PantryInventoryTab quick actions', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.spyOn(apiClient, 'get').mockResolvedValue([] as never)
    vi.spyOn(apiClient, 'post').mockResolvedValue({} as never)
  })

  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('shows a real reset action when a quick filter has no results', async () => {
    const wrapper = mountInventoryTab({ items: [], itemsTotal: 0, quickFilterLabel: 'Scorte basse' })
    expect(wrapper.get('[data-testid="inventory-quick-filter"]').text()).toContain('Scorte basse')
    await wrapper.get('[data-testid="inventory-reset-filters"]').trigger('click')
    expect(wrapper.emitted('clear-quick-filter')).toHaveLength(1)
    wrapper.unmount()
  })

  it('does not add an active duplicate to the shopping list', async () => {
    vi.mocked(apiClient.get).mockResolvedValueOnce([
      { id: 'shopping-1', name: '  RISO  ', completed: false }
    ] as never)
    const wrapper = mountInventoryTab()

    await wrapper.get('.shopping-quick-btn').trigger('click')
    await flushPromises()

    expect(apiClient.get).toHaveBeenCalledWith('/api/v1/shopping')
    expect(apiClient.post).not.toHaveBeenCalled()
    expect(wrapper.emitted('toast')?.[0]?.[0]).toContain('già presente')
    expect(wrapper.get('.shopping-quick-btn').element).toHaveProperty('disabled', true)
    wrapper.unmount()
  })

  it('adds a product only after confirming that no active duplicate exists', async () => {
    const wrapper = mountInventoryTab()

    await wrapper.get('.shopping-quick-btn').trigger('click')
    await flushPromises()

    expect(apiClient.post).toHaveBeenCalledWith('/api/v1/shopping', expect.objectContaining({
      name: 'Riso',
      quantity: '3 kg',
      category: 'alimentari',
      added_by: 'Dispensa Automatica'
    }))
    expect(wrapper.emitted('toast')?.[0]?.[0]).toContain('Aggiunto')
    wrapper.unmount()
  })
})
