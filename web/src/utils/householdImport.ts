import type { PantryCategory, PantryLocation, PantryUnit, MealType } from '../api/types'

export type HouseholdImportMode = 'pantry' | 'meals' | 'shopping'

export type HouseholdImportIssueCode =
  | 'emptyInput' | 'invalidJson' | 'expectedObject' | 'invalidFormat' | 'invalidVersion'
  | 'missingRequired' | 'expectedArray' | 'expectedString' | 'expectedNumber' | 'expectedInteger'
  | 'invalidValue' | 'outOfRange' | 'invalidDate' | 'tooManyEntries' | 'stringTooLong'
  | 'unknownProperty' | 'recipeNotFound' | 'recipeCheckFailed' | 'recipeChoiceRequired' | 'multipleRecipeChoices' | 'recipeAmbiguous' | 'fileTooLarge' | 'fileMustBeJson'

export interface HouseholdImportIssue {
  path: string
  code: HouseholdImportIssueCode
}

export interface PantryImportEntry {
  name: string
  category: PantryCategory
  quantity: number
  unit: PantryUnit
  min_threshold: number
  expiration_date?: string
  location: PantryLocation
  barcode?: string
  cost: number
  unit_cost?: number
}

export interface MealImportEntry {
  plan_date: string
  meal_type: MealType
  recipe_id?: string
  recipe_title?: string
  custom_title?: string
  persons_count: number
  notes?: string
}

export type ShoppingCategory = 'alimentari' | 'frutta_verdura' | 'bevande' | 'igiene' | 'casa' | 'altro'

export interface ShoppingImportEntry {
  name: string
  quantity?: string
  category: ShoppingCategory
  supermarket?: string
}

export type HouseholdImportPayload =
  | { mode: 'pantry'; entries: PantryImportEntry[] }
  | { mode: 'meals'; entries: MealImportEntry[] }
  | { mode: 'shopping'; entries: ShoppingImportEntry[] }

export interface HouseholdImportValidation {
  payload: HouseholdImportPayload | null
  issues: HouseholdImportIssue[]
}

type JsonRecord = Record<string, unknown>

const FORMAT: Record<HouseholdImportMode, string> = {
  pantry: 'domus.pantry-import',
  meals: 'domus.meal-plan-import',
  shopping: 'domus.shopping-list-import'
}
const MAX_ENTRIES = 100
const pantryCategories: PantryCategory[] = [
  'produce', 'dairy', 'meat_fish', 'bakery', 'pantry', 'frozen',
  'drinks', 'condiments', 'snacks', 'household', 'other'
]
const pantryUnits: PantryUnit[] = ['pz', 'g', 'kg', 'ml', 'l', 'pack']
const pantryLocations: PantryLocation[] = ['fridge', 'freezer', 'pantry', 'cellar', 'other']
const mealTypes: MealType[] = ['breakfast', 'lunch', 'dinner', 'snack', 'dessert']
const shoppingCategories: ShoppingCategory[] = [
  'alimentari', 'frutta_verdura', 'bevande', 'igiene', 'casa', 'altro'
]

function isRecord(value: unknown): value is JsonRecord {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function addIssue(issues: HouseholdImportIssue[], path: string, code: HouseholdImportIssueCode) {
  if (issues.length < 100) issues.push({ path, code })
}

function checkKeys(value: JsonRecord, allowed: string[], path: string, issues: HouseholdImportIssue[]) {
  for (const key of Object.keys(value)) {
    if (!allowed.includes(key)) addIssue(issues, path + '.' + key, 'unknownProperty')
  }
}

function readString(
  value: unknown,
  path: string,
  issues: HouseholdImportIssue[],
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
  if (required && !normalized) {
    addIssue(issues, path, 'missingRequired')
    return undefined
  }
  if (normalized.length > maxLength) {
    addIssue(issues, path, 'stringTooLong')
    return undefined
  }
  return normalized
}

function readNumber(
  value: unknown,
  path: string,
  issues: HouseholdImportIssue[],
  min: number,
  max: number,
  integer = false,
  required = true
): number | undefined {
  if (value === undefined) {
    if (required) addIssue(issues, path, 'missingRequired')
    return undefined
  }
  if (typeof value !== 'number' || !Number.isFinite(value)) {
    addIssue(issues, path, integer ? 'expectedInteger' : 'expectedNumber')
    return undefined
  }
  if (integer && !Number.isInteger(value)) {
    addIssue(issues, path, 'expectedInteger')
    return undefined
  }
  if (value < min || value > max) {
    addIssue(issues, path, 'outOfRange')
    return undefined
  }
  return value
}

function readEnum<T extends string>(
  value: unknown,
  allowed: readonly T[],
  path: string,
  issues: HouseholdImportIssue[],
  required = true
): T | undefined {
  if (value === undefined || value === '') {
    if (required) addIssue(issues, path, 'missingRequired')
    return undefined
  }
  if (typeof value !== 'string' || !allowed.includes(value as T)) {
    addIssue(issues, path, 'invalidValue')
    return undefined
  }
  return value as T
}

function isISODate(value: string): boolean {
  if (
    value.length !== 10 ||
    value[4] !== '-' ||
    value[7] !== '-'
  ) return false
  const year = Number(value.slice(0, 4))
  const month = Number(value.slice(5, 7))
  const day = Number(value.slice(8, 10))
  if (!Number.isInteger(year) || year < 1000) return false
  if (!Number.isInteger(month) || month < 1 || month > 12) return false
  if (!Number.isInteger(day) || day < 1 || day > 31) return false
  const date = new Date(Date.UTC(year, month - 1, day))
  return date.getUTCFullYear() === year &&
    date.getUTCMonth() === month - 1 &&
    date.getUTCDate() === day
}

export function validateHouseholdImportJson(
  input: string,
  mode: HouseholdImportMode
): HouseholdImportValidation {
  const issues: HouseholdImportIssue[] = []
  if (!input.trim()) return { payload: null, issues: [{ path: '$', code: 'emptyInput' }] }

  let document: unknown
  try {
    document = JSON.parse(input) as unknown
  } catch {
    return { payload: null, issues: [{ path: '$', code: 'invalidJson' }] }
  }
  if (!isRecord(document)) return { payload: null, issues: [{ path: '$', code: 'expectedObject' }] }

  checkKeys(document, ['format', 'version', mode === 'pantry' ? 'items' : mode === 'meals' ? 'meal_plans' : 'items'], '$', issues)
  if (document.format !== FORMAT[mode]) addIssue(issues, '$.format', 'invalidFormat')
  if (document.version !== 1) addIssue(issues, '$.version', 'invalidVersion')

  const collectionKey = mode === 'meals' ? 'meal_plans' : 'items'
  const rawEntries = document[collectionKey]
  if (!Array.isArray(rawEntries)) {
    addIssue(issues, '$.' + collectionKey, 'expectedArray')
    return { payload: null, issues }
  }
  if (rawEntries.length === 0) addIssue(issues, '$.' + collectionKey, 'missingRequired')
  if (rawEntries.length > MAX_ENTRIES) addIssue(issues, '$.' + collectionKey, 'tooManyEntries')

  if (mode === 'pantry') {
    const entries: PantryImportEntry[] = []
    rawEntries.slice(0, MAX_ENTRIES).forEach((raw, index) => {
      const path = '$.items[' + index + ']'
      const before = issues.length
      if (!isRecord(raw)) {
        addIssue(issues, path, 'expectedObject')
        return
      }
      checkKeys(raw, [
        'name', 'category', 'quantity', 'unit', 'min_threshold',
        'expiration_date', 'location', 'barcode', 'cost', 'unit_cost'
      ], path, issues)
      const name = readString(raw.name, path + '.name', issues, true, 150)
      const category = readEnum(raw.category, pantryCategories, path + '.category', issues)
      const quantity = readNumber(raw.quantity, path + '.quantity', issues, 0, 1_000_000)
      const unit = readEnum(raw.unit, pantryUnits, path + '.unit', issues)
      const minThreshold = readNumber(raw.min_threshold, path + '.min_threshold', issues, 0, 1_000_000, false, false) ?? 1
      const location = readEnum(raw.location, pantryLocations, path + '.location', issues)
      const cost = readNumber(raw.cost, path + '.cost', issues, 0, 1_000_000, false, false) ?? 0
      const unitCost = readNumber(raw.unit_cost, path + '.unit_cost', issues, 0, 1_000_000, false, false)
      const expirationDate = readString(raw.expiration_date, path + '.expiration_date', issues, false, 10)
      if (expirationDate && !isISODate(expirationDate)) addIssue(issues, path + '.expiration_date', 'invalidDate')
      const barcode = readString(raw.barcode, path + '.barcode', issues, false, 128)
      if (issues.length === before && name && category && quantity !== undefined && unit && location) {
        entries.push({
          name, category, quantity, unit, min_threshold: minThreshold, location, cost,
          ...(expirationDate ? { expiration_date: expirationDate } : {}),
          ...(barcode ? { barcode } : {}),
          ...(unitCost !== undefined ? { unit_cost: unitCost } : {})
        })
      }
    })
    return { payload: issues.length === 0 ? { mode, entries } : null, issues }
  }

  if (mode === 'meals') {
    const entries: MealImportEntry[] = []
    rawEntries.slice(0, MAX_ENTRIES).forEach((raw, index) => {
      const path = '$.meal_plans[' + index + ']'
      const before = issues.length
      if (!isRecord(raw)) {
        addIssue(issues, path, 'expectedObject')
        return
      }
      checkKeys(raw, ['plan_date', 'meal_type', 'recipe_id', 'recipe_title', 'custom_title', 'persons_count', 'notes'], path, issues)
      const planDate = readString(raw.plan_date, path + '.plan_date', issues, true, 10)
      if (planDate && !isISODate(planDate)) addIssue(issues, path + '.plan_date', 'invalidDate')
      const mealType = readEnum(raw.meal_type, mealTypes, path + '.meal_type', issues)
      const recipeId = readString(raw.recipe_id, path + '.recipe_id', issues, false, 128)
      const recipeTitle = readString(raw.recipe_title, path + '.recipe_title', issues, false, 200)
      const customTitle = readString(raw.custom_title, path + '.custom_title', issues, false, 200)
      const personsCount = readNumber(raw.persons_count, path + '.persons_count', issues, 1, Number.MAX_SAFE_INTEGER, true)
      const notes = readString(raw.notes, path + '.notes', issues, false, 500)
      const selectionCount = [recipeId, recipeTitle, customTitle].filter(Boolean).length
      if (selectionCount === 0) addIssue(issues, path + '.custom_title', 'recipeChoiceRequired')
      if (selectionCount > 1) addIssue(issues, path, 'multipleRecipeChoices')
      if (
        issues.length === before && planDate && mealType && personsCount !== undefined &&
        selectionCount === 1
      ) {
        entries.push({
          plan_date: planDate,
          meal_type: mealType,
          persons_count: personsCount,
          ...(recipeId ? { recipe_id: recipeId } : {}),
          ...(recipeTitle ? { recipe_title: recipeTitle } : {}),
          ...(customTitle ? { custom_title: customTitle } : {}),
          ...(notes ? { notes } : {})
        })
      }
    })
    return { payload: issues.length === 0 ? { mode, entries } : null, issues }
  }

  const entries: ShoppingImportEntry[] = []
  rawEntries.slice(0, MAX_ENTRIES).forEach((raw, index) => {
    const path = '$.items[' + index + ']'
    const before = issues.length
    if (!isRecord(raw)) {
      addIssue(issues, path, 'expectedObject')
      return
    }
    checkKeys(raw, ['name', 'quantity', 'category', 'supermarket'], path, issues)
    const name = readString(raw.name, path + '.name', issues, true, 200)
    const quantity = readString(raw.quantity, path + '.quantity', issues, false, 100)
    const category = readEnum(raw.category, shoppingCategories, path + '.category', issues)
    const supermarket = readString(raw.supermarket, path + '.supermarket', issues, false, 150)
    if (issues.length === before && name && category) {
      entries.push({
        name, category,
        ...(quantity ? { quantity } : {}),
        ...(supermarket ? { supermarket } : {})
      })
    }
  })
  return { payload: issues.length === 0 ? { mode, entries } : null, issues }
}
