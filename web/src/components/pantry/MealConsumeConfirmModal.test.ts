import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import type { MealPlan, Recipe } from '../../api/types'
import MealConsumeConfirmModal from './MealConsumeConfirmModal.vue'

vi.mock('vue-i18n', () => ({
  useI18n: () => ({ t: (key: string) => key, locale: { value: 'en' } })
}))
vi.mock('../../composables/useModalScrollLock', () => ({ useModalScrollLock: vi.fn() }))

const plan: MealPlan = {
  id: 'meal-1', plan_date: '2027-01-01', meal_type: 'lunch',
  recipe_id: 'recipe-1', persons_count: 2, status: 'planned',
  created_at: '2027-01-01T08:00:00Z', updated_at: '2027-01-01T08:00:00Z'
}
const recipe: Recipe = {
  id: 'recipe-1', title: 'Pasta al pomodoro', category: 'first_course',
  portions_base: 3, prep_time_minutes: 10, cook_time_minutes: 20,
  instructions: 'Cuocere la pasta.',
  ingredients: [
    { id: 'pasta', name: 'Pasta', quantity: 240, unit: 'g' },
    { id: 'tomato', name: 'Pomodori', quantity: 300, unit: 'g' }
  ],
  created_at: '2026-12-01T00:00:00Z', updated_at: '2026-12-01T00:00:00Z'
}

describe('MealConsumeConfirmModal', () => {
  it('shows the quantities that will be deducted for the planned servings', () => {
    const wrapper = mount(MealConsumeConfirmModal, {
      props: { isOpen: true, mealPlan: plan, recipe },
      global: { stubs: { teleport: true } }
    })
    expect(wrapper.get('[data-testid="meal-consume-ingredients"]').text()).toContain('160 g')
    expect(wrapper.get('[data-testid="meal-consume-ingredients"]').text()).toContain('200 g')
    wrapper.unmount()
  })

  it('requires a successful recipe load before confirming a linked meal', () => {
    const wrapper = mount(MealConsumeConfirmModal, {
      props: { isOpen: true, mealPlan: plan, recipe: null, error: 'recipe unavailable' },
      global: { stubs: { teleport: true } }
    })
    expect((wrapper.get('[data-testid="meal-consume-confirm"]').element as HTMLButtonElement).disabled).toBe(true)
    wrapper.unmount()
  })

  it('allows custom meals without recipes and emits confirmation', async () => {
    const customPlan = { ...plan, recipe_id: undefined, custom_title: 'Cena libera' }
    const wrapper = mount(MealConsumeConfirmModal, {
      props: { isOpen: true, mealPlan: customPlan, recipe: null },
      global: { stubs: { teleport: true } }
    })
    expect(wrapper.get('[data-testid="meal-consume-no-ingredients"]').text()).toContain('noRecipeIngredients')
    await wrapper.get('[data-testid="meal-consume-confirm"]').trigger('click')
    expect(wrapper.emitted('confirm')).toHaveLength(1)
    wrapper.unmount()
  })
})
