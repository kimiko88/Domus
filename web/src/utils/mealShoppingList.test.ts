import { describe, expect, it } from 'vitest'
import type { PantryItem, Recipe } from '../api/types'
import { calculateMissingShoppingItems } from './mealShoppingList'

function recipe(title: string, ingredients: Recipe['ingredients'], portions = 2): Recipe {
  return {
    id: title,
    title,
    category: 'first_course',
    portions_base: portions,
    prep_time_minutes: 0,
    cook_time_minutes: 0,
    instructions: '',
    ingredients,
    created_at: '',
    updated_at: ''
  }
}

function stock(name: string, quantity: number, unit: PantryItem['unit'], id = name): PantryItem {
  return {
    id,
    name,
    category: 'pantry',
    quantity,
    unit,
    min_threshold: 0,
    location: 'pantry',
    created_at: '',
    updated_at: ''
  }
}

describe('weekly meal shopping list', () => {
  it('aggregates shared ingredients across meals before subtracting pantry stock', () => {
    const meals = [
      { recipe: recipe('Pasta', [{ name: 'Farina', quantity: 200, unit: 'g' }]), persons_count: 2 },
      { recipe: recipe('Torta', [{ name: 'farina', quantity: 300, unit: 'g' }]), persons_count: 2 }
    ]

    expect(calculateMissingShoppingItems(meals, [stock('Farina', 150, 'g')])).toEqual([
      { name: 'Farina', quantity: 350, unit: 'g' }
    ])
  })

  it('scales ingredients for guests and ignores optional ingredients', () => {
    const meals = [{
      recipe: recipe('Pasta', [
        { name: 'Pasta', quantity: 100, unit: 'g' },
        { name: 'Pepe', quantity: 2, unit: 'g', is_optional: true }
      ]),
      persons_count: 4
    }]

    expect(calculateMissingShoppingItems(meals, [])).toEqual([
      { name: 'Pasta', quantity: 200, unit: 'g' }
    ])
  })

  it('converts compatible stock units and ignores incompatible units', () => {
    const meals = [{
      recipe: recipe('Pasta', [
        { name: 'Latte', quantity: 500, unit: 'ml' },
        { name: 'Farina', quantity: 500, unit: 'g' }
      ]),
      persons_count: 2
    }]

    expect(calculateMissingShoppingItems(meals, [
      stock('Latte', 1, 'l'),
      stock('Farina', 1, 'pz')
    ])).toEqual([
      { name: 'Farina', quantity: 500, unit: 'g' }
    ])
  })

  it('aggregates ingredient aliases linked to the same pantry item before subtracting stock', () => {
    const meals = [
      {
        recipe: recipe('Pasta', [{ name: 'Passata', quantity: 200, unit: 'g', pantry_item_id: 'p-1' }]),
        persons_count: 2
      },
      {
        recipe: recipe('Pizza', [{ name: 'Polpa di pomodoro', quantity: 200, unit: 'g', pantry_item_id: 'p-1' }]),
        persons_count: 2
      }
    ]

    expect(calculateMissingShoppingItems(meals, [
      stock('Polpa di pomodoro', 250, 'g', 'p-1')
    ])).toEqual([
      { name: 'Polpa di pomodoro', quantity: 150, unit: 'g' }
    ])
  })
})
