import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import RecipeCookModal from './RecipeCookModal.vue'
import { i18n } from '../../locales'

const recipe = {
  id: 'recipe-cook-test', title: 'Pasta al forno', category: 'first_course' as const,
  portions_base: 2, prep_time_minutes: 10, cook_time_minutes: 20,
  instructions: JSON.stringify([
    { step: 1, text: 'Prepara gli ingredienti', time_minutes: 2 },
    { step: 2, text: 'Inforna la teglia', time_minutes: 20 }
  ]),
  ingredients: [{ name: 'Pasta', quantity: 100, unit: 'g' as const, is_optional: false }],
  appliances: ['forno'], equipment: ['teglia'],
  created_at: '2026-12-01T00:00:00Z', updated_at: '2026-12-01T00:00:00Z'
}

describe('RecipeCookModal', () => {
  it('scales ingredient amounts for selected portions', async () => {
    const wrapper = mount(RecipeCookModal, {
      props: { isOpen: true, recipe },
      global: { plugins: [i18n], stubs: { teleport: true } }
    })
    await wrapper.get('#recipe-cook-portions').setValue('4')
    expect(wrapper.get('.recipe-cook-ingredients').text()).toContain('200 g')
    wrapper.unmount()
  })

  it('tracks completed preparation steps and updates progress', async () => {
    const wrapper = mount(RecipeCookModal, {
      props: { isOpen: true, recipe },
      global: { plugins: [i18n], stubs: { teleport: true } }
    })
    const steps = wrapper.findAll('.recipe-cook-step input[type="checkbox"]')
    expect(steps).toHaveLength(2)
    await steps[0].setValue(true)
    expect(wrapper.get('.recipe-cook-progress').text()).toContain('1/2 · 50%')
    await wrapper.findAll('.recipe-cook-step input[type="checkbox"]')[1].setValue(true)
    expect(wrapper.get('.recipe-cook-progress').text()).toContain('2/2 · 100%')
    expect(wrapper.text()).toContain('Hai completato tutti i passaggi.')
    wrapper.unmount()
  })
})
