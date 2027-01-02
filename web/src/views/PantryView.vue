<script setup lang="ts">
import { ref, computed, onMounted, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { apiClient, ApiError } from '../api/client'
import {
  Package,
  ChefHat,
  Calendar,
  Sparkles,
  AlertTriangle,
  Upload
} from '@lucide/vue'
import { usePantryStore } from '../stores/pantry'
import PantryKpiCards from '../components/pantry/PantryKpiCards.vue'
import PantryInventoryTab from '../components/pantry/PantryInventoryTab.vue'
import PantryRecipeTab from '../components/pantry/PantryRecipeTab.vue'
import PantryMealCalendarTab from '../components/pantry/PantryMealCalendarTab.vue'
import MealPlanViewModal from '../components/pantry/MealPlanViewModal.vue'
import RecipeCookModal from '../components/pantry/RecipeCookModal.vue'
import PantryItemModal from '../components/pantry/PantryItemModal.vue'
import RecipeModal from '../components/pantry/RecipeModal.vue'
import MealPlanModal from '../components/pantry/MealPlanModal.vue'
import MealConsumeConfirmModal from '../components/pantry/MealConsumeConfirmModal.vue'
import HouseholdJsonImportModal from '../components/pantry/HouseholdJsonImportModal.vue'
import type { PantryItem, PantryCategory, PantryLocation, Recipe, RecipeCategory, MealPlan, MealType } from '../api/types'
import type { RecipeImportPayload } from '../utils/recipeImport'
import type { HouseholdImportPayload } from '../utils/householdImport'
import { calculateMissingShoppingItems } from '../utils/mealShoppingList'

const { t } = useI18n()
const pantryStore = usePantryStore()

type TabKey = 'inventory' | 'recipes' | 'calendar'
const activeTab = ref<TabKey>('inventory')

const inventoryFilters = ref({
  category: 'all' as PantryCategory | 'all',
  location: 'all' as PantryLocation | 'all',
  search: ''
})
type InventoryQuickFilter = 'all' | 'low-stock' | 'expiring'
const inventoryQuickFilter = ref<InventoryQuickFilter>('all')
const inventoryQuickPage = ref(1)
const inventoryQuickPageSize = ref(25)
const isInventoryQuickFilter = computed(() => inventoryQuickFilter.value !== 'all')
const quickFilterItems = computed(() => {
  if (inventoryQuickFilter.value === 'low-stock') return pantryStore.lowStockItems
  if (inventoryQuickFilter.value === 'expiring') return pantryStore.expiringItems
  return []
})
const visibleInventoryItems = computed(() => {
  if (!isInventoryQuickFilter.value) return pantryStore.items
  const start = (inventoryQuickPage.value - 1) * inventoryQuickPageSize.value
  return quickFilterItems.value.slice(start, start + inventoryQuickPageSize.value)
})
const visibleInventoryTotal = computed(() =>
  isInventoryQuickFilter.value ? quickFilterItems.value.length : pantryStore.itemsTotal
)
const visibleInventoryPage = computed(() => isInventoryQuickFilter.value ? inventoryQuickPage.value : pantryStore.itemsPage)
const visibleInventoryPageSize = computed(() => isInventoryQuickFilter.value ? inventoryQuickPageSize.value : pantryStore.itemsPageSize)
const quickFilterLabel = computed(() => {
  if (inventoryQuickFilter.value === 'low-stock') return t('pantry.view.kpis.lowStock')
  if (inventoryQuickFilter.value === 'expiring') return t('pantry.view.kpis.expiring')
  return ''
})
const recipeSelectionResetKey = ref(0)
const recipeFilters = ref({
  category: 'all' as RecipeCategory | 'all',
  search: '',
  excludeAllergens: [] as string[],
  favoriteIds: undefined as string[] | undefined,
  onlyCookable: false
})

async function loadInventoryPage(page = pantryStore.itemsPage, pageSize = pantryStore.itemsPageSize) {
  await pantryStore.fetchPantryItems(
    inventoryFilters.value.category,
    inventoryFilters.value.location,
    { search: inventoryFilters.value.search, page, pageSize }
  )
}

async function loadRecipePage(page = pantryStore.recipesPage, pageSize = pantryStore.recipesPageSize) {
  await pantryStore.fetchRecipes({
    category: recipeFilters.value.category,
    search: recipeFilters.value.search,
    excludeAllergens: recipeFilters.value.excludeAllergens,
    ids: recipeFilters.value.favoriteIds,
    onlyCookable: recipeFilters.value.onlyCookable,
    page,
    pageSize
  })
  await pantryStore.fetchCookableRecipes(pantryStore.recipes.map(recipe => recipe.id))
}

function onInventoryFiltersChange(filters: typeof inventoryFilters.value) {
  inventoryFilters.value = filters
  inventoryQuickFilter.value = 'all'
  inventoryQuickPage.value = 1
  void loadInventoryPage(1)
}

function onInventoryPageChange(page: number) {
  if (isInventoryQuickFilter.value) {
    inventoryQuickPage.value = page
    return
  }
  void loadInventoryPage(page)
}

function onInventoryPageSizeChange(pageSize: number) {
  if (isInventoryQuickFilter.value) {
    inventoryQuickPageSize.value = pageSize
    inventoryQuickPage.value = 1
    return
  }
  void loadInventoryPage(1, pageSize)
}

function onClearInventoryQuickFilter() {
  inventoryQuickFilter.value = 'all'
  inventoryQuickPage.value = 1
  inventoryFilters.value = { category: 'all', location: 'all', search: '' }
  void loadInventoryPage(1)
}

function onRecipeFiltersChange(filters: {
  category: RecipeCategory | 'all'
  search: string
  excludeAllergens: string[]
  favoriteIds?: string[]
  onlyCookable: boolean
}) {
  recipeFilters.value = {
    ...filters,
    excludeAllergens: [...filters.excludeAllergens],
    favoriteIds: filters.favoriteIds ? [...filters.favoriteIds] : undefined
  }
  void loadRecipePage(1)
}

function onRecipePageChange(page: number) {
  void loadRecipePage(page)
}

function onRecipePageSizeChange(pageSize: number) {
  void loadRecipePage(1, pageSize)
}

watch(activeTab, tab => {
  if (tab === 'recipes') void loadRecipePage(1)
})

// Modals
const isItemModalOpen = ref(false)
const itemToEdit = ref<PantryItem | null>(null)

const isRecipeModalOpen = ref(false)
const recipeToEdit = ref<Recipe | null>(null)

const isMealModalOpen = ref(false)
const mealPlanToEdit = ref<MealPlan | null>(null)
const mealToConsume = ref<MealPlan | null>(null)
const mealConsumeRecipe = ref<Recipe | null>(null)
const isMealConsumeOpen = ref(false)
const mealConsumeLoading = ref(false)
const mealConsumeProcessing = ref(false)
const mealConsumeError = ref<string | null>(null)
const selectedMealPlan = ref<MealPlan | null>(null)
const selectedMealRecipe = ref<Recipe | null>(null)
const isMealDetailsOpen = ref(false)
const isMealCookingOpen = ref(false)
const mealRecipeLoading = ref(false)
const mealRecipeError = ref<string | null>(null)
const initialMealDate = ref<string | undefined>()
const initialMealType = ref<MealType | undefined>()
const initialRecipeId = ref<string | undefined>()
const isHouseholdJsonImportOpen = ref(false)
const householdJsonImportMode = ref<'pantry' | 'meals'>('pantry')

interface MealSuggestion {
  plan_date: string
  meal_type: MealType
  recipe: Recipe
  persons_count: number
  is_cookable: boolean
  available_percent: number
  missing_ingredients: Array<{ name: string; quantity: number; unit: string }>
  expiring_ingredients?: string[]
}
interface MealPlanningSuggestions {
  start_date: string
  days: number
  persons_count: number
  suggestions: MealSuggestion[]
  shopping_list: Array<{ name: string; quantity: number; unit: string }>
}
const mealSuggestions = ref<MealPlanningSuggestions | null>(null)
const suggestionsCollapsed = ref(false)
const suggestionPersonsCount = ref(2)
const suggestionDays = ref<3 | 7 | 14>(7)
const suggestionsLoading = ref(false)
const planningSelectedMeals = ref(false)
const addingShoppingList = ref(false)
const suggestionStartDate = ref(getMondayStartDate())
const selectedSuggestionKeys = ref<string[]>([])
const scheduledSuggestionKeys = ref<string[]>([])

function localDateKey(date: Date): string {
  const year = date.getFullYear()
  const month = String(date.getMonth() + 1).padStart(2, '0')
  const day = String(date.getDate()).padStart(2, '0')
  return `${year}-${month}-${day}`
}

function getMondayStartDate(): string {
  const date = new Date()
  const daysFromMonday = (date.getDay() + 6) % 7
  date.setDate(date.getDate() - daysFromMonday + (daysFromMonday > 0 ? 7 : 0))
  return localDateKey(date)
}

function suggestionKey(item: MealSuggestion): string {
  return `${item.plan_date}:${item.meal_type}:${item.recipe.id}`
}

function toggleSuggestionSelection(item: MealSuggestion) {
  const key = suggestionKey(item)
  selectedSuggestionKeys.value = selectedSuggestionKeys.value.includes(key)
    ? selectedSuggestionKeys.value.filter(selected => selected !== key)
    : [...selectedSuggestionKeys.value, key]
}

function selectAllSuggestedMeals() {
  selectedSuggestionKeys.value = (mealSuggestions.value?.suggestions ?? [])
    .filter(item => !scheduledSuggestionKeys.value.includes(suggestionKey(item)))
    .map(suggestionKey)
}

function clearMealSelection() {
  selectedSuggestionKeys.value = []
}

function dismissMealSuggestions() {
  mealSuggestions.value = null
  selectedSuggestionKeys.value = []
  scheduledSuggestionKeys.value = []
  suggestionsCollapsed.value = false
}

const selectedMealSuggestions = computed(() =>
  (mealSuggestions.value?.suggestions ?? []).filter(item =>
    selectedSuggestionKeys.value.includes(suggestionKey(item))
  )
)

const selectedShoppingList = computed(() =>
  calculateMissingShoppingItems(selectedMealSuggestions.value, pantryStore.items)
)

async function loadMealSuggestions() {
  const requestedPersons = Number(suggestionPersonsCount.value)
  const persons = Number.isFinite(requestedPersons)
    ? Math.min(20, Math.max(1, Math.trunc(requestedPersons)))
    : 2
  suggestionPersonsCount.value = persons
  const requestedDays = Number(suggestionDays.value)
  suggestionDays.value = ([3, 7, 14].includes(requestedDays) ? requestedDays : 7) as 3 | 7 | 14
  suggestionsLoading.value = true
  try {
    mealSuggestions.value = await apiClient.get<MealPlanningSuggestions>(
      '/api/v1/meals/suggestions',
      { start_date: suggestionStartDate.value, days: String(suggestionDays.value), persons: String(persons) }
    )
    selectedSuggestionKeys.value = mealSuggestions.value.suggestions.map(suggestionKey)
    scheduledSuggestionKeys.value = []
    suggestionsCollapsed.value = false
  } catch {
    showToast(t('pantry.suggestionsFailed'))
  } finally {
    suggestionsLoading.value = false
  }
}

async function planSelectedMeals() {
  const selected = selectedMealSuggestions.value
  if (selected.length === 0 || planningSelectedMeals.value) return
  planningSelectedMeals.value = true
  let created = 0
  let failed = 0
  const existingSlots = new Set(
    pantryStore.mealPlans
      .filter(plan => plan.status === 'planned')
      .map(plan => `${plan.plan_date}:${plan.meal_type}`)
  )
  try {
    for (const item of selected) {
      const slot = `${item.plan_date}:${item.meal_type}`
      if (existingSlots.has(slot)) {
        scheduledSuggestionKeys.value.push(suggestionKey(item))
        continue
      }
      try {
        await pantryStore.createMealPlan({
          plan_date: item.plan_date,
          meal_type: item.meal_type,
          recipe_id: item.recipe.id,
          persons_count: item.persons_count
        })
        existingSlots.add(slot)
        scheduledSuggestionKeys.value.push(suggestionKey(item))
        created += 1
      } catch {
        failed += 1
      }
    }
    await pantryStore.fetchMealPlans()
    if (created > 0 && failed === 0) {
      showToast(t('pantry.weeklyPlanCreated', { count: created }))
    } else if (created > 0 || failed > 0) {
      showToast(t('pantry.weeklyPlanPartial', { created, failed }))
    }
  } finally {
    planningSelectedMeals.value = false
  }
}

async function addSelectedShoppingItems() {
  const missing = selectedShoppingList.value
  if (missing.length === 0 || addingShoppingList.value) return
  addingShoppingList.value = true
  let added = 0
  let skipped = 0
  let failed = 0
  try {
    const existing = await apiClient.get<Array<{ name: string; completed: boolean }>>('/api/v1/shopping')
    const activeNames = new Set(
      (existing ?? [])
        .filter(item => !item.completed)
        .map(item => item.name.trim().normalize('NFKC').replace(/\s+/g, ' ').toLocaleLowerCase())
    )
    for (const item of missing) {
      const normalizedName = item.name.trim().normalize('NFKC').replace(/\s+/g, ' ').toLocaleLowerCase()
      if (activeNames.has(normalizedName)) {
        skipped += 1
        continue
      }
      try {
        await apiClient.post('/api/v1/shopping', {
          name: item.name,
          quantity: `${item.quantity} ${item.unit}`,
          category: 'alimentari',
          added_by: 'Domus · Piano pasti'
        })
        activeNames.add(normalizedName)
        added += 1
      } catch {
        failed += 1
      }
    }
    if (failed === 0) showToast(t('pantry.shoppingListAdded', { added, skipped }))
    else showToast(t('pantry.shoppingListPartial', { added, skipped, failed }))
  } catch {
    showToast(t('pantry.shoppingListFailed'))
  } finally {
    addingShoppingList.value = false
  }
}

// Toast
const toastMessage = ref<string | null>(null)
let toastTimeout: ReturnType<typeof setTimeout> | undefined

function showToast(msg: string) {
  toastMessage.value = msg
  if (toastTimeout) clearTimeout(toastTimeout)
  toastTimeout = setTimeout(() => {
    toastMessage.value = null
  }, 4000)
}

function refreshInventoryHighlights() {
  // KPI refreshes are derived UI data and must not delay inventory operations.
  void Promise.allSettled([
    pantryStore.fetchLowStockItems(),
    pantryStore.fetchExpiringItems()
  ])
}

onMounted(async () => {
  await Promise.allSettled([
    loadInventoryPage(1),
    pantryStore.fetchRecipeCount(),
    pantryStore.fetchCookableRecipeCount(),
    pantryStore.fetchExpiringItems(),
    pantryStore.fetchLowStockItems(),
    pantryStore.fetchMealPlans()
  ])
})

// Tab navigation helpers from KPI cards
function onFilterLowStock() {
  inventoryFilters.value = { category: 'all', location: 'all', search: '' }
  inventoryQuickFilter.value = 'low-stock'
  inventoryQuickPage.value = 1
  activeTab.value = 'inventory'
}
function onFilterExpiring() {
  inventoryFilters.value = { category: 'all', location: 'all', search: '' }
  inventoryQuickFilter.value = 'expiring'
  inventoryQuickPage.value = 1
  activeTab.value = 'inventory'
}
function onGoRecipesCookable() {
  recipeFilters.value.onlyCookable = true
  activeTab.value = 'recipes'
}

// Pantry Item CRUD
function openAddItem() {
  itemToEdit.value = null
  isItemModalOpen.value = true
}

function openEditItem(item: PantryItem) {
  itemToEdit.value = item
  isItemModalOpen.value = true
}

async function handleSaveItem(payload: Partial<PantryItem>) {
  if (itemToEdit.value) {
    await pantryStore.updatePantryItem(itemToEdit.value.id, payload)
    refreshInventoryHighlights()
    void pantryStore.fetchCookableRecipeCount()
    showToast(t('pantry.view.itemUpdated'))
  } else {
    await pantryStore.createPantryItem(payload)
    refreshInventoryHighlights()
    void pantryStore.fetchCookableRecipeCount()
    showToast(t('pantry.view.itemCreated'))
  }
}

async function handleDeleteItem(id: string) {
  if (window.confirm(t('pantry.view.confirmDeleteItem'))) {
    await pantryStore.deletePantryItem(id)
    refreshInventoryHighlights()
    void pantryStore.fetchCookableRecipeCount()
    showToast(t('pantry.view.itemDeleted'))
  }
}

async function handleSetQty(id: string, quantity: number) {
  try {
    const updated = await pantryStore.updatePantryItem(id, { quantity })
    refreshInventoryHighlights()
    void pantryStore.fetchCookableRecipeCount()
    showToast(t('pantry.view.quantityUpdated', { name: updated.name, quantity: updated.quantity, unit: updated.unit }))
  } catch {
    showToast(t('pantry.view.stockAdjustFailed'))
  }
}
async function handleAdjustQty(id: string, delta: number) {
  try {
    const updated = await pantryStore.adjustQuantity(id, delta)
    refreshInventoryHighlights()
    void pantryStore.fetchCookableRecipeCount()
    if (updated.quantity <= updated.min_threshold) {
      showToast(t('pantry.view.lowStockToast', { name: updated.name, quantity: updated.quantity, unit: updated.unit }))
    }
  } catch (err: any) {
    showToast(t('pantry.view.stockAdjustFailed'))
  }
}

// Recipe CRUD & Scheduling
function openAddRecipe() {
  recipeToEdit.value = null
  isRecipeModalOpen.value = true
}

function openEditRecipe(recipe: Recipe) {
  recipeToEdit.value = recipe
  isRecipeModalOpen.value = true
}

function normalizeRecipeTitle(title: string): string {
  return title.trim().replace(/\s+/g, ' ').toLocaleLowerCase()
}

async function handleSaveRecipe(payload: Partial<Recipe>) {
  const title = payload.title ?? ''
  const duplicate = pantryStore.recipes.some(recipe =>
    recipe.id !== recipeToEdit.value?.id &&
    normalizeRecipeTitle(recipe.title) === normalizeRecipeTitle(title)
  )
  if (duplicate) {
    showToast(t('pantry.view.duplicateRecipeTitle'))
    return
  }

  try {
    if (recipeToEdit.value) {
      await pantryStore.updateRecipe(recipeToEdit.value.id, payload)
      showToast(t('pantry.view.recipeUpdated'))
    } else {
      await pantryStore.createRecipe(payload)
      showToast(t('pantry.view.recipeCreated'))
    }
  } catch (error) {
    if (error instanceof ApiError && error.status === 409) {
      showToast(t('pantry.view.duplicateRecipeTitle'))
    } else {
      showToast(t('common.errors.createFailed'))
    }
  }
}


async function handleImportRecipes(payloads: RecipeImportPayload[]) {
  try {
    const result = await pantryStore.createRecipesBulk(payloads)
    if (result.failedTitle) {
      if (result.created.length > 0) {
        showToast(t('pantry.view.recipeImport.partialSuccess', {
          count: result.created.length,
          title: result.failedTitle
        }))
      } else {
        showToast(t('pantry.view.recipeImport.failed', { title: result.failedTitle }))
      }
      return
    }
    showToast(t('pantry.view.recipeImport.success', { count: result.created.length }))
  } catch {
    showToast(t('pantry.view.recipeImport.failed', { title: '' }))
  }
}

async function handleDeleteRecipe(id: string) {
  if (window.confirm(t('pantry.view.confirmDeleteRecipe'))) {
    await pantryStore.deleteRecipe(id)
    showToast(t('pantry.view.recipeDeleted'))
  }
}

async function handleDeleteRecipes(ids: string[]) {
  if (ids.length === 0 || !window.confirm(t('pantry.view.confirmDeleteSelectedRecipes', { count: ids.length }))) return
  const result = await pantryStore.deleteRecipesBulk(ids)
  recipeSelectionResetKey.value += 1
  if (result.failedIds.length === 0) {
    showToast(t('pantry.view.deletedSelectedRecipes', { count: result.deletedCount }))
  } else {
    showToast(t('pantry.view.partialDeleteSelectedRecipes', { deleted: result.deletedCount, failed: result.failedIds.length }))
  }
}

function handleScheduleRecipe(recipe: Recipe) {
  mealPlanToEdit.value = null
  initialRecipeId.value = recipe.id
  initialMealDate.value = new Date().toISOString().slice(0, 10)
  initialMealType.value = 'dinner'
  isMealModalOpen.value = true
}

// Meal Planning
function openAddMealPlan(date?: string, mealType?: MealType) {
  mealPlanToEdit.value = null
  initialMealDate.value = date
  initialMealType.value = mealType
  initialRecipeId.value = undefined
  isMealModalOpen.value = true
}

function openEditMealPlan(plan: MealPlan) {
  mealPlanToEdit.value = plan
  initialMealDate.value = plan.plan_date
  initialMealType.value = plan.meal_type
  initialRecipeId.value = undefined
  isMealModalOpen.value = true
}

function closeMealPlanModal() {
  isMealModalOpen.value = false
  mealPlanToEdit.value = null
}

async function handleSaveMealPlan(payload: Partial<MealPlan>) {
  const editing = mealPlanToEdit.value
  try {
    if (editing) {
      await pantryStore.updateMealPlan(editing.id, payload)
      showToast(t('pantry.view.mealUpdated'))
    } else {
      await pantryStore.createMealPlan(payload)
      showToast(t('pantry.view.mealCreated'))
    }
    mealPlanToEdit.value = null
  } catch {
    showToast(t(editing ? 'common.errors.updateFailed' : 'common.errors.createFailed'))
  }
}

function openHouseholdJsonImport(mode: 'pantry' | 'meals') {
  householdJsonImportMode.value = mode
  isHouseholdJsonImportOpen.value = true
}

async function handleHouseholdJsonImport(payload: HouseholdImportPayload) {
  let created = 0
  let failed = 0

  if (payload.mode === 'pantry') {
    for (const entry of payload.entries) {
      try {
        await pantryStore.createPantryItem(entry)
        created += 1
      } catch {
        failed += 1
      }
    }
    if (created > 0) {
      await Promise.allSettled([
        loadInventoryPage(1),
        pantryStore.fetchExpiringItems(),
        pantryStore.fetchLowStockItems()
      ])
    }
  } else if (payload.mode === 'meals') {
    for (const entry of payload.entries) {
      try {
        await pantryStore.createMealPlan(entry)
        created += 1
      } catch {
        failed += 1
      }
    }
  } else {
    return
  }

  showToast(failed > 0
    ? t('pantry.view.householdImport.partial', { created, failed })
    : t('pantry.view.householdImport.success', { count: created }))
}

function closeMealConsumeConfirmation() {
  isMealConsumeOpen.value = false
  mealToConsume.value = null
  mealConsumeRecipe.value = null
  mealConsumeLoading.value = false
  mealConsumeError.value = null
}

async function loadMealRecipeForConsumption() {
  const plan = mealToConsume.value
  if (!plan?.recipe_id || mealConsumeLoading.value) return
  mealConsumeLoading.value = true
  mealConsumeError.value = null
  try {
    const recipe = await apiClient.get<Recipe>('/api/v1/recipes/' + encodeURIComponent(plan.recipe_id))
    if (mealToConsume.value?.id === plan.id) mealConsumeRecipe.value = recipe
  } catch {
    if (mealToConsume.value?.id === plan.id) {
      mealConsumeError.value = t('pantry.view.mealConsume.recipeLoadFailed')
    }
  } finally {
    if (mealToConsume.value?.id === plan.id) mealConsumeLoading.value = false
  }
}

function openMealConsumeConfirmation(id: string) {
  const plan = pantryStore.mealPlans.find(item => item.id === id)
  if (!plan) return
  mealToConsume.value = plan
  mealConsumeRecipe.value = plan.recipe ?? null
  mealConsumeLoading.value = false
  mealConsumeError.value = null
  isMealConsumeOpen.value = true
  if (!plan.recipe && plan.recipe_id) void loadMealRecipeForConsumption()
}

function retryMealConsumeRecipe() {
  if (mealToConsume.value?.recipe_id && !mealConsumeRecipe.value) {
    void loadMealRecipeForConsumption()
  }
}

async function confirmMealConsumption() {
  const plan = mealToConsume.value
  if (!plan || mealConsumeProcessing.value || mealConsumeLoading.value) return
  if (plan.recipe_id && !mealConsumeRecipe.value) return
  mealConsumeProcessing.value = true
  try {
    await pantryStore.consumeMealPlan(plan.id)
    refreshInventoryHighlights()
    void pantryStore.fetchCookableRecipeCount()
    closeMealConsumeConfirmation()
    showToast(t('pantry.view.mealConsumed'))
  } catch {
    showToast(t('pantry.view.mealConsumeFailed'))
  } finally {
    mealConsumeProcessing.value = false
  }
}

async function handleDeleteMeal(id: string) {
  if (window.confirm(t('pantry.view.confirmDeleteMeal'))) {
    await pantryStore.deleteMealPlan(id)
    showToast(t('pantry.view.mealDeleted'))
  }
}

async function openMealPlanDetails(plan: MealPlan) {
  selectedMealPlan.value = plan
  selectedMealRecipe.value = plan.recipe ?? null
  mealRecipeError.value = null
  mealRecipeLoading.value = false
  isMealCookingOpen.value = false
  isMealDetailsOpen.value = true

  if (!plan.recipe && plan.recipe_id) {
    mealRecipeLoading.value = true
    try {
      const recipe = await apiClient.get<Recipe>('/api/v1/recipes/' + encodeURIComponent(plan.recipe_id))
      if (selectedMealPlan.value?.id === plan.id) selectedMealRecipe.value = recipe
    } catch {
      if (selectedMealPlan.value?.id === plan.id) {
        mealRecipeError.value = t('pantry.view.mealCalendar.recipeLoadFailed')
      }
    } finally {
      if (selectedMealPlan.value?.id === plan.id) mealRecipeLoading.value = false
    }
  }
}

function closeMealPlanDetails() {
  isMealDetailsOpen.value = false
  if (!isMealCookingOpen.value) {
    selectedMealPlan.value = null
    selectedMealRecipe.value = null
    mealRecipeError.value = null
  }
}

function startMealRecipeCooking() {
  if (!selectedMealRecipe.value) return
  isMealDetailsOpen.value = false
  isMealCookingOpen.value = true
}

function closeMealRecipeCooking() {
  isMealCookingOpen.value = false
  if (selectedMealPlan.value) {
    isMealDetailsOpen.value = true
  } else {
    selectedMealRecipe.value = null
    mealRecipeError.value = null
  }
}

function editSelectedMealPlan() {
  const plan = selectedMealPlan.value
  if (!plan) return
  const editingPlan = { ...plan, recipe: selectedMealRecipe.value ?? plan.recipe }
  closeMealPlanDetails()
  openEditMealPlan(editingPlan)
}


</script>

<template>
  <main id="main-content" class="pantry-view-container">
    <!-- Header -->
    <header class="pantry-header">
      <div>
        <h1 class="page-title">{{ t('pantry.view.title') }}</h1>
        <p class="page-subtitle">
          {{ t('pantry.view.subtitle') }}
        </p>
      </div>
      <div class="meal-suggestions-actions">
        <label class="meal-suggestions-date" for="meal-suggestion-start-date">
          <span>{{ t('pantry.weeklyPlanStartDate') }}</span>
          <input id="meal-suggestion-start-date" v-model="suggestionStartDate" type="date" @change="loadMealSuggestions" />
        </label>
        <label class="meal-suggestions-days" for="meal-suggestion-days">
          <span>{{ t('pantry.mealSuggestionsDays') }}</span>
          <select id="meal-suggestion-days" v-model.number="suggestionDays">
            <option :value="3">3</option>
            <option :value="7">7</option>
            <option :value="14">14</option>
          </select>
        </label>
        <label class="meal-suggestions-persons" for="meal-suggestion-persons">
          <span>{{ t('pantry.mealSuggestionsPersons') }}</span>
          <input
            id="meal-suggestion-persons"
            v-model.number="suggestionPersonsCount"
            type="number"
            min="1"
            max="20"
            step="1"
            inputmode="numeric"
          />
        </label>
        <button class="meal-suggestions-trigger" type="button" :disabled="suggestionsLoading" @click="loadMealSuggestions">
          <Sparkles :size="16" />
          {{ suggestionsLoading ? t('pantry.suggestionsLoading') : t('pantry.mealSuggestionsButton') }}
        </button>
      </div>
    </header>

    <section v-if="mealSuggestions" class="meal-suggestions-panel glass-panel" data-testid="meal-suggestions-panel" aria-live="polite">
      <div class="meal-suggestions-heading">
        <div>
          <h2>{{ t('pantry.mealSuggestionsTitle') }}</h2>
          <p>{{ t('pantry.mealSuggestionsSubtitle', { days: mealSuggestions.days, persons: mealSuggestions.persons_count }) }}</p>
        </div>
        <div class="meal-suggestions-heading-actions">
          <span class="meal-suggestions-count">{{ mealSuggestions.suggestions.length }}</span>
          <button type="button" class="meal-suggestion-action" data-testid="meal-suggestions-collapse"
            :aria-expanded="!suggestionsCollapsed" aria-controls="meal-suggestions-content"
            @click="suggestionsCollapsed = !suggestionsCollapsed">{{ suggestionsCollapsed ? 'Mostra pasti' : 'Riduci' }}</button>
          <button type="button" class="meal-suggestions-dismiss" data-testid="meal-suggestions-dismiss"
            aria-label="Chiudi suggerimenti pasti" title="Chiudi suggerimenti pasti" @click="dismissMealSuggestions">×</button>
        </div>
      </div>
      <div id="meal-suggestions-content" data-testid="meal-suggestions-content" v-show="!suggestionsCollapsed" class="meal-suggestions-content">
      <p v-if="mealSuggestions.suggestions.length === 0" class="suggestion-empty">{{ t('pantry.noMealSuggestions') }}</p>
      <div v-else class="weekly-selection-controls" role="group" :aria-label="t('pantry.weeklyPlanSelection')">
        <button type="button" class="meal-suggestion-action" @click="selectAllSuggestedMeals">{{ t('pantry.selectAllSuggestedMeals') }}</button>
        <button type="button" class="meal-suggestion-action" @click="clearMealSelection">{{ t('pantry.clearMealSelection') }}</button>
      </div>
      <div v-if="mealSuggestions.suggestions.length > 0" class="meal-suggestion-list">
        <article v-for="item in mealSuggestions.suggestions" :key="`${item.plan_date}:${item.meal_type}:${item.recipe.id}`" class="meal-suggestion-row">
          <label class="meal-suggestion-select">
            <input
              type="checkbox"
              :checked="selectedSuggestionKeys.includes(suggestionKey(item))"
              :disabled="scheduledSuggestionKeys.includes(suggestionKey(item))"
              @change="toggleSuggestionSelection(item)"
            />
            <span class="meal-suggestion-check" aria-hidden="true"></span>
          </label>
          <div class="meal-suggestion-main">
            <strong>{{ item.recipe.title }}</strong>
            <span>{{ item.plan_date }} · {{ t(`pantry.view.mealCalendar.mealTypes.${item.meal_type}`) }}</span>
            <span :class="item.is_cookable ? 'suggestion-ready' : 'suggestion-missing'">
              {{ item.is_cookable ? t('pantry.allIngredientsAvailable') : t('pantry.ingredientsAvailable', { percent: Math.round(item.available_percent) }) }}
            </span>
            <small v-if="scheduledSuggestionKeys.includes(suggestionKey(item))" class="suggestion-ready">{{ t('pantry.weeklyPlanAlreadyScheduled') }}</small>
            <small v-if="item.expiring_ingredients?.length">
              {{ t('pantry.expiringIngredientsToUse') }}: {{ item.expiring_ingredients.join(', ') }}
            </small>
          </div>
        </article>
      </div>
      <div class="weekly-plan-actions">
        <span>{{ t('pantry.weeklyPlanSelectedCount', { count: selectedMealSuggestions.length }) }}</span>
        <button
          type="button"
          class="meal-suggestions-trigger"
          data-testid="weekly-plan-save"
          :disabled="selectedMealSuggestions.length === 0 || planningSelectedMeals || selectedMealSuggestions.every(item => scheduledSuggestionKeys.includes(suggestionKey(item)))"
          @click="planSelectedMeals"
        >{{ planningSelectedMeals ? t('pantry.weeklyPlanSaving') : t('pantry.weeklyPlanSaveSelected') }}</button>
      </div>
      <div class="suggested-shopping-list">
        <div class="suggested-shopping-heading">
          <strong>{{ t('pantry.shoppingListForSelectedMeals') }}</strong>
          <button
            type="button"
            class="meal-suggestion-action"
            data-testid="weekly-plan-shopping-add"
            :disabled="selectedShoppingList.length === 0 || addingShoppingList"
            @click="addSelectedShoppingItems"
          >{{ addingShoppingList ? t('pantry.shoppingListAdding') : t('pantry.addMissingToShoppingList') }}</button>
        </div>
        <p v-if="selectedShoppingList.length === 0" class="suggestion-empty">{{ t('pantry.noMissingIngredientsForSelectedMeals') }}</p>
        <ul v-else class="weekly-shopping-items">
          <li v-for="item in selectedShoppingList" :key="item.name + '-' + item.unit">
            <span>{{ item.name }}</span><strong>{{ item.quantity }} {{ item.unit }}</strong>
          </li>
        </ul>
        <small>{{ t('pantry.shoppingListBasedOnCurrentStock') }}</small>
      </div>
      </div>
    </section>

    <!-- Global Toast Alert -->
    <div
      v-if="toastMessage"
      class="toast-notification glass-panel"
      role="status"
      aria-live="polite"
    >
      <Sparkles :size="18" class="text-primary" />
      <span>{{ toastMessage }}</span>
    </div>

    <!-- Top KPI Cards -->
    <PantryKpiCards
      :total-items="pantryStore.totalItemsCount"
      :low-stock-count="pantryStore.lowStockCount"
      :expiring-count="pantryStore.expiringCount"
      :cookable-count="pantryStore.cookableCount"
      @filter-low-stock="onFilterLowStock"
      @filter-expiring="onFilterExpiring"
      @go-recipes-cookable="onGoRecipesCookable"
    />

    <!-- Main Navigation Tabs -->
    <div class="main-tabs-bar" role="tablist" :aria-label="t('pantry.view.sections')">
      <button
        type="button"
        :class="['tab-nav-btn', { active: activeTab === 'inventory' }]"
        role="tab"
        :aria-selected="activeTab === 'inventory'"
        @click="activeTab = 'inventory'"
      >
        <Package :size="18" />
        <span>{{ t('pantry.view.inventoryTab') }}</span>
        <span class="badge-count">{{ pantryStore.totalItemsCount }}</span>
      </button>

      <button
        type="button"
        :class="['tab-nav-btn', { active: activeTab === 'recipes' }]"
        role="tab"
        :aria-selected="activeTab === 'recipes'"
        @click="activeTab = 'recipes'"
      >
        <ChefHat :size="18" />
        <span>{{ t('pantry.view.recipesTab') }}</span>
        <span
          class="badge-count"
          data-testid="pantry-recipe-count"
          :aria-label="pantryStore.recipesCatalogCountLoading ? t('pantry.view.recipeCountLoading') : t('pantry.view.recipeCount', { count: pantryStore.recipesCatalogTotal })"
          :aria-busy="pantryStore.recipesCatalogCountLoading"
        >{{ pantryStore.recipesCatalogCountLoading ? '…' : pantryStore.recipesCatalogTotal }}</span>
        <span v-if="pantryStore.cookableCount > 0" class="badge-cookable">
          {{ pantryStore.cookableCount }} {{ t('pantry.view.cookableRecipes') }}
        </span>
      </button>

      <button
        type="button"
        :class="['tab-nav-btn', { active: activeTab === 'calendar' }]"
        role="tab"
        :aria-selected="activeTab === 'calendar'"
        @click="activeTab = 'calendar'"
      >
        <Calendar :size="18" />
        <span>{{ t('pantry.view.mealCalendarTab') }}</span>
      </button>

    </div>

    <div v-if="activeTab === 'inventory' || activeTab === 'calendar'" class="household-import-toolbar">
      <button
        v-if="activeTab === 'inventory'"
        type="button"
        class="household-import-open-button"
        data-testid="pantry-json-import-open"
        @click="openHouseholdJsonImport('pantry')"
      >
        <Upload :size="17" />
        <span>{{ t('pantry.view.householdImport.openPantryButton') }}</span>
      </button>
      <button
        v-else
        type="button"
        class="household-import-open-button"
        data-testid="meals-json-import-open"
        @click="openHouseholdJsonImport('meals')"
      >
        <Upload :size="17" />
        <span>{{ t('pantry.view.householdImport.openMealsButton') }}</span>
      </button>
    </div>

    <!-- Active Tab Component -->
    <section class="tab-body">
      <!-- 1. Inventory -->
      <PantryInventoryTab
        v-if="activeTab === 'inventory'"
        :items="visibleInventoryItems"
        :items-total="visibleInventoryTotal"
        :items-page="visibleInventoryPage"
        :items-page-size="visibleInventoryPageSize"
        :filters="inventoryFilters"
        :quick-filter-label="quickFilterLabel"
        :loading="pantryStore.loading"
        @add-item="openAddItem"
        @edit-item="openEditItem"
        @delete-item="handleDeleteItem"
        @adjust-qty="handleAdjustQty"
        @set-qty="handleSetQty"
        @toast="showToast"
        @filter-change="onInventoryFiltersChange"
        @clear-quick-filter="onClearInventoryQuickFilter"
        @page-change="onInventoryPageChange"
        @page-size-change="onInventoryPageSizeChange"
      />

      <!-- 2. Recipes -->
      <PantryRecipeTab
        v-else-if="activeTab === 'recipes'"
        :recipes="pantryStore.recipes"
        :cookable-results="pantryStore.cookableRecipes"
        :recipes-total="pantryStore.recipesTotal"
        :recipes-catalog-total="pantryStore.recipesCatalogTotal"
        :recipes-page="pantryStore.recipesPage"
        :recipes-page-size="pantryStore.recipesPageSize"
        :filters="recipeFilters"
        :loading="pantryStore.loading"
        :selection-reset-key="recipeSelectionResetKey"
        @add-recipe="openAddRecipe"
        @edit-recipe="openEditRecipe"
        @delete-recipe="handleDeleteRecipe"
        @delete-recipes="handleDeleteRecipes"
        @schedule-recipe="handleScheduleRecipe"
        @import-recipes="handleImportRecipes"
        @filter-change="onRecipeFiltersChange"
        @page-change="onRecipePageChange"
        @page-size-change="onRecipePageSizeChange"
      />

      <!-- 3. Meal Calendar -->
      <PantryMealCalendarTab
        v-else-if="activeTab === 'calendar'"
        :meal-plans="pantryStore.mealPlans"
        :loading="pantryStore.loading"
        @add-meal-plan="openAddMealPlan"
        @consume-meal="openMealConsumeConfirmation"
        @delete-meal="handleDeleteMeal"
        @view-meal="openMealPlanDetails"
      />

    </section>

    <!-- Modals -->
    <PantryItemModal
      :is-open="isItemModalOpen"
      :item-to-edit="itemToEdit"
      @close="isItemModalOpen = false"
      @save="handleSaveItem"
    />

    <RecipeModal
      :is-open="isRecipeModalOpen"
      :recipe-to-edit="recipeToEdit"
      @close="isRecipeModalOpen = false"
      @save="handleSaveRecipe"
    />

    <MealPlanModal
      :is-open="isMealModalOpen"
      :recipes="pantryStore.recipes"
      :initial-date="initialMealDate"
      :initial-meal-type="initialMealType"
      :initial-recipe-id="initialRecipeId"
      :meal-plan-to-edit="mealPlanToEdit"
      @close="closeMealPlanModal"
      @save="handleSaveMealPlan"
    />

    <MealPlanViewModal
      :is-open="isMealDetailsOpen"
      :meal-plan="selectedMealPlan"
      :recipe="selectedMealRecipe"
      :loading="mealRecipeLoading"
      :error="mealRecipeError"
      @close="closeMealPlanDetails"
      @cook="startMealRecipeCooking"
      @edit="editSelectedMealPlan"
    />

    <RecipeCookModal
      :is-open="isMealCookingOpen"
      :recipe="selectedMealRecipe"
      :initial-portions="selectedMealPlan?.persons_count"
      @close="closeMealRecipeCooking"
    />

    <MealConsumeConfirmModal
      :is-open="isMealConsumeOpen"
      :meal-plan="mealToConsume"
      :recipe="mealConsumeRecipe"
      :loading="mealConsumeLoading"
      :error="mealConsumeError"
      :processing="mealConsumeProcessing"
      @cancel="closeMealConsumeConfirmation"
      @confirm="confirmMealConsumption"
      @retry="retryMealConsumeRecipe"
    />

    <HouseholdJsonImportModal
      :is-open="isHouseholdJsonImportOpen"
      :mode="householdJsonImportMode"
      @close="isHouseholdJsonImportOpen = false"
      @import="handleHouseholdJsonImport"
    />
  </main>
</template>

<style scoped>
.household-import-toolbar { display: flex; justify-content: flex-end; align-items: center; margin-top: -8px; }
.household-import-open-button { display: inline-flex; align-items: center; justify-content: center; gap: 8px; min-height: 42px; padding: 9px 14px; border: 1px solid var(--border-card); border-radius: var(--radius-md); background: var(--bg-surface-hover); color: var(--text-main); font: inherit; font-size: 13px; font-weight: 650; cursor: pointer; }
.household-import-open-button:hover { border-color: var(--primary); background: var(--bg-surface); }
.household-import-open-button:focus-visible { outline: 2px solid var(--primary); outline-offset: 2px; }
.meal-suggestions-actions { display: flex; align-items: flex-end; justify-content: flex-end; flex-wrap: wrap; gap: 8px; }
.meal-suggestions-date, .meal-suggestions-persons, .meal-suggestions-days { display: grid; gap: 4px; min-width: 130px; color: var(--text-muted); font-size: 11px; font-weight: 650; }
.meal-suggestions-date input, .meal-suggestions-persons input, .meal-suggestions-days select { width: 100%; min-height: 42px; padding: 8px 10px; border: 1px solid var(--border-card); border-radius: var(--radius-md); background: var(--bg-surface-hover); color: var(--text-main); font: inherit; font-size: 14px; }
.meal-suggestions-date input:focus-visible, .meal-suggestions-persons input:focus-visible, .meal-suggestions-days select:focus-visible { outline: 2px solid var(--primary); outline-offset: 2px; }
.meal-suggestions-trigger, .meal-suggestion-action {
  display: inline-flex; align-items: center; justify-content: center; gap: 7px;
  min-height: 38px; padding: 8px 12px; border: 1px solid var(--border-card);
  border-radius: var(--radius-md); background: var(--bg-surface-hover);
  color: var(--text-main); font-size: 12px; font-weight: 650; cursor: pointer;
}
.meal-suggestions-trigger:disabled, .meal-suggestion-action:disabled { opacity: .55; cursor: wait; }
.meal-suggestions-panel { margin: 0 0 18px; padding: 16px; }
.meal-suggestions-heading { display: flex; justify-content: space-between; gap: 12px; align-items: center; }
.meal-suggestions-heading h2 { margin: 0; font-size: 16px; }
.meal-suggestions-heading p { margin: 4px 0 0; color: var(--text-muted); font-size: 12px; }
.meal-suggestions-heading-actions { display: flex; align-items: center; justify-content: flex-end; gap: 8px; flex: 0 0 auto; }
.meal-suggestions-count { display: inline-flex; align-items: center; justify-content: center; min-width: 28px; min-height: 28px; padding: 0 7px; border-radius: 999px; background: var(--bg-surface-hover); color: var(--text-main); font-size: 12px; font-weight: 700; }
.meal-suggestions-dismiss { display: inline-flex; align-items: center; justify-content: center; width: 36px; height: 36px; border: 1px solid var(--border-card); border-radius: var(--radius-md); background: transparent; color: var(--text-muted); font-size: 22px; line-height: 1; cursor: pointer; }
.meal-suggestions-dismiss:hover { color: var(--text-main); border-color: var(--primary); }
.meal-suggestions-content { margin-top: 12px; }
.meal-suggestion-list { display: grid; gap: 9px; margin-top: 12px; }
.meal-suggestion-row { display: flex; justify-content: flex-start; align-items: center; gap: 12px; padding: 10px 0; border-top: 1px solid var(--border-card); }
.meal-suggestion-select { display: flex; align-items: center; min-height: 40px; cursor: pointer; }
.meal-suggestion-select input { width: 20px; height: 20px; accent-color: var(--primary); }
.weekly-selection-controls { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 12px; }
.weekly-plan-actions { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 10px; padding-top: 12px; margin-top: 12px; border-top: 1px solid var(--border-card); }
.weekly-plan-actions > span { color: var(--text-muted); font-size: 12px; }
.suggested-shopping-heading { display: flex; justify-content: space-between; align-items: center; flex-wrap: wrap; gap: 10px; }
.weekly-shopping-items { list-style: none; padding: 0; margin: 0; display: grid; gap: 6px; }
.weekly-shopping-items li { display: flex; justify-content: space-between; gap: 12px; padding: 7px 0; border-bottom: 1px solid var(--border-card); font-size: 12px; }
.weekly-shopping-items li strong { white-space: nowrap; }
.meal-suggestion-main { display: flex; flex-direction: column; gap: 3px; min-width: 0; }
.meal-suggestion-main strong { color: var(--text-main); font-size: 13px; }
.meal-suggestion-main span, .meal-suggestion-main small, .suggested-shopping-list span { color: var(--text-muted); font-size: 11px; }
.suggestion-ready { color: var(--color-success, #16a34a) !important; }
.suggestion-missing { color: var(--color-warning, #d97706) !important; }
.suggested-shopping-list { display: flex; flex-direction: column; gap: 5px; border-top: 1px solid var(--border-card); margin-top: 12px; padding-top: 12px; }
.suggested-shopping-list strong { font-size: 12px; }
.suggestion-empty { color: var(--text-muted); font-size: 12px; }
@media (max-width: 620px) {
  .meal-suggestion-row { align-items: flex-start; flex-direction: column; }
  .household-import-toolbar { width: 100%; margin-top: -4px; }
  .household-import-open-button { width: 100%; min-height: 46px; }
  .meal-suggestions-actions { width: 100%; min-width: 0; display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); align-items: end; }
  .meal-suggestions-date { grid-column: 1 / -1; min-width: 0; }
  .meal-suggestions-persons { min-width: 0; }
  .meal-suggestions-trigger { width: 100%; min-width: 0; min-height: 44px; white-space: normal; overflow-wrap: anywhere; line-height: 1.2; }
  .meal-suggestions-heading { align-items: flex-start; }
  .meal-suggestions-heading-actions { flex-wrap: wrap; }
  .meal-suggestions-heading-actions .meal-suggestion-action { min-height: 36px; }
  .meal-suggestions-date input, .meal-suggestions-persons input { min-height: 44px; }
  .suggested-shopping-heading { align-items: stretch; }
  .suggested-shopping-heading .meal-suggestion-action { width: 100%; }
}

.pantry-view-container {
  width: 100%;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: var(--space-5, 20px);
  padding: var(--space-6, 24px);
  max-width: 1400px;
  margin: 0 auto;
  width: 100%;
}

.pantry-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.page-title {
  font-size: 1.75rem;
  font-weight: 700;
  color: var(--text-main, #f8fafc);
  margin: 0 0 6px 0;
  letter-spacing: -0.02em;
}

.page-subtitle {
  font-size: 0.95rem;
  color: var(--text-muted, #94a3b8);
  margin: 0;
  line-height: 1.5;
}

.toast-notification {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  padding: 12px 18px;
  border-radius: var(--radius-md, 12px);
  background: rgba(30, 41, 59, 0.9);
  border: 1px solid var(--primary, #3b82f6);
  color: var(--text-main, #f8fafc);
  font-size: 0.9rem;
  box-shadow: 0 10px 25px rgba(0, 0, 0, 0.3);
  animation: slideInDown 0.25s ease;
}

@keyframes slideInDown {
  from {
    transform: translateY(-8px);
    opacity: 0;
  }
  to {
    transform: translateY(0);
    opacity: 1;
  }
}

.main-tabs-bar {
  display: flex;
  gap: 10px;
  border-bottom: 1px solid var(--border-color, rgba(255, 255, 255, 0.08));
  padding-bottom: 2px;
  overflow-x: auto;
  scrollbar-width: thin;
}

.tab-nav-btn {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  height: 44px;
  padding: 0 18px;
  border-radius: 10px 10px 0 0;
  background: transparent;
  border: none;
  border-bottom: 2px solid transparent;
  color: var(--text-muted, #94a3b8);
  font-size: 0.92rem;
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
  transition: all 0.2s ease;
}

.tab-nav-btn:hover {
  color: var(--text-main, #f8fafc);
  background: rgba(255, 255, 255, 0.03);
}

.tab-nav-btn.active {
  color: var(--primary, #3b82f6);
  font-weight: 600;
  border-bottom-color: var(--primary, #3b82f6);
  background: rgba(59, 130, 246, 0.06);
}

.badge-count {
  font-size: 0.75rem;
  padding: 2px 6px;
  border-radius: 10px;
  background: rgba(255, 255, 255, 0.1);
  color: var(--text-main, #f8fafc);
}

.badge-cookable {
  font-size: 0.72rem;
  padding: 2px 6px;
  border-radius: 10px;
  background: rgba(16, 185, 129, 0.2);
  color: var(--success, #10b981);
  font-weight: 600;
}

.tab-body {
  margin-top: var(--space-2, 8px);
}

@media (max-width: 768px) {
  .pantry-view-container {
    padding: var(--space-4, 16px);
  }
  .pantry-header {
    flex-direction: column;
    align-items: stretch;
    gap: 14px;
  }
  .pantry-header > div:first-child,
  .meal-suggestions-actions { width: 100%; min-width: 0; }
  .meal-suggestions-actions { justify-content: stretch; }
  .page-title {
    font-size: 1.4rem;
    overflow-wrap: anywhere;
  }

  .main-tabs-bar {
    max-width: 100%;
    overscroll-behavior-x: contain;
    -webkit-overflow-scrolling: touch;
  }

  .tab-nav-btn {
    min-height: 44px;
    flex-shrink: 0;
  }

  .tab-body,
  .pantry-header,
  .pantry-header > div {
    min-width: 0;
  }
}
</style>
