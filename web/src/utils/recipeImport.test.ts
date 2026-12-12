import { describe, expect, it } from 'vitest'
import { validateRecipeImportJson } from './recipeImport'

const validRecipe = {
  title: 'Pasta al pomodoro',
  description: 'Un primo semplice.',
  category: 'first_course',
  portions_base: 2,
  prep_time_minutes: 10,
  cook_time_minutes: 15,
  ingredients: [
    { name: 'Pasta', quantity: 180, unit: 'g' },
    { name: 'Passata di pomodoro', quantity: 200, unit: 'g', is_optional: false }
  ],
  appliances: ['forno'],
  equipment: ['teglia', 'coltello'],
  steps: [
    { text: 'Portare a ebollizione l’acqua.', time_minutes: 5 },
    { text: 'Cuocere la pasta e condirla.', time_minutes: 10 }
  ]
}

function documentWith(recipes: unknown[]) {
  return JSON.stringify({ format: 'domus.recipe-import', version: 1, recipes })
}

describe('recipe JSON import validation', () => {
  it('accepts the documented format and converts steps to internal instructions JSON', () => {
    const result = validateRecipeImportJson(documentWith([validRecipe]))
    expect(result.issues).toEqual([])
    expect(result.recipes).toHaveLength(1)
    expect(result.recipes[0]).toMatchObject({
      title: 'Pasta al pomodoro',
      category: 'first_course',
      portions_base: 2,
      appliances: ['forno'],
      equipment: ['teglia', 'coltello'],
      ingredients: [
        { name: 'Pasta', quantity: 180, unit: 'g', is_optional: false },
        { name: 'Passata di pomodoro', quantity: 200, unit: 'g', is_optional: false }
      ]
    })
    expect(JSON.parse(result.recipes[0].instructions)).toEqual([
      { step: 1, text: 'Portare a ebollizione l’acqua.', time_minutes: 5, prep_ahead: false },
      { step: 2, text: 'Cuocere la pasta e condirla.', time_minutes: 10, prep_ahead: false }
    ])
  })


  it('validates and imports optional kitchen equipment lists', () => {
    const result = validateRecipeImportJson(documentWith([{
      ...validRecipe,
      appliances: [' forno ', 'FORNO', 'friggitrice ad aria'],
      equipment: ['teglia', ' coltello ']
    }]))
    expect(result.issues).toEqual([])
    expect(result.recipes[0].appliances).toEqual(['forno', 'friggitrice ad aria'])
    expect(result.recipes[0].equipment).toEqual(['teglia', 'coltello'])
  })

  it('imports allergens, substitutions, nutrition, storage, tags and make-ahead tasks', () => {
    const enriched = {
      ...validRecipe,
      allergens: ['glutine', 'latte'],
      tags: ['veloce', 'economica'],
      nutrition: { calories_kcal: 420, protein_g: 14, carbs_g: 68, fat_g: 10, fiber_g: 5 },
      storage: { fridge_days: 2, freezer_days: 30, notes: 'Contenitore ermetico.' },
      prep_ahead: [{ title: 'Preparare la salsa', duration_minutes: 10, notes: 'Il giorno prima.' }],
      personal_notes: 'Aggiungere basilico alla fine.',
      family_rating: 4.5,
      ingredients: [{
        ...validRecipe.ingredients[0],
        allergens: ['glutine'],
        substitutions: [{ name: 'Pasta senza glutine', quantity: 180, unit: 'g', note: 'Controllare la cottura.', allergens: ['soia'] }]
      }],
      steps: [{ text: 'Cuocere la pasta.', time_minutes: 10, image_url: 'https://example.test/step.jpg', prep_ahead: true }]
    }
    const result = validateRecipeImportJson(documentWith([enriched]))
    expect(result.issues).toEqual([])
    expect(result.recipes[0]).toMatchObject({
      allergens: ['glutine', 'latte'],
      tags: ['veloce', 'economica'],
      nutrition: { calories_kcal: 420, protein_g: 14, carbs_g: 68, fat_g: 10, fiber_g: 5 },
      storage: { fridge_days: 2, freezer_days: 30, notes: 'Contenitore ermetico.' },
      prep_ahead: [{ title: 'Preparare la salsa', duration_minutes: 10, notes: 'Il giorno prima.' }],
      personal_notes: 'Aggiungere basilico alla fine.',
      family_rating: 4.5,
      ingredients: [{ allergens: ['glutine'], substitutions: [{ name: 'Pasta senza glutine', quantity: 180, unit: 'g', note: 'Controllare la cottura.', allergens: ['soia'] }] }]
    })
    expect(JSON.parse(result.recipes[0].instructions)[0]).toMatchObject({
      image_url: 'https://example.test/step.jpg',
      prep_ahead: true
    })
  })

  it('rejects unsafe step image URLs and non-boolean make-ahead flags', () => {
    const invalid = {
      ...validRecipe,
      steps: [{ text: 'Step', image_url: 'javascript:alert(1)', prep_ahead: 'yes' }]
    }
    const result = validateRecipeImportJson(documentWith([invalid]))
    expect(result.issues.some(issue => issue.path === '$.recipes[0].steps[0].image_url')).toBe(true)
    expect(result.issues.some(issue => issue.path === '$.recipes[0].steps[0].prep_ahead')).toBe(true)
    expect(result.recipes).toEqual([])
  })

  it('rejects invalid nutrition, ratings, storage and substitution quantities', () => {
    const invalid = {
      ...validRecipe,
      family_rating: 5.5,
      nutrition: { calories_kcal: -1, protein_g: 0, carbs_g: 0, fat_g: 0, fiber_g: 0 },
      storage: { fridge_days: 366, freezer_days: 0 },
      ingredients: [{
        ...validRecipe.ingredients[0],
        substitutions: [{ name: 'Alternativa', quantity: 0, unit: 'g' }]
      }]
    }
    const result = validateRecipeImportJson(documentWith([invalid]))
    expect(result.issues.length).toBeGreaterThan(0)
    expect(result.recipes).toEqual([])
  })

  it('rejects malformed or oversized appliance and tool lists', () => {
    const result = validateRecipeImportJson(documentWith([{
      ...validRecipe,
      appliances: ['forno', 12],
      equipment: Array.from({ length: 21 }, (_, index) => 'tool-' + index)
    }]))
    expect(result.issues.some(issue => issue.path === '$.recipes[0].appliances[1]')).toBe(true)
    expect(result.issues.some(issue => issue.path === '$.recipes[0].equipment')).toBe(true)
    expect(result.recipes).toEqual([])
  })

  it('rejects malformed JSON and unsupported format versions', () => {
    expect(validateRecipeImportJson('{').issues[0].code).toBe('invalidJson')
    const result = validateRecipeImportJson(JSON.stringify({
      format: 'other', version: 2, recipes: [validRecipe]
    }))
    expect(result.issues.map(issue => issue.code)).toContain('invalidFormat')
    expect(result.issues.map(issue => issue.code)).toContain('invalidVersion')
    expect(result.recipes).toEqual([])
  })

  it('rejects unsupported units, categories, non-positive quantities and unknown fields', () => {
    const invalid = {
      ...validRecipe,
      category: 'soup',
      unexpected: 'not supported',
      ingredients: [{ name: 'Pasta', quantity: 0, unit: 'cup' }]
    }
    const result = validateRecipeImportJson(documentWith([invalid]))
    const paths = result.issues.map(issue => issue.path)
    expect(paths).toContain('$.recipes[0].unexpected')
    expect(paths).toContain('$.recipes[0].category')
    expect(paths).toContain('$.recipes[0].ingredients[0].unit')
    expect(paths).toContain('$.recipes[0].ingredients[0].quantity')
    expect(result.recipes).toEqual([])
  })

  it('blocks duplicate titles within the file and existing in the cookbook', () => {
    const duplicate = { ...validRecipe, title: ' pasta al pomodoro ' }
    const withinFile = validateRecipeImportJson(documentWith([validRecipe, duplicate]))
    expect(withinFile.issues.some(issue => issue.code === 'duplicateTitle')).toBe(true)
    const existing = validateRecipeImportJson(documentWith([validRecipe]), ['PASTA AL POMODORO'])
    expect(existing.issues.some(issue => issue.code === 'duplicateTitle')).toBe(true)
  })

  it('normalizes case and repeated whitespace when checking duplicates', () => {
    const duplicate = { ...validRecipe, title: '  PASTA   AL POMODORO  ' }
    const withinFile = validateRecipeImportJson(documentWith([validRecipe, duplicate]))
    expect(withinFile.issues.some(issue => issue.code === 'duplicateTitle')).toBe(true)

    const existing = validateRecipeImportJson(documentWith([validRecipe]), ['Pasta   al   Pomodoro'])
    expect(existing.issues.some(issue => issue.code === 'duplicateTitle')).toBe(true)
  })

  it('does not expose partially valid recipes if any recipe has an error', () => {
    const result = validateRecipeImportJson(documentWith([
      validRecipe, { ...validRecipe, title: '', portions_base: 0 }
    ]))
    expect(result.issues.length).toBeGreaterThan(0)
    expect(result.recipes).toEqual([])
  })
})
