import { describe, expect, it } from 'vitest'
import { readFileSync } from 'node:fs'

const responsiveComponents = [
  './TwoFactorModal.vue',
  './modals/AppTourModal.vue',
  './modals/AreaEditorModal.vue',
  './modals/SceneEditorModal.vue',
  './modals/AutomationFlowchartModal.vue',
  './modals/IntercomCallModal.vue',
  './modals/VoiceAssistantModal.vue',
  './modals/FirmwareFlasherModal.vue',
  './modals/ActionableNotificationsModal.vue',
  './finance/BudgetModal.vue',
  './finance/ExpenseModal.vue',
  './pantry/MealPlanModal.vue',
  './pantry/RecipeModal.vue',
  './pantry/TransferShoppingModal.vue',
  './pantry/PantryItemModal.vue',
  '../App.vue',
  '../views/HomeCareView.vue',
  '../views/MedicinesView.vue',
]

describe('mobile modal layout regressions', () => {
  it.each(responsiveComponents)('%s keeps mobile viewport and safe-area rules', (componentPath) => {
    const source = readFileSync(new URL(componentPath, import.meta.url), 'utf8')
    expect(source).toMatch(/@media\s*\(max-width:\s*\d+px\)/)
    expect(source).toContain('100dvh')
    expect(source).toContain('safe-area-inset-bottom')
  })
})
