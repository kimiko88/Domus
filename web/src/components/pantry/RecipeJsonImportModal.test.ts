import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import RecipeJsonImportModal from './RecipeJsonImportModal.vue'
import { i18n } from '../../locales'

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
  it('provides a direct JSON download link for the recipe template', () => {
    const wrapper = mount(RecipeJsonImportModal, {
      props: { isOpen: true, existingTitles: [] },
      global: { plugins: [i18n], stubs: { teleport: true } }
    })
    const link = wrapper.get('[data-testid="recipe-template-download"]')
    expect(link.element.tagName).toBe('A')
    expect(link.attributes('href')).toBe('/templates/recipe-import.template.json')
    expect(link.attributes('download')).toBe('recipe-import.template.json')
    wrapper.unmount()
  })

  it('previews valid data and emits recipes only after confirmation', async () => {
    const wrapper = mount(RecipeJsonImportModal, {
      props: { isOpen: true, existingTitles: [] },
      global: { plugins: [i18n], stubs: { teleport: true } }
    })
    await wrapper.find('textarea').setValue(JSON.stringify(validDocument))
    const confirmBeforeValidation = wrapper.get('[data-testid="bulk-json-import-confirm"]')
    expect((confirmBeforeValidation.element as HTMLButtonElement).disabled).toBe(true)
    await wrapper.get('[data-testid="bulk-json-import-validate"]').trigger('click')
    expect(wrapper.text()).toContain('Frittata alle erbe')
    const confirm = wrapper.get('[data-testid="bulk-json-import-confirm"]')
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
    expect((wrapper.get('[data-testid="bulk-json-import-confirm"]').element as HTMLButtonElement).disabled).toBe(true)
    expect(wrapper.text()).not.toContain('ingredients[0].unit')
    await wrapper.get('[data-testid="bulk-json-import-validate"]').trigger('click')
    expect(wrapper.text()).toContain('ingredients[0].unit')
    expect((wrapper.get('[data-testid="bulk-json-import-confirm"]').element as HTMLButtonElement).disabled).toBe(true)
  })

  it('requires revalidation after the JSON changes', async () => {
    const wrapper = mount(RecipeJsonImportModal, {
      props: { isOpen: true, existingTitles: [] },
      global: { plugins: [i18n], stubs: { teleport: true } }
    })
    await wrapper.get('textarea').setValue(JSON.stringify(validDocument))
    await wrapper.get('[data-testid="bulk-json-import-validate"]').trigger('click')
    expect((wrapper.get('[data-testid="bulk-json-import-confirm"]').element as HTMLButtonElement).disabled).toBe(false)
    await wrapper.get('textarea').setValue(JSON.stringify({
      ...validDocument,
      recipes: [{ ...validDocument.recipes[0], title: 'Ricetta modificata' }]
    }))
    expect((wrapper.get('[data-testid="bulk-json-import-confirm"]').element as HTMLButtonElement).disabled).toBe(true)
    expect(wrapper.text()).not.toContain('Ricetta modificata')
    await wrapper.get('[data-testid="bulk-json-import-validate"]').trigger('click')
    expect(wrapper.text()).toContain('Ricetta modificata')
    wrapper.unmount()
  })
})
