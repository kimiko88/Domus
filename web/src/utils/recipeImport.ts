import type { PantryUnit, RecipeCategory } from '../api/types'

export const RECIPE_IMPORT_FORMAT = 'domus.recipe-import'
export const RECIPE_IMPORT_VERSION = 1
export const RECIPE_IMPORT_MAX_RECIPES = 100
export const RECIPE_IMPORT_MAX_FILE_CHARS = 1_000_000

const categories: RecipeCategory[] = [
  'first_course', 'main_course', 'side_dish', 'single_dish',
  'breakfast', 'dessert', 'snack'
]
const units: PantryUnit[] = ['g', 'kg', 'pz', 'ml', 'l', 'pack']

export type RecipeImportIssueCode =
  | 'emptyInput' | 'invalidJson' | 'expectedObject' | 'missingRequired'
  | 'expectedArray' | 'expectedString' | 'expectedInteger' | 'invalidValue'
  | 'outOfRange' | 'tooFewEntries' | 'tooManyEntries' | 'stringTooLong'
  | 'duplicateTitle' | 'unknownProperty' | 'invalidFormat' | 'invalidVersion'
  | 'fileTooLarge' | 'fileMustBeJson'

export interface RecipeImportIssue {
  path: string
  code: RecipeImportIssueCode
}

export interface RecipeImportPayload {
  title: string
  description?: string
  category: RecipeCategory
  portions_base: number
  prep_time_minutes: number
  cook_time_minutes: number
  instructions: string
  appliances?: string[]
  equipment?: string[]
  allergens?: string[]
  nutrition?: { calories_kcal: number; protein_g: number; carbs_g: number; fat_g: number; fiber_g: number }
  storage?: { fridge_days: number; freezer_days: number; notes?: string }
  tags?: string[]
  prep_ahead?: Array<{ title: string; duration_minutes?: number; notes?: string }>
  personal_notes?: string
  family_rating?: number
  ingredients: Array<{
    name: string
    quantity: number
    unit: PantryUnit
    is_optional: boolean
    allergens?: string[]
    substitutions?: Array<{ name: string; quantity: number; unit: PantryUnit; note?: string; allergens?: string[] }>
  }>
}

export interface RecipeImportValidation {
  recipes: RecipeImportPayload[]
  issues: RecipeImportIssue[]
}

type JsonRecord = Record<string, unknown>

function isRecord(value: unknown): value is JsonRecord {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function addIssue(issues: RecipeImportIssue[], path: string, code: RecipeImportIssueCode): void {
  if (issues.length < 100) issues.push({ path, code })
}

function checkUnknownProperties(
  value: JsonRecord,
  allowed: string[],
  path: string,
  issues: RecipeImportIssue[]
): void {
  for (const key of Object.keys(value)) {
    if (!allowed.includes(key)) addIssue(issues, path + '.' + key, 'unknownProperty')
  }
}

function readString(
  value: unknown,
  path: string,
  issues: RecipeImportIssue[],
  required: boolean,
  maxLength: number
): string | undefined {
  if (value === undefined) {
    if (required) addIssue(issues, path, 'missingRequired')
    return undefined
  }
  if (typeof value !== 'string') {
    addIssue(issues, path, 'expectedString')
    return undefined
  }
  const normalized = value.trim()
  if (required && normalized.length === 0) {
    addIssue(issues, path, 'missingRequired')
    return undefined
  }
  if (normalized.length > maxLength) {
    addIssue(issues, path, 'stringTooLong')
    return undefined
  }
  return normalized
}

function readInteger(
  value: unknown,
  path: string,
  issues: RecipeImportIssue[],
  min: number,
  max: number
): number | undefined {
  if (value === undefined) {
    addIssue(issues, path, 'missingRequired')
    return undefined
  }
  if (typeof value !== 'number' || !Number.isInteger(value)) {
    addIssue(issues, path, 'expectedInteger')
    return undefined
  }
  if (value < min || value > max) {
    addIssue(issues, path, 'outOfRange')
    return undefined
  }
  return value
}

function readStringArray(
  value: unknown,
  path: string,
  issues: RecipeImportIssue[],
  maxItems = 20,
  maxLength = 80
): string[] | undefined {
  if (value === undefined) return undefined
  if (!Array.isArray(value)) {
    addIssue(issues, path, 'expectedArray')
    return undefined
  }
  if (value.length > maxItems) addIssue(issues, path, 'tooManyEntries')
  const values: string[] = []
  const seen = new Set<string>()
  value.slice(0, maxItems).forEach((item, index) => {
    if (typeof item !== 'string') {
      addIssue(issues, path + '[' + index + ']', 'expectedString')
      return
    }
    const normalized = item.trim()
    if (!normalized) {
      addIssue(issues, path + '[' + index + ']', 'missingRequired')
      return
    }
    if (normalized.length > maxLength) {
      addIssue(issues, path + '[' + index + ']', 'stringTooLong')
      return
    }
    const key = normalized.toLocaleLowerCase()
    if (!seen.has(key)) {
      seen.add(key)
      values.push(normalized)
    }
  })
  return values
}

function isSafeRecipeImageURL(value: string): boolean {
  const candidate = value.trim()
  if (candidate.startsWith('/') && !candidate.startsWith('//')) return true
  try {
    const url = new URL(candidate)
    return url.protocol === 'https:' || url.protocol === 'http:'
  } catch {
    return false
  }
}

function readNonNegativeNumber(value: unknown, path: string, issues: RecipeImportIssue[], max = 100000): number | undefined {
  if (typeof value !== 'number' || !Number.isFinite(value) || value < 0 || value > max) {
    addIssue(issues, path, 'outOfRange')
    return undefined
  }
  return value
}

function normalizeTitle(title: string): string {
  return title.trim().replace(/\s+/g, ' ').toLocaleLowerCase()
}

export function validateRecipeImportJson(
  input: string,
  existingTitles: string[] = []
): RecipeImportValidation {
  const issues: RecipeImportIssue[] = []
  if (!input.trim()) {
    addIssue(issues, '$', 'emptyInput')
    return { recipes: [], issues }
  }
  if (input.length > RECIPE_IMPORT_MAX_FILE_CHARS) {
    addIssue(issues, '$', 'fileTooLarge')
    return { recipes: [], issues }
  }

  let parsed: unknown
  try {
    parsed = JSON.parse(input) as unknown
  } catch {
    addIssue(issues, '$', 'invalidJson')
    return { recipes: [], issues }
  }

  if (!isRecord(parsed)) {
    addIssue(issues, '$', 'expectedObject')
    return { recipes: [], issues }
  }

  checkUnknownProperties(parsed, ['format', 'version', 'recipes'], '$', issues)
  if (parsed.format !== RECIPE_IMPORT_FORMAT) addIssue(issues, '$.format', 'invalidFormat')
  if (parsed.version !== RECIPE_IMPORT_VERSION) addIssue(issues, '$.version', 'invalidVersion')

  if (!Array.isArray(parsed.recipes)) {
    addIssue(issues, '$.recipes', 'expectedArray')
    return { recipes: [], issues }
  }
  if (parsed.recipes.length < 1) addIssue(issues, '$.recipes', 'tooFewEntries')
  if (parsed.recipes.length > RECIPE_IMPORT_MAX_RECIPES) addIssue(issues, '$.recipes', 'tooManyEntries')

  const seenTitles = new Set<string>()
  for (const title of existingTitles) seenTitles.add(normalizeTitle(title))
  const candidates: RecipeImportPayload[] = []

  parsed.recipes.slice(0, RECIPE_IMPORT_MAX_RECIPES).forEach((rawRecipe, recipeIndex) => {
    const path = '$.recipes[' + recipeIndex + ']'
    const issueCountBefore = issues.length
    if (!isRecord(rawRecipe)) {
      addIssue(issues, path, 'expectedObject')
      return
    }

    checkUnknownProperties(
      rawRecipe,
      [
        'title', 'description', 'category', 'portions_base',
        'prep_time_minutes', 'cook_time_minutes', 'ingredients', 'steps', 'appliances', 'equipment', 'allergens', 'nutrition', 'storage', 'tags', 'prep_ahead', 'personal_notes', 'family_rating'
      ],
      path,
      issues
    )

    const title = readString(rawRecipe.title, path + '.title', issues, true, 120)
    let description: string | undefined
    if (rawRecipe.description !== undefined) {
      description = readString(rawRecipe.description, path + '.description', issues, false, 1200)
    }

    let category: RecipeCategory | undefined
    if (rawRecipe.category === undefined) {
      addIssue(issues, path + '.category', 'missingRequired')
    } else if (typeof rawRecipe.category !== 'string' || !categories.includes(rawRecipe.category as RecipeCategory)) {
      addIssue(issues, path + '.category', 'invalidValue')
    } else {
      category = rawRecipe.category as RecipeCategory
    }

    const portionsBase = readInteger(rawRecipe.portions_base, path + '.portions_base', issues, 1, 100)
    const prepTime = readInteger(rawRecipe.prep_time_minutes, path + '.prep_time_minutes', issues, 0, 1440)
    const cookTime = readInteger(rawRecipe.cook_time_minutes, path + '.cook_time_minutes', issues, 0, 1440)
    const appliances = readStringArray(rawRecipe.appliances, path + '.appliances', issues)
    const equipment = readStringArray(rawRecipe.equipment, path + '.equipment', issues)
    const allergens = readStringArray(rawRecipe.allergens, path + '.allergens', issues)
    const tags = readStringArray(rawRecipe.tags, path + '.tags', issues)
    const personalNotes = readString(rawRecipe.personal_notes, path + '.personal_notes', issues, false, 2000)
    const familyRating = rawRecipe.family_rating === undefined ? undefined : readNonNegativeNumber(rawRecipe.family_rating, path + '.family_rating', issues, 5)

    let nutrition: RecipeImportPayload['nutrition']
    if (rawRecipe.nutrition !== undefined) {
      if (!isRecord(rawRecipe.nutrition)) addIssue(issues, path + '.nutrition', 'expectedObject')
      else {
        checkUnknownProperties(rawRecipe.nutrition, ['calories_kcal', 'protein_g', 'carbs_g', 'fat_g', 'fiber_g'], path + '.nutrition', issues)
        const calories = readNonNegativeNumber(rawRecipe.nutrition.calories_kcal, path + '.nutrition.calories_kcal', issues)
        const protein = readNonNegativeNumber(rawRecipe.nutrition.protein_g, path + '.nutrition.protein_g', issues)
        const carbs = readNonNegativeNumber(rawRecipe.nutrition.carbs_g, path + '.nutrition.carbs_g', issues)
        const fat = readNonNegativeNumber(rawRecipe.nutrition.fat_g, path + '.nutrition.fat_g', issues)
        const fiber = readNonNegativeNumber(rawRecipe.nutrition.fiber_g, path + '.nutrition.fiber_g', issues)
        if ([calories, protein, carbs, fat, fiber].every(value => value !== undefined)) nutrition = { calories_kcal: calories!, protein_g: protein!, carbs_g: carbs!, fat_g: fat!, fiber_g: fiber! }
      }
    }

    let storage: RecipeImportPayload['storage']
    if (rawRecipe.storage !== undefined) {
      if (!isRecord(rawRecipe.storage)) addIssue(issues, path + '.storage', 'expectedObject')
      else {
        checkUnknownProperties(rawRecipe.storage, ['fridge_days', 'freezer_days', 'notes'], path + '.storage', issues)
        const fridge = rawRecipe.storage.fridge_days === undefined ? 0 : readInteger(rawRecipe.storage.fridge_days, path + '.storage.fridge_days', issues, 0, 365)
        const freezer = rawRecipe.storage.freezer_days === undefined ? 0 : readInteger(rawRecipe.storage.freezer_days, path + '.storage.freezer_days', issues, 0, 730)
        const notes = readString(rawRecipe.storage.notes, path + '.storage.notes', issues, false, 500)
        if (fridge !== undefined && freezer !== undefined) storage = { fridge_days: fridge, freezer_days: freezer, ...(notes !== undefined ? { notes } : {}) }
      }
    }

    const prepAhead: NonNullable<RecipeImportPayload['prep_ahead']> = []
    if (rawRecipe.prep_ahead !== undefined) {
      if (!Array.isArray(rawRecipe.prep_ahead)) addIssue(issues, path + '.prep_ahead', 'expectedArray')
      else {
        if (rawRecipe.prep_ahead.length > 20) addIssue(issues, path + '.prep_ahead', 'tooManyEntries')
        rawRecipe.prep_ahead.slice(0, 20).forEach((rawTask, taskIndex) => {
          const taskPath = path + '.prep_ahead[' + taskIndex + ']'
          if (!isRecord(rawTask)) { addIssue(issues, taskPath, 'expectedObject'); return }
          checkUnknownProperties(rawTask, ['title', 'duration_minutes', 'notes'], taskPath, issues)
          const taskTitle = readString(rawTask.title, taskPath + '.title', issues, true, 120)
          const duration = rawTask.duration_minutes === undefined ? 0 : readInteger(rawTask.duration_minutes, taskPath + '.duration_minutes', issues, 0, 1440)
          const taskNotes = readString(rawTask.notes, taskPath + '.notes', issues, false, 500)
          if (taskTitle !== undefined && duration !== undefined) prepAhead.push({ title: taskTitle, duration_minutes: duration, ...(taskNotes !== undefined ? { notes: taskNotes } : {}) })
        })
      }
    }

    const ingredients: RecipeImportPayload['ingredients'] = []
    if (!Array.isArray(rawRecipe.ingredients)) {
      addIssue(issues, path + '.ingredients', 'expectedArray')
    } else {
      if (rawRecipe.ingredients.length < 1) addIssue(issues, path + '.ingredients', 'tooFewEntries')
      if (rawRecipe.ingredients.length > 100) addIssue(issues, path + '.ingredients', 'tooManyEntries')
      rawRecipe.ingredients.slice(0, 100).forEach((rawIngredient, ingredientIndex) => {
        const ingredientPath = path + '.ingredients[' + ingredientIndex + ']'
        if (!isRecord(rawIngredient)) {
          addIssue(issues, ingredientPath, 'expectedObject')
          return
        }
        checkUnknownProperties(rawIngredient, ['name', 'quantity', 'unit', 'is_optional', 'allergens', 'substitutions'], ingredientPath, issues)
        const ingredientAllergens = readStringArray(rawIngredient.allergens, ingredientPath + '.allergens', issues)
        const name = readString(rawIngredient.name, ingredientPath + '.name', issues, true, 150)
        const quantity = rawIngredient.quantity
        if (quantity === undefined) {
          addIssue(issues, ingredientPath + '.quantity', 'missingRequired')
        } else if (
          typeof quantity !== 'number' || !Number.isFinite(quantity) ||
          quantity <= 0 || quantity > 1_000_000
        ) {
          addIssue(issues, ingredientPath + '.quantity', 'outOfRange')
        }

        let unit: PantryUnit | undefined
        if (rawIngredient.unit === undefined) {
          addIssue(issues, ingredientPath + '.unit', 'missingRequired')
        } else if (typeof rawIngredient.unit !== 'string' || !units.includes(rawIngredient.unit as PantryUnit)) {
          addIssue(issues, ingredientPath + '.unit', 'invalidValue')
        } else {
          unit = rawIngredient.unit as PantryUnit
        }

        let isOptional = false
        if (rawIngredient.is_optional !== undefined) {
          if (typeof rawIngredient.is_optional !== 'boolean') {
            addIssue(issues, ingredientPath + '.is_optional', 'invalidValue')
          } else {
            isOptional = rawIngredient.is_optional
          }
        }

        const substitutions: NonNullable<RecipeImportPayload['ingredients'][number]['substitutions']> = []
        if (rawIngredient.substitutions !== undefined) {
          if (!Array.isArray(rawIngredient.substitutions)) addIssue(issues, ingredientPath + '.substitutions', 'expectedArray')
          else {
            if (rawIngredient.substitutions.length > 10) addIssue(issues, ingredientPath + '.substitutions', 'tooManyEntries')
            rawIngredient.substitutions.slice(0, 10).forEach((rawSub, subIndex) => {
              const subPath = ingredientPath + '.substitutions[' + subIndex + ']'
              if (!isRecord(rawSub)) { addIssue(issues, subPath, 'expectedObject'); return }
              checkUnknownProperties(rawSub, ['name', 'quantity', 'unit', 'note', 'allergens'], subPath, issues)
              const substitutionAllergens = readStringArray(rawSub.allergens, subPath + '.allergens', issues)
              const subName = readString(rawSub.name, subPath + '.name', issues, true, 100)
              const subQuantity = rawSub.quantity
              if (typeof subQuantity !== 'number' || !Number.isFinite(subQuantity) || subQuantity <= 0 || subQuantity > 1000000) addIssue(issues, subPath + '.quantity', 'outOfRange')
              const subUnit = typeof rawSub.unit === 'string' && units.includes(rawSub.unit as PantryUnit) ? rawSub.unit as PantryUnit : undefined
              if (!subUnit) addIssue(issues, subPath + '.unit', 'invalidValue')
              const subNote = readString(rawSub.note, subPath + '.note', issues, false, 240)
              if (subName !== undefined && typeof subQuantity === 'number' && subQuantity > 0 && subUnit) substitutions.push({ name: subName, quantity: subQuantity, unit: subUnit, ...(subNote ? { note: subNote } : {}), ...(substitutionAllergens !== undefined ? { allergens: substitutionAllergens } : {}) })
            })
          }
        }

        if (
          name !== undefined && typeof quantity === 'number' &&
          Number.isFinite(quantity) && quantity > 0 && quantity <= 1_000_000 &&
          unit !== undefined
        ) {
          ingredients.push({ name, quantity, unit, is_optional: isOptional, ...(ingredientAllergens !== undefined ? { allergens: ingredientAllergens } : {}), ...(substitutions.length ? { substitutions } : {}) })
        }
      })
    }

    const steps: Array<{ step: number; text: string; time_minutes: number; image_url?: string; prep_ahead?: boolean }> = []
    if (rawRecipe.steps !== undefined) {
      if (!Array.isArray(rawRecipe.steps)) {
        addIssue(issues, path + '.steps', 'expectedArray')
      } else {
        if (rawRecipe.steps.length > 100) addIssue(issues, path + '.steps', 'tooManyEntries')
        rawRecipe.steps.slice(0, 100).forEach((rawStep, stepIndex) => {
          const stepPath = path + '.steps[' + stepIndex + ']'
          if (!isRecord(rawStep)) {
            addIssue(issues, stepPath, 'expectedObject')
            return
          }
          checkUnknownProperties(rawStep, ['text', 'time_minutes', 'image_url', 'prep_ahead'], stepPath, issues)
          const imageURL = readString(rawStep.image_url, stepPath + '.image_url', issues, false, 500)
          if (imageURL && !isSafeRecipeImageURL(imageURL)) addIssue(issues, stepPath + '.image_url', 'invalidValue')
          if (rawStep.prep_ahead !== undefined && typeof rawStep.prep_ahead !== 'boolean') addIssue(issues, stepPath + '.prep_ahead', 'invalidValue')
          const prepAheadStep = rawStep.prep_ahead === true
          const text = readString(rawStep.text, stepPath + '.text', issues, true, 1000)
          const timeMinutes = rawStep.time_minutes === undefined
            ? 0
            : readInteger(rawStep.time_minutes, stepPath + '.time_minutes', issues, 0, 1440)
          if (text !== undefined && timeMinutes !== undefined) {
            steps.push({ step: stepIndex + 1, text, time_minutes: timeMinutes, ...(imageURL ? { image_url: imageURL } : {}), prep_ahead: prepAheadStep })
          }
        })
      }
    }

    if (title !== undefined) {
      const normalizedTitle = normalizeTitle(title)
      if (seenTitles.has(normalizedTitle)) {
        addIssue(issues, path + '.title', 'duplicateTitle')
      } else {
        seenTitles.add(normalizedTitle)
      }
    }

    if (
      issues.length === issueCountBefore &&
      title !== undefined && category !== undefined &&
      portionsBase !== undefined && prepTime !== undefined && cookTime !== undefined
    ) {
      candidates.push({
        title,
        ...(description !== undefined ? { description } : {}),
        category,
        portions_base: portionsBase,
        prep_time_minutes: prepTime,
        cook_time_minutes: cookTime,
        instructions: steps.length > 0 ? JSON.stringify(steps) : '',
        ...(appliances !== undefined ? { appliances } : {}),
        ...(equipment !== undefined ? { equipment } : {}),
        ...(allergens !== undefined ? { allergens } : {}),
        ...(nutrition !== undefined ? { nutrition } : {}),
        ...(storage !== undefined ? { storage } : {}),
        ...(tags !== undefined ? { tags } : {}),
        ...(prepAhead.length ? { prep_ahead: prepAhead } : {}),
        ...(personalNotes !== undefined ? { personal_notes: personalNotes } : {}),
        ...(familyRating !== undefined ? { family_rating: familyRating } : {}),
        ingredients
      })
    }
  })

  return { recipes: issues.length === 0 ? candidates : [], issues }
}
