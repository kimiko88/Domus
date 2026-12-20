import { describe, expect, it } from 'vitest'
import { validateHouseholdImportJson } from './householdImport'

function documentFor(mode: 'pantry' | 'meals' | 'shopping', entries: unknown[], extra: Record<string, unknown> = {}) {
  const collection = mode === 'meals' ? 'meal_plans' : 'items'
  const format = mode === 'pantry'
    ? 'domus.pantry-import'
    : mode === 'meals'
      ? 'domus.meal-plan-import'
      : 'domus.shopping-list-import'
  return JSON.stringify({ format, version: 1, [collection]: entries, ...extra })
}

describe('household JSON import validation', () => {
  it('accepts pantry products using only the actual dropdown values and applies form defaults', () => {
    const result = validateHouseholdImportJson(documentFor('pantry', [{
      name: 'Latte intero',
      category: 'dairy',
      quantity: 2,
      unit: 'l',
      location: 'fridge'
    }]), 'pantry')

    expect(result.issues).toEqual([])
    expect(result.payload).toEqual({
      mode: 'pantry',
      entries: [{
        name: 'Latte intero', category: 'dairy', quantity: 2, unit: 'l',
        location: 'fridge', min_threshold: 1, cost: 0
      }]
    })
  })

  it('rejects invalid pantry dropdown values, negative quantities and malformed expiration dates', () => {
    const result = validateHouseholdImportJson(documentFor('pantry', [{
      name: 'Pasta', category: 'grocery', quantity: -2, unit: 'cup',
      location: 'garage', expiration_date: '2026-02-31'
    }]), 'pantry')
    const paths = result.issues.map(issue => issue.path)

    expect(paths).toContain('$.items[0].category')
    expect(paths).toContain('$.items[0].quantity')
    expect(paths).toContain('$.items[0].unit')
    expect(paths).toContain('$.items[0].location')
    expect(paths).toContain('$.items[0].expiration_date')
    expect(result.payload).toBeNull()
  })

  it('accepts recipe-linked meals and free dishes, but requires exactly one of the two', () => {
    const result = validateHouseholdImportJson(documentFor('meals', [
      { plan_date: '2026-12-21', meal_type: 'dinner', recipe_id: 'recipe-123', persons_count: 3 },
      { plan_date: '2026-12-22', meal_type: 'lunch', custom_title: 'Piadina fatta in casa', persons_count: 2, notes: 'Senza cipolla' }
    ]), 'meals')

    expect(result.issues).toEqual([])
    expect(result.payload).toMatchObject({
      mode: 'meals',
      entries: [
        { plan_date: '2026-12-21', meal_type: 'dinner', recipe_id: 'recipe-123', persons_count: 3 },
        { plan_date: '2026-12-22', meal_type: 'lunch', custom_title: 'Piadina fatta in casa', persons_count: 2 }
      ]
    })
  })

  it('rejects invalid meal types, invalid dates, and missing or conflicting recipe/free-title selections', () => {
    const result = validateHouseholdImportJson(documentFor('meals', [
      { plan_date: '2026-13-01', meal_type: 'brunch', persons_count: 2 },
      { plan_date: '2026-12-21', meal_type: 'dinner', recipe_id: 'recipe-1', custom_title: 'Pasta', persons_count: 2 }
    ]), 'meals')
    const paths = result.issues.map(issue => issue.path)

    expect(paths).toContain('$.meal_plans[0].plan_date')
    expect(paths).toContain('$.meal_plans[0].meal_type')
    expect(result.issues).toContainEqual({
      path: '$.meal_plans[0].custom_title', code: 'recipeChoiceRequired'
    })
    expect(result.issues).toContainEqual({
      path: '$.meal_plans[1]', code: 'multipleRecipeChoices'
    })
    expect(result.payload).toBeNull()
  })

  it('accepts shared shopping list entries and strictly validates categories', () => {
    const valid = validateHouseholdImportJson(documentFor('shopping', [
      { name: 'Pomodori', quantity: '1 kg', category: 'frutta_verdura', supermarket: 'Coop' },
      { name: 'Detersivo', category: 'casa' }
    ]), 'shopping')
    expect(valid.issues).toEqual([])
    expect(valid.payload).toMatchObject({
      mode: 'shopping',
      entries: [
        { name: 'Pomodori', quantity: '1 kg', category: 'frutta_verdura', supermarket: 'Coop' },
        { name: 'Detersivo', category: 'casa' }
      ]
    })

    const invalid = validateHouseholdImportJson(documentFor('shopping', [
      { name: 'Mele', category: 'produce' }
    ]), 'shopping')
    expect(invalid.issues).toContainEqual({ path: '$.items[0].category', code: 'invalidValue' })
    expect(invalid.payload).toBeNull()
  })

  it('rejects malformed JSON, unknown properties, wrong formats and oversized batches', () => {
    expect(validateHouseholdImportJson('{', 'shopping').issues[0]).toEqual({
      path: '$', code: 'invalidJson'
    })

    const unknown = validateHouseholdImportJson(documentFor('shopping', [
      { name: 'Pane', category: 'alimentari', completed: true }
    ]), 'shopping')
    expect(unknown.issues).toContainEqual({
      path: '$.items[0].completed', code: 'unknownProperty'
    })

    const wrongFormat = validateHouseholdImportJson(documentFor('pantry', [], { format: 'wrong', version: 2 }), 'pantry')
    expect(wrongFormat.issues.map(issue => issue.code)).toContain('invalidFormat')
    expect(wrongFormat.issues.map(issue => issue.code)).toContain('invalidVersion')

    const tooMany = validateHouseholdImportJson(documentFor('shopping',
      Array.from({ length: 101 }, (_, index) => ({ name: 'Item ' + index, category: 'alimentari' }))
    ), 'shopping')
    expect(tooMany.issues).toContainEqual({ path: '$.items', code: 'tooManyEntries' })
    expect(tooMany.payload).toBeNull()
  })

  it('does not expose partial payloads when any row is invalid', () => {
    const result = validateHouseholdImportJson(documentFor('shopping', [
      { name: 'Riso', category: 'alimentari' },
      { name: '', category: 'alimentari' }
    ]), 'shopping')
    expect(result.issues.length).toBeGreaterThan(0)
    expect(result.payload).toBeNull()
  })
})
