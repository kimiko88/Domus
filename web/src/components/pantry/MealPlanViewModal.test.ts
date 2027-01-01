import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import type { MealPlan, Recipe } from '../../api/types'
import MealPlanViewModal from './MealPlanViewModal.vue'
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key, locale: { value: 'en' } }) }))
vi.mock('../../composables/useModalScrollLock', () => ({ useModalScrollLock: vi.fn() }))
const plan: MealPlan = {
  id: 'meal-1', plan_date: '2027-01-01', meal_type: 'lunch', recipe_id: 'recipe-1',
  persons_count: 2, notes: 'Pranzo in famiglia', status: 'planned',
  created_at: '2027-01-01T08:00:00Z', updated_at: '2027-01-01T08:00:00Z'
}
const recipe: Recipe = {
  id: 'recipe-1', title: 'Pasta al pomodoro', category: 'first_course',
  portions_base: 3, prep_time_minutes: 10, cook_time_minutes: 20,
  instructions: '1. Bollire l’acqua\n2. Cuocere la pasta',
  ingredients: [{ id: 'ingredient-1', name: 'Pasta', quantity: 240, unit: 'g' } as Recipe['ingredients'][number]],
  created_at: '2026-12-01T00:00:00Z', updated_at: '2026-12-01T00:00:00Z'
}
describe('MealPlanViewModal', () => {
  it('shows the linked recipe, ingredients and cooking instructions', () => {
    const wrapper = mount(MealPlanViewModal, { props: { isOpen: true, mealPlan: plan, recipe }, global: { stubs: { teleport: true } } })
    expect(wrapper.get('[data-testid="meal-detail-title"]').text()).toBe(recipe.title)
    expect(wrapper.get('[data-testid="meal-detail-scrollable"]').attributes()).toHaveProperty('data-modal-scrollable')
    expect(wrapper.get('[data-testid="meal-recipe-ingredients"]').text()).toContain('Pasta')
    expect(wrapper.get('[data-testid="meal-recipe-ingredients"]').text()).toContain('160 g')
    expect(wrapper.get('[data-testid="meal-recipe-steps"]').text()).toContain('Bollire l’acqua')
    expect(wrapper.text()).toContain('Pranzo in famiglia')
    wrapper.unmount()
  })
  it('shows a fallback for a custom meal without a linked recipe', () => {
    const customPlan = { ...plan, recipe_id: undefined, custom_title: 'Cena libera' }
    const wrapper = mount(MealPlanViewModal, { props: { isOpen: true, mealPlan: customPlan, recipe: null }, global: { stubs: { teleport: true } } })
    expect(wrapper.get('[data-testid="meal-no-recipe"]').text()).toContain('noRecipeForMeal')
    wrapper.unmount()
  })
  it('offers editing from the meal details', async () => {
    const wrapper = mount(MealPlanViewModal, { props: { isOpen: true, mealPlan: plan, recipe }, global: { stubs: { teleport: true } } })
    await wrapper.get('.meal-detail-edit').trigger('click')
    expect(wrapper.emitted('edit')).toHaveLength(1)
    wrapper.unmount()
  })

  it('offers the cooking mode for a linked recipe', async () => {
    const wrapper = mount(MealPlanViewModal, { props: { isOpen: true, mealPlan: plan, recipe }, global: { stubs: { teleport: true } } })
    await wrapper.get('.meal-detail-cook').trigger('click')
    expect(wrapper.emitted('cook')).toHaveLength(1)
    wrapper.unmount()
  })
})
