import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import RecipeCookModal from './RecipeCookModal.vue'
import { i18n } from '../../locales'
import { usePantryStore } from '../../stores/pantry'
import { apiClient } from '../../api/client'
import type { PantryItem, Recipe } from '../../api/types'

const recipe: Recipe = {
  id: 'recipe-cook-test', title: 'Pasta al forno', category: 'first_course' as const,
  portions_base: 2, prep_time_minutes: 10, cook_time_minutes: 20,
  instructions: JSON.stringify([
    { step: 1, text: 'Prepara gli ingredienti', time_minutes: 1, prep_ahead: true },
    { step: 2, text: 'Inforna la teglia', time_minutes: 2 }
  ]),
  ingredients: [{ name: 'Pasta', quantity: 100, unit: 'g' as const, is_optional: false, allergens: ['glutine'] }],
  appliances: ['forno'], equipment: ['teglia'], allergens: ['glutine'],
  tags: ['pranzo'],
  nutrition: { calories_kcal: 420, protein_g: 14, carbs_g: 68, fat_g: 10, fiber_g: 5 },
  storage: { fridge_days: 2, freezer_days: 30, notes: 'Contenitore ermetico.' },
  prep_ahead: [{ title: 'Preparare la salsa', duration_minutes: 10 }],
  personal_notes: 'Aggiungere basilico.', family_rating: 4.5,
  created_at: '2026-12-01T00:00:00Z', updated_at: '2026-12-01T00:00:00Z'
}

function mountCookingModal(recipeToMount: Recipe = recipe, initialPortions?: number) {
  return mount(RecipeCookModal, {
    props: { isOpen: true, recipe: recipeToMount, initialPortions },
    global: { plugins: [i18n], stubs: { teleport: true } }
  })
}

const originalWakeLockDescriptor = Object.getOwnPropertyDescriptor(navigator, 'wakeLock')
const originalVisibilityStateDescriptor = Object.getOwnPropertyDescriptor(document, 'visibilityState')

function setWakeLockMock(request: ReturnType<typeof vi.fn>) {
  Object.defineProperty(navigator, 'wakeLock', {
    configurable: true,
    value: { request }
  })
}

function restoreWakeLockEnvironment() {
  if (originalWakeLockDescriptor) {
    Object.defineProperty(navigator, 'wakeLock', originalWakeLockDescriptor)
  } else {
    Reflect.deleteProperty(navigator, 'wakeLock')
  }
  if (originalVisibilityStateDescriptor) {
    Object.defineProperty(document, 'visibilityState', originalVisibilityStateDescriptor)
  } else {
    Reflect.deleteProperty(document, 'visibilityState')
  }
}

function dispatchTouch(
  target: Element,
  type: 'touchstart' | 'touchend',
  point: { clientX: number; clientY: number }
) {
  const event = new Event(type, { bubbles: true })
  Object.defineProperty(event, type === 'touchstart' ? 'touches' : 'changedTouches', {
    value: [point]
  })
  target.dispatchEvent(event)
}

describe('RecipeCookModal', () => {
  enableAutoUnmount(afterEach)

  beforeEach(() => {
    setActivePinia(createPinia())
    vi.spyOn(apiClient, 'get').mockResolvedValue({
      items: [], total: 0, page: 1, page_size: 100, total_pages: 0
    } as never)
  })

  afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
    restoreWakeLockEnvironment()
  })

  it('scales ingredient amounts for selected portions', async () => {
    const wrapper = mountCookingModal()
    await wrapper.get('#recipe-cook-portions').setValue('4')
    expect(wrapper.get('.recipe-cook-ingredients').text()).toContain('200 g')
    wrapper.unmount()
  })

  it('clears prepared ingredient checks when the serving count changes', async () => {
    const wrapper = mountCookingModal()
    await wrapper.get('.recipe-cook-ingredient-check input').setValue(true)
    expect(wrapper.get('[data-testid="ingredients-prep-progress"]').text()).toContain('Preparati: 1/1')

    await wrapper.get('#recipe-cook-portions').setValue('4')

    expect(wrapper.get('.recipe-cook-ingredients').text()).toContain('200 g')
    expect((wrapper.get('.recipe-cook-ingredient-check input').element as HTMLInputElement).checked).toBe(false)
    expect(wrapper.get('[data-testid="ingredients-prep-progress"]').text()).toContain('Preparati: 0/1')
    wrapper.unmount()
  })

  it('keeps the preparation portions label associated with its numeric field', () => {
    const wrapper = mountCookingModal()
    const portionsSection = wrapper.get('.recipe-cook-portions')
    expect(portionsSection.get('label').attributes('for')).toBe('recipe-cook-portions')
    expect(portionsSection.find('#recipe-cook-portions').exists()).toBe(true)
    wrapper.unmount()
  })

  it('starts with the participant count selected in the meal calendar', () => {
    const wrapper = mountCookingModal(recipe, 4)
    expect((wrapper.get('#recipe-cook-portions').element as HTMLInputElement).value).toBe('4')
    expect(wrapper.get('.recipe-cook-ingredients').text()).toContain('200 g')
    wrapper.unmount()
  })

  it('finds ingredient stock beyond the currently loaded pantry page', async () => {
    const pantryStore = usePantryStore()
    pantryStore.items = []
    const remoteItem: PantryItem = {
      id: 'remote-pasta-batch', name: 'Pasta', category: 'pantry',
      quantity: 250, unit: 'g', min_threshold: 0, location: 'pantry',
      created_at: '2026-12-01T00:00:00Z', updated_at: '2026-12-01T00:00:00Z'
    }
    vi.mocked(apiClient.get).mockResolvedValueOnce({
      items: [remoteItem], total: 1, page: 1, page_size: 100, total_pages: 1
    } as never)

    const wrapper = mountCookingModal()
    await flushPromises()

    expect(apiClient.get).toHaveBeenCalledWith('/api/v1/pantry/items', {
      q: 'Pasta', page: 1, page_size: 100
    })
    expect(wrapper.get('.recipe-cook-ingredients').text()).toContain('Disponibile in dispensa')
    expect(wrapper.get('.recipe-cook-ingredients').text()).not.toContain('Quantità mancante')
    wrapper.unmount()
  })

  it('starts with equipment and ingredients, then guides one step at a time with back and forward navigation', async () => {
    const wrapper = mountCookingModal()
    expect(wrapper.get('.recipe-cook-body').classes()).toContain('recipe-cook-body--prep')
    expect(wrapper.get('.recipe-cook-prep').text()).toContain('forno')
    expect(wrapper.get('.recipe-cook-prep').text()).toContain('teglia')
    expect(wrapper.get('[data-testid="recipe-cook-ingredients-panel"]').text()).toContain('Pasta')
    expect(wrapper.find('[data-testid="guided-cooking-steps"]').exists()).toBe(false)

    await wrapper.get('[data-testid="recipe-cook-start-steps"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('.recipe-cook-body').classes()).toContain('recipe-cook-body--guided')
    expect(wrapper.get('.recipe-cook-navigation').text()).toContain('Indietro')
    expect(wrapper.get('.recipe-cook-navigation').text()).toContain('Passo successivo')
    expect(wrapper.get('[data-testid="guided-cooking-steps"]').text()).toContain('Prepara gli ingredienti')
    expect(wrapper.get('[data-testid="recipe-cook-ingredients-panel"]').text()).toContain('Pasta')
    expect(wrapper.findAll('.recipe-cook-step input[type="checkbox"]')).toHaveLength(1)

    await wrapper.get('.recipe-cook-step input[type="checkbox"]').setValue(true)
    expect(wrapper.get('.recipe-cook-progress').text()).toContain('1/2 · 50%')
    await wrapper.get('.recipe-cook-navigation button:last-child').trigger('click')
    expect(wrapper.get('[data-testid="guided-cooking-steps"]').text()).toContain('Inforna la teglia')
    await wrapper.get('.recipe-cook-step input[type="checkbox"]').setValue(true)
    expect(wrapper.get('.recipe-cook-progress').text()).toContain('2/2 · 100%')
    expect(wrapper.text()).toContain('Hai completato tutti i passaggi.')

    await wrapper.get('.recipe-cook-navigation button:first-child').trigger('click')
    expect(wrapper.get('[data-testid="guided-cooking-steps"]').text()).toContain('Prepara gli ingredienti')
    await wrapper.get('.recipe-cook-navigation button:first-child').trigger('click')
    expect(wrapper.find('.recipe-cook-prep').exists()).toBe(true)
    wrapper.unmount()
  })

  it('supports horizontal swipe navigation without hijacking vertical scroll or control taps', async () => {
    const wrapper = mountCookingModal()
    await wrapper.get('.recipe-cook-navigation button:last-child').trigger('click')

    expect(wrapper.get('[data-testid="recipe-cook-swipe-hint"]').text()).toContain('Scorri')
    let step = wrapper.get('[data-testid="recipe-cook-step-card"]').element
    dispatchTouch(step, 'touchstart', { clientX: 240, clientY: 100 })
    dispatchTouch(step, 'touchend', { clientX: 150, clientY: 108 })
    await flushPromises()
    expect(wrapper.get('[data-testid="guided-cooking-steps"]').text()).toContain('Inforna la teglia')

    step = wrapper.get('[data-testid="recipe-cook-step-card"]').element
    dispatchTouch(step, 'touchstart', { clientX: 150, clientY: 100 })
    dispatchTouch(step, 'touchend', { clientX: 240, clientY: 108 })
    await flushPromises()
    expect(wrapper.get('[data-testid="guided-cooking-steps"]').text()).toContain('Prepara gli ingredienti')

    // A predominantly vertical gesture should leave the active instruction unchanged.
    step = wrapper.get('[data-testid="recipe-cook-step-card"]').element
    dispatchTouch(step, 'touchstart', { clientX: 220, clientY: 100 })
    dispatchTouch(step, 'touchend', { clientX: 130, clientY: 190 })
    await flushPromises()
    expect(wrapper.get('[data-testid="guided-cooking-steps"]').text()).toContain('Prepara gli ingredienti')

    // Starting on an interactive control must not navigate away from the current step.
    const checkbox = wrapper.get('.recipe-cook-step-main input').element
    dispatchTouch(checkbox, 'touchstart', { clientX: 220, clientY: 100 })
    dispatchTouch(checkbox, 'touchend', { clientX: 130, clientY: 100 })
    await flushPromises()
    expect(wrapper.get('[data-testid="guided-cooking-steps"]').text()).toContain('Prepara gli ingredienti')

    // Swiping right on the first instruction returns to the preparation overview.
    step = wrapper.get('[data-testid="recipe-cook-step-card"]').element
    dispatchTouch(step, 'touchstart', { clientX: 150, clientY: 100 })
    dispatchTouch(step, 'touchend', { clientX: 240, clientY: 108 })
    await flushPromises()
    expect(wrapper.get('.recipe-cook-body').classes()).toContain('recipe-cook-body--prep')
    wrapper.unmount()
  })

  it('navigates guided cooking with arrow keys while preserving form-control keyboard behavior', async () => {
    const wrapper = mountCookingModal()
    const dialog = wrapper.get('.recipe-cook-dialog')

    // Arrow keys do not leave the preparation overview.
    await dialog.trigger('keydown', { key: 'ArrowRight' })
    expect(wrapper.get('.recipe-cook-body').classes()).toContain('recipe-cook-body--prep')

    await wrapper.get('.recipe-cook-navigation button:last-child').trigger('click')
    await dialog.trigger('keydown', { key: 'ArrowRight' })
    await flushPromises()
    expect(wrapper.get('[data-testid="guided-cooking-steps"]').text()).toContain('Inforna la teglia')

    await dialog.trigger('keydown', { key: 'ArrowLeft' })
    await flushPromises()
    expect(wrapper.get('[data-testid="guided-cooking-steps"]').text()).toContain('Prepara gli ingredienti')

    // The second left arrow returns from the first instruction to preparation.
    await dialog.trigger('keydown', { key: 'ArrowLeft' })
    await flushPromises()
    expect(wrapper.get('.recipe-cook-body').classes()).toContain('recipe-cook-body--prep')

    // Arrow keys originating from form controls remain available to those controls.
    await wrapper.get('.recipe-cook-navigation button:last-child').trigger('click')
    const checkbox = wrapper.get('.recipe-cook-step-main input')
    await checkbox.trigger('keydown', { key: 'ArrowRight' })
    await flushPromises()
    expect(wrapper.get('[data-testid="guided-cooking-steps"]').text()).toContain('Prepara gli ingredienti')

    // Modified shortcuts and unrelated keys are not intercepted.
    await dialog.trigger('keydown', { key: 'ArrowRight', shiftKey: true })
    await dialog.trigger('keydown', { key: 'ArrowDown' })
    await flushPromises()
    expect(wrapper.get('[data-testid="guided-cooking-steps"]').text()).toContain('Prepara gli ingredienti')

    wrapper.unmount()
  })

  it('allows hiding and restoring the ingredient panel during guided cooking without losing checklist state', async () => {
    const wrapper = mountCookingModal()
    await wrapper.get('.recipe-cook-ingredient-check input').setValue(true)
    await wrapper.get('[data-testid="recipe-cook-start-steps"]').trigger('click')

    const toggle = wrapper.get('[data-testid="toggle-cooking-ingredients"]')
    expect(toggle.attributes('aria-expanded')).toBe('true')
    expect(wrapper.find('[data-testid="recipe-cook-ingredients-panel"]').exists()).toBe(true)

    await toggle.trigger('click')
    expect(wrapper.find('[data-testid="recipe-cook-ingredients-panel"]').exists()).toBe(false)
    expect(wrapper.get('.recipe-cook-body').classes()).toContain('recipe-cook-body--guided-ingredients-hidden')
    expect(wrapper.get('[data-testid="toggle-cooking-ingredients"]').text()).toContain('Mostra ingredienti')
    expect(wrapper.find('[data-testid="guided-cooking-steps"]').exists()).toBe(true)

    await wrapper.get('[data-testid="toggle-cooking-ingredients"]').trigger('click')
    expect(wrapper.find('[data-testid="recipe-cook-ingredients-panel"]').exists()).toBe(true)
    expect((wrapper.get('.recipe-cook-ingredient-check input').element as HTMLInputElement).checked).toBe(true)
    expect(wrapper.get('[data-testid="toggle-cooking-ingredients"]').attributes('aria-expanded')).toBe('true')
    wrapper.unmount()
  })

  it('tracks ingredients prepared and keeps their checklist available during guided cooking', async () => {
    const wrapper = mountCookingModal()
    const ingredientCheckbox = wrapper.get('.recipe-cook-ingredient-check input')

    expect(wrapper.get('[data-testid="ingredients-prep-progress"]').text()).toContain('Preparati: 0/1')
    await ingredientCheckbox.setValue(true)
    await flushPromises()
    expect(wrapper.get('[data-testid="ingredients-prep-progress"]').text()).toContain('Preparati: 1/1')
    expect(wrapper.get('.recipe-cook-ingredients li').classes()).toContain('is-prepared')

    await wrapper.get('.recipe-cook-navigation button:last-child').trigger('click')
    expect((wrapper.get('.recipe-cook-ingredient-check input').element as HTMLInputElement).checked).toBe(true)
    expect(wrapper.get('[data-testid="ingredients-prep-progress"]').text()).toContain('Preparati: 1/1')

    await wrapper.get('[data-testid="reset-prepared-ingredients"]').trigger('click')
    expect(wrapper.get('[data-testid="ingredients-prep-progress"]').text()).toContain('Preparati: 0/1')
    expect((wrapper.get('.recipe-cook-ingredient-check input').element as HTMLInputElement).checked).toBe(false)
    wrapper.unmount()
  })

  it('resets ingredient preparation when a new cooking session is opened', async () => {
    const wrapper = mountCookingModal()
    await wrapper.get('.recipe-cook-ingredient-check input').setValue(true)
    expect((wrapper.get('.recipe-cook-ingredient-check input').element as HTMLInputElement).checked).toBe(true)

    await wrapper.setProps({ isOpen: false })
    await wrapper.setProps({ isOpen: true })

    expect((wrapper.get('.recipe-cook-ingredient-check input').element as HTMLInputElement).checked).toBe(false)
    expect(wrapper.get('[data-testid="ingredients-prep-progress"]').text()).toContain('Preparati: 0/1')
    wrapper.unmount()
  })

  it('displays declared allergens, nutrition, storage and make-ahead information', () => {
    const wrapper = mountCookingModal()
    expect(wrapper.get('.recipe-cook-allergens').text()).toContain('glutine')
    expect(wrapper.get('.recipe-cook-nutrition-grid').text()).toContain('420')
    expect(wrapper.text()).toContain('Preparare la salsa')
    expect(wrapper.text()).toContain('Contenitore ermetico.')
    expect(wrapper.get('[data-testid="recipe-cook-appliances"]').text()).toContain('forno')
    expect(wrapper.get('[data-testid="recipe-cook-personal-notes"]').text()).toContain('Aggiungere basilico.')
    expect(wrapper.get('[data-testid="recipe-cook-personal-notes"]').element.parentElement).toBe(wrapper.get('.recipe-cook-body').element)
    expect(wrapper.get('[data-testid="recipe-cook-appliances"]').element.parentElement).toBe(wrapper.get('.recipe-cook-prep').element)
    expect(wrapper.text()).toContain('Aggiungere basilico.')
    expect(wrapper.text()).toContain('4.5/5')
    wrapper.unmount()
  })

  it('automatically suggests an available substitute and uses it for the ingredient calculation', async () => {
    const pantryStore = usePantryStore()
    pantryStore.items.push(
      {
        id: 'oat-drink-batch-1', name: 'Bevanda di avena', category: 'dairy',
        quantity: 100, unit: 'ml', min_threshold: 0, location: 'fridge',
        cost: 0.2, unit_cost: 0.002,
        created_at: '2026-12-01T00:00:00Z', updated_at: '2026-12-01T00:00:00Z'
      },
      {
        id: 'oat-drink-batch-2', name: 'Bevanda di avena', category: 'dairy',
        quantity: 100, unit: 'ml', min_threshold: 0, location: 'fridge',
        cost: 0.3, unit_cost: 0.003,
        created_at: '2026-12-02T00:00:00Z', updated_at: '2026-12-02T00:00:00Z'
      }
    )
    const recipeWithMissingMilk: Recipe = {
      ...recipe,
      allergens: [],
      ingredients: [{
        id: 'milk-ingredient', name: 'Latte', quantity: 200, unit: 'ml' as const,
        is_optional: false,
        allergens: ['latte'],
        substitutions: [{
          name: 'Bevanda di avena', quantity: 200, unit: 'ml' as const,
          note: 'Alternativa disponibile.', allergens: ['soia']
        }]
      }]
    }
    const wrapper = mountCookingModal(recipeWithMissingMilk)
    expect(wrapper.get('.recipe-cook-ingredients').text()).toContain('Bevanda di avena')
    expect(wrapper.get('.recipe-cook-ingredients').text()).toContain('Disponibile in dispensa')
    await wrapper.get('.recipe-cook-ingredient-check input').setValue(true)
    expect(wrapper.get('[data-testid="ingredients-prep-progress"]').text()).toContain('Preparati: 1/1')
    expect(wrapper.get('.recipe-cook-allergens').text()).toContain('soia')
    expect(wrapper.get('.recipe-cook-allergens').text()).not.toContain('latte')
    const originalButton = wrapper.findAll('.substitution-choice').find(button => button.text().includes('Usa ingrediente originale'))
    expect(originalButton).toBeDefined()
    await originalButton!.trigger('click')
    expect((wrapper.get('.recipe-cook-ingredient-check input').element as HTMLInputElement).checked).toBe(false)
    expect(wrapper.get('[data-testid="ingredients-prep-progress"]').text()).toContain('Preparati: 0/1')
    expect(wrapper.get('.recipe-cook-ingredients').text()).toContain('Latte')
    expect(wrapper.get('.recipe-cook-ingredients').text()).toContain('Quantità mancante')
    expect(wrapper.get('.recipe-cook-allergens').text()).toContain('latte')
    expect(wrapper.get('.recipe-cook-allergens').text()).not.toContain('soia')
    wrapper.unmount()
  })

  it('saves leftover portions to the selected storage location with the recipe expiry guidance', async () => {
    const pantryStore = usePantryStore()
    const createdItem = {
      id: 'leftover-item', name: 'Pasta al forno — avanzi', category: 'other' as const,
      quantity: 1.5, unit: 'pz' as const, min_threshold: 0, location: 'fridge' as const,
      cost: 0, unit_cost: 0, created_at: '2026-12-01T00:00:00Z', updated_at: '2026-12-01T00:00:00Z'
    }
    const createSpy = vi.spyOn(pantryStore, 'createPantryItem').mockResolvedValue(createdItem)
    const wrapper = mountCookingModal()
    await wrapper.get('.recipe-leftovers-controls input').setValue('1.5')
    await wrapper.get('.recipe-leftover-save').trigger('click')
    await flushPromises()
    expect(createSpy).toHaveBeenCalledWith(expect.objectContaining({
      name: expect.stringContaining('Pasta al forno'),
      quantity: 1.5,
      location: 'fridge',
      unit: 'pz',
      source_recipe_id: recipe.id,
      expiration_date: expect.stringMatching(/^\d{4}-\d{2}-\d{2}$/)
    }))
    expect(wrapper.get('.recipe-leftover-success').text()).toContain('Avanzi aggiunti alla dispensa')
    wrapper.unmount()
  })

  it('runs independent timers for separate preparation steps', async () => {
    vi.useFakeTimers()
    const wrapper = mountCookingModal()
    await wrapper.get('.recipe-cook-navigation button:last-child').trigger('click')
    await wrapper.get('.recipe-step-timer button:not(.timer-reset)').trigger('click')
    await wrapper.get('.recipe-cook-navigation button:last-child').trigger('click')
    await wrapper.get('.recipe-step-timer button:not(.timer-reset)').trigger('click')
    await vi.advanceTimersByTimeAsync(60_000)
    await wrapper.get('.recipe-cook-navigation button:first-child').trigger('click')
    expect(wrapper.find('.recipe-step-timer').text()).toContain('Tempo terminato')
    await wrapper.get('.recipe-cook-navigation button:last-child').trigger('click')
    expect(wrapper.find('.recipe-step-timer').text()).toContain('01:00')
    wrapper.unmount()
  })

  it('requests a screen wake lock while cooking and releases it when the modal closes', async () => {
    const sentinel = {
      release: vi.fn().mockResolvedValue(undefined),
      addEventListener: vi.fn()
    }
    const request = vi.fn().mockResolvedValue(sentinel)
    setWakeLockMock(request)

    const wrapper = mountCookingModal()
    await flushPromises()

    expect(request).toHaveBeenCalledTimes(1)
    expect(request).toHaveBeenCalledWith('screen')
    expect(sentinel.addEventListener).toHaveBeenCalledWith('release', expect.any(Function), { once: true })

    await wrapper.setProps({ isOpen: false })
    await flushPromises()
    expect(sentinel.release).toHaveBeenCalledTimes(1)
    wrapper.unmount()
  })

  it('reacquires the screen wake lock when the cooking page becomes visible again', async () => {
    const firstSentinel = {
      release: vi.fn().mockResolvedValue(undefined),
      addEventListener: vi.fn()
    }
    const secondSentinel = {
      release: vi.fn().mockResolvedValue(undefined),
      addEventListener: vi.fn()
    }
    const request = vi.fn()
      .mockResolvedValueOnce(firstSentinel)
      .mockResolvedValueOnce(secondSentinel)
    setWakeLockMock(request)

    const wrapper = mountCookingModal()
    await flushPromises()
    expect(request).toHaveBeenCalledTimes(1)

    Object.defineProperty(document, 'visibilityState', { configurable: true, value: 'hidden' })
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(firstSentinel.release).toHaveBeenCalledTimes(1)

    Object.defineProperty(document, 'visibilityState', { configurable: true, value: 'visible' })
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(request).toHaveBeenCalledTimes(2)
    expect(request).toHaveBeenLastCalledWith('screen')

    wrapper.unmount()
    await flushPromises()
    expect(secondSentinel.release).toHaveBeenCalledTimes(1)
  })

  it('continues normally when the browser does not support the Screen Wake Lock API', async () => {
    const wrapper = mountCookingModal()
    await flushPromises()

    expect(wrapper.find('.recipe-cook-dialog').exists()).toBe(true)
    expect(wrapper.find('.recipe-cook-prep').exists()).toBe(true)
    wrapper.unmount()
  })

  it('locks background page scrolling while the cooking dialog is open', async () => {
    const previousOverflow = document.body.style.overflow
    const wrapper = mountCookingModal()
    expect(document.body.style.overflow).toBe('hidden')
    await wrapper.setProps({ isOpen: false })
    expect(document.body.style.overflow).toBe(previousOverflow)
    wrapper.unmount()
  })
})
