import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import HouseholdJsonImportModal from './HouseholdJsonImportModal.vue'
import { ApiError, apiClient } from '../../api/client'
import { i18n } from '../../locales'

vi.mock('../../api/client', () => ({
  ApiError: class ApiError extends Error {
    status: number
    constructor(status: number, message: string) { super(message); this.status = status }
  },
  apiClient: { get: vi.fn() }
}))

describe('HouseholdJsonImportModal.vue', () => {
  it('previews valid pantry rows and emits only after confirmation', async () => {
    const wrapper = mount(HouseholdJsonImportModal, {
      props: { isOpen: true, mode: 'pantry' },
      global: { plugins: [i18n], stubs: { teleport: true } }
    })
    await wrapper.get('textarea').setValue(JSON.stringify({
      format: 'domus.pantry-import',
      version: 1,
      items: [{
        name: 'Latte intero', category: 'dairy', quantity: 2, unit: 'l', location: 'fridge'
      }]
    }))

    expect(wrapper.text()).toContain('Latte intero')
    const confirm = wrapper.get('[data-testid="household-import-confirm"]')
    expect((confirm.element as HTMLButtonElement).disabled).toBe(false)
    await confirm.trigger('click')
    expect(wrapper.emitted('import')?.[0]?.[0]).toMatchObject({
      mode: 'pantry',
      entries: [{ name: 'Latte intero', category: 'dairy', min_threshold: 1, cost: 0 }]
    })
    expect(wrapper.emitted('close')).toHaveLength(1)
    wrapper.unmount()
  })

  it('shows field-level errors and blocks unsupported dropdown values', async () => {
    const wrapper = mount(HouseholdJsonImportModal, {
      props: { isOpen: true, mode: 'shopping' },
      global: { plugins: [i18n], stubs: { teleport: true } }
    })
    await wrapper.get('textarea').setValue(JSON.stringify({
      format: 'domus.shopping-list-import',
      version: 1,
      items: [{ name: 'Pasta', category: 'pantry' }]
    }))
    expect(wrapper.text()).toContain('$.items[0].category')
    expect((wrapper.get('[data-testid="household-import-confirm"]').element as HTMLButtonElement).disabled).toBe(true)
    expect(wrapper.emitted('import')).toBeUndefined()
    wrapper.unmount()
  })

  it('allows free dishes without a recipe lookup', async () => {
    const wrapper = mount(HouseholdJsonImportModal, {
      props: { isOpen: true, mode: 'meals' },
      global: { plugins: [i18n], stubs: { teleport: true } }
    })
    await wrapper.get('textarea').setValue(JSON.stringify({
      format: 'domus.meal-plan-import',
      version: 1,
      meal_plans: [{
        plan_date: '2026-12-21', meal_type: 'dinner',
        custom_title: 'Pizza fatta in casa', persons_count: 4
      }]
    }))
    await flushPromises()
    expect(apiClient.get).not.toHaveBeenCalled()
    expect((wrapper.get('[data-testid="household-import-confirm"]').element as HTMLButtonElement).disabled).toBe(false)
    await wrapper.get('[data-testid="household-import-confirm"]').trigger('click')
    expect(wrapper.emitted('import')?.[0]?.[0]).toMatchObject({
      mode: 'meals',
      entries: [{ custom_title: 'Pizza fatta in casa', meal_type: 'dinner' }]
    })
    wrapper.unmount()
  })

  it('checks recipe IDs against the server before enabling meal import', async () => {
    vi.mocked(apiClient.get).mockResolvedValue({ id: 'recipe-1' })
    const wrapper = mount(HouseholdJsonImportModal, {
      props: { isOpen: true, mode: 'meals' },
      global: { plugins: [i18n], stubs: { teleport: true } }
    })
    await wrapper.get('textarea').setValue(JSON.stringify({
      format: 'domus.meal-plan-import',
      version: 1,
      meal_plans: [{
        plan_date: '2026-12-21', meal_type: 'lunch',
        recipe_id: 'recipe-1', persons_count: 2
      }]
    }))
    await flushPromises()

    expect(apiClient.get).toHaveBeenCalledWith('/api/v1/recipes/recipe-1')
    expect((wrapper.get('[data-testid="household-import-confirm"]').element as HTMLButtonElement).disabled).toBe(false)
    await wrapper.get('[data-testid="household-import-confirm"]').trigger('click')
    expect(wrapper.emitted('import')?.[0]?.[0]).toMatchObject({
      mode: 'meals',
      entries: [{ recipe_id: 'recipe-1' }]
    })
    wrapper.unmount()
  })
})
