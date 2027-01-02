import { describe, it, expect, beforeEach, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { setActivePinia, createPinia } from 'pinia'
import PantryItemModal from './PantryItemModal.vue'
import { usePantryStore } from '../../stores/pantry'
import type { PantryItem } from '../../api/types'
import { i18n } from '../../locales'
import { apiClient } from '../../api/client'

describe('PantryItemModal.vue - Autocomplete & Threshold Confirmation', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
  })

  const sampleItems: PantryItem[] = [
    {
      id: 'item-1',
      name: 'Mele Golden',
      category: 'produce',
      quantity: 5,
      unit: 'kg',
      min_threshold: 2,
      location: 'pantry',
      expiration_date: '2026-10-28',
      created_at: '2026-10-20T00:00:00Z',
      updated_at: '2026-10-20T00:00:00Z'
    },
    {
      id: 'item-2',
      name: 'Mele Golden',
      category: 'produce',
      quantity: 3,
      unit: 'kg',
      min_threshold: 2,
      location: 'pantry',
      expiration_date: '2026-11-05',
      created_at: '2026-10-24T00:00:00Z',
      updated_at: '2026-10-24T00:00:00Z'
    },
    {
      id: 'item-3',
      name: 'Latte Intero',
      category: 'dairy',
      quantity: 2,
      unit: 'l',
      min_threshold: 1,
      location: 'fridge',
      expiration_date: '2026-11-02',
      created_at: '2026-10-25T00:00:00Z',
      updated_at: '2026-10-25T00:00:00Z'
    }
  ]

  it('renders modal when isOpen is true', () => {
    const store = usePantryStore()
    store.items = sampleItems

    const wrapper = mount(PantryItemModal, {
      props: {
        isOpen: true
      },
      global: {
        plugins: [i18n],
        stubs: { Teleport: true }
      }
    })

    expect(wrapper.find('h2.modal-title').text()).toBe('Nuovo Alimento in Dispensa')
    expect(wrapper.find('#pantry-name').exists()).toBe(true)
  })

  it('filters and displays autocomplete suggestions based on existing items', async () => {
    const store = usePantryStore()
    store.items = sampleItems

    const wrapper = mount(PantryItemModal, {
      props: {
        isOpen: true
      },
      global: {
        plugins: [i18n],
        stubs: { Teleport: true }
      }
    })

    const input = wrapper.find('#pantry-name')
    await input.setValue('mel')
    await input.trigger('input')
    await input.trigger('focus')
    await wrapper.vm.$nextTick()

    const dropdown = wrapper.find('.autocomplete-dropdown')
    expect(dropdown.exists()).toBe(true)

    const items = wrapper.findAll('.autocomplete-item')
    expect(items.length).toBe(1)
    expect(items[0].text()).toContain('Mele Golden')
    expect(items[0].text()).toContain('Soglia: 2 kg')
    expect(items[0].text()).toContain('2 lotti')
  })

  it('finds existing products that are outside the currently loaded inventory page', async () => {
    vi.useFakeTimers()
    const remoteItem: PantryItem = {
      id: 'remote-walnuts',
      name: 'Noci',
      category: 'pantry',
      quantity: 500,
      unit: 'g',
      min_threshold: 100,
      location: 'pantry',
      created_at: '2026-12-01T00:00:00Z',
      updated_at: '2026-12-01T00:00:00Z'
    }
    const lookup = vi.spyOn(apiClient, 'get').mockResolvedValueOnce({
      items: [remoteItem], total: 1, page: 1, page_size: 100, total_pages: 1
    } as never)
    const wrapper = mount(PantryItemModal, {
      props: { isOpen: true },
      global: { plugins: [i18n], stubs: { Teleport: true } }
    })

    const input = wrapper.find('#pantry-name')
    await input.setValue('Noci')
    await input.trigger('focus')
    await vi.advanceTimersByTimeAsync(250)
    await flushPromises()
    await wrapper.vm.$nextTick()

    expect(lookup).toHaveBeenCalledWith('/api/v1/pantry/items', {
      q: 'Noci', page: 1, page_size: 100
    })
    expect(wrapper.find('.autocomplete-dropdown').text()).toContain('Noci')
    expect(wrapper.find('.autocomplete-dropdown').text()).toContain('Soglia')
    wrapper.unmount()
    lookup.mockRestore()
    vi.useRealTimers()
  })

  it('auto-fills fields when clicking an autocomplete suggestion', async () => {
    const store = usePantryStore()
    store.items = sampleItems

    const wrapper = mount(PantryItemModal, {
      props: {
        isOpen: true
      },
      global: {
        plugins: [i18n],
        stubs: { Teleport: true }
      }
    })

    const input = wrapper.find('#pantry-name')
    await input.setValue('mel')
    await input.trigger('input')
    await input.trigger('focus')
    await wrapper.vm.$nextTick()

    const suggestion = wrapper.find('.autocomplete-item')
    await suggestion.trigger('mousedown')
    await wrapper.vm.$nextTick()

    // Assert auto-filled fields
    expect((wrapper.find('#pantry-name').element as HTMLInputElement).value).toBe('Mele Golden')
    expect((wrapper.find('#pantry-category').element as HTMLSelectElement).value).toBe('produce')
    expect((wrapper.find('#pantry-unit').element as HTMLSelectElement).value).toBe('kg')
    expect((wrapper.find('#pantry-threshold').element as HTMLInputElement).value).toBe('2')

    // Matching hint banner should be visible
    expect(wrapper.find('.match-hint-banner').exists()).toBe(true)
    expect(wrapper.find('.match-hint-banner').text()).toContain('Alimento già presente in dispensa')
  })

  it('submits directly without prompt if threshold matches established threshold', async () => {
    const store = usePantryStore()
    store.items = sampleItems

    const wrapper = mount(PantryItemModal, {
      props: {
        isOpen: true
      },
      global: {
        plugins: [i18n],
        stubs: { Teleport: true }
      }
    })

    const input = wrapper.find('#pantry-name')
    await input.setValue('Mele Golden')
    await input.trigger('input')
    await wrapper.vm.$nextTick()

    // Threshold remains at 2 (matches existing item)
    const thresholdInput = wrapper.find('#pantry-threshold')
    await thresholdInput.setValue(2)

    const form = wrapper.find('form')
    await form.trigger('submit.prevent')
    await wrapper.vm.$nextTick()

    // Should NOT show threshold confirmation
    expect(wrapper.find('.threshold-confirm-overlay').exists()).toBe(false)

    // Should emit save event
    expect(wrapper.emitted('save')).toBeTruthy()
    const payload = wrapper.emitted('save')![0][0] as Partial<PantryItem>
    expect(payload.name).toBe('Mele Golden')
    expect(payload.min_threshold).toBe(2)
  })

  it('prompts user when threshold is modified for existing item, and allows keeping established threshold', async () => {
    const store = usePantryStore()
    store.items = sampleItems

    const wrapper = mount(PantryItemModal, {
      props: {
        isOpen: true
      },
      global: {
        plugins: [i18n],
        stubs: { Teleport: true }
      }
    })

    const input = wrapper.find('#pantry-name')
    await input.setValue('Mele Golden')
    await input.trigger('input')
    await wrapper.vm.$nextTick()

    // User changes threshold to 5 (different from established threshold 2)
    const thresholdInput = wrapper.find('#pantry-threshold')
    await thresholdInput.setValue(5)
    await wrapper.vm.$nextTick()

    expect(wrapper.find('.thresh-diff-badge').exists()).toBe(true)

    // Submit form
    const form = wrapper.find('form')
    await form.trigger('submit.prevent')
    await wrapper.vm.$nextTick()

    // Threshold confirmation overlay MUST be displayed
    const overlay = wrapper.find('.threshold-confirm-overlay')
    expect(overlay.exists()).toBe(true)
    expect(overlay.text()).toContain('Conferma Soglia di Avviso')
    expect(overlay.text()).toContain('2 kg')
    expect(overlay.text()).toContain('5 kg')

    // Click "Mantieni Soglia Esistente"
    const keepBtn = wrapper.find('.btn-thresh-keep')
    await keepBtn.trigger('click')
    await wrapper.vm.$nextTick()

    expect(wrapper.emitted('save')).toBeTruthy()
    const payload = wrapper.emitted('save')![0][0] as Partial<PantryItem>
    expect(payload.min_threshold).toBe(2)
  })

  it('prompts user and allows confirming the new modified threshold', async () => {
    const store = usePantryStore()
    store.items = sampleItems
    const updateSpy = vi.spyOn(store, 'updatePantryItem').mockResolvedValue({} as any)

    const wrapper = mount(PantryItemModal, {
      props: {
        isOpen: true
      },
      global: {
        plugins: [i18n],
        stubs: { Teleport: true }
      }
    })

    const input = wrapper.find('#pantry-name')
    await input.setValue('Mele Golden')
    await input.trigger('input')
    await wrapper.vm.$nextTick()

    // Change threshold to 6
    const thresholdInput = wrapper.find('#pantry-threshold')
    await thresholdInput.setValue(6)
    await wrapper.vm.$nextTick()

    // Submit form
    const form = wrapper.find('form')
    await form.trigger('submit.prevent')
    await wrapper.vm.$nextTick()

    expect(wrapper.find('.threshold-confirm-overlay').exists()).toBe(true)

    // Click "Modifica Soglia a 6 kg"
    const modifyBtn = wrapper.find('.btn-thresh-modify')
    await modifyBtn.trigger('click')
    await wrapper.vm.$nextTick()

    expect(wrapper.emitted('save')).toBeTruthy()
    const payload = wrapper.emitted('save')![0][0] as Partial<PantryItem>
    expect(payload.min_threshold).toBe(6)

    // Verify other existing batches of Mele Golden are updated to maintain consistent alert threshold
    expect(updateSpy).toHaveBeenCalledWith('item-1', { min_threshold: 6 })
    expect(updateSpy).toHaveBeenCalledWith('item-2', { min_threshold: 6 })
  })

  function expiryInDays(days: number): string {
    const date = new Date()
    date.setHours(12, 0, 0, 0)
    date.setDate(date.getDate() + days)
    const year = date.getFullYear()
    const month = String(date.getMonth() + 1).padStart(2, '0')
    const day = String(date.getDate()).padStart(2, '0')
    return `${year}-${month}-${day}`
  }

  it('updates the automatic expiry suggestion whenever the food category changes', async () => {
    const wrapper = mount(PantryItemModal, {
      props: { isOpen: true },
      global: { plugins: [i18n], stubs: { Teleport: true } }
    })

    const category = wrapper.find('#pantry-category')
    const expiry = wrapper.find('#pantry-expiry')

    await category.setValue('produce')
    await wrapper.vm.$nextTick()
    expect((category.element as HTMLSelectElement).value).toBe('produce')
    expect((wrapper.find('#pantry-expiry').element as HTMLInputElement).value).toBe(expiryInDays(5))

    await category.setValue('dairy')
    await wrapper.vm.$nextTick()
    expect((wrapper.find('#pantry-expiry').element as HTMLInputElement).value).toBe(expiryInDays(7))

    await category.setValue('meat_fish')
    await wrapper.vm.$nextTick()
    expect((wrapper.find('#pantry-expiry').element as HTMLInputElement).value).toBe(expiryInDays(3))

    await category.setValue('frozen')
    await wrapper.vm.$nextTick()
    expect((wrapper.find('#pantry-expiry').element as HTMLInputElement).value).toBe('')
  })

  it('keeps expiry empty after the user explicitly selects no expiry, including category changes', async () => {
    const wrapper = mount(PantryItemModal, {
      props: { isOpen: true },
      global: { plugins: [i18n], stubs: { Teleport: true } }
    })

    const category = wrapper.find('#pantry-category')
    await category.setValue('produce')
    await wrapper.vm.$nextTick()
    expect((wrapper.find('#pantry-expiry').element as HTMLInputElement).value).not.toBe('')

    await wrapper.find('.expiry-none-btn').trigger('click')
    await wrapper.vm.$nextTick()
    expect((wrapper.find('#pantry-expiry').element as HTMLInputElement).value).toBe('')
    // Re-query after Vue's render: the previous wrapper may refer to a detached node.
    expect(wrapper.find('.expiry-none-btn').attributes('aria-pressed')).toBe('true')

    await category.setValue('dairy')
    await wrapper.vm.$nextTick()
    expect((wrapper.find('#pantry-expiry').element as HTMLInputElement).value).toBe('')
    expect(wrapper.find('.expiry-none-btn').attributes('aria-pressed')).toBe('true')
  })

  it('preserves a manually selected quick expiry when the category changes', async () => {
    const wrapper = mount(PantryItemModal, {
      props: { isOpen: true },
      global: { plugins: [i18n], stubs: { Teleport: true } }
    })

    const category = wrapper.find('#pantry-category')
    await category.setValue('produce')
    const quickExpiry = wrapper.find('.chip-btn[data-expiry-days="14"]')
    await quickExpiry.trigger('click')
    const manuallySelectedDate = (wrapper.find('#pantry-expiry').element as HTMLInputElement).value
    expect(manuallySelectedDate).toBe(expiryInDays(14))

    await category.setValue('meat_fish')
    expect((wrapper.find('#pantry-expiry').element as HTMLInputElement).value).toBe(manuallySelectedDate)
  })

  it('does not replace an existing item expiry when its category is edited', async () => {
    const item = { ...sampleItems[0], expiration_date: '2026-12-30' }
    const wrapper = mount(PantryItemModal, {
      props: { isOpen: true, itemToEdit: item },
      global: { plugins: [i18n], stubs: { Teleport: true } }
    })

    await wrapper.find('#pantry-category').setValue('dairy')
    expect((wrapper.find('#pantry-expiry').element as HTMLInputElement).value).toBe('2026-12-30')
  })
})
