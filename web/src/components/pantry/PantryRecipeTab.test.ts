import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import PantryRecipeTab from './PantryRecipeTab.vue'
import { i18n } from '../../locales'

describe('PantryRecipeTab bulk recipe import entry points', () => {
  it('keeps JSON import visible in the toolbar and empty state', () => {
    const wrapper = mount(PantryRecipeTab, {
      props: {
        recipes: [],
        cookableResults: []
      },
      global: {
        plugins: [i18n],
        stubs: { teleport: true }
      }
    })

    expect(wrapper.get('[data-testid="recipe-import-open"]').text()).toContain('Importa ricette (JSON)')
    expect(wrapper.find('[data-testid="recipe-import-empty-open"]').exists()).toBe(true)
    expect(wrapper.text()).toContain('Non hai ancora ricette?')
  })

  it('opens the JSON import dialog from the empty-state action', async () => {
    const wrapper = mount(PantryRecipeTab, {
      props: {
        recipes: [],
        cookableResults: []
      },
      global: {
        plugins: [i18n],
        stubs: { teleport: true }
      }
    })

    await wrapper.get('[data-testid="recipe-import-empty-open"]').trigger('click')

    expect(wrapper.get('[role="dialog"]').text()).toContain('Importa ricette da JSON')
    expect(wrapper.get('[data-testid="recipe-import-confirm"]').element).toHaveProperty('disabled', true)
  })

  it('shows the recipe count and supports selecting and bulk deleting titles', async () => {
    const recipe = {
      id: 'recipe-1',
      title: 'Pasta al pomodoro',
      category: 'first_course' as const,
      portions_base: 2,
      prep_time_minutes: 5,
      cook_time_minutes: 10,
      instructions: '',
      ingredients: [],
      created_at: '2026-12-01T00:00:00Z',
      updated_at: '2026-12-01T00:00:00Z'
    }
    const wrapper = mount(PantryRecipeTab, {
      props: { recipes: [recipe], cookableResults: [] },
      global: { plugins: [i18n], stubs: { teleport: true } }
    })

    expect(wrapper.get('[data-testid="recipe-total-count"]').text()).toContain('1')
    await wrapper.get('[data-testid="recipe-titles-view"]').trigger('click')
    expect(wrapper.find('[data-testid="recipe-title-list"]').exists()).toBe(true)
    await wrapper.get('[data-testid="recipe-title-list"] input[type="checkbox"]').trigger('change')
    await wrapper.get('[data-testid="recipe-bulk-delete"]').trigger('click')

    expect(wrapper.emitted('delete-recipes')?.[0]).toEqual([['recipe-1']])
  })

})
