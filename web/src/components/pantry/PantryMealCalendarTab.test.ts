import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import type { MealPlan } from '../../api/types'
import PantryMealCalendarTab from './PantryMealCalendarTab.vue'
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key, locale: { value: 'en' } }) }))
function today(): string {
  const date = new Date()
  return date.getFullYear() + '-' + String(date.getMonth() + 1).padStart(2, '0') + '-' + String(date.getDate()).padStart(2, '0')
}
const plan: MealPlan = {
  id: 'meal-1', plan_date: today(), meal_type: 'lunch', recipe_id: 'recipe-1',
  custom_title: 'Pasta al pomodoro', persons_count: 2, notes: 'Senza peperoncino',
  status: 'planned', created_at: '2027-01-01T08:00:00Z', updated_at: '2027-01-01T08:00:00Z'
}
describe('PantryMealCalendarTab meal actions', () => {
  it('opens the selected meal from its title and details area', async () => {
    const wrapper = mount(PantryMealCalendarTab, { props: { mealPlans: [plan] } })
    await wrapper.get('[data-testid="meal-card-open"]').trigger('click')
    expect(wrapper.emitted('view-meal')?.[0]).toEqual([plan])
    wrapper.unmount()
  })
  it('keeps delete separate from opening the meal', async () => {
    const wrapper = mount(PantryMealCalendarTab, { props: { mealPlans: [plan] } })
    await wrapper.get('[data-testid="meal-delete"]').trigger('click')
    expect(wrapper.emitted('delete-meal')?.[0]).toEqual([plan.id])
    expect(wrapper.emitted('view-meal')).toBeUndefined()
    wrapper.unmount()
  })
  it('keeps consume separate from opening the meal', async () => {
    const wrapper = mount(PantryMealCalendarTab, { props: { mealPlans: [plan] } })
    await wrapper.get('.btn-consume-action').trigger('click')
    expect(wrapper.emitted('consume-meal')?.[0]).toEqual([plan.id])
    expect(wrapper.emitted('view-meal')).toBeUndefined()
    wrapper.unmount()
  })
})
