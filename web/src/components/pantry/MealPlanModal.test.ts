import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import MealPlanModal from './MealPlanModal.vue'
import { apiClient } from '../../api/client'
import type { Recipe } from '../../api/types'

vi.mock('../../api/client', () => ({
  apiClient: { get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() }
}))

const recipe: Recipe = {
  id: 'recipe-pasta', title: 'Pasta al pomodoro', category: 'first_course',
  portions_base: 3, prep_time_minutes: 10, cook_time_minutes: 20,
  instructions: 'Cuocere e condire.', ingredients: [],
  created_at: '2026-12-01T00:00:00Z', updated_at: '2026-12-01T00:00:00Z'
}

describe('MealPlanModal recipe autocomplete', () => {
  beforeEach(() => { vi.useFakeTimers(); vi.clearAllMocks() })
  afterEach(() => { vi.useRealTimers() })

  it('does not load the catalogue on open and searches a bounded page after typing', async () => {
    vi.mocked(apiClient.get).mockResolvedValue({
      items: [recipe], total: 1, page: 1, page_size: 10, total_pages: 1
    })
    const wrapper = mount(MealPlanModal, {
      props: { isOpen: true, recipes: [] },
      global: { stubs: { teleport: true } }
    })
    await flushPromises()
    expect(apiClient.get).not.toHaveBeenCalled()

    const search = wrapper.get('[data-testid="recipe-search-input"]')
    await search.setValue('pa')
    await vi.advanceTimersByTimeAsync(249)
    expect(apiClient.get).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(1)
    await flushPromises()
    expect(apiClient.get).toHaveBeenCalledWith('/api/v1/recipes', { page: 1, page_size: 10, q: 'pa' })
    expect(wrapper.get('[data-testid="recipe-search-results"]').text()).toContain(recipe.title)

    await wrapper.get('[data-testid="recipe-search-option"]').trigger('click')
    expect(wrapper.get('[data-testid="selected-recipe"]').text()).toContain(recipe.title)
    expect((wrapper.get('#persons-count').element as HTMLInputElement).value).toBe('3')
    await wrapper.get('form').trigger('submit')
    expect(wrapper.emitted('save')?.[0]?.[0]).toMatchObject({ recipe_id: recipe.id, persons_count: 3 })
    wrapper.unmount()
  })

  it('loads one preselected recipe by ID when it is not in the current page', async () => {
    vi.mocked(apiClient.get).mockResolvedValue(recipe)
    const wrapper = mount(MealPlanModal, {
      props: { isOpen: true, recipes: [], initialRecipeId: recipe.id },
      global: { stubs: { teleport: true } }
    })
    await flushPromises()
    expect(apiClient.get).toHaveBeenCalledWith('/api/v1/recipes/recipe-pasta')
    expect(wrapper.get('[data-testid="selected-recipe"]').text()).toContain(recipe.title)
    wrapper.unmount()
  })
})
