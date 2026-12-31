import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import RecipeJsonImportModal from './RecipeJsonImportModal.vue'
import { i18n } from '../../locales'
import { downloadJsonTemplate } from '../../utils/jsonTemplateDownload'

vi.mock('../../utils/jsonTemplateDownload', () => ({
  downloadJsonTemplate: vi.fn().mockResolvedValue(undefined)
}))

const validDocument = {
  format: 'domus.recipe-import',
  version: 1,
  recipes: [{
    title: 'Frittata alle erbe',
    category: 'main_course',
    portions_base: 2,
    prep_time_minutes: 5,
    cook_time_minutes: 12,
    ingredients: [{ name: 'Uova', quantity: 4, unit: 'pz' }],
    steps: [{ text: 'Sbattere le uova e cuocere in padella.', time_minutes: 12 }]
  }]
}

describe('RecipeJsonImportModal.vue', () => {
  it('downloads the recipe template as a JSON file', async () => {
    const wrapper = mount(RecipeJsonImportModal, {
      props: { isOpen: true, existingTitles: [] },
      global: { plugins: [i18n], stubs: { teleport: true } }
    })

    await wrapper.get('[data-testid="recipe-template-download"]').trigger('click')
    expect(downloadJsonTemplate).toHaveBeenCalledWith('/templates/recipe-import.template.json', 'recipe-import.template.json')
    wrapper.unmount()
  })

  it('previews valid data and emits recipes only after confirmation', async () => {
    const wrapper = mount(RecipeJsonImportModal, {
      props: { isOpen: true, existingTitles: [] },
      global: { plugins: [i18n], stubs: { teleport: true } }
    })
    await wrapper.find('textarea').setValue(JSON.stringify(validDocument))
    expect(wrapper.text()).toContain('Frittata alle erbe')
    const confirm = wrapper.get('[data-testid="recipe-import-confirm"]')
    expect((confirm.element as HTMLButtonElement).disabled).toBe(false)
    await confirm.trigger('click')
    expect(wrapper.emitted('import')).toHaveLength(1)
    expect(wrapper.emitted('import')?.[0][0]).toMatchObject([
      { title: 'Frittata alle erbe', portions_base: 2 }
    ])
    expect(wrapper.emitted('close')).toHaveLength(1)
  })

  it('keeps confirmation disabled and shows the field path for invalid JSON data', async () => {
    const wrapper = mount(RecipeJsonImportModal, {
      props: { isOpen: true, existingTitles: [] },
      global: { plugins: [i18n], stubs: { teleport: true } }
    })
    await wrapper.find('textarea').setValue(JSON.stringify({
      ...validDocument,
      recipes: [{
        ...validDocument.recipes[0],
        ingredients: [{ name: 'Uova', quantity: 4, unit: 'cup' }]
      }]
    }))
    expect((wrapper.get('[data-testid="recipe-import-confirm"]').element as HTMLButtonElement).disabled).toBe(true)
    expect(wrapper.text()).toContain('ingredients[0].unit')
  })
})
