import { describe, it, expect, beforeEach } from 'vitest'
import itLocale from './it.json'
import enLocale from './en.json'
import frLocale from './fr.json'
import esLocale from './es.json'
import deLocale from './de.json'
import ruLocale from './ru'
import { i18n, setLanguage, getAvailableLanguages, type SupportedLanguage } from './index'

describe('Localization (i18n)', () => {
  beforeEach(() => {
    localStorage.clear()
    setLanguage('it')
  })

  it('contains identical translation keys recursively across all 6 locales', () => {
    const locales: Record<string, Record<string, any>> = {
      it: itLocale,
      en: enLocale,
      fr: frLocale,
      es: esLocale,
      de: deLocale,
      ru: ruLocale
    }

    const compareKeys = (baseline: any, current: any, path: string, code: string) => {
      expect(current, `Locale ${code} is missing ${path}`).toBeDefined()
      if (baseline && typeof baseline === 'object' && !Array.isArray(baseline)) {
        expect(current && typeof current === 'object' && !Array.isArray(current),
          `Locale ${code} has an invalid structure at ${path}`).toBe(true)
        expect(Object.keys(current).sort(), `Locale ${code} keys mismatch at ${path}`)
          .toEqual(Object.keys(baseline).sort())
        for (const key of Object.keys(baseline)) {
          compareKeys(baseline[key], current[key], `${path}.${key}`, code)
        }
      }
    }

    for (const [code, catalog] of Object.entries(locales)) {
      compareKeys(itLocale, catalog, 'root', code)
    }
  })

  it('fully localizes recipe editing, cooking, import and meal planning in all six languages', () => {
    const catalogs = [
      { code: 'it', catalog: itLocale },
      { code: 'en', catalog: enLocale },
      { code: 'fr', catalog: frLocale },
      { code: 'de', catalog: deLocale },
      { code: 'es', catalog: esLocale },
      { code: 'ru', catalog: ruLocale }
    ]

    const paths = [
      ['pantry', 'view', 'allergenFiltersLabel'],
      ['pantry', 'view', 'recipeCount'],
      ['pantry', 'view', 'duplicateRecipeTitle'],
      ['pantry', 'view', 'unitCostHint'],
      ['pantry', 'view', 'leftoverFromRecipe'],
      ['pantry', 'view', 'expiry', 'label'],
      ['pantry', 'view', 'expiry', 'clear'],
      ['pantry', 'view', 'expiry', 'quickFromPurchase'],
      ['pantry', 'view', 'expiry', 'none'],
      ['pantry', 'view', 'expiry', 'presets', 'days3'],
      ['pantry', 'view', 'expiry', 'presets', 'days5'],
      ['pantry', 'view', 'expiry', 'presets', 'days7'],
      ['pantry', 'view', 'expiry', 'presets', 'days14'],
      ['pantry', 'view', 'expiry', 'presets', 'days30'],
      ['pantry', 'view', 'expiry', 'presets', 'days180'],
      ['pantry', 'view', 'recipeEditor', 'recipeMetadataTitle'],
      ['pantry', 'view', 'recipeEditor', 'ingredientAllergensLabel'],
      ['pantry', 'view', 'recipeEditor', 'substitutionsLabel'],
      ['pantry', 'view', 'recipeEditor', 'substitutionsPlaceholder'],
      ['pantry', 'view', 'recipeEditor', 'substitutionsHint'],
      ['pantry', 'view', 'recipeEditor', 'allergensHint'],
      ['pantry', 'view', 'recipeEditor', 'nutritionSection'],
      ['pantry', 'view', 'recipeEditor', 'storageSection'],
      ['pantry', 'view', 'recipeEditor', 'prepAheadLabel'],
      ['pantry', 'view', 'recipeEditor', 'personalNotesLabel'],
      ['pantry', 'view', 'recipeEditor', 'stepPrepAheadLabel'],
      ['pantry', 'view', 'recipeCooking', 'mode'],
      ['pantry', 'view', 'recipeCooking', 'allergenWarning'],
      ['pantry', 'view', 'recipeCooking', 'substitutionAllergensUnknown'],
      ['pantry', 'view', 'recipeCooking', 'stockAvailable'],
      ['pantry', 'view', 'recipeCooking', 'costDisclaimer'],
      ['pantry', 'view', 'recipeCooking', 'storageDisclaimer'],
      ['pantry', 'view', 'recipeCooking', 'leftoversTitle'],
      ['pantry', 'view', 'recipeCooking', 'saveLeftovers'],
      ['pantry', 'view', 'recipeImport', 'title'],
      ['pantry', 'view', 'recipeImport', 'validationFailed'],
      ['pantry', 'view', 'recipeImport', 'errors', 'duplicateTitle'],
      ['pantry', 'view', 'mealCalendar', 'planMeal'],
      ['pantry', 'view', 'mealCalendar', 'consumeTitle'],
      ['pantry', 'view', 'mealCalendar', 'mealTypes', 'breakfast'],
      ['pantry', 'mealSuggestionsTitle'],
      ['pantry', 'mealSuggestionsButton'],
      ['pantry', 'mealSuggestionsSubtitle'],
      ['pantry', 'noMealSuggestions'],
      ['pantry', 'shoppingListForSelectedMeals']
    ] as const

    const resolve = (catalog: Record<string, any>, path: readonly string[]) =>
      path.reduce((value: any, key) => value?.[key], catalog as any)

    const interpolationTokens = (value: string) =>
      [...value.matchAll(/\{([a-zA-Z0-9_]+)\}/g)].map(match => match[1]).sort()

    for (const { code, catalog } of catalogs) {
      for (const path of paths) {
        const keyPath = path.join('.')
        const translated = resolve(catalog, path)
        const english = resolve(enLocale, path)
        expect(typeof translated, `${code}.${keyPath}`).toBe('string')
        expect(translated.trim(), `${code}.${keyPath} must not be empty`).not.toBe('')
        if (code !== 'en') {
          expect(translated, `${code}.${keyPath} must not fall back to English`).not.toBe(english)
        }
        expect(interpolationTokens(translated), `${code}.${keyPath} interpolation tokens`)
          .toEqual(interpolationTokens(english))
      }
    }

    // Every string in the recipe-focused sections must exist and be non-empty,
    // including validation messages that are only shown for invalid imports.
    const sections = [
      ['pantry', 'view', 'recipeEditor'],
      ['pantry', 'view', 'recipeCooking'],
      ['pantry', 'view', 'recipeImport'],
      ['pantry', 'view', 'mealCalendar']
    ] as const

    const visit = (value: unknown, path: string, code: string): void => {
      if (typeof value === 'string') {
        expect(value.trim(), `${code}.${path} must not be empty`).not.toBe('')
        return
      }
      if (Array.isArray(value)) {
        value.forEach((child, index) => visit(child, `${path}[${index}]`, code))
        return
      }
      if (value && typeof value === 'object') {
        for (const [key, child] of Object.entries(value)) {
          visit(child, `${path}.${key}`, code)
        }
      }
    }

    for (const { code, catalog } of catalogs) {
      for (const path of sections) {
        visit(resolve(catalog, path), path.join('.'), code)
      }
    }
  })

  it('translates the recently migrated device, shopping, chores and media copy', () => {
    const locales = [
      { code: 'it', catalog: itLocale },
      { code: 'fr', catalog: frLocale },
      { code: 'es', catalog: esLocale },
      { code: 'de', catalog: deLocale },
      { code: 'ru', catalog: ruLocale }
    ]
    const samples = [
      ['devices', 'view', 'scanLanTitle'],
      ['shopping', 'view', 'receiptIntro'],
      ['chores', 'view', 'googleStep1'],
      ['media', 'view', 'broadcastDesc'],
      ['dashboard', 'view', 'climateThermostat'],
      ['dashboard', 'view', 'batteryLabel'],
      ['dashboard', 'view', 'defaultProfileLivingRoom'],
      ['dashboard', 'view', 'defaultProfileKitchen'],
      ['dashboard', 'view', 'defaultProfileNight'],
      ['dashboard', 'view', 'roomLivingRoom'],
      ['dashboard', 'view', 'roomKitchen'],
      ['dashboard', 'view', 'roomBedroom'],
      ['integrations', 'view', 'genericLanHost'],
      ['integrations', 'view', 'selectedForLocalTuya'],
      ['integrations', 'view', 'filterAll'],
      ['integrations', 'view', 'filterOnline'],
      ['integrations', 'view', 'filterOffline'],
      ['integrations', 'view', 'filterSelected'],
      ['integrations', 'view', 'filterUnselected'],
      ['integrations', 'view', 'unblock'],
      ['integrations', 'view', 'messages', 'tuyaConnectedTitle'],
      ['integrations', 'view', 'messages', 'deviceOfflineDesc'],
      ['integrations', 'view', 'messages', 'arpScanCompleteDesc'],
      ['integrations', 'view', 'messages', 'deviceUnblockedTitle'],
      ['common', 'wsNotifications', 'deviceDiscoveredTitle'],
      ['common', 'wsNotifications', 'deviceDiscoveredMessage'],
      ['common', 'wsNotifications', 'automationFailedMessage'],
      ['common', 'pwa', 'updateAvailableTitle'],
      ['common', 'pwa', 'updateAvailableDescription'],
      ['common', 'pwa', 'updateNow'],
      ['common', 'pwa', 'later'],
      ['common', 'notificationRegion'],
      ['common', 'notifications', 'actionExecutedTitle'],
      ['common', 'notifications', 'actionExecutedMessage'],
      ['common', 'notifications', 'actionFailedMessage'],
      ['common', 'errors', 'fileReadFailed'],
      ['integrations', 'view', 'deviceOnline'],
      ['integrations', 'view', 'valueToSend'],
      ['integrations', 'view', 'messages', 'unsupportedTemperatureTitle'],
      ['integrations', 'view', 'messages', 'setpointUpdatedDesc'],
      ['integrations', 'view', 'messages', 'commandSentDesc'],
      ['scenes', 'editor', 'actionRequired'],
      ['chores', 'view', 'completedMessage'],
      ['predictiveClimate', 'view', 'invalidSample'],
      ['cameras', 'view', 'filterPerson'],
      ['media', 'view', 'stateBuffering'],
      ['areas', 'nameRequired'],
      ['flowchart', 'view', 'palette', 'stateChangeTitle'],
      ['flowchart', 'view', 'validation', 'unsupportedAction'],
      ['energy', 'powerWheelTitle'],
      ['energy', 'recalculateModulation'],
      ['floorplan', 'view', 'commandSentTitle'],
      ['floorplan', 'view', 'roomTypes', 'kitchen'],
      ['devices', 'view', 'scanCompletedTitle'],
      ['devices', 'view', 'filteredCount'],
      ['integrations', 'view', 'tuyaCloudSetupInstruction'],
      ['shopping', 'view', 'transferCompleted'],
      ['store', 'view', 'rejectedByAdministrator'],
      ['dashboard', 'view', 'customize'],
      ['dashboard', 'view', 'deleteConfirm'],
      ['automations', 'editor', 'titleEdit'],
      ['automations', 'editor', 'errors', 'invalidJson'],
      ['automations', 'validation', 'objectExpected'],
      ['automations', 'graphErrors', 'conditionCycle'],
      ['flowchart', 'conditionEditor', 'entityLabel'],
      ['flowchart', 'conditionEditor', 'stateLabel'],
      ['guide', 'searchAria'],
      ['pantry', 'view', 'kpis', 'lowStock'],
      ['pantry', 'view', 'kpis', 'filterLowStock'],
      ['satellites', 'askPlaceholder'],
      ['satellites', 'quickChips', 'pastaTimer'],
      ['satellites', 'fallbackSatellites', 'kitchenArea'],
      ['integrations', 'view', 'tuyaProjectIntro'],
      ['integrations', 'view', 'tuyaProjectPath'],
      ['common', 'done'],
      ['automations', 'cooldown'],
      ['integrations', 'view', 'deviceOnline'],
      ['flowchart', 'view', 'nodeTypes', 'trigger'],
      ['pantry', 'view', 'mealCalendar', 'mealTypes', 'dessert'],
      ['guide', 'sec7RouteLabel'],
      ['tour', 'step1Title'],
      ['tour', 'step5Desc'],
      ['tour', 'step12Desc'],
      ['tour', 'openSection'],
      ['guide', 'expandAll'],
      ['guide', 'sec14Title'],
      ['guide', 'sec15H2'],
      ['guide', 'sec16Desc'],
      ['guide', 'sec17H3'],
      ['guide', 'sec18Title'],
      ['automations', 'graphErrors', 'conditionTitles', 'state'],
      ['pantry', 'view', 'kpis', 'filterExpiring'],
      ['zones', 'vacationDesc'],
      ['zones', 'vacationLoadFailed'],
      ['zones', 'actionsLoadFailed'],
      ['zones', 'vacationSaveFailed'],
      ['zones', 'actionSaveFailed'],
      ['zones', 'actionDeleteFailed'],
      ['zones', 'confirmDeleteAction'],
      ['zones', 'deleteActionAria'],
      ['zones', 'removeAction'],
      ['zones', 'commandTurnOn'],
      ['zones', 'commandTurnOff'],
      ['zones', 'commandToggle'],
      ['zones', 'commandOpen'],
      ['zones', 'commandClose'],
      ['zones', 'daysOfWeek'],
      ['zones', 'everyDay'],
      ['zones', 'safeTargetsHint'],
      ['zones', 'weekdays', 'mon'],
      ['zones', 'weekdays', 'tue'],
      ['zones', 'weekdays', 'wed'],
      ['zones', 'weekdays', 'thu'],
      ['zones', 'weekdays', 'fri'],
      ['zones', 'weekdays', 'sat'],
      ['zones', 'weekdays', 'sun'],
      ['maintenanceAutomation', 'title'],
      ['maintenanceAutomation', 'createChore'],
      ['maintenanceAutomation', 'createAppointment'],
      ['maintenanceAutomation', 'addShoppingItem'],
      ['maintenanceAutomation', 'invalidChoreDesc'],
      ['maintenanceAutomation', 'invalidAppointmentDesc'],
      ['maintenanceAutomation', 'invalidShoppingDesc'],
      ['maintenanceAutomation', 'successDesc'],
      ['maintenanceAutomation', 'partialDesc']
    ]

    for (const { code, catalog } of locales) {
      for (const path of samples) {
        const keyPath = path.join('.')
        const translated = path.reduce((value: any, key) => value?.[key], catalog as any)
        const english = path.reduce((value: any, key) => value?.[key], enLocale as any)
        expect(typeof translated, keyPath).toBe('string')
        expect(translated.length, keyPath).toBeGreaterThan(0)
        // Some words are legitimately shared across languages and are not English fallbacks.
        if (code === 'fr' && keyPath === 'pantry.view.mealCalendar.mealTypes.dessert') {
          expect(translated, keyPath).toBe('Dessert')
        } else if (code === 'de' && keyPath === 'integrations.view.deviceOnline') {
          expect(translated, keyPath).toBe('Online')
        } else if (code === 'de' && keyPath === 'cameras.view.filterPerson') {
          // "Person" is also the correct German spelling.
          expect(translated, keyPath).toBe('Person')
        } else {
          expect(translated, `Missing translation for ${keyPath}`).not.toBe(english)
        }
      }
    }
  })


  it('contains localized fail-safe energy copy in all six supported languages', () => {
    const catalogs = [
      { code: 'it', catalog: itLocale },
      { code: 'en', catalog: enLocale },
      { code: 'fr', catalog: frLocale },
      { code: 'es', catalog: esLocale },
      { code: 'de', catalog: deLocale },
      { code: 'ru', catalog: ruLocale }
    ]
    const keys = [
      'tariffEstimateWarning',
      'loadPowerRequired',
      'loadPowerLabel',
      'noPriceLimit'
    ] as const

    for (const { code, catalog } of catalogs) {
      for (const key of keys) {
        const translated = catalog.energy[key]
        expect(typeof translated, `${code}.energy.${key}`).toBe('string')
        expect(translated.trim(), `${code}.energy.${key} must not be empty`).not.toBe('')
        if (code !== 'en') {
          expect(translated, `${code}.energy.${key} must not fall back to English`)
            .not.toBe(enLocale.energy[key])
        }
      }
    }
  })

  it('defaults to Italian or saved language', () => {
    expect(i18n.global.locale.value).toBe('it')
  })

  it('switches between all 6 languages and persists to localStorage', () => {
    const languages: SupportedLanguage[] = ['en', 'fr', 'es', 'de', 'ru', 'it']

    for (const lang of languages) {
      setLanguage(lang)
      expect(i18n.global.locale.value).toBe(lang)
      expect(localStorage.getItem('domus_language')).toBe(lang)
    }
  })

  it('exposes all 6 available languages metadata with codes, names, and flags', () => {
    const langs = getAvailableLanguages()
    expect(langs).toEqual([
      { code: 'it', name: 'Italiano', flag: '🇮🇹' },
      { code: 'en', name: 'English', flag: '🇬🇧' },
      { code: 'fr', name: 'Français', flag: '🇫🇷' },
      { code: 'es', name: 'Español', flag: '🇪🇸' },
      { code: 'de', name: 'Deutsch', flag: '🇩🇪' },
      { code: 'ru', name: 'Русский', flag: '🇷🇺' }
    ])
  })

  it('localizes medication therapy and reminder preferences in every supported language', () => {
    const locales = [
      { code: 'it', catalog: itLocale },
      { code: 'en', catalog: enLocale },
      { code: 'fr', catalog: frLocale },
      { code: 'es', catalog: esLocale },
      { code: 'de', catalog: deLocale },
      { code: 'ru', catalog: ruLocale }
    ]
    for (const { code, catalog } of locales) {
      expect(catalog.medicines.planTherapy, `missing therapy label for ${code}`).toBeTruthy()
      expect(catalog.medicines.therapyEndDate, `missing end date for ${code}`).toBeTruthy()
      expect(catalog.medicines.therapyActionOnlyAssignee, `missing permission explanation for ${code}`).toBeTruthy()
      expect(catalog.medicines.therapyPlannerHint, `missing planner explanation for ${code}`).toBeTruthy()
      expect(catalog.medicines.therapyMedicine, `missing medicine selector label for ${code}`).toBeTruthy()
      expect(catalog.medicines.therapyChooseMedicine, `missing medicine selector placeholder for ${code}`).toBeTruthy()
      expect(catalog.medicines.therapyChooseMedicineError, `missing medicine selection validation for ${code}`).toBeTruthy()
      expect(catalog.medicines.therapyMembersLoading, `missing family loading copy for ${code}`).toBeTruthy()
      expect(catalog.medicines.therapyMembersLoadFailed, `missing family loading error for ${code}`).toBeTruthy()
      expect(catalog.medicines.therapyNoMembers, `missing no family members state for ${code}`).toBeTruthy()
      expect(catalog.medicines.therapyManagementPermissionHint, `missing role hint for ${code}`).toBeTruthy()
      if (code !== 'en') {
        expect(catalog.medicines.therapyPlannerHint).not.toBe(enLocale.medicines.therapyPlannerHint)
        expect(catalog.medicines.therapyManagementPermissionHint).not.toBe(enLocale.medicines.therapyManagementPermissionHint)
      }
      expect(catalog.settings.webPush.medicineIntake, `missing intake preference for ${code}`).toBeTruthy()
    }
  })

})

describe('document language sync (W6)', () => {
  it('updates <html lang> when the UI language changes', () => {
    setLanguage('de')
    expect(document.documentElement.lang).toBe('de')
    setLanguage('it')
    expect(document.documentElement.lang).toBe('it')
  })
})
