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
})
