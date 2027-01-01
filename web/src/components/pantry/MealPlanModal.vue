<script setup lang="ts">
import { ref, watch, computed, onMounted, onUnmounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { X, Calendar, AlertCircle } from '@lucide/vue'
import { apiClient } from '../../api/client'
import type { MealPlan, MealType, Recipe, PaginatedResponse } from '../../api/types'
import { useModalScrollLock } from '../../composables/useModalScrollLock'

interface Props {
  isOpen: boolean
  recipes: Recipe[]
  initialDate?: string
  initialMealType?: MealType
  initialRecipeId?: string
  mealPlanToEdit?: MealPlan | null
}

const props = defineProps<Props>()
const { t } = useI18n()
useModalScrollLock(() => props.isOpen)

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'save', payload: Partial<MealPlan>): void
}>()

const planDate = ref('')
const mealType = ref<MealType>('dinner')
const selectedRecipeId = ref<string>('')
const selectedRecipe = ref<Recipe | null>(null)
const recipeSearchQuery = ref('')
const recipeSearchResults = ref<Recipe[]>([])
const recipeResultsVisible = ref(false)
const recipeSearchLoading = ref(false)
const recipeSearchCompleted = ref(false)
const recipeSearchError = ref<string | null>(null)
const customTitle = ref('')
const personsCount = ref<number>(2)
const notes = ref('')
const errorMessage = ref<string | null>(null)
let recipeSearchTimer: ReturnType<typeof setTimeout> | null = null
let recipeSearchRequestId = 0

const mealTypes = computed<{ key: MealType; label: string }[]>(() => [
  { key: 'breakfast', label: '☕ ' + t('pantry.view.mealPlanForm.mealTypes.breakfast') },
  { key: 'lunch', label: '☀️ ' + t('pantry.view.mealPlanForm.mealTypes.lunch') },
  { key: 'dinner', label: '🌙 ' + t('pantry.view.mealPlanForm.mealTypes.dinner') },
  { key: 'snack', label: '🥪 ' + t('pantry.view.mealPlanForm.mealTypes.snack') },
  { key: 'dessert', label: '🍰 ' + t('pantry.view.mealPlanForm.mealTypes.dessert') }
])

function getTodayString(): string {
  const d = new Date()
  const year = d.getFullYear()
  const month = String(d.getMonth() + 1).padStart(2, '0')
  const day = String(d.getDate()).padStart(2, '0')
  return `${year}-${month}-${day}`
}

function clearRecipeSearchState() {
  if (recipeSearchTimer) clearTimeout(recipeSearchTimer)
  recipeSearchTimer = null
  recipeSearchRequestId += 1
  recipeSearchLoading.value = false
  recipeResultsVisible.value = false
  recipeSearchResults.value = []
  recipeSearchCompleted.value = false
  recipeSearchError.value = null
}

function applySelectedRecipe(recipe: Recipe) {
  selectedRecipe.value = recipe
  selectedRecipeId.value = recipe.id
  recipeSearchQuery.value = recipe.title
  recipeResultsVisible.value = false
  recipeSearchResults.value = []
  recipeSearchCompleted.value = false
  recipeSearchError.value = null
  personsCount.value = recipe.portions_base || 2
  customTitle.value = ''
}

async function loadInitialRecipe(id: string) {
  const cached = props.recipes.find(recipe => recipe.id === id)
  if (cached) {
    applySelectedRecipe(cached)
    if (props.mealPlanToEdit?.recipe_id === id) personsCount.value = props.mealPlanToEdit.persons_count
    return
  }
  try {
    const recipe = await apiClient.get<Recipe>(`/api/v1/recipes/${encodeURIComponent(id)}`)
    if (!props.isOpen || selectedRecipeId.value !== id || recipeSearchQuery.value.trim()) return
    applySelectedRecipe(recipe)
    if (props.mealPlanToEdit?.recipe_id === id) personsCount.value = props.mealPlanToEdit.persons_count
  } catch {
    if (!props.isOpen || selectedRecipeId.value !== id) return
    selectedRecipeId.value = ''
    errorMessage.value = t('pantry.view.mealPlanForm.selectedRecipeLoadFailed')
  }
}

watch(recipeSearchQuery, (value, _previous, onCleanup) => {
  const query = value.trim()
  if (recipeSearchTimer) clearTimeout(recipeSearchTimer)
  recipeSearchTimer = null
  recipeSearchRequestId += 1
  const requestId = recipeSearchRequestId
  recipeSearchResults.value = []
  recipeSearchCompleted.value = false
  recipeSearchError.value = null
  recipeResultsVisible.value = false

  if (selectedRecipe.value && query === selectedRecipe.value.title.trim()) {
    recipeSearchLoading.value = false
    return
  }
  if (selectedRecipe.value || selectedRecipeId.value) {
    selectedRecipe.value = null
    selectedRecipeId.value = ''
  }
  if (query.length < 2) {
    recipeSearchLoading.value = false
    return
  }

  const timer = setTimeout(async () => {
    recipeSearchTimer = null
    if (requestId !== recipeSearchRequestId || !props.isOpen) return
    recipeSearchLoading.value = true
    try {
      // Only a single bounded page is returned; the full catalogue is never fetched.
      const response = await apiClient.get<PaginatedResponse<Recipe>>('/api/v1/recipes', {
        page: 1,
        page_size: 10,
        q: query
      })
      if (requestId !== recipeSearchRequestId || !props.isOpen) return
      recipeSearchResults.value = response?.items ?? []
      recipeSearchCompleted.value = true
      recipeResultsVisible.value = true
    } catch {
      if (requestId === recipeSearchRequestId) recipeSearchError.value = t('pantry.view.mealPlanForm.recipeSearchFailed')
    } finally {
      if (requestId === recipeSearchRequestId) recipeSearchLoading.value = false
    }
  }, 250)
  recipeSearchTimer = timer
  onCleanup(() => {
    if (recipeSearchTimer === timer) {
      clearTimeout(timer)
      recipeSearchTimer = null
    }
  })
})

function selectRecipe(recipe: Recipe) {
  applySelectedRecipe(recipe)
}

function clearSelectedRecipe() {
  selectedRecipe.value = null
  selectedRecipeId.value = ''
  recipeSearchQuery.value = ''
  recipeSearchResults.value = []
  recipeResultsVisible.value = false
  recipeSearchCompleted.value = false
  recipeSearchError.value = null
  customTitle.value = ''
  personsCount.value = 2
}

function hideRecipeResults() {
  recipeResultsVisible.value = false
}

watch(() => [props.isOpen, props.mealPlanToEdit?.id] as const, ([val]) => {
  if (val) {
    errorMessage.value = null
    clearRecipeSearchState()
    const editing = props.mealPlanToEdit
    planDate.value = editing?.plan_date || props.initialDate || getTodayString()
    mealType.value = editing?.meal_type || props.initialMealType || 'dinner'
    selectedRecipeId.value = editing?.recipe_id || ''
    selectedRecipe.value = null
    recipeSearchQuery.value = ''
    customTitle.value = editing?.custom_title || ''
    personsCount.value = editing?.persons_count || 2
    notes.value = editing?.notes || ''

    if (editing?.recipe) {
      applySelectedRecipe(editing.recipe)
      personsCount.value = editing.persons_count
    } else if (editing?.recipe_id || props.initialRecipeId) {
      const recipeId = editing?.recipe_id || props.initialRecipeId
      if (recipeId) {
        selectedRecipeId.value = recipeId
        void loadInitialRecipe(recipeId)
      }
    }
  } else {
    clearRecipeSearchState()
    selectedRecipeId.value = ''
    selectedRecipe.value = null
    recipeSearchQuery.value = ''
  }
}, { immediate: true })

function onKeyDown(e: KeyboardEvent) {
  if (e.key === 'Escape' && props.isOpen) emit('close')
}
onMounted(() => window.addEventListener('keydown', onKeyDown))
onUnmounted(() => {
  window.removeEventListener('keydown', onKeyDown)
  clearRecipeSearchState()
})

function handleSubmit() {
  if (!planDate.value) {
    errorMessage.value = t('pantry.view.mealPlanForm.dateRequired')
    return
  }
  if (!selectedRecipeId.value && !customTitle.value.trim()) {
    errorMessage.value = t('pantry.view.mealPlanForm.recipeOrTitleRequired')
    return
  }
  if (!Number.isFinite(Number(personsCount.value)) || personsCount.value < 1 || personsCount.value > 100) {
    errorMessage.value = t('pantry.view.mealPlanForm.personsRange')
    return
  }
  emit('save', {
    plan_date: planDate.value,
    meal_type: mealType.value,
    recipe_id: selectedRecipeId.value || undefined,
    custom_title: customTitle.value.trim() || undefined,
    persons_count: Number(personsCount.value),
    notes: notes.value.trim() || undefined
  })
  emit('close')
}
</script>

<template>
  <Teleport to="body">
    <div
      v-if="isOpen"
      class="modal-backdrop"
      @click="emit('close')"
    >
      <div
        class="modal-dialog glass-panel"
        role="dialog"
        aria-modal="true"
        aria-labelledby="meal-plan-title"
        @click.stop
      >
        <div class="modal-header">
          <h2 id="meal-plan-title" class="modal-title">
            {{ props.mealPlanToEdit ? t('pantry.view.mealPlanForm.editTitle') : t('pantry.view.mealPlanForm.title') }}
          </h2>
          <button
            type="button"
            class="icon-btn"
            :aria-label="t('pantry.view.mealPlanForm.close')"
            @click="emit('close')"
          >
            <X :size="20" />
          </button>
        </div>

        <form class="modal-body" data-modal-scrollable @submit.prevent="handleSubmit">
          <div v-if="errorMessage" class="error-banner" role="alert">
            <AlertCircle :size="18" />
            <span>{{ errorMessage }}</span>
          </div>

          <!-- Date & Meal Type -->
          <div class="form-row">
            <div class="form-group">
              <label for="meal-date" class="form-label">{{ t('pantry.view.mealPlanForm.date') }} *</label>
              <input
                id="meal-date"
                v-model="planDate"
                type="date"
                class="form-control"
                required
              />
            </div>

            <div class="form-group">
              <label for="meal-type" class="form-label">{{ t('pantry.view.mealPlanForm.mealType') }}</label>
              <select id="meal-type" v-model="mealType" class="form-control">
                <option v-for="m in mealTypes" :key="m.key" :value="m.key">
                  {{ m.label }}
                </option>
              </select>
            </div>
          </div>

          <!-- Search recipes lazily instead of binding a full catalogue. -->
          <div class="form-group">
            <label for="meal-recipe-search" class="form-label">{{ t('pantry.view.mealPlanForm.selectRecipe') }}</label>
            <div class="recipe-autocomplete">
              <input id="meal-recipe-search" v-model="recipeSearchQuery" data-testid="recipe-search-input"
                type="search" class="form-control" role="combobox" aria-autocomplete="list"
                aria-controls="meal-recipe-results" :aria-expanded="recipeResultsVisible"
                :placeholder="t('pantry.view.mealPlanForm.recipeSearchPlaceholder')"
                @focus="recipeResultsVisible = recipeSearchResults.length > 0"
                @keydown.esc.stop.prevent="hideRecipeResults" />
              <div v-if="recipeResultsVisible && recipeSearchResults.length > 0" id="meal-recipe-results"
                class="recipe-results" role="listbox" data-testid="recipe-search-results">
                <button v-for="r in recipeSearchResults" :key="r.id" type="button" class="recipe-option"
                  role="option" :aria-selected="selectedRecipeId === r.id" data-testid="recipe-search-option"
                  @mousedown.prevent @click="selectRecipe(r)">
                  <span>{{ r.title }}</span>
                  <small>{{ t('pantry.view.mealPlanForm.recipeBasePeople', { count: r.portions_base }) }}</small>
                </button>
              </div>
              <p v-if="recipeSearchLoading" class="recipe-search-message" role="status">{{ t('pantry.view.mealPlanForm.searchingRecipes') }}</p>
              <p v-else-if="recipeSearchError" class="recipe-search-message recipe-search-error" role="alert">{{ recipeSearchError }}</p>
              <p v-else-if="recipeSearchCompleted && recipeSearchResults.length === 0" class="recipe-search-message">{{ t('pantry.view.mealPlanForm.noRecipeResults') }}</p>
              <div v-if="selectedRecipe" class="recipe-selection" data-testid="selected-recipe">
                <span>{{ selectedRecipe.title }} · {{ t('pantry.view.mealPlanForm.recipeBasePeople', { count: selectedRecipe.portions_base }) }}</span>
                <button type="button" class="recipe-selection-clear" @click="clearSelectedRecipe">{{ t('pantry.view.mealPlanForm.removeRecipe') }}</button>
              </div>
              <span class="help-text">{{ t('pantry.view.mealPlanForm.searchHint') }}</span>
            </div>
          </div>

          <!-- Custom Title (if not using recipe or override) -->
          <div v-if="!selectedRecipeId" class="form-group">
            <label for="custom-title" class="form-label">{{ t('pantry.view.mealPlanForm.customTitle') }} *</label>
            <input
              id="custom-title"
              v-model="customTitle"
              type="text"
              class="form-control"
              :placeholder="t('pantry.view.mealPlanForm.customTitlePlaceholder')"
            />
          </div>

          <!-- Persons Count -->
          <div class="form-group">
            <label for="persons-count" class="form-label">{{ t('pantry.view.mealPlanForm.persons') }} *</label>
            <div class="persons-selector">
              <input
                id="persons-count"
                v-model.number="personsCount"
                type="number"
                min="1"
                max="100"
                class="form-control count-input"
                required
              />
              <div class="quick-persons">
                <button
                  v-for="p in [1, 2, 4, 6]"
                  :key="p"
                  type="button"
                  :class="['pill-btn', { active: personsCount === p }]"
                  @click="personsCount = p"
                >
                  {{ p }} {{ t('pantry.view.mealPlanForm.personShort') }}
                </button>
              </div>
            </div>
          </div>

          <!-- Notes -->
          <div class="form-group">
            <label for="meal-notes" class="form-label">{{ t('pantry.view.mealPlanForm.notes') }}</label>
            <input
              id="meal-notes"
              v-model="notes"
              type="text"
              class="form-control"
              :placeholder="t('pantry.view.mealPlanForm.notesPlaceholder')"
            />
          </div>

          <div class="modal-footer">
            <button
              type="button"
              class="btn btn-secondary"
              @click="emit('close')"
            >
              {{ t('pantry.view.mealPlanForm.cancel') }}
            </button>
            <button
              type="submit"
              class="btn btn-primary"
            >
              <Calendar :size="18" />
              <span>{{ props.mealPlanToEdit ? t('pantry.view.mealPlanForm.saveChanges') : t('pantry.view.mealPlanForm.planMeal') }}</span>
            </button>
          </div>
        </form>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.modal-backdrop {
  position: fixed;
  inset: 0;
  background: rgba(0, 0, 0, 0.65);
  backdrop-filter: blur(8px);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: 1090;
  padding: var(--space-4, 16px);
  overscroll-behavior: contain;
}

.modal-dialog {
  width: 100%;
  max-width: 540px;
  max-height: min(90dvh, 900px);
  display: flex;
  flex-direction: column;
  min-height: 0;
  background: var(--surface-card, #1e293b);
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.1));
  border-radius: var(--radius-xl, 20px);
  box-shadow: 0 20px 40px rgba(0, 0, 0, 0.4);
  overflow: hidden;
}

.modal-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: var(--space-4, 16px) var(--space-6, 24px);
  border-bottom: 1px solid var(--border-color, rgba(255, 255, 255, 0.08));
  flex: 0 0 auto;
}

.modal-title {
  font-size: 1.15rem;
  font-weight: 600;
  color: var(--text-main, #f8fafc);
  margin: 0;
}

.modal-body {
  padding: var(--space-6, 24px);
  display: flex;
  flex-direction: column;
  gap: var(--space-4, 16px);
  flex: 1 1 auto;
  min-height: 0;
  overflow-y: auto;
  overscroll-behavior: contain;
  -webkit-overflow-scrolling: touch;
}

.form-group {
  display: flex;
  flex-direction: column;
  gap: 6px;
  flex: 1;
}

.form-row {
  display: flex;
  gap: var(--space-3, 12px);
}

.form-label {
  font-size: 0.85rem;
  font-weight: 500;
  color: var(--text-muted, #94a3b8);
}

.help-text {
  font-size: 0.78rem;
  color: var(--primary, #3b82f6);
  line-height: 1.4;
  margin-top: 2px;
}

.form-control {
  height: 44px;
  padding: 0 14px;
  border-radius: var(--radius-md, 10px);
  background: rgba(255, 255, 255, 0.04);
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.12));
  color: var(--text-main, #f8fafc);
  font-size: 0.95rem;
}
.form-control:focus {
  outline: none;
  border-color: var(--primary, #3b82f6);
  box-shadow: 0 0 0 2px rgba(59, 130, 246, 0.25);
}

select.form-control {
  color-scheme: dark;
}
select.form-control option {
  background-color: #1e293b !important;
  color: #f8fafc !important;
}

.recipe-autocomplete { display: flex; flex-direction: column; gap: 7px; min-width: 0; }
.recipe-results { display: grid; gap: 4px; max-height: 220px; overflow-y: auto; padding: 6px; border: 1px solid var(--border-color, rgba(255,255,255,.12)); border-radius: var(--radius-md, 10px); background: var(--surface-card, #1e293b); overscroll-behavior: contain; }
.recipe-option { display: flex; flex-direction: column; align-items: flex-start; gap: 3px; width: 100%; min-width: 0; padding: 9px 11px; border: 1px solid transparent; border-radius: 8px; background: transparent; color: var(--text-main, #f8fafc); text-align: left; font: inherit; cursor: pointer; }
.recipe-option:hover, .recipe-option:focus-visible { background: rgba(59,130,246,.12); border-color: rgba(59,130,246,.3); outline: none; }
.recipe-option span { overflow-wrap: anywhere; font-size: .9rem; font-weight: 600; }
.recipe-option small { color: var(--text-muted, #94a3b8); font-size: .75rem; }
.recipe-search-message { margin: 0; color: var(--text-muted, #94a3b8); font-size: .78rem; }
.recipe-search-error { color: var(--danger, #ef4444); }
.recipe-selection { display: flex; align-items: center; justify-content: space-between; gap: 10px; min-width: 0; padding: 9px 11px; border: 1px solid rgba(59,130,246,.35); border-radius: 9px; background: rgba(59,130,246,.09); color: var(--text-main, #f8fafc); font-size: .84rem; }
.recipe-selection span { min-width: 0; overflow-wrap: anywhere; }
.recipe-selection-clear { flex: 0 0 auto; min-height: 34px; padding: 5px 9px; border: 1px solid var(--border-color, rgba(255,255,255,.15)); border-radius: 8px; background: transparent; color: var(--text-muted, #94a3b8); font: inherit; font-size: .78rem; cursor: pointer; }

.persons-selector {
  display: flex;
  align-items: center;
  gap: 12px;
}

.count-input {
  width: 90px;
}

.quick-persons {
  display: flex;
  gap: 6px;
}

.pill-btn {
  padding: 6px 12px;
  border-radius: 20px;
  font-size: 0.82rem;
  background: rgba(255, 255, 255, 0.05);
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.12));
  color: var(--text-muted, #94a3b8);
  cursor: pointer;
  transition: all 0.2s ease;
}
.pill-btn:hover {
  background: rgba(255, 255, 255, 0.1);
  color: var(--text-main, #f8fafc);
}
.pill-btn.active {
  background: var(--primary, #3b82f6);
  border-color: var(--primary, #3b82f6);
  color: #fff;
}

.error-banner {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 14px;
  background: rgba(239, 68, 68, 0.15);
  border: 1px solid var(--danger, #ef4444);
  border-radius: var(--radius-md, 8px);
  color: var(--danger, #ef4444);
  font-size: 0.85rem;
}

.modal-footer {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: var(--space-3, 12px);
  margin-top: var(--space-2, 8px);
}

.btn {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  height: 44px;
  padding: 0 20px;
  border-radius: var(--radius-md, 10px);
  font-size: 0.92rem;
  font-weight: 600;
  cursor: pointer;
  border: none;
}
.btn-secondary {
  background: rgba(255, 255, 255, 0.06);
  color: var(--text-main, #f8fafc);
}
.btn-primary {
  background: var(--primary, #3b82f6);
  color: #fff;
}
.btn-primary:hover {
  background: #2563eb;
}

.icon-btn {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 44px;
  height: 44px;
  background: transparent;
  border: none;
  color: var(--text-muted, #94a3b8);
  border-radius: 50%;
  cursor: pointer;
}

@media (max-width: 500px) {
  .form-row {
    flex-direction: column;
  }
}

/* Mobile meal planner: constrain the sheet and scroll the form independently. */
@media (max-width: 600px) {
  .modal-backdrop { inset: 0 0 calc(66px + env(safe-area-inset-bottom, 0px)); z-index: 1090; align-items: flex-end; padding: max(8px, env(safe-area-inset-top, 0px)) 0 0; overflow: hidden; overscroll-behavior: contain; }
  .modal-dialog { width: 100%; max-width: none; max-height: calc(100dvh - 66px - env(safe-area-inset-top, 0px) - env(safe-area-inset-bottom, 0px)); display: flex; flex-direction: column; min-height: 0; border-radius: 18px 18px 0 0; }
  .modal-header { padding: 12px 14px; gap: 10px; }
  .modal-title { min-width: 0; font-size: 1rem; overflow-wrap: anywhere; }
  .modal-body { min-height: 0; overflow-y: auto; overscroll-behavior: contain; padding: 14px; }
  .form-row, .persons-selector { flex-direction: column; align-items: stretch; }
  .count-input { width: 100%; }
  .quick-persons { flex-wrap: wrap; }
  .pill-btn { min-height: 40px; }
  .modal-footer { position: sticky; bottom: 0; flex-wrap: wrap; padding: 12px 0 max(12px, env(safe-area-inset-bottom)); background: var(--surface-card, #1e293b); }
  .modal-footer > * { flex: 1 1 130px; justify-content: center; }
}

</style>