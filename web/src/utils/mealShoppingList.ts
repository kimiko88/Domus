import type { PantryItem, PantryUnit, Recipe } from '../api/types'

export interface MissingShoppingItem {
  name: string
  quantity: number
  unit: Recipe['ingredients'][number]['unit']
}

export interface PlannedRecipeForShopping {
  recipe: Recipe
  persons_count: number
}

function normalizeIngredientName(name: string): string {
  return name.trim().replace(/\s+/g, ' ').toLocaleLowerCase()
}

const UNIT_SCALE: Record<PantryUnit, { family: 'mass' | 'volume' | 'count' | 'pack'; baseFactor: number }> = {
  g: { family: 'mass', baseFactor: 1 },
  kg: { family: 'mass', baseFactor: 1000 },
  ml: { family: 'volume', baseFactor: 1 },
  l: { family: 'volume', baseFactor: 1000 },
  pz: { family: 'count', baseFactor: 1 },
  pack: { family: 'pack', baseFactor: 1 }
}

function convertStockQuantity(quantity: number, from: PantryUnit, to: PantryUnit): number | null {
  const fromScale = UNIT_SCALE[from]
  const toScale = UNIT_SCALE[to]
  if (fromScale.family !== toScale.family) return null
  return quantity * fromScale.baseFactor / toScale.baseFactor
}

/**
 * Calculates the remaining quantities for all selected meals as a single
 * basket, subtracting pantry stock once per ingredient and unit.
 */
export function calculateMissingShoppingItems(
  meals: PlannedRecipeForShopping[],
  pantryItems: PantryItem[]
): MissingShoppingItem[] {
  const required = new Map<string, {
    name: string
    unit: Recipe['ingredients'][number]['unit']
    quantity: number
  }>()

  for (const meal of meals) {
    const portionsBase = Math.max(1, meal.recipe.portions_base || 1)
    const scale = Math.max(1, meal.persons_count) / portionsBase
    for (const ingredient of meal.recipe.ingredients ?? []) {
      if (ingredient.is_optional) continue
      const linkedPantryItem = ingredient.pantry_item_id
        ? pantryItems.find(item => item.id === ingredient.pantry_item_id)
        : undefined
      const name = linkedPantryItem?.name.trim() || ingredient.name.trim()
      const unit = ingredient.unit
      const key = `${normalizeIngredientName(name)}|${unit}`
      const entry = required.get(key) ?? {
        name,
        unit,
        quantity: 0
      }
      entry.quantity += ingredient.quantity * scale
      required.set(key, entry)
    }
  }

  return [...required.entries()].map(([key, ingredient]) => {
    const matchingStock = pantryItems.filter(item =>
      normalizeIngredientName(item.name) === key.slice(0, key.lastIndexOf('|')) &&
      convertStockQuantity(item.quantity, item.unit, ingredient.unit) !== null
    )
    const available = matchingStock.reduce((sum, item) =>
      sum + (convertStockQuantity(item.quantity, item.unit, ingredient.unit) ?? 0), 0)
    const quantity = Math.max(0, ingredient.quantity - available)
    return {
      name: ingredient.name,
      unit: ingredient.unit,
      quantity: Math.round(quantity * 1000) / 1000
    }
  }).filter(item => item.quantity > 0)
}
