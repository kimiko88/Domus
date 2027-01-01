import { beforeEach, describe, expect, it, vi } from 'vitest'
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
  beforeEach(() => vi.clearAllMocks())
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

    expect((wrapper.get('[data-testid="bulk-json-import-confirm"]').element as HTMLButtonElement).disabled).toBe(true)
    const validate = wrapper.get('[data-testid="bulk-json-import-validate"]')
    expect((validate.element as HTMLButtonElement).disabled).toBe(false)
    await validate.trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain('Latte intero')
    const confirmAfterValidation = wrapper.get('[data-testid="bulk-json-import-confirm"]')
    expect((confirmAfterValidation.element as HTMLButtonElement).disabled).toBe(false)
    await confirmAfterValidation.trigger('click')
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
    expect((wrapper.get('[data-testid="bulk-json-import-confirm"]').element as HTMLButtonElement).disabled).toBe(true)
    await wrapper.get('[data-testid="bulk-json-import-validate"]').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('$.items[0].category')
    expect((wrapper.get('[data-testid="bulk-json-import-confirm"]').element as HTMLButtonElement).disabled).toBe(true)
    expect(wrapper.emitted('import')).toBeUndefined()
    wrapper.unmount()
  })

  it('keeps free dishes when no exact cookbook recipe exists', async () => {
    vi.mocked(apiClient.get).mockResolvedValue({ items: [], total: 0 })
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
    expect((wrapper.get('[data-testid="bulk-json-import-confirm"]').element as HTMLButtonElement).disabled).toBe(true)
    await wrapper.get('[data-testid="bulk-json-import-validate"]').trigger('click')
    await flushPromises()
    const confirmAfterValidation = wrapper.get('[data-testid="bulk-json-import-confirm"]')
    expect((confirmAfterValidation.element as HTMLButtonElement).disabled).toBe(false)
    await confirmAfterValidation.trigger('click')
    expect(wrapper.emitted('import')?.[0]?.[0]).toMatchObject({
      mode: 'meals',
      entries: [{ custom_title: 'Pizza fatta in casa', meal_type: 'dinner' }]
    })
    wrapper.unmount()
  })

  it('automatically links a custom meal title when it exactly matches a cookbook recipe', async () => {
    vi.mocked(apiClient.get).mockResolvedValue({
      items: [{ id: 'recipe-pizza', title: 'Pizza fatta in casa' }],
      total: 1
    })
    const wrapper = mount(HouseholdJsonImportModal, {
      props: { isOpen: true, mode: 'meals' },
      global: { plugins: [i18n], stubs: { teleport: true } }
    })
    await wrapper.get('textarea').setValue(JSON.stringify({
      format: 'domus.meal-plan-import',
      version: 1,
      meal_plans: [{
        plan_date: '2026-12-23', meal_type: 'dinner',
        custom_title: 'Pizza fatta in casa', persons_count: 2
      }]
    }))
    await wrapper.get('[data-testid="bulk-json-import-validate"]').trigger('click')
    await flushPromises()
    expect(apiClient.get).toHaveBeenCalledWith('/api/v1/recipes', {
      page: 1, page_size: 50, q: 'Pizza fatta in casa'
    })
    expect((wrapper.get('[data-testid="bulk-json-import-confirm"]').element as HTMLButtonElement).disabled).toBe(false)
    await wrapper.get('[data-testid="bulk-json-import-confirm"]').trigger('click')
    expect(wrapper.emitted('import')?.[0]?.[0]).toMatchObject({
      mode: 'meals',
      entries: [{ recipe_id: 'recipe-pizza' }]
    })
    expect(JSON.stringify(wrapper.emitted('import')?.[0]?.[0])).not.toContain('custom_title')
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

    expect(apiClient.get).not.toHaveBeenCalled()
    expect((wrapper.get('[data-testid="bulk-json-import-confirm"]').element as HTMLButtonElement).disabled).toBe(true)
    await wrapper.get('[data-testid="bulk-json-import-validate"]').trigger('click')
    await flushPromises()
    expect(apiClient.get).toHaveBeenCalledWith('/api/v1/recipes/recipe-1')
    const confirmAfterValidation = wrapper.get('[data-testid="bulk-json-import-confirm"]')
    expect((confirmAfterValidation.element as HTMLButtonElement).disabled).toBe(false)
    await confirmAfterValidation.trigger('click')
    expect(wrapper.emitted('import')?.[0]?.[0]).toMatchObject({
      mode: 'meals',
      entries: [{ recipe_id: 'recipe-1' }]
    })
    wrapper.unmount()
  })
  it('resolves an exact recipe title to the recipe ID before creating a meal plan', async () => {
    vi.mocked(apiClient.get).mockResolvedValue({
      items: [{ id: 'recipe-2', title: 'Lasagne' }]
    })
    const wrapper = mount(HouseholdJsonImportModal, {
      props: { isOpen: true, mode: 'meals' },
      global: { plugins: [i18n], stubs: { teleport: true } }
    })
    await wrapper.get('textarea').setValue(JSON.stringify({
      format: 'domus.meal-plan-import',
      version: 1,
      meal_plans: [{
        plan_date: '2026-12-22', meal_type: 'dinner',
        recipe_title: 'Lasagne', persons_count: 3
      }]
    }))
    await flushPromises()

    expect(apiClient.get).not.toHaveBeenCalled()
    expect((wrapper.get('[data-testid="bulk-json-import-confirm"]').element as HTMLButtonElement).disabled).toBe(true)
    await wrapper.get('[data-testid="bulk-json-import-validate"]').trigger('click')
    await flushPromises()
    expect(apiClient.get).toHaveBeenCalledWith('/api/v1/recipes', {
      page: 1, page_size: 50, q: 'Lasagne'
    })
    const confirmAfterValidation = wrapper.get('[data-testid="bulk-json-import-confirm"]')
    expect((confirmAfterValidation.element as HTMLButtonElement).disabled).toBe(false)
    await confirmAfterValidation.trigger('click')
    expect(wrapper.emitted('import')?.[0]?.[0]).toMatchObject({
      mode: 'meals',
      entries: [{ recipe_id: 'recipe-2' }]
    })
    expect(JSON.stringify(wrapper.emitted('import')?.[0]?.[0])).not.toContain('recipe_title')
    wrapper.unmount()
  })

  it('blocks ambiguous recipe titles instead of selecting an arbitrary cookbook entry', async () => {
    vi.mocked(apiClient.get).mockResolvedValue({
      items: [
        { id: 'recipe-a', title: 'Pasta al forno' },
        { id: 'recipe-b', title: 'Pasta al forno' }
      ]
    })
    const wrapper = mount(HouseholdJsonImportModal, {
      props: { isOpen: true, mode: 'meals' },
      global: { plugins: [i18n], stubs: { teleport: true } }
    })
    await wrapper.get('textarea').setValue(JSON.stringify({
      format: 'domus.meal-plan-import',
      version: 1,
      meal_plans: [{
        plan_date: '2026-12-22', meal_type: 'dinner',
        recipe_title: 'Pasta al forno', persons_count: 2
      }]
    }))
    await flushPromises()

    await wrapper.get('[data-testid="bulk-json-import-validate"]').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('$.meal_plans[0].recipe_title')
    expect((wrapper.get('[data-testid="bulk-json-import-confirm"]').element as HTMLButtonElement).disabled).toBe(true)
    wrapper.unmount()
  })


  it('blocks import when a referenced recipe ID is not in the cookbook', async () => {
    vi.mocked(apiClient.get).mockRejectedValue(new ApiError(404, 'not found'))
    const wrapper = mount(HouseholdJsonImportModal, {
      props: { isOpen: true, mode: 'meals' },
      global: { plugins: [i18n], stubs: { teleport: true } }
    })
    await wrapper.get('textarea').setValue(JSON.stringify({
      format: 'domus.meal-plan-import',
      version: 1,
      meal_plans: [{
        plan_date: '2026-12-21', meal_type: 'dinner',
        recipe_id: 'missing-recipe', persons_count: 2
      }]
    }))
    await flushPromises()

    await wrapper.get('[data-testid="bulk-json-import-validate"]').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('$.meal_plans[0].recipe_id')
    expect((wrapper.get('[data-testid="bulk-json-import-confirm"]').element as HTMLButtonElement).disabled).toBe(true)
    expect(wrapper.emitted('import')).toBeUndefined()
    wrapper.unmount()
  })


  it('shows meal-plan validation errors at the top of the scrollable modal', async () => {
    const wrapper = mount(HouseholdJsonImportModal, {
      props: { isOpen: true, mode: 'meals' },
      global: { plugins: [i18n], stubs: { teleport: true } }
    })
    await wrapper.get('textarea').setValue(JSON.stringify({
      format: 'domus.meal-plan-import',
      version: 1,
      meal_plans: [
        { plan_date: '2026-13-01', meal_type: 'brunch', persons_count: 2 },
        { plan_date: '2026-12-21', meal_type: 'dinner', recipe_id: 'recipe-1', custom_title: 'Pasta', persons_count: 2 }
      ]
    }))

    const body = wrapper.get('[data-testid="bulk-json-import-body"]')
    const bodyElement = body.element as HTMLDivElement
    bodyElement.scrollTop = 240

    await wrapper.get('[data-testid="bulk-json-import-validate"]').trigger('click')
    await flushPromises()

    const errors = wrapper.get('[data-testid="bulk-json-import-errors"]')
    const tools = wrapper.get('.bulk-json-import-tools')
    // Vue may replace the scroll container when the validation panel is rendered.
    // Always assert against the live element rather than the pre-validation wrapper.
    const currentBody = wrapper.get('[data-testid="bulk-json-import-body"]').element as HTMLDivElement
    expect(errors.element.closest('[data-modal-scrollable]')).toBe(currentBody)
    expect(currentBody.scrollTop).toBe(0)
    expect(errors.element.compareDocumentPosition(tools.element) & 4).toBe(4)
    expect(errors.text()).toContain('$.meal_plans[0].plan_date')
    expect(errors.text()).toContain('$.meal_plans[0].meal_type')
    expect(errors.text()).toContain('$.meal_plans[0].custom_title')
    expect(errors.text()).toContain('$.meal_plans[1]')
    expect((wrapper.get('[data-testid="bulk-json-import-confirm"]').element as HTMLButtonElement).disabled).toBe(true)
    wrapper.unmount()
  })

  it('requires revalidation after the JSON is edited', async () => {
    const wrapper = mount(HouseholdJsonImportModal, {
      props: { isOpen: true, mode: 'shopping' },
      global: { plugins: [i18n], stubs: { teleport: true } }
    })
    const textarea = wrapper.get('textarea')
    const validateSelector = '[data-testid="bulk-json-import-validate"]'
    const confirmSelector = '[data-testid="bulk-json-import-confirm"]'
    const validDocument = {
      format: 'domus.shopping-list-import',
      version: 1,
      items: [{ name: 'Pasta', category: 'alimentari' }]
    }

    await textarea.setValue(JSON.stringify(validDocument))
    await wrapper.get(validateSelector).trigger('click')
    await flushPromises()
    expect((wrapper.get(confirmSelector).element as HTMLButtonElement).disabled).toBe(false)

    await textarea.setValue(JSON.stringify({
      ...validDocument,
      items: [{ name: 'Pasta', category: 'pantry' }]
    }))
    expect((wrapper.get(confirmSelector).element as HTMLButtonElement).disabled).toBe(true)
    expect(wrapper.text()).not.toContain('$.items[0].category')

    await wrapper.get(validateSelector).trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('$.items[0].category')
    expect((wrapper.get(confirmSelector).element as HTMLButtonElement).disabled).toBe(true)
    wrapper.unmount()
  })

  
  it.each(['pantry', 'meals', 'shopping'] as const)('provides a direct JSON download link for the %s template', (mode) => {
    const wrapper = mount(HouseholdJsonImportModal, {
      props: { isOpen: true, mode },
      global: { plugins: [i18n], stubs: { teleport: true } }
    })
    const filename = `household-${mode}-import.template.json`
    const link = wrapper.get('[data-testid="household-template-download"]')
    expect(link.element.tagName).toBe('A')
    expect(link.attributes('href')).toBe(`/templates/${filename}`)
    expect(link.attributes('download')).toBe(filename)
    wrapper.unmount()
  })

})
