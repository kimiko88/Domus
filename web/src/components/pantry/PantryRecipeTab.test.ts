import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import PantryRecipeTab from './PantryRecipeTab.vue'
import { i18n } from '../../locales'
import type { Recipe } from '../../api/types'

function mountRecipeTab(recipes: Recipe[] = [], extraProps: Record<string, any> = {}) {
  return mount(PantryRecipeTab, {
    props: { recipes, cookableResults: [], ...extraProps },
    global: { plugins: [i18n, createPinia()], stubs: { teleport: true } }
  })
}

describe('PantryRecipeTab recipe management', () => {
  it('keeps JSON import visible in the toolbar and empty state', () => {
    const wrapper = mountRecipeTab()
    expect(wrapper.get('[data-testid="recipe-import-open"]').text()).toContain('Importa ricette (JSON)')
    expect(wrapper.find('[data-testid="recipe-import-empty-open"]').exists()).toBe(true)
    expect(wrapper.text()).toContain('Non hai ancora ricette?')
    wrapper.unmount()
  })

  it('does not present an import-empty prompt when active filters hide an existing catalogue', async () => {
    const wrapper = mountRecipeTab([], {
      recipesTotal: 0,
      recipesCatalogTotal: 266,
      filters: {
        category: 'all',
        search: 'Ricetta inesistente',
        excludeAllergens: [],
        onlyCookable: false
      }
    })

    expect(wrapper.get('[data-testid="recipe-empty-state"]').text()).toContain('Nessuna ricetta corrisponde')
    expect(wrapper.find('[data-testid="recipe-import-empty-open"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="recipe-reset-filters"]').exists()).toBe(true)

    await wrapper.get('[data-testid="recipe-reset-filters"]').trigger('click')
    expect(wrapper.find('[data-testid="recipe-reset-filters"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="recipe-import-empty-open"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('opens the JSON import dialog from the empty-state action', async () => {
    const wrapper = mountRecipeTab()
    await wrapper.get('[data-testid="recipe-import-empty-open"]').trigger('click')
    expect(wrapper.get('[role="dialog"]').text()).toContain('Importa ricette da JSON')
    expect(wrapper.get('[data-testid="bulk-json-import-confirm"]').element).toHaveProperty('disabled', true)
    wrapper.unmount()
  })

  it('shows the recipe count and supports selecting and bulk deleting titles', async () => {
    const recipe = {
      id: 'recipe-1', title: 'Pasta al pomodoro', category: 'first_course' as const,
      portions_base: 2, prep_time_minutes: 5, cook_time_minutes: 10,
      instructions: '', ingredients: [],
      created_at: '2026-12-01T00:00:00Z', updated_at: '2026-12-01T00:00:00Z'
    }
    const wrapper = mountRecipeTab([recipe])
    expect(wrapper.get('[data-testid="recipe-total-count"]').text()).toContain('1')
    await wrapper.get('[data-testid="recipe-titles-view"]').trigger('click')
    expect(wrapper.find('[data-testid="recipe-title-list"]').exists()).toBe(true)
    await wrapper.get('[data-testid="recipe-title-list"] input[type="checkbox"]').trigger('change')
    await wrapper.get('[data-testid="recipe-bulk-delete"]').trigger('click')
    expect(wrapper.emitted('delete-recipes')?.[0]).toEqual([['recipe-1']])
    await wrapper.setProps({ selectionResetKey: 1 })
    expect((wrapper.get('.recipe-title-row input').element as HTMLInputElement).checked).toBe(false)
    expect(wrapper.get('[data-testid="recipe-bulk-delete"]').element).toHaveProperty('disabled', true)
    wrapper.unmount()
  })

  it('filters recipes by personal favorites and persists favorite changes', async () => {
    const recipe = {
      id: 'recipe-favorite', title: 'Risotto', category: 'first_course' as const,
      portions_base: 2, prep_time_minutes: 5, cook_time_minutes: 10,
      instructions: '[{"step":1,"text":"Mescola","time_minutes":1}]', ingredients: [],
      created_at: '2026-12-01T00:00:00Z', updated_at: '2026-12-01T00:00:00Z'
    }
    localStorage.setItem('domus.pantry.recipe-favorites.v1', JSON.stringify([recipe.id]))
    const wrapper = mountRecipeTab([recipe])
    await wrapper.get('[data-testid="recipe-favorites-filter"]').trigger('click')
    expect(wrapper.find('.recipe-card').exists()).toBe(true)
    await wrapper.get('[aria-label="Rimuovi dai preferiti"]').trigger('click')
    expect(localStorage.getItem('domus.pantry.recipe-favorites.v1')).toBe('[]')
    expect(wrapper.find('.recipe-card').exists()).toBe(false)
    wrapper.unmount()
    localStorage.removeItem('domus.pantry.recipe-favorites.v1')
  })

  it('keeps an active allergen filter visible even when the current results contain no allergens', async () => {
    const safeRecipe = {
      id: 'recipe-safe', title: 'Riso', category: 'first_course' as const,
      portions_base: 2, prep_time_minutes: 5, cook_time_minutes: 10,
      instructions: '', ingredients: [],
      created_at: '2026-12-01T00:00:00Z', updated_at: '2026-12-01T00:00:00Z'
    }
    const wrapper = mountRecipeTab([safeRecipe], {
      filters: { category: 'all', search: '', excludeAllergens: ['glutine'], onlyCookable: false }
    })

    expect(wrapper.find('[data-testid="recipe-empty-state"]').exists()).toBe(false)
    expect(wrapper.find('.allergen-filter-bar').exists()).toBe(true)
    expect(wrapper.get('.allergen-filter-chip').text()).toContain('glutine')
    expect((wrapper.get('.allergen-filter-chip input').element as HTMLInputElement).checked).toBe(true)
    expect(wrapper.find('.allergen-filter-clear').exists()).toBe(true)
    await wrapper.get('.allergen-filter-clear').trigger('click')
    expect(wrapper.find('.allergen-filter-bar').exists()).toBe(false)
    wrapper.unmount()
  })

  it('offers clear-search and reset-filter actions while recipes are still visible', async () => {
    const recipe = {
      id: 'recipe-search', title: 'Risotto', category: 'first_course' as const,
      portions_base: 2, prep_time_minutes: 5, cook_time_minutes: 10,
      instructions: '', ingredients: [],
      created_at: '2026-12-01T00:00:00Z', updated_at: '2026-12-01T00:00:00Z'
    }
    const wrapper = mountRecipeTab([recipe], {
      filters: { category: 'first_course', search: 'Risotto', excludeAllergens: [], onlyCookable: false }
    })

    expect(wrapper.find('.search-clear-btn').exists()).toBe(true)
    expect(wrapper.find('[data-testid="recipe-clear-filters"]').exists()).toBe(true)
    await wrapper.get('.search-clear-btn').trigger('click')
    expect((wrapper.get('.search-input').element as HTMLInputElement).value).toBe('')
    await wrapper.get('[data-testid="recipe-clear-filters"]').trigger('click')
    expect(wrapper.find('[data-testid="recipe-clear-filters"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('filters recipes by declared allergens and highlights ingredient allergens', async () => {
    const allergenRecipe = {
      id: 'recipe-gluten', title: 'Pasta', category: 'first_course' as const,
      portions_base: 2, prep_time_minutes: 5, cook_time_minutes: 10,
      instructions: '', allergens: ['glutine'], ingredients: [
        { name: 'Pasta', quantity: 180, unit: 'g' as const, allergens: ['glutine'] }
      ],
      created_at: '2026-12-01T00:00:00Z', updated_at: '2026-12-01T00:00:00Z'
    }
    const safeRecipe = {
      id: 'recipe-rice', title: 'Riso', category: 'first_course' as const,
      portions_base: 2, prep_time_minutes: 5, cook_time_minutes: 10,
      instructions: '', ingredients: [{ name: 'Riso', quantity: 180, unit: 'g' as const }],
      created_at: '2026-12-01T00:00:00Z', updated_at: '2026-12-01T00:00:00Z'
    }
    const wrapper = mountRecipeTab([allergenRecipe, safeRecipe])
    expect(wrapper.findAll('.recipe-card')).toHaveLength(2)
    expect(wrapper.text()).toContain('glutine')
    await wrapper.get('.allergen-filter-chip input').setValue(true)
    expect(wrapper.findAll('.recipe-card')).toHaveLength(1)
    expect(wrapper.get('.recipe-card').text()).toContain('Riso')
    await wrapper.get('.allergen-filter-clear').trigger('click')
    expect(wrapper.findAll('.recipe-card')).toHaveLength(2)
    wrapper.unmount()
  })

  it('renders structured cooking instructions in the recipe timeline', () => {
    const recipe = {
      id: 'recipe-instruction-view', title: 'Pasta al forno', category: 'first_course' as const,
      portions_base: 2, prep_time_minutes: 5, cook_time_minutes: 10,
      instructions: JSON.stringify([{ step: 1, text: 'Cuoci la pasta', time_minutes: 5 }]), ingredients: [],
      created_at: '2026-12-01T00:00:00Z', updated_at: '2026-12-01T00:00:00Z'
    }
    const wrapper = mountRecipeTab([recipe])
    expect(wrapper.get('[data-testid="recipe-instruction-steps"]').text()).toContain('Cuoci la pasta')
    wrapper.unmount()
  })

  it('opens and closes the cooking mode through its dedicated actions', async () => {
    const recipe = {
      id: 'recipe-cook', title: 'Pasta al forno', category: 'first_course' as const,
      portions_base: 2, prep_time_minutes: 5, cook_time_minutes: 10,
      instructions: '[{"step":1,"text":"Cuoci la pasta","time_minutes":5}]', ingredients: [],
      appliances: ['forno'], equipment: ['teglia'],
      created_at: '2026-12-01T00:00:00Z', updated_at: '2026-12-01T00:00:00Z'
    }
    const wrapper = mountRecipeTab([recipe])
    const openButton = wrapper.get('[data-testid="recipe-open-cooking-mode"]')
    expect(openButton.classes()).toContain('btn-cook-now')
    await openButton.trigger('click')
    expect(wrapper.get('[aria-labelledby="recipe-cook-title"]').text()).toContain('Pasta al forno')
    expect(wrapper.text()).toContain('forno')
    expect(wrapper.text()).toContain('teglia')
    const closeButton = wrapper.get('[data-testid="recipe-cook-close-action"]')
    expect(closeButton.classes()).toContain('recipe-cook-secondary')
    await closeButton.trigger('click')
    expect(wrapper.find('[aria-labelledby="recipe-cook-title"]').exists()).toBe(false)
    wrapper.unmount()
  })
})
