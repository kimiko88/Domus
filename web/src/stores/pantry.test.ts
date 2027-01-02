import { describe, it, expect, beforeEach, vi } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import { usePantryStore } from './pantry'
import { apiClient } from '../api/client'
import type {
  PantryItem,
  Recipe,
  MealPlan,
  CookableRecipeResult,
  Receipt,
  ReceiptImportResult
} from '../api/types'

vi.mock('../api/client', () => ({
  apiClient: {
    get: vi.fn(),
    post: vi.fn(),
    put: vi.fn(),
    delete: vi.fn()
  }
}))

describe('Pantry Store', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
  })

  const mockItem: PantryItem = {
    id: 'pantry_1',
    name: 'Pasta Penne',
    category: 'pantry',
    quantity: 3,
    unit: 'pz',
    min_threshold: 1,
    location: 'pantry',
    created_at: '2026-10-17T00:00:00Z',
    updated_at: '2026-10-17T00:00:00Z'
  }

  const mockRecipe: Recipe = {
    id: 'rec_1',
    title: 'Spaghetti al Pomodoro',
    category: 'first_course',
    portions_base: 2,
    prep_time_minutes: 5,
    cook_time_minutes: 10,
    instructions: 'Cuocere e condire.',
    ingredients: [
      { name: 'Spaghetti', quantity: 200, unit: 'g' }
    ],
    created_at: '2026-10-17T00:00:00Z',
    updated_at: '2026-10-17T00:00:00Z'
  }

  const mockMealPlan: MealPlan = {
    id: 'meal_1',
    plan_date: '2026-10-18',
    meal_type: 'lunch',
    recipe_id: 'rec_1',
    recipe: mockRecipe,
    persons_count: 2,
    status: 'planned',
    created_at: '2026-10-17T00:00:00Z',
    updated_at: '2026-10-17T00:00:00Z'
  }

  it('fetches pantry items and computes counts', async () => {
    vi.mocked(apiClient.get).mockResolvedValueOnce({
      items: [mockItem], total: 1, page: 1, page_size: 25, total_pages: 1
    })
    const store = usePantryStore()

    await store.fetchPantryItems()
    expect(store.items).toHaveLength(1)
    expect(store.totalItemsCount).toBe(1)
    expect(apiClient.get).toHaveBeenCalledWith('/api/v1/pantry/items', { page: 1, page_size: 25 })
  })

  it('keeps the total inventory KPI global while the visible list is filtered', async () => {
    vi.mocked(apiClient.get)
      .mockResolvedValueOnce({
        items: [mockItem], total: 250, page: 1, page_size: 25, total_pages: 10
      })
      .mockResolvedValueOnce({
        items: [mockItem], total: 4, page: 1, page_size: 25, total_pages: 1
      })
    const store = usePantryStore()

    await store.fetchPantryItems()
    expect(store.totalItemsCount).toBe(250)

    await store.fetchPantryItems('pantry', undefined, { search: 'Pasta' })
    expect(store.itemsTotal).toBe(4)
    expect(store.totalItemsCount).toBe(250)
  })

  it('loads the full recipe catalogue total for the navigation badge', async () => {
    vi.mocked(apiClient.get).mockResolvedValueOnce({
      items: [mockRecipe], total: 266, page: 1, page_size: 100, total_pages: 3
    })
    const store = usePantryStore()

    await store.fetchRecipeCount()

    expect(store.recipesCatalogTotal).toBe(266)
    expect(apiClient.get).toHaveBeenCalledWith('/api/v1/recipes', { page: 1, page_size: 100 })
  })

  it('counts all recipe pages when a paginated response omits total', async () => {
    const firstPage = Array.from({ length: 100 }, (_, index) => ({ ...mockRecipe, id: `recipe-${index}` }))
    const secondPage = Array.from({ length: 100 }, (_, index) => ({ ...mockRecipe, id: `recipe-${index + 100}` }))
    const thirdPage = Array.from({ length: 66 }, (_, index) => ({ ...mockRecipe, id: `recipe-${index + 200}` }))
    vi.mocked(apiClient.get)
      .mockResolvedValueOnce({ items: firstPage, page: 1, page_size: 100, total_pages: 3 })
      .mockResolvedValueOnce({ items: secondPage, page: 2, page_size: 100, total_pages: 3 })
      .mockResolvedValueOnce({ items: thirdPage, page: 3, page_size: 100, total_pages: 3 })
    const store = usePantryStore()

    await store.fetchRecipeCount()

    expect(store.recipesCatalogTotal).toBe(266)
    expect(apiClient.get).toHaveBeenNthCalledWith(2, '/api/v1/recipes', { page: 2, page_size: 100 })
    expect(apiClient.get).toHaveBeenNthCalledWith(3, '/api/v1/recipes', { page: 3, page_size: 100 })
  })

  it('creates and deletes pantry items', async () => {
    vi.mocked(apiClient.post).mockResolvedValueOnce(mockItem)
    vi.mocked(apiClient.delete).mockResolvedValueOnce({})
    const store = usePantryStore()

    const created = await store.createPantryItem({ name: 'Pasta Penne' })
    expect(created.id).toBe('pantry_1')
    expect(store.items).toHaveLength(1)

    await store.deletePantryItem('pantry_1')
    expect(store.items).toHaveLength(0)
  })

  it('fetches cookable recipes and computes count', async () => {
    const cookableResult: CookableRecipeResult = {
      recipe: mockRecipe,
      is_cookable: true,
      available_percent: 100
    }
    vi.mocked(apiClient.get).mockResolvedValueOnce([cookableResult])
    const store = usePantryStore()

    await store.fetchCookableRecipes()
    expect(store.cookableRecipes).toHaveLength(1)
    expect(store.cookableCount).toBe(1)
  })

  it('fetches the complete recipe catalogue count without loading a full page', async () => {
    vi.mocked(apiClient.get).mockResolvedValueOnce({
      items: [mockRecipe],
      total: 266,
      page: 1,
      page_size: 100,
      total_pages: 3
    })
    const store = usePantryStore()

    const count = await store.fetchRecipeCount()

    expect(count).toBe(266)
    expect(store.recipesCatalogTotal).toBe(266)
    expect(store.recipes).toEqual([])
    expect(apiClient.get).toHaveBeenCalledWith('/api/v1/recipes', { page: 1, page_size: 100 })
  })

  it('loads the global cookable recipe count from server-side pagination metadata', async () => {
    vi.mocked(apiClient.get).mockResolvedValueOnce({
      items: [mockRecipe],
      total: 148,
      page: 1,
      page_size: 10,
      total_pages: 15
    })
    const store = usePantryStore()

    const count = await store.fetchCookableRecipeCount()

    expect(count).toBe(148)
    expect(store.cookableCount).toBe(148)
    expect(apiClient.get).toHaveBeenCalledWith('/api/v1/recipes', {
      page: 1, page_size: 10, cookable: true
    })
  })

  it('consumes meal plan and refreshes inventory', async () => {
    const consumedMeal: MealPlan = { ...mockMealPlan, status: 'consumed' }
    vi.mocked(apiClient.post).mockResolvedValueOnce(consumedMeal)
    vi.mocked(apiClient.get).mockResolvedValue([])

    const store = usePantryStore()
    store.mealPlans = [mockMealPlan]

    const result = await store.consumeMealPlan('meal_1')
    expect(result.status).toBe('consumed')
    expect(store.mealPlans[0].status).toBe('consumed')
    expect(apiClient.post).toHaveBeenCalledWith('/api/v1/meals/meal_1/consume')
  })

  it('parses receipt and imports into pantry and finance', async () => {
    const mockReceipt: Receipt = {
      store_name: 'Esselunga',
      date: '2026-10-18',
      total_amount: 15.5,
      items: [
        {
          name: 'Latte',
          quantity: 1,
          unit: 'l',
          unit_price: 1.5,
          total_price: 1.5,
          category: 'dairy'
        }
      ],
      confidence: 0.95
    }
    const mockImportResult: ReceiptImportResult = {
      items_added: 1,
      items_updated: 0,
      expense_id: 'exp_123',
      expense_amount: 15.5
    }

    vi.mocked(apiClient.post)
      .mockResolvedValueOnce(mockReceipt)
      .mockResolvedValueOnce(mockImportResult)
    vi.mocked(apiClient.get).mockResolvedValue([])

    const store = usePantryStore()
    const parsed = await store.parseReceipt('ESSELUNGA...')
    expect(parsed.store_name).toBe('Esselunga')
    expect(store.parsedReceipt).toEqual(mockReceipt)

    const imported = await store.importReceipt({
      store_name: parsed.store_name,
      date: parsed.date,
      items: parsed.items,
      total_amount: parsed.total_amount,
      document_type: 'receipt',
      auto_add_to_finance: true,
      auto_update_pantry: true
    })
    expect(imported.items_added).toBe(1)
    expect(imported.expense_id).toBe('exp_123')
    expect(store.parsedReceipt).toBeNull()
  })
})


  it('reuses the receipt idempotency key when a failed import is retried', async () => {
    const mockImportResult: ReceiptImportResult = {
      items_added: 1,
      items_updated: 0,
      expense_id: 'exp_retry',
      expense_amount: 2.5
    }
    const requestData = {
      store_name: 'Coop',
      date: '2026-11-26',
      items: [{
        name: 'Pasta',
        quantity: 1,
        unit: 'pz' as const,
        unit_price: 2.5,
        total_price: 2.5,
        category: 'pantry' as const
      }],
      total_amount: 2.5,
      document_type: 'receipt' as const,
      auto_add_to_finance: true,
      auto_update_pantry: true
    }

    vi.mocked(apiClient.post)
      .mockRejectedValueOnce(new Error('network timeout'))
      .mockResolvedValueOnce(mockImportResult)
    vi.mocked(apiClient.get).mockResolvedValue([])

    const store = usePantryStore()
    await expect(store.importReceipt(requestData)).rejects.toThrow('network timeout')
    await store.importReceipt(requestData)

    const firstHeaders = vi.mocked(apiClient.post).mock.calls[0][2]?.headers as Record<string, string>
    const secondHeaders = vi.mocked(apiClient.post).mock.calls[1][2]?.headers as Record<string, string>
    expect(firstHeaders['X-Idempotency-Key']).toBeTruthy()
    expect(secondHeaders['X-Idempotency-Key']).toBe(firstHeaders['X-Idempotency-Key'])
    expect(secondHeaders['Content-Type']).toBe('application/json')
  })

describe('Pantry purchase history', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
  })

  const savedReceipt: Receipt = {
    id: 'receipt_1',
    store_name: 'Esselunga',
    date: '2026-11-26',
    document_type: 'receipt',
    items: [{ name: 'Pasta', quantity: 500, unit: 'g', unit_price: 0.002, total_price: 1, category: 'pantry' }],
    total_amount: 1,
    confidence: 0.9
  }

  it('loads saved purchase records', async () => {
    vi.mocked(apiClient.get).mockResolvedValueOnce([savedReceipt])
    const store = usePantryStore()
    const result = await store.fetchReceiptHistory()
    expect(result).toEqual([savedReceipt])
    expect(store.receiptHistory).toEqual([savedReceipt])
    expect(apiClient.get).toHaveBeenCalledWith('/api/v1/receipts?limit=50')
  })

  it('updates an existing purchase and replaces it in history', async () => {
    const updated = { ...savedReceipt, store_name: 'Coop', total_amount: 2 }
    vi.mocked(apiClient.put).mockResolvedValueOnce(updated)
    const store = usePantryStore()
    store.receiptHistory = [savedReceipt]
    const payload = { store_name: 'Coop', date: savedReceipt.date, document_type: 'receipt' as const, total_amount: 2, items: savedReceipt.items }
    const result = await store.updateReceipt('receipt_1', payload)
    expect(result.store_name).toBe('Coop')
    expect(store.receiptHistory[0].store_name).toBe('Coop')
    expect(apiClient.put).toHaveBeenCalledWith('/api/v1/receipts/receipt_1', payload)
  })
})

describe('Pantry item partial updates', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
  })

  it('merges a quantity-only edit with the existing stock metadata', async () => {
    const item: PantryItem = {
      id: 'pantry_quantity_test', name: 'Pasta', category: 'pantry', quantity: 3, unit: 'pz',
      min_threshold: 1, location: 'pantry', cost: 2.4, expiration_date: '2027-01-01',
      created_at: '2026-10-17T00:00:00Z', updated_at: '2026-10-17T00:00:00Z'
    }
    const updated = { ...item, quantity: 8 }
    vi.mocked(apiClient.put).mockResolvedValueOnce(updated)
    const store = usePantryStore()
    store.items = [item]
    await store.updatePantryItem(item.id, { quantity: 8 })
    expect(apiClient.put).toHaveBeenCalledWith(`/api/v1/pantry/items/${item.id}`, { ...item, quantity: 8 })
  })
})
describe('Pantry Store bulk recipe deletion', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
  })

  it('deletes selected recipes sequentially and refreshes cookable results', async () => {
    const store = usePantryStore()
    store.recipes = [
      { id: 'recipe-1', title: 'Pasta', category: 'first_course', portions_base: 2, prep_time_minutes: 5, cook_time_minutes: 10, instructions: '', ingredients: [], created_at: '2026-10-17T00:00:00Z', updated_at: '2026-10-17T00:00:00Z' },
      { id: 'recipe-2', title: 'Risotto', category: 'first_course', portions_base: 2, prep_time_minutes: 5, cook_time_minutes: 10, instructions: '', ingredients: [], created_at: '2026-10-17T00:00:00Z', updated_at: '2026-10-17T00:00:00Z' }
    ]
    vi.mocked(apiClient.delete).mockResolvedValue({})
    vi.mocked(apiClient.get).mockResolvedValue([])

    const result = await store.deleteRecipesBulk(['recipe-1', 'recipe-2', 'recipe-1'])

    expect(result).toEqual({ deletedCount: 2, failedIds: [] })
    expect(apiClient.delete).toHaveBeenCalledTimes(2)
    expect(store.recipes).toEqual([])
    expect(apiClient.get).toHaveBeenCalledWith('/api/v1/recipes', { page: 1, page_size: 25 })
  })

  it('keeps failed deletions visible and reports their identifiers', async () => {
    const store = usePantryStore()
    store.recipes = [
      { id: 'recipe-1', title: 'Pasta', category: 'first_course', portions_base: 2, prep_time_minutes: 5, cook_time_minutes: 10, instructions: '', ingredients: [], created_at: '2026-10-17T00:00:00Z', updated_at: '2026-10-17T00:00:00Z' },
      { id: 'recipe-2', title: 'Risotto', category: 'first_course', portions_base: 2, prep_time_minutes: 5, cook_time_minutes: 10, instructions: '', ingredients: [], created_at: '2026-10-17T00:00:00Z', updated_at: '2026-10-17T00:00:00Z' }
    ]
    vi.mocked(apiClient.delete)
      .mockRejectedValueOnce(new Error('forbidden'))
      .mockResolvedValueOnce({})
    vi.mocked(apiClient.get)
      .mockResolvedValueOnce({
        items: [store.recipes[0]], total: 1, page: 1, page_size: 25, total_pages: 1
      })
      .mockResolvedValueOnce([])

    const result = await store.deleteRecipesBulk(['recipe-1', 'recipe-2'])

    expect(result).toEqual({ deletedCount: 1, failedIds: ['recipe-1'] })
    expect(store.recipes.map(recipe => recipe.id)).toEqual(['recipe-1'])
  })
})
