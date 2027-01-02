import { describe, expect, it } from 'vitest'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'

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
  './pantry/RecipeCookModal.vue',
  './pantry/TransferShoppingModal.vue',
  './pantry/PantryItemModal.vue',
  '../App.vue',
  '../views/HomeCareView.vue',
  '../views/MedicinesView.vue',
  './pantry/BulkJsonImportDialog.vue',
]

describe('dark theme primary button contrast guardrails', () => {
  const tokens = readFileSync(resolve(process.cwd(), 'src/assets/styles/tokens.css'), 'utf8')
  const styles = readFileSync(resolve(process.cwd(), 'src/assets/styles/main.css'), 'utf8')

  it('uses a white primary foreground in dark and OLED themes while preserving the light override', () => {
    expect(tokens).toContain('--primary-foreground: #ffffff')
    expect(tokens).toContain(':root[data-theme="light"]')
  })

  it('overrides muted WebKit text fill on primary action buttons in dark and OLED modes', () => {
    expect(styles).toContain(':root:not([data-theme="light"]) #app button:is(')
    expect(styles).toContain('-webkit-text-fill-color: #ffffff !important')
    expect(styles).toContain('[class*="confirm"]')
    expect(styles).toContain('[class*="save"]')
  })
})

describe('mobile modal layout regressions', () => {
  it.each(responsiveComponents)('%s keeps mobile viewport and safe-area rules', (componentPath) => {
    const source = readFileSync(resolve(process.cwd(), 'src/components', componentPath), 'utf8')
    expect(source).toMatch(/@media\s*\(max-width:\s*\d+px\)/)
    expect(source).toContain('100dvh')
    expect(source).toContain('safe-area-inset-bottom')
  })
})


describe('global PWA viewport and modal overflow guardrails', () => {
  const styles = readFileSync(resolve(process.cwd(), 'src/assets/styles/main.css'), 'utf8')

  it('keeps page content inset from mobile screen and safe-area edges', () => {
    expect(styles).toContain('#app .page-content')
    expect(styles).toContain('padding-inline: max(14px, env(safe-area-inset-left))')
    expect(styles).toContain('env(safe-area-inset-right)')
  })

  it('clamps shared modal surfaces to the dynamic viewport and safe areas', () => {
    expect(styles).toContain(':root .modal-backdrop')
    expect(styles).toContain('max-width: 100dvw')
    expect(styles).toContain('calc(100dvh - env(safe-area-inset-top)')
    expect(styles).toContain('overflow-x: hidden')
    expect(styles).toContain('overscroll-behavior: contain')
  })

  it('allows long modal content to scroll without widening the viewport', () => {
    expect(styles).toContain(':root .modal-backdrop > :is(.modal-dialog, .modal-card)')
    expect(styles).toContain('flex-wrap: wrap')
    expect(styles).toContain('overflow-x: auto')
  })

  it('keeps tall mobile modals below the safe-area top instead of centering them off-screen', () => {
    expect(styles).toContain(':root .modal-backdrop {')
    expect(styles).toContain('align-items: flex-start')
    expect(styles).toContain('margin-block: auto')
    expect(styles).toContain('max-height: calc(100dvh - max(12px, env(safe-area-inset-top))')
  })

  it('covers the entire mobile viewport instead of leaving the bottom navigation strip exposed', () => {
    expect(styles).toContain(':root:root .modal-backdrop')
    expect(styles).toContain('position: fixed !important')
    expect(styles).toContain('inset: 0 !important')
    expect(styles).toContain('z-index: 1200 !important')
    expect(styles).toContain('background: rgba(2, 6, 23, 0.84) !important')
    expect(styles).not.toContain(':root:has(.modal-backdrop) .mobile-bottom-nav')
  })

  it('keeps modal surfaces opaque and action footers reachable on mobile', () => {
    expect(styles).toContain('background: var(--modal-bg, var(--bg-surface, #111827)) !important')
    expect(styles).toContain('position: sticky')
    expect(styles).toContain('bottom: 0')
    expect(styles).toContain('.modal-footer')
  })

  it('keeps modal title and close control visible while modal content scrolls', () => {
    expect(styles).toContain(':root .modal-backdrop > :is(.modal-dialog, .modal-card) .modal-header')
    expect(styles).toContain('position: sticky')
    expect(styles).toContain('top: 0')
    expect(styles).toContain('z-index: 20')
  })
})

describe('mobile first-run and manual archive journeys', () => {
  const appShell = readFileSync(resolve(process.cwd(), 'src', 'App.vue'), 'utf8')
  const sidebar = readFileSync(resolve(process.cwd(), 'src', 'components/layout/AppSidebar.vue'), 'utf8')
  const router = readFileSync(resolve(process.cwd(), 'src', 'router/index.ts'), 'utf8')
  const homeCare = readFileSync(resolve(process.cwd(), 'src', 'views/HomeCareView.vue'), 'utf8')
  const medicines = readFileSync(resolve(process.cwd(), 'src', 'views/MedicinesView.vue'), 'utf8')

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
    expect(homeCare).toContain('assetPurchasedAt(documentAssetId(item))')
    expect(homeCare).toContain('function documentAssetId(item: HomeCareDocument)')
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


describe('tablet navigation and manuals layout regressions', () => {
  const appShell = readFileSync(resolve(process.cwd(), 'src', 'App.vue'), 'utf8')
  const sidebar = readFileSync(resolve(process.cwd(), 'src', 'components/layout/AppSidebar.vue'), 'utf8')
  const topbar = readFileSync(resolve(process.cwd(), 'src', 'components/layout/AppTopbar.vue'), 'utf8')
  const homeCare = readFileSync(resolve(process.cwd(), 'src', 'views/HomeCareView.vue'), 'utf8')

  it('switches the persistent sidebar to an overlay drawer on tablets', () => {
    expect(appShell).toContain('@media (max-width: 1024px)')
    expect(sidebar).toContain('@media (max-width: 1024px)')
    expect(topbar).toContain('@media (max-width: 1024px)')
    expect(topbar).toContain('.quick-actions-container { display: block; }')
  })

  it('keeps tablet topbar actions on one row and moves Guide & Manual into the overflow menu', () => {
    expect(topbar).toContain('@media (min-width: 769px) and (max-width: 1366px)')
    expect(topbar).toContain('flex-wrap: nowrap;')
    expect(topbar).toContain('.guide-toggle-btn,')
    expect(topbar).toContain('.quick-actions-container { display: block; }')
    expect(topbar).toContain("t('nav.guide')")
    expect(topbar).toContain('class="quick-actions-item" role="menuitem"')
    expect(topbar).toContain('min-height: 44px;')
  })

  it('moves manual actions below metadata rather than squeezing titles into narrow columns', () => {
    expect(homeCare).toContain('.document-grid { grid-template-columns:minmax(0,1fr); }')
    expect(homeCare).toContain('.document-card { grid-template-columns:42px minmax(0,1fr); }')
    expect(homeCare).toContain('grid-column:2;')
    expect(homeCare).toContain('flex-wrap:wrap;')
  })
})

 
describe('mobile first-block usability guardrails', () => {
  const topbar = readFileSync(resolve(process.cwd(), 'src/components/layout/AppTopbar.vue'), 'utf8')
  const helpers = readFileSync(resolve(process.cwd(), 'src/views/HelpersView.vue'), 'utf8')
  const family = readFileSync(resolve(process.cwd(), 'src/views/FamilyView.vue'), 'utf8')
  const templates = readFileSync(resolve(process.cwd(), 'src/views/TemplateEntitiesView.vue'), 'utf8')
  const floorplanView = readFileSync(resolve(process.cwd(), 'src/views/FloorplanView.vue'), 'utf8')
  const medicines = readFileSync(resolve(process.cwd(), 'src/views/MedicinesView.vue'), 'utf8')
  const scenes = readFileSync(resolve(process.cwd(), 'src/components/cards/SceneCard.vue'), 'utf8')

  it('keeps the page title visible at 360px and exposes hidden actions in the compact menu', () => {
    expect(topbar).toContain('max-width: min(24vw, 84px)')
    expect(topbar).toContain('toggleTheme(); isQuickActionsOpen = false')
    expect(topbar).toContain('handleLogout(); isQuickActionsOpen = false')
    expect(topbar).not.toContain('.page-title { display: none; }')
  })

  it('prevents fixed 320px cards from widening helper, family and template pages', () => {
    expect(helpers).toContain('minmax(min(100%, 320px), 1fr)')
    expect(family).toContain('minmax(min(100%, 320px), 1fr)')
    expect(templates).toContain('minmax(min(100%, 320px), 1fr)')
  })

  it('stacks the floorplan marker drawer below the map on mobile', () => {
    expect(floorplanView).toContain('.floorplan-workspace.with-sidebar')
    expect(floorplanView).toContain('grid-template-columns: minmax(0, 1fr);')
    expect(floorplanView).toContain('.edit-sidebar { min-width: 0; max-height: 360px;')
  })

  it('keeps medicine dose actions and scene card actions at least 44px tall', () => {
    expect(medicines).toContain('min-height: 44px;')
    expect(medicines).toContain('min-height: 46px;')
    expect(scenes).toContain('width: 44px;')
    expect(scenes).toContain('height: 44px;')
    expect(scenes).toContain('min-height: 44px;')
  })
})


describe('mobile chores and climate schedule guardrails', () => {
  const chores = readFileSync(resolve(process.cwd(), 'src/views/ChoresView.vue'), 'utf8')
  const schedules = readFileSync(resolve(process.cwd(), 'src/views/ScheduleView.vue'), 'utf8')

  it('uses a day picker instead of a horizontal seven-column chores calendar on mobile', () => {
    expect(chores).toContain('data-testid="chores-weekday-picker"')
    expect(chores).toContain('.week-day-col.is-mobile-selected { display: flex; }')
    expect(chores).toContain('grid-template-columns: minmax(0, 1fr);')
  })

  it('keeps climate schedule editing focused on one selected weekday on mobile', () => {
    expect(schedules).toContain('data-testid="schedule-day-picker"')
    expect(schedules).toContain('.weekly-matrix .day-row.is-mobile-selected { display: grid; }')
    expect(schedules).toContain('.btn-del-slot { width: 44px; height: 44px;')
  })
})


describe('mobile automations and devices usability guardrails', () => {
  const automationCard = readFileSync(resolve(process.cwd(), 'src/components/cards/AutomationCard.vue'), 'utf8')
  const automationEditor = readFileSync(resolve(process.cwd(), 'src/components/modals/AutomationEditorModal.vue'), 'utf8')
  const devices = readFileSync(resolve(process.cwd(), 'src/views/DevicesView.vue'), 'utf8')
  const automations = readFileSync(resolve(process.cwd(), 'src/views/AutomationsView.vue'), 'utf8')

  it('keeps automation card toggles and actions accessible on touch screens', () => {
    expect(automationCard).toContain(':aria-pressed="automation.enabled"')
    expect(automationCard).toContain('width: 52px;')
    expect(automationCard).toContain('min-height: 44px;')
    expect(automationCard).toContain('width: 44px;')
  })

  it('provides guided editing for simple actions while retaining advanced JSON rules', () => {
    expect(automationEditor).toContain('data-testid="add-service-action"')
    expect(automationEditor).toContain('data-testid="advanced-actions-hint"')
    expect(automationEditor).toContain('max-height: calc(100dvh - max(8px, env(safe-area-inset-top)))')
    expect(automationEditor).toContain('min-height: 44px;')
  })

  it('keeps device modal forms scrollable with the header and footer reachable', () => {
    expect(devices).toContain('overflow-y: auto;')
    expect(devices).toContain('overscroll-behavior: contain;')
    expect(devices).toContain('max-height: calc(100dvh - max(8px, env(safe-area-inset-top)))')
    expect(devices).toContain('grid-template-columns: repeat(2, minmax(0, 1fr));')
  })

  it('keeps the logical condition selector accessible on narrow screens', () => {
    expect(automationEditor).toContain('data-testid="condition-group-mode"')
    expect(automationEditor).toContain('.condition-group-picker select')
    expect(automationEditor).toContain('.condition-group-picker select { width: 100%; }')
  })

  it('gives inbound webhook copy and delete controls a touch-sized target', () => {
    expect(automations).toContain('min-width: 44px;')
    expect(automations).toContain('min-height: 44px;')
  })
})


describe('mobile automation rule editor guardrails', () => {
  const editor = readFileSync(resolve(process.cwd(), 'src/components/modals/AutomationEditorModal.vue'), 'utf8')

  it('keeps trigger and condition editing touch-sized on narrow viewports', () => {
    expect(editor).toContain('data-testid="add-trigger"')
    expect(editor).toContain('data-testid="add-condition"')
    expect(editor).toContain('data-testid="advanced-triggers-hint"')
    expect(editor).toContain('data-testid="advanced-conditions-hint"')
    expect(editor).toContain('.rule-item-fields { grid-template-columns: minmax(0, 1fr); }')
    expect(editor).toContain('.rule-item-remove')
    expect(editor).toContain('width: 44px;')
  })
})
