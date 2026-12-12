import type { PantryItem, Recipe } from '../api/types'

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
    pantryItemIds: Set<string>
  }>()

  for (const meal of meals) {
    const portionsBase = Math.max(1, meal.recipe.portions_base || 1)
    const scale = Math.max(1, meal.persons_count) / portionsBase
    for (const ingredient of meal.recipe.ingredients ?? []) {
      if (ingredient.is_optional) continue
      const name = ingredient.name.trim()
      const unit = ingredient.unit
      const key = `${normalizeIngredientName(name)}|${unit}`
      const entry = required.get(key) ?? {
        name,
        unit,
        quantity: 0,
        pantryItemIds: new Set<string>()
      }
      entry.quantity += ingredient.quantity * scale
      if (ingredient.pantry_item_id) entry.pantryItemIds.add(ingredient.pantry_item_id)
      required.set(key, entry)
    }
  }

  return [...required.entries()].map(([key, ingredient]) => {
    const linkedStock = pantryItems.filter(item =>
      item.unit === ingredient.unit && ingredient.pantryItemIds.has(item.id)
    )
    const matchingStock = linkedStock.length > 0
      ? linkedStock
      : pantryItems.filter(item =>
        item.unit === ingredient.unit &&
        normalizeIngredientName(item.name) === key.slice(0, key.lastIndexOf('|'))
      )
    const available = matchingStock.reduce((sum, item) => sum + item.quantity, 0)
    const quantity = Math.max(0, ingredient.quantity - available)
    return {
      name: ingredient.name,
      unit: ingredient.unit,
      quantity: Math.round(quantity * 1000) / 1000
    }
  }).filter(item => item.quantity > 0)
}
