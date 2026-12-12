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

describe('mobile first-run and manual archive journeys', () => {
  const appShell = readFileSync(new URL('../App.vue', import.meta.url), 'utf8')
  const sidebar = readFileSync(new URL('./layout/AppSidebar.vue', import.meta.url), 'utf8')
  const router = readFileSync(new URL('../router/index.ts', import.meta.url), 'utf8')
  const homeCare = readFileSync(new URL('../views/HomeCareView.vue', import.meta.url), 'utf8')
  const medicines = readFileSync(new URL('../views/MedicinesView.vue', import.meta.url), 'utf8')

  it('keeps quick navigation available without covering the drawer', () => {
    expect(appShell).toContain('mobile-bottom-nav')
    expect(appShell).toContain('!isSidebarOpen')
    expect(appShell).toContain('aria-controls="app-navigation"')
    expect(sidebar).toContain('id="app-navigation"')
    expect(sidebar).toContain("path: '/manuals'")
  })

  it('opens a dedicated manuals archive and supports upload and original PDF import', () => {
    expect(router).toContain("path: '/manuals'")
    expect(router).toContain("props: { initialTab: 'documents', manualsOnly: true }")
    expect(homeCare).toContain('/api/v1/home-care/documents/import-url')
    expect(homeCare).toContain("documentSourceMode === 'url'")
    expect(homeCare).toContain('assetPurchasedAt(item.asset_id)')
    expect(homeCare).toContain('item.source_url')
    expect(homeCare).toContain('item.stored_size_bytes')
  })

  it('starts medicine entry in compact mode and retains the advanced fields', () => {
    expect(medicines).toContain('isQuickScanMode.value = true')
    expect(medicines).toContain("t('medicines.showAdvancedFields')")
    expect(medicines).toContain("t('medicines.quickModeHint')")
    expect(medicines).toContain('v-if="!isQuickScanMode"')
    expect(medicines).toContain('isQuickScanMode.value = false')
  })
})
