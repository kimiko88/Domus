import { describe, it, expect, beforeEach, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { setActivePinia, createPinia } from 'pinia'
import ShoppingListView from './ShoppingListView.vue'
import { apiClient } from '../api/client'

vi.mock('../api/client', () => ({
  apiClient: {
    get: vi.fn(),
    post: vi.fn(),
    put: vi.fn(),
    delete: vi.fn()
  }
}))

describe('ShoppingListView.vue', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
  })

  it('renders page title and initial or fetched items', async () => {
    const mockItems = [
      {
        id: 'item-1',
        name: 'Pane Integrale',
        quantity: '500g',
        category: 'alimentari',
        completed: false,
        added_by: 'Marco',
        created_at: 'Oggi'
      },
      {
        id: 'item-2',
        name: 'Mela Rossa',
        quantity: '1kg',
        category: 'frutta_verdura',
        completed: true,
        added_by: 'Chiara',
        completed_by: 'Marco',
        created_at: 'Ieri'
      }
    ]
    vi.mocked(apiClient.get).mockResolvedValue(mockItems)

    const wrapper = mount(ShoppingListView)
    await wrapper.vm.$nextTick()
    await wrapper.vm.$nextTick()

    expect(wrapper.find('h1.page-title').text()).toBe('Lista della Spesa Condivisa')
    expect(wrapper.text()).toContain('Pane Integrale')
    expect(wrapper.text()).toContain('Mela Rossa')
  })

  it('allows adding a new item and calls apiClient.post', async () => {
    vi.mocked(apiClient.get).mockResolvedValue([])
    vi.mocked(apiClient.post).mockResolvedValue({
      id: 'item-new',
      name: 'Olio Extravergine',
      quantity: '1L',
      category: 'alimentari',
      completed: false,
      added_by: 'Io',
      created_at: 'Adesso'
    })

    const wrapper = mount(ShoppingListView)
    await wrapper.vm.$nextTick()

    const nameInput = wrapper.find('input.input-name')
    const qtyInput = wrapper.find('input.input-qty')
    await nameInput.setValue('Olio Extravergine')
    await qtyInput.setValue('1L')

    await wrapper.find('form.add-form').trigger('submit')
    await wrapper.vm.$nextTick()
    await wrapper.vm.$nextTick()

    expect(apiClient.post).toHaveBeenCalledWith('/api/v1/shopping', expect.objectContaining({
      name: 'Olio Extravergine',
      quantity: '1L',
      category: 'alimentari',
      added_by: 'Io'
    }))
    expect(wrapper.text()).toContain('Olio Extravergine')
  })

  it('toggles item status and clears completed items', async () => {
    const mockItems = [
      {
        id: 'item-10',
        name: 'Sapone Mani',
        quantity: '1 flacone',
        category: 'igiene',
        completed: false,
        added_by: 'Io',
        created_at: 'Oggi'
      }
    ]
    vi.mocked(apiClient.get).mockResolvedValue(mockItems)
    vi.mocked(apiClient.post).mockResolvedValue({})

    const wrapper = mount(ShoppingListView)
    await wrapper.vm.$nextTick()
    await wrapper.vm.$nextTick()

    // Toggle the checkbox button
    const toggleBtn = wrapper.find('.checkbox-btn')
    expect(toggleBtn.exists()).toBe(true)
    await toggleBtn.trigger('click')
    await wrapper.vm.$nextTick()

    expect(apiClient.post).toHaveBeenCalledWith('/api/v1/shopping/item-10/toggle', expect.objectContaining({
      completed_by: 'Io'
    }))

    // Clear completed items button should appear
    const clearBtn = wrapper.find('.btn-clear-completed')
    expect(clearBtn.exists()).toBe(true)
    await clearBtn.trigger('click')
    await wrapper.vm.$nextTick()

    expect(apiClient.post).toHaveBeenCalledWith('/api/v1/shopping/clear-completed', {})
  })

  it('deletes an item when delete button is clicked', async () => {
    const mockItems = [
      {
        id: 'item-to-delete',
        name: 'Detersivo Piatti',
        quantity: '1L',
        category: 'casa',
        completed: false,
        added_by: 'Io',
        created_at: 'Oggi'
      }
    ]
    vi.mocked(apiClient.get).mockResolvedValue(mockItems)
    vi.mocked(apiClient.delete).mockResolvedValue({})

    const wrapper = mount(ShoppingListView)
    await wrapper.vm.$nextTick()
    await wrapper.vm.$nextTick()

    const deleteBtn = wrapper.find('.btn-delete')
    expect(deleteBtn.exists()).toBe(true)
    await deleteBtn.trigger('click')
    await wrapper.vm.$nextTick()

    expect(apiClient.delete).toHaveBeenCalledWith('/api/v1/shopping/item-to-delete')
    expect(wrapper.text()).not.toContain('Detersivo Piatti')
  })

  it('opens receipt modal, parses receipt, and allows matching items', async () => {
    const mockItems = [
      {
        id: 'item-pasta',
        name: 'Pasta Penne',
        quantity: '500g',
        category: 'alimentari',
        completed: false,
        added_by: 'Io',
        created_at: 'Oggi'
      }
    ]
    vi.mocked(apiClient.get).mockResolvedValue(mockItems)

    const wrapper = mount(ShoppingListView)
    await wrapper.vm.$nextTick()
    await wrapper.vm.$nextTick()

    // Find and click the Scan Receipt button
    const scanBtn = wrapper.find('.btn-scan-receipt')
    expect(scanBtn.exists()).toBe(true)
    await scanBtn.trigger('click')
    await wrapper.vm.$nextTick()

    expect(wrapper.find('.receipt-modal-backdrop').exists()).toBe(true)
    expect(wrapper.text()).toContain('Scansiona scontrino spesa')
    expect(wrapper.find('#receipt-image-input').exists()).toBe(true)
    expect(wrapper.find('#receipt-image-input').attributes('capture')).toBe('environment')

    // Mock receipt parsing
    vi.mocked(apiClient.post).mockResolvedValueOnce({
      store_name: 'Esselunga',
      date: '2026-10-18',
      items: [
        { name: 'Pasta Penne Rigate', quantity: 1, unit: 'pz', total_price: 1.30, category: 'pantry' }
      ],
      total_amount: 1.30,
      confidence: 0.95
    })

    const textarea = wrapper.find('.receipt-textarea')
    await textarea.setValue('ESSELUNGA PASTA PENNE 1.30')
    const parseBtn = wrapper.find('.scanner-input-card button.btn-primary')
    await parseBtn.trigger('click')
    await wrapper.vm.$nextTick()
    await wrapper.vm.$nextTick()

    expect(apiClient.post).toHaveBeenCalledWith('/api/v1/receipts/parse', expect.objectContaining({
      raw_text: 'ESSELUNGA PASTA PENNE 1.30'
    }))
  })

  it('marks products only through the checkbox and lets users restore mistaken purchases', async () => {
    vi.mocked(apiClient.get).mockResolvedValue([
      { id: 'item-pending', name: 'Latte intero fresco', quantity: '2 bottiglie da 1,5 litri', category: 'bevande', supermarket: 'Coop', completed: false, added_by: 'Io', created_at: 'Oggi' },
      { id: 'item-pending-2', name: 'Farina', quantity: '1 kg', category: 'alimentari', supermarket: 'Conad', completed: false, added_by: 'Io', created_at: 'Oggi' },
      { id: 'item-bought', name: 'Pane', quantity: '1', category: 'alimentari', supermarket: 'Coop', completed: true, added_by: 'Io', completed_by: 'Io', created_at: 'Ieri' }
    ])
    vi.mocked(apiClient.post).mockResolvedValue({})

    const wrapper = mount(ShoppingListView)
    await flushPromises()

    await wrapper.get('[data-testid="shopping-mode-toggle"]').trigger('click')
    expect(wrapper.find('[data-testid="shopping-mode-progress"]').element).toBeTruthy()
    expect(wrapper.get('[data-testid="shopping-items-to-buy"]').text()).toContain('Latte intero fresco')
    expect(wrapper.get('[data-testid="shopping-items-to-buy"]').text()).toContain('2 bottiglie da 1,5 litri')
    expect(wrapper.get('[data-testid="shopping-items-to-buy"]').text()).toContain('Farina')
    expect(wrapper.get('[data-testid="shopping-purchased-section"]').text()).toContain('Pane')

    // Tapping the product name or store must never mark it as purchased.
    await wrapper.get('[data-item-id="item-pending"] .item-name').trigger('click')
    await wrapper.get('[data-item-id="item-pending"] .supermarket-tag').trigger('click')
    expect(apiClient.post).not.toHaveBeenCalled()

    // Only the empty circle marks the product as purchased.
    await wrapper.get('[data-testid="shopping-items-to-buy"] [data-item-id="item-pending"] [data-testid="shopping-item-toggle"]').trigger('click')
    await flushPromises()
    expect(apiClient.post).toHaveBeenCalledWith('/api/v1/shopping/item-pending/toggle', { completed_by: 'Io' })
    expect(wrapper.get('[data-testid="shopping-purchased-list"] [data-item-id="item-pending"]').text()).toContain('Latte intero fresco')
    expect(wrapper.get('[data-testid="shopping-purchased-list"] [data-item-id="item-pending"]').text()).toContain('2 bottiglie da 1,5 litri')

    // A second press on the checked circle restores a mistaken purchase.
    await wrapper.get('[data-testid="shopping-purchased-list"] [data-item-id="item-pending"] [data-testid="shopping-item-restore"]').trigger('click')
    await flushPromises()
    expect(apiClient.post).toHaveBeenCalledTimes(2)
    expect(wrapper.get('[data-testid="shopping-items-to-buy"] [data-item-id="item-pending"]').text()).toContain('Latte intero fresco')
    expect(wrapper.find('[data-testid="shopping-purchased-list"] [data-item-id="item-pending"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('bulk-updates supermarkets and deletes the selected shopping items', async () => {
    vi.mocked(apiClient.get).mockResolvedValue([
      { id: 'item-1', name: 'Pasta', category: 'alimentari', completed: false, added_by: 'Io', created_at: 'Oggi' },
      { id: 'item-2', name: 'Pomodori', category: 'frutta_verdura', completed: false, added_by: 'Io', created_at: 'Oggi' }
    ])
    vi.mocked(apiClient.put).mockResolvedValue({})
    vi.mocked(apiClient.delete).mockResolvedValue({})

    const wrapper = mount(ShoppingListView)
    await flushPromises()

    await wrapper.get('[data-testid="shopping-selection-toggle"]').trigger('click')
    await wrapper.get('.bulk-select-all').trigger('click')
    await wrapper.get('[data-testid="shopping-bulk-supermarket"]').setValue('Coop')
    await wrapper.get('[data-testid="shopping-apply-supermarket"]').trigger('click')
    await flushPromises()

    expect(apiClient.put).toHaveBeenCalledWith('/api/v1/shopping/item-1', { supermarket: 'Coop' })
    expect(apiClient.put).toHaveBeenCalledWith('/api/v1/shopping/item-2', { supermarket: 'Coop' })

    await wrapper.get('.bulk-select-all').trigger('click')
    await wrapper.get('[data-testid="shopping-delete-selected"]').trigger('click')
    await flushPromises()

    expect(apiClient.delete).toHaveBeenCalledWith('/api/v1/shopping/item-1')
    expect(apiClient.delete).toHaveBeenCalledWith('/api/v1/shopping/item-2')
    expect(wrapper.text()).not.toContain('Pasta')
    expect(wrapper.text()).not.toContain('Pomodori')
    wrapper.unmount()
  })

  it('persists the selected items order using the reorder endpoint', async () => {
    vi.mocked(apiClient.get).mockResolvedValue([
      { id: 'item-1', name: 'Pasta', category: 'alimentari', completed: false, added_by: 'Io', created_at: 'Oggi' },
      { id: 'item-2', name: 'Pomodori', category: 'frutta_verdura', completed: false, added_by: 'Io', created_at: 'Oggi' }
    ])
    vi.mocked(apiClient.post).mockResolvedValue({})

    const wrapper = mount(ShoppingListView)
    await flushPromises()

    await wrapper.get('[data-testid="shopping-selection-toggle"]').trigger('click')
    await wrapper.findAll('.item-selection-checkbox')[1].setValue(true)
    await wrapper.get('[data-testid="shopping-move-selected-top"]').trigger('click')
    await flushPromises()

    expect(apiClient.post).toHaveBeenCalledWith('/api/v1/shopping/reorder', {
      ids: ['item-2', 'item-1']
    })
    expect(wrapper.findAll('.item-card .item-name').map(node => node.text())).toEqual(['Pomodori', 'Pasta'])
    wrapper.unmount()
  })

  it('prints every shopping item without resetting the active screen mode or filters', async () => {
    vi.mocked(apiClient.get).mockResolvedValue([
      { id: 'pending', name: 'Latte', quantity: '2 litri', category: 'alimentari', completed: false, added_by: 'Io', created_at: 'Oggi' },
      { id: 'purchased', name: 'Pane', category: 'alimentari', completed: true, added_by: 'Io', created_at: 'Ieri' }
    ])
    const wrapper = mount(ShoppingListView)
    await flushPromises()

    expect(wrapper.find('[data-testid="shopping-print"]').element).toBeTruthy()
    expect(wrapper.find('.print-only-heading').element).toBeTruthy()
    expect(wrapper.get('[data-testid="shopping-print-items"]').text()).toContain('Latte')
    expect(wrapper.get('[data-testid="shopping-print-items"]').text()).toContain('Pane')

    await wrapper.get('[data-testid="shopping-mode-toggle"]').trigger('click')
    expect(wrapper.get('[data-testid="shopping-mode-toggle"]').attributes('aria-pressed')).toBe('true')
    expect(wrapper.get('[data-testid="shopping-items-to-buy"]').text()).toContain('Latte')
    expect(wrapper.get('[data-testid="shopping-items-to-buy"]').text()).not.toContain('Pane')

    await wrapper.get('[data-testid="shopping-print"]').trigger('click')
    await flushPromises()

    expect(wrapper.get('[data-testid="shopping-mode-toggle"]').attributes('aria-pressed')).toBe('true')
    expect(wrapper.get('[data-testid="shopping-items-to-buy"]').text()).toContain('Latte')
    expect(wrapper.get('[data-testid="shopping-items-to-buy"]').text()).not.toContain('Pane')
    expect(wrapper.get('[data-testid="shopping-print-items"]').text()).toContain('Pane')
    wrapper.unmount()
  })

})
