<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { apiClient } from '../api/client'
import {
  Package,
  ChefHat,
  Calendar,
  Sparkles,
  AlertTriangle
} from '@lucide/vue'
import { usePantryStore } from '../stores/pantry'
import PantryKpiCards from '../components/pantry/PantryKpiCards.vue'
import PantryInventoryTab from '../components/pantry/PantryInventoryTab.vue'
import PantryRecipeTab from '../components/pantry/PantryRecipeTab.vue'
import PantryMealCalendarTab from '../components/pantry/PantryMealCalendarTab.vue'
import PantryItemModal from '../components/pantry/PantryItemModal.vue'
import RecipeModal from '../components/pantry/RecipeModal.vue'
import MealPlanModal from '../components/pantry/MealPlanModal.vue'
import type { PantryItem, Recipe, MealPlan, MealType } from '../api/types'
import type { RecipeImportPayload } from '../utils/recipeImport'

const { t } = useI18n()
const pantryStore = usePantryStore()

type TabKey = 'inventory' | 'recipes' | 'calendar'
const activeTab = ref<TabKey>('inventory')

// Modals
const isItemModalOpen = ref(false)
const itemToEdit = ref<PantryItem | null>(null)

const isRecipeModalOpen = ref(false)
const recipeToEdit = ref<Recipe | null>(null)

const isMealModalOpen = ref(false)
const initialMealDate = ref<string | undefined>()
const initialMealType = ref<MealType | undefined>()
const initialRecipeId = ref<string | undefined>()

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
const suggestionPersonsCount = ref(2)
const suggestionsLoading = ref(false)
const schedulingSuggestionKey = ref<string | null>(null)

function localDateKey(date: Date): string {
  const year = date.getFullYear()
  const month = String(date.getMonth() + 1).padStart(2, '0')
  const day = String(date.getDate()).padStart(2, '0')
  return `${year}-${month}-${day}`
}

async function loadMealSuggestions() {
  const requestedPersons = Number(suggestionPersonsCount.value)
  const persons = Number.isFinite(requestedPersons)
    ? Math.min(20, Math.max(1, Math.trunc(requestedPersons)))
    : 2
  suggestionPersonsCount.value = persons
  suggestionsLoading.value = true
  try {
    mealSuggestions.value = await apiClient.get<MealPlanningSuggestions>(
      '/api/v1/meals/suggestions',
      { start_date: localDateKey(new Date()), days: '7', persons: String(persons) }
    )
  } catch {
    showToast(t('pantry.suggestionsFailed'))
  } finally {
    suggestionsLoading.value = false
  }
}

async function scheduleSuggestion(item: MealSuggestion) {
  const key = `${item.plan_date}:${item.meal_type}:${item.recipe.id}`
  if (schedulingSuggestionKey.value) return
  schedulingSuggestionKey.value = key
  try {
    await pantryStore.createMealPlan({
      plan_date: item.plan_date,
      meal_type: item.meal_type,
      recipe_id: item.recipe.id,
      persons_count: item.persons_count
    })
    await pantryStore.fetchMealPlans()
    showToast(t('pantry.suggestionScheduled'))
    await loadMealSuggestions()
  } catch {
    showToast(t('pantry.suggestionScheduleFailed'))
  } finally {
    schedulingSuggestionKey.value = null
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

onMounted(async () => {
  await Promise.allSettled([
    pantryStore.fetchPantryItems(),
    pantryStore.fetchExpiringItems(),
    pantryStore.fetchLowStockItems(),
    pantryStore.fetchRecipes(),
    pantryStore.fetchCookableRecipes(),
    pantryStore.fetchMealPlans()
  ])
})

// Tab navigation helpers from KPI cards
function onFilterLowStock() {
  activeTab.value = 'inventory'
}
function onFilterExpiring() {
  activeTab.value = 'inventory'
}
function onGoRecipesCookable() {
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
    showToast(t('pantry.view.itemUpdated'))
  } else {
    await pantryStore.createPantryItem(payload)
    showToast(t('pantry.view.itemCreated'))
  }
}

async function handleDeleteItem(id: string) {
  if (window.confirm(t('pantry.view.confirmDeleteItem'))) {
    await pantryStore.deletePantryItem(id)
    showToast(t('pantry.view.itemDeleted'))
  }
}

async function handleSetQty(id: string, quantity: number) {
  try {
    const updated = await pantryStore.updatePantryItem(id, { quantity })
    showToast(t('pantry.view.quantityUpdated', { name: updated.name, quantity: updated.quantity, unit: updated.unit }))
  } catch {
    showToast(t('pantry.view.stockAdjustFailed'))
  }
}
async function handleAdjustQty(id: string, delta: number) {
  try {
    const updated = await pantryStore.adjustQuantity(id, delta)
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

async function handleSaveRecipe(payload: Partial<Recipe>) {
  if (recipeToEdit.value) {
    await pantryStore.updateRecipe(recipeToEdit.value.id, payload)
    showToast(t('pantry.view.recipeUpdated'))
  } else {
    await pantryStore.createRecipe(payload)
    showToast(t('pantry.view.recipeCreated'))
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

function handleScheduleRecipe(recipe: Recipe) {
  initialRecipeId.value = recipe.id
  initialMealDate.value = new Date().toISOString().slice(0, 10)
  initialMealType.value = 'dinner'
  isMealModalOpen.value = true
}

// Meal Planning
function openAddMealPlan(date?: string, mealType?: MealType) {
  initialMealDate.value = date
  initialMealType.value = mealType
  initialRecipeId.value = undefined
  isMealModalOpen.value = true
}

async function handleSaveMealPlan(payload: Partial<MealPlan>) {
  await pantryStore.createMealPlan(payload)
  showToast(t('pantry.view.mealCreated'))
}

async function handleConsumeMeal(id: string) {
  try {
    await pantryStore.consumeMealPlan(id)
    showToast(t('pantry.view.mealConsumed'))
  } catch (err: any) {
    showToast(t('pantry.view.mealConsumeFailed'))
  }
}

async function handleDeleteMeal(id: string) {
  if (window.confirm(t('pantry.view.confirmDeleteMeal'))) {
    await pantryStore.deleteMealPlan(id)
    showToast(t('pantry.view.mealDeleted'))
  }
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

    <section v-if="mealSuggestions" class="meal-suggestions-panel glass-panel" aria-live="polite">
      <div class="meal-suggestions-heading">
        <div>
          <h2>{{ t('pantry.mealSuggestionsTitle') }}</h2>
          <p>{{ t('pantry.mealSuggestionsSubtitle', { days: mealSuggestions.days, persons: mealSuggestions.persons_count }) }}</p>
        </div>
        <span>{{ mealSuggestions.suggestions.length }}</span>
      </div>
      <p v-if="mealSuggestions.suggestions.length === 0" class="suggestion-empty">{{ t('pantry.noMealSuggestions') }}</p>
      <div v-else class="meal-suggestion-list">
        <article v-for="item in mealSuggestions.suggestions" :key="`${item.plan_date}:${item.meal_type}:${item.recipe.id}`" class="meal-suggestion-row">
          <div class="meal-suggestion-main">
            <strong>{{ item.recipe.title }}</strong>
            <span>{{ item.plan_date }} · {{ t(`pantry.view.mealCalendar.mealTypes.${item.meal_type}`) }}</span>
            <span :class="item.is_cookable ? 'suggestion-ready' : 'suggestion-missing'">
              {{ item.is_cookable ? t('pantry.allIngredientsAvailable') : t('pantry.ingredientsAvailable', { percent: Math.round(item.available_percent) }) }}
            </span>
            <small v-if="item.missing_ingredients.length">
              {{ t('pantry.missingIngredients') }}: {{ item.missing_ingredients.map(ingredient => ingredient.name + ' (' + ingredient.quantity + ' ' + ingredient.unit + ')').join(', ') }}
            </small>
            <small v-if="item.expiring_ingredients?.length">
              {{ t('pantry.expiringIngredientsToUse') }}: {{ item.expiring_ingredients.join(', ') }}
            </small>
          </div>
          <button type="button" class="meal-suggestion-action" :disabled="schedulingSuggestionKey !== null" @click="scheduleSuggestion(item)">
            {{ schedulingSuggestionKey === `${item.plan_date}:${item.meal_type}:${item.recipe.id}` ? t('pantry.schedulingSuggestion') : t('pantry.scheduleSuggestion') }}
          </button>
        </article>
      </div>
      <div v-if="mealSuggestions.shopping_list.length" class="suggested-shopping-list">
        <strong>{{ t('pantry.suggestedShoppingList') }}</strong>
        <span>{{ mealSuggestions.shopping_list.map(item => item.name + ' · ' + item.quantity + ' ' + item.unit).join(' · ') }}</span>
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

    <!-- Active Tab Component -->
    <section class="tab-body">
      <!-- 1. Inventory -->
      <PantryInventoryTab
        v-if="activeTab === 'inventory'"
        :items="pantryStore.items"
        :loading="pantryStore.loading"
        @add-item="openAddItem"
        @edit-item="openEditItem"
        @delete-item="handleDeleteItem"
        @adjust-qty="handleAdjustQty"
        @set-qty="handleSetQty"
        @toast="showToast"
      />

      <!-- 2. Recipes -->
      <PantryRecipeTab
        v-else-if="activeTab === 'recipes'"
        :recipes="pantryStore.recipes"
        :cookable-results="pantryStore.cookableRecipes"
        :loading="pantryStore.loading"
        @add-recipe="openAddRecipe"
        @edit-recipe="openEditRecipe"
        @delete-recipe="handleDeleteRecipe"
        @schedule-recipe="handleScheduleRecipe"
        @import-recipes="handleImportRecipes"
      />

      <!-- 3. Meal Calendar -->
      <PantryMealCalendarTab
        v-else-if="activeTab === 'calendar'"
        :meal-plans="pantryStore.mealPlans"
        :loading="pantryStore.loading"
        @add-meal-plan="openAddMealPlan"
        @consume-meal="handleConsumeMeal"
        @delete-meal="handleDeleteMeal"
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
      @close="isMealModalOpen = false"
      @save="handleSaveMealPlan"
    />
  </main>
</template>

<style scoped>
.meal-suggestions-actions { display: flex; align-items: flex-end; justify-content: flex-end; flex-wrap: wrap; gap: 8px; }
.meal-suggestions-persons { display: grid; gap: 4px; min-width: 112px; color: var(--text-muted); font-size: 11px; font-weight: 650; }
.meal-suggestions-persons input { width: 100%; min-height: 42px; padding: 8px 10px; border: 1px solid var(--border-card); border-radius: var(--radius-md); background: var(--bg-surface-hover); color: var(--text-main); font: inherit; font-size: 14px; }
.meal-suggestions-persons input:focus-visible { outline: 2px solid var(--primary); outline-offset: 2px; }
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
.meal-suggestion-list { display: grid; gap: 9px; margin-top: 12px; }
.meal-suggestion-row { display: flex; justify-content: space-between; align-items: center; gap: 12px; padding: 10px 0; border-top: 1px solid var(--border-card); }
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
  .meal-suggestions-actions { width: 100%; display: grid; grid-template-columns: minmax(96px, 0.65fr) minmax(0, 1.35fr); align-items: end; }
  .meal-suggestions-trigger { width: 100%; min-height: 44px; }
  .meal-suggestions-persons input { min-height: 44px; }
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
