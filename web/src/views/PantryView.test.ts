import { describe, it, expect, beforeEach, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { setActivePinia, createPinia } from 'pinia'
import PantryView from './PantryView.vue'
import { apiClient } from '../api/client'
import { i18n } from '../locales'
import type { PantryItem, Recipe, MealPlan } from '../api/types'

vi.mock('../api/client', () => ({
  apiClient: {
    get: vi.fn(),
    post: vi.fn(),
    put: vi.fn(),
    delete: vi.fn()
  }
}))

describe('PantryView.vue', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
  })

  const mockPantryItems: PantryItem[] = [
    {
      id: 'item-1',
      name: 'Pasta Spaghetti',
      category: 'pantry',
      quantity: 500,
      unit: 'g',
      min_threshold: 200,
      location: 'pantry',
      created_at: '2026-10-17T00:00:00Z',
      updated_at: '2026-10-17T00:00:00Z'
    }
  ]

  const mockRecipes: Recipe[] = [
    {
      id: 'rec-1',
      title: 'Spaghetti al Pomodoro',
      category: 'first_course',
      portions_base: 2,
      prep_time_minutes: 5,
      cook_time_minutes: 10,
      instructions: 'Cuocere e condire.',
      ingredients: [
        { name: 'Pasta Spaghetti', quantity: 200, unit: 'g' }
      ],
      created_at: '2026-10-17T00:00:00Z',
      updated_at: '2026-10-17T00:00:00Z'
    }
  ]

  const mockMealPlans: MealPlan[] = [
    {
      id: 'meal-1',
      plan_date: '2026-10-18',
      meal_type: 'dinner',
      recipe_id: 'rec-1',
      recipe: mockRecipes[0],
      persons_count: 2,
      status: 'planned',
      created_at: '2026-10-17T00:00:00Z',
      updated_at: '2026-10-17T00:00:00Z'
    }
  ]

  it('renders header, KPI cards, and navigation tabs', async () => {
    vi.mocked(apiClient.get).mockImplementation((url: string) => {
      if (url.includes('/items')) return Promise.resolve(mockPantryItems)
      if (url.includes('/recipes')) return Promise.resolve(mockRecipes)
      if (url.includes('/meals')) return Promise.resolve(mockMealPlans)
      return Promise.resolve([])
    })

    const wrapper = mount(PantryView, { global: { plugins: [i18n] } })
    await wrapper.vm.$nextTick()
    await wrapper.vm.$nextTick()

    expect(wrapper.find('h1.page-title').text()).toBe('Dispensa e ricettario intelligente')
    expect(wrapper.text()).toContain(i18n.global.t('pantry.view.kpis.totalItems'))
    expect(wrapper.text()).toContain('Dispensa e scorte')
    expect(wrapper.text()).toContain('Ricettario')
    expect(wrapper.text()).toContain('Calendario pasti')
  })

  it('shows the full recipe catalogue count before opening the recipes tab', async () => {
    vi.mocked(apiClient.get).mockImplementation((url: string) => {
      if (url === '/api/v1/recipes') {
        return Promise.resolve({
          items: [mockRecipes[0]],
          total: 266,
          page: 1,
          page_size: 10,
          total_pages: 27
        })
      }
      if (url === '/api/v1/recipes/cookable') return Promise.resolve([])
      if (url.includes('/items')) {
        return Promise.resolve({ items: mockPantryItems, total: 1, page: 1, page_size: 25, total_pages: 1 })
      }
      if (url === '/api/v1/meals') return Promise.resolve(mockMealPlans)
      return Promise.resolve([])
    })

    const wrapper = mount(PantryView, { global: { plugins: [i18n] } })
    await flushPromises()

    expect(wrapper.get('[data-testid="pantry-recipe-count"]').text()).toBe('266')

    await wrapper.findAll('button.tab-nav-btn')[1].trigger('click')
    await flushPromises()

    // The navigation badge reports the complete catalogue, not the current page.
    expect(wrapper.get('[data-testid="pantry-recipe-count"]').text()).toBe('266')
    expect(wrapper.get('[data-testid="recipe-total-count"]').text()).toContain('266')
    wrapper.unmount()
  })

  it('applies the low-stock KPI as a real inventory filter and can clear it', async () => {
    const lowStockItem = { ...mockPantryItems[0], id: 'low-stock-item', name: 'Riso', quantity: 0, min_threshold: 2 }
    vi.mocked(apiClient.get).mockImplementation((url: string) => {
      if (url === '/api/v1/pantry/items') {
        return Promise.resolve({ items: mockPantryItems, total: 1, page: 1, page_size: 25, total_pages: 1 })
      }
      if (url === '/api/v1/pantry/low-stock') return Promise.resolve([lowStockItem])
      if (url === '/api/v1/pantry/expiring') return Promise.resolve([])
      if (url === '/api/v1/recipes') {
        return Promise.resolve({ items: mockRecipes, total: 1, page: 1, page_size: 10, total_pages: 1 })
      }
      if (url === '/api/v1/meals') return Promise.resolve(mockMealPlans)
      return Promise.resolve([])
    })

    const wrapper = mount(PantryView, { global: { plugins: [i18n] } })
    await flushPromises()

    await wrapper.get(`[aria-label="${i18n.global.t('pantry.view.kpis.filterLowStock')}"]`).trigger('click')
    await flushPromises()

    expect(wrapper.get('[data-testid="inventory-quick-filter"]').text()).toContain(i18n.global.t('pantry.view.kpis.lowStock'))
    expect(wrapper.find('.item-title').text()).toContain('Riso')

    await wrapper.get('[data-testid="inventory-quick-filter"] button').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="inventory-quick-filter"]').exists()).toBe(false)
    expect(wrapper.find('.item-title').text()).toContain('Pasta Spaghetti')
    wrapper.unmount()
  })

  it('switches tabs properly between inventory, recipes, and calendar', async () => {
    vi.mocked(apiClient.get).mockResolvedValue([])

    const wrapper = mount(PantryView, { global: { plugins: [i18n] } })
    await wrapper.vm.$nextTick()

    const tabs = wrapper.findAll('button.tab-nav-btn')
    expect(tabs.length).toBe(3)

    // Switch to Recipes tab
    await tabs[1].trigger('click')
    expect(wrapper.text()).toContain('Nuova Ricetta')

    // Switch to Calendar tab
    await tabs[2].trigger('click')
    expect(wrapper.text()).toContain(i18n.global.t('pantry.view.mealCalendar.planMeal'))

  })

  it('uses the selected participant count when requesting meal suggestions', async () => {
    vi.mocked(apiClient.get).mockImplementation((url: string) => {
      if (url === '/api/v1/meals/suggestions') {
        return Promise.resolve({
          start_date: '2026-12-12',
          days: 7,
          persons_count: 4,
          suggestions: [],
          shopping_list: []
        })
      }
      return Promise.resolve([])
    })

    const wrapper = mount(PantryView, { global: { plugins: [i18n] } })
    await flushPromises()

    const peopleInput = wrapper.find('#meal-suggestion-persons')
    expect((peopleInput.element as HTMLInputElement).value).toBe('2')
    await peopleInput.setValue('4')
    await wrapper.find('.meal-suggestions-trigger').trigger('click')
    await flushPromises()

    expect(apiClient.get).toHaveBeenCalledWith('/api/v1/meals/suggestions', {
      start_date: expect.any(String),
      days: '7',
      persons: '4'
    })
    expect(wrapper.text()).toContain('4')

    const daysSelect = wrapper.get('#meal-suggestion-days')
    expect((daysSelect.element as HTMLSelectElement).value).toBe('7')
    await daysSelect.setValue('14')
    await wrapper.find('.meal-suggestions-trigger').trigger('click')
    await flushPromises()
    expect(apiClient.get).toHaveBeenLastCalledWith('/api/v1/meals/suggestions', {
      start_date: expect.any(String),
      days: '14',
      persons: '4'
    })
    await daysSelect.setValue('3')
    await wrapper.find('.meal-suggestions-trigger').trigger('click')
    await flushPromises()
    expect(apiClient.get).toHaveBeenLastCalledWith('/api/v1/meals/suggestions', {
      start_date: expect.any(String),
      days: '3',
      persons: '4'
    })

    // Restore the default horizon before checking the participant upper bound.
    await daysSelect.setValue('7')
    await peopleInput.setValue('25')
    await wrapper.find('.meal-suggestions-trigger').trigger('click')
    await flushPromises()
    expect((peopleInput.element as HTMLInputElement).value).toBe('20')
    expect(apiClient.get).toHaveBeenLastCalledWith('/api/v1/meals/suggestions', {
      start_date: expect.any(String),
      days: '7',
      persons: '20'
    })

    const collapse = wrapper.get('[data-testid="meal-suggestions-collapse"]')
    await collapse.trigger('click')
    expect(collapse.attributes('aria-expanded')).toBe('false')
    expect(wrapper.get('[data-testid="meal-suggestions-content"]').attributes('style')).toContain('display: none')

    await wrapper.get('[data-testid="meal-suggestions-dismiss"]').trigger('click')
    expect(wrapper.find('[data-testid="meal-suggestions-panel"]').exists()).toBe(false)
  })

  it('shows JSON import actions inside the inventory and meal-planning tabs', async () => {
    vi.mocked(apiClient.get).mockResolvedValue([])

    const wrapper = mount(PantryView, {
      global: { plugins: [i18n], stubs: { teleport: true } }
    })
    await flushPromises()

    const pantryImport = wrapper.get('[data-testid="pantry-json-import-open"]')
    expect(pantryImport.isVisible()).toBe(true)
    await pantryImport.trigger('click')
    expect(wrapper.find('#household-import-json').exists()).toBe(true)
    expect(wrapper.text()).toContain(i18n.global.t('pantry.view.householdImport.pantry.title'))

    await wrapper.get('[data-testid="bulk-json-import-close"]').trigger('click')
    await wrapper.findAll('button.tab-nav-btn')[2].trigger('click')
    const mealsImport = wrapper.get('[data-testid="meals-json-import-open"]')
    expect(mealsImport.isVisible()).toBe(true)
    await mealsImport.trigger('click')
    expect(wrapper.find('#household-import-json').exists()).toBe(true)
    expect(wrapper.text()).toContain(i18n.global.t('pantry.view.householdImport.meals.title'))
  })

  it('opens and closes item creation modal', async () => {
    vi.mocked(apiClient.get).mockResolvedValue([])

    const wrapper = mount(PantryView, { global: { plugins: [i18n] } })
    await wrapper.vm.$nextTick()

    // Click "Nuovo Alimento" button in inventory tab
    const addBtn = wrapper.find('button.btn-primary')
    expect(addBtn.exists()).toBe(true)
    await addBtn.trigger('click')

    // Item modal is mounted
    expect(wrapper.findComponent({ name: 'PantryItemModal' }).props('isOpen')).toBe(true)
  })
})
