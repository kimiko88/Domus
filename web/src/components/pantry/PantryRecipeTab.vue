<script setup lang="ts">
import { ref, computed, watch, onMounted, onBeforeUnmount } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  ChefHat,
  Plus,
  Clock,
  Users,
  CheckCircle2,
  AlertCircle,
  Calendar,
  Edit2,
  Trash2,
  Sparkles,
  Upload,
  Star,
  X
} from '@lucide/vue'
import type { Recipe, RecipeCategory, CookableRecipeResult } from '../../api/types'
import type { RecipeImportPayload } from '../../utils/recipeImport'
import RecipeJsonImportModal from './RecipeJsonImportModal.vue'
import RecipeCookModal from './RecipeCookModal.vue'
import PaginationControls from '../ui/PaginationControls.vue'

interface Props {
  recipes: Recipe[]
  cookableResults: CookableRecipeResult[]
  recipesTotal?: number
  recipesCatalogTotal?: number
  recipesPage?: number
  recipesPageSize?: number
  filters?: {
    category: RecipeCategory | 'all'
    search: string
    excludeAllergens: string[]
    favoriteIds?: string[]
    onlyCookable: boolean
  }
  loading?: boolean
  selectionResetKey?: number
}

const props = defineProps<Props>()
const { t } = useI18n()
const recipesTotal = computed(() => props.recipesTotal ?? props.recipes.length)
const recipeCatalogTotal = computed(() => props.recipesCatalogTotal ?? recipesTotal.value)
const recipesPage = computed(() => props.recipesPage ?? 1)
const recipesPageSize = computed(() => props.recipesPageSize ?? 25)
const isRecipeImportOpen = ref(false)
const existingRecipeTitles = computed(() => props.recipes.map((recipe) => recipe.title))
const favoritesStorageKey = 'domus.pantry.recipe-favorites.v1'
const favoriteRecipeIds = ref<string[]>(props.filters?.favoriteIds ?? [])
const showFavoritesOnly = ref(props.filters?.favoriteIds !== undefined)
const openedRecipe = ref<Recipe | null>(null)
const favoriteCount = computed(() => favoriteRecipeIds.value.length)

onMounted(() => {
  try {
    const stored = JSON.parse(localStorage.getItem(favoritesStorageKey) || '[]') as unknown
    if (Array.isArray(stored)) {
      favoriteRecipeIds.value = [...new Set(stored.filter((id): id is string => typeof id === 'string' && id.length > 0))]
    }
  } catch {
    favoriteRecipeIds.value = []
  }
})

watch(favoriteRecipeIds, (ids) => {
  try { localStorage.setItem(favoritesStorageKey, JSON.stringify(ids)) } catch { /* Storage can be disabled or full. */ }
}, { deep: true })

function isFavorite(recipeId: string): boolean {
  return favoriteRecipeIds.value.includes(recipeId)
}

function toggleFavorite(recipeId: string) {
  favoriteRecipeIds.value = isFavorite(recipeId)
    ? favoriteRecipeIds.value.filter(id => id !== recipeId)
    : [...favoriteRecipeIds.value, recipeId]
}

const emit = defineEmits<{
  (e: 'add-recipe'): void
  (e: 'edit-recipe', recipe: Recipe): void
  (e: 'delete-recipe', id: string): void
  (e: 'delete-recipes', ids: string[]): void
  (e: 'schedule-recipe', recipe: Recipe): void
  (e: 'import-recipes', recipes: RecipeImportPayload[]): void
  (e: 'filter-change', filters: { category: RecipeCategory | 'all'; search: string; excludeAllergens: string[]; favoriteIds?: string[]; onlyCookable: boolean }): void
  (e: 'page-change', page: number): void
  (e: 'page-size-change', pageSize: number): void
}>()

const selectedCategory = ref<RecipeCategory | 'all'>(props.filters?.category ?? 'all')
const onlyCookable = ref(props.filters?.onlyCookable ?? false)
const searchQuery = ref(props.filters?.search ?? '')
const viewMode = ref<'cards' | 'titles'>('cards')
const selectedRecipeIds = ref<string[]>([])
watch(() => props.selectionResetKey, (key, previousKey) => {
  if (key !== previousKey) selectedRecipeIds.value = []
})
const selectedAllergens = ref<string[]>(props.filters?.excludeAllergens ?? [])
const availableAllergens = computed(() => [...new Set(props.recipes.flatMap(recipe => [
  ...(recipe.allergens ?? []),
  ...(recipe.ingredients ?? []).flatMap(ingredient => ingredient.allergens ?? [])
]))].sort((a, b) => a.localeCompare(b)))
const allergenFilterOptions = computed(() => [...new Set([
  ...availableAllergens.value,
  ...selectedAllergens.value
])].sort((a, b) => a.localeCompare(b)))
function toggleAllergenFilter(allergen: string) {
  selectedAllergens.value = selectedAllergens.value.includes(allergen)
    ? selectedAllergens.value.filter(item => item !== allergen)
    : [...selectedAllergens.value, allergen]
}

const hasActiveFilters = computed(() =>
  selectedCategory.value !== 'all' ||
  !!searchQuery.value.trim() ||
  selectedAllergens.value.length > 0 ||
  showFavoritesOnly.value ||
  onlyCookable.value
)

function clearRecipeFilters() {
  selectedCategory.value = 'all'
  searchQuery.value = ''
  selectedAllergens.value = []
  showFavoritesOnly.value = false
  onlyCookable.value = false
  selectedRecipeIds.value = []
}
function toggleRecipeSelection(id: string) {
  selectedRecipeIds.value = selectedRecipeIds.value.includes(id)
    ? selectedRecipeIds.value.filter((selectedId) => selectedId !== id)
    : [...selectedRecipeIds.value, id]
}

function toggleAllFilteredRecipes() {
  const visibleIds = filteredRecipes.value.map((recipe) => recipe.id)
  if (allFilteredSelected.value) {
    const visible = new Set(visibleIds)
    selectedRecipeIds.value = selectedRecipeIds.value.filter((id) => !visible.has(id))
  } else {
    selectedRecipeIds.value = [...new Set([...selectedRecipeIds.value, ...visibleIds])]
  }
}

function deleteSelectedRecipes() {
  if (selectedRecipeIds.value.length === 0) return
  emit('delete-recipes', [...selectedRecipeIds.value])
}

const categories: { key: RecipeCategory | 'all'; label: string }[] = [
  { key: 'all', label: 'Tutte' },
  { key: 'first_course', label: '🍝 Primi' },
  { key: 'main_course', label: '🥩 Secondi' },
  { key: 'side_dish', label: '🥗 Contorni' },
  { key: 'single_dish', label: '🍲 Piatti Unici' },
  { key: 'breakfast', label: '☕ Colazioni' },
  { key: 'dessert', label: '🍰 Dolci' },
  { key: 'snack', label: '🥪 Spuntini' }
]

// Index cookable results by recipe ID
const cookableMap = computed(() => {
  const map = new Map<string, CookableRecipeResult>()
  for (const c of props.cookableResults) {
    if (c.recipe?.id) {
      map.set(c.recipe.id, c)
    }
  }
  return map
})

const filteredRecipes = computed(() => props.recipes.filter((recipe) => {
  if (showFavoritesOnly.value && !isFavorite(recipe.id)) return false
  if (selectedCategory.value !== 'all' && recipe.category !== selectedCategory.value) return false
  const recipeAllergens = [...new Set([
    ...(recipe.allergens ?? []),
    ...(recipe.ingredients ?? []).flatMap(ingredient => ingredient.allergens ?? [])
  ])]
  if (selectedAllergens.value.some(allergen => recipeAllergens.includes(allergen))) return false
  if (searchQuery.value.trim()) {
    const query = searchQuery.value.trim().toLocaleLowerCase()
    const matchesText =
      recipe.title.toLocaleLowerCase().includes(query) ||
      (recipe.description ?? '').toLocaleLowerCase().includes(query) ||
      (recipe.ingredients ?? []).some(ingredient => ingredient.name.toLocaleLowerCase().includes(query)) ||
      (recipe.tags ?? []).some(tag => tag.toLocaleLowerCase().includes(query)) ||
      recipeAllergens.some(allergen => allergen.toLocaleLowerCase().includes(query))
    if (!matchesText) return false
  }
  if (onlyCookable.value) {
    const cookable = cookableMap.value.get(recipe.id)
    if (!cookable?.is_cookable) return false
  }
  return true
}))

let filterTimer: ReturnType<typeof setTimeout> | undefined
watch(
  [selectedCategory, searchQuery, selectedAllergens, showFavoritesOnly, favoriteRecipeIds, onlyCookable],
  () => {
    if (filterTimer) clearTimeout(filterTimer)
    filterTimer = setTimeout(() => {
      emit('filter-change', {
        category: selectedCategory.value,
        search: searchQuery.value.trim(),
        excludeAllergens: [...selectedAllergens.value],
        favoriteIds: showFavoritesOnly.value ? [...favoriteRecipeIds.value] : undefined,
        onlyCookable: onlyCookable.value
      })
    }, 250)
  },
  { deep: true }
)
onBeforeUnmount(() => {
  if (filterTimer) clearTimeout(filterTimer)
})

const allFilteredSelected = computed(() =>
  filteredRecipes.value.length > 0 &&
  filteredRecipes.value.every((recipe) => selectedRecipeIds.value.includes(recipe.id))
)

function getCategoryLabel(cat: RecipeCategory): string {
  switch (cat) {
    case 'first_course':
      return 'Primo Piatto'
    case 'main_course':
      return 'Secondo Piatto'
    case 'side_dish':
      return 'Contorno'
    case 'single_dish':
      return 'Piatto Unico'
    case 'breakfast':
      return 'Colazione'
    case 'dessert':
      return 'Dolce'
    case 'snack':
      return 'Spuntino'
    default:
      return 'Piatto'
  }
}

function parseRecipeSteps(instructions?: string): Array<{ step: number; text: string; time_minutes?: number }> | null {
  if (!instructions || !instructions.trim()) return null
  const trimmed = instructions.trim()
  if (trimmed.startsWith('[') && trimmed.endsWith(']')) {
    try {
      const parsed = JSON.parse(trimmed)
      if (Array.isArray(parsed) && parsed.length > 0) {
        return parsed
      }
    } catch {}
  }
  return null
}
</script>

<template>
  <div class="recipe-tab-content">
    <!-- Toolbar -->
    <div class="toolbar-row">
      <div class="search-box">
        <input
          v-model="searchQuery"
          type="text"
          class="search-input"
          placeholder="Cerca ricette o ingredienti..."
          aria-label="Cerca ricette"
        />
        <button
          v-if="searchQuery"
          type="button"
          class="search-clear-btn"
          :aria-label="t('pantry.view.clearSearch')"
          :title="t('pantry.view.clearSearch')"
          @click="searchQuery = ''"
        ><X :size="16" /></button>
      </div>

      <div class="toolbar-actions" data-testid="recipe-toolbar-actions">
        <!-- Cookable Only Switch -->
        <label class="switch-control" title="Mostra solo le ricette che puoi preparare con gli alimenti attualmente in dispensa">
          <input
            v-model="onlyCookable"
            type="checkbox"
            role="switch"
            :aria-checked="onlyCookable"
          />
          <span class="switch-slider"></span>
          <span class="switch-label">
            <Sparkles :size="16" class="text-success" />
            Cucinabili Subito
          </span>
        </label>

        <button
          type="button"
          class="btn btn-import"
          data-testid="recipe-import-open"
          @click="isRecipeImportOpen = true"
        >
          <Upload :size="18" />
          <span>{{ t('pantry.view.recipeImport.openButton') }}</span>
        </button>
        <button
          type="button"
          class="btn btn-primary"
          @click="emit('add-recipe')"
        >
          <Plus :size="18" />
          <span>Nuova Ricetta</span>
        </button>
      </div>
    </div>

    <div class="recipe-overview">
      <strong data-testid="recipe-total-count">{{ t('pantry.view.recipeCount', { count: recipesTotal }) }}</strong>
      <div class="recipe-overview-actions">
        <button
          type="button"
          class="recipe-favorites-filter"
          data-testid="recipe-favorites-filter"
          :aria-pressed="showFavoritesOnly"
          :class="{ active: showFavoritesOnly }"
          @click="showFavoritesOnly = !showFavoritesOnly"
        ><Star :size="15" /> {{ t('pantry.view.favoritesOnly') }} <span>{{ favoriteCount }}</span></button>
        <button
          v-if="hasActiveFilters"
          type="button"
          class="recipe-clear-filters"
          data-testid="recipe-clear-filters"
          @click="clearRecipeFilters"
        ><X :size="14" /> {{ t('pantry.view.resetFilters') }}</button>
      </div>
      <div class="recipe-view-controls" role="group" :aria-label="t('pantry.view.recipeDisplayMode')">
        <button
          type="button"
          :class="['recipe-view-btn', { active: viewMode === 'cards' }]"
          :aria-pressed="viewMode === 'cards'"
          @click="viewMode = 'cards'"
        >{{ t('pantry.view.recipeCardsView') }}</button>
        <button
          type="button"
          data-testid="recipe-titles-view"
          :class="['recipe-view-btn', { active: viewMode === 'titles' }]"
          :aria-pressed="viewMode === 'titles'"
          @click="viewMode = 'titles'"
        >{{ t('pantry.view.recipeTitlesView') }}</button>
      </div>
    </div>

    <!-- Category Filter Bar -->
    <div class="categories-row" role="tablist" aria-label="Categorie ricette">
      <button
        v-for="cat in categories"
        :key="cat.key"
        type="button"
        :class="['cat-btn', { active: selectedCategory === cat.key }]"
        role="tab"
        :aria-selected="selectedCategory === cat.key"
        @click="selectedCategory = cat.key"
      >
        {{ cat.label }}
      </button>
    </div>

    <div v-if="availableAllergens.length || selectedAllergens.length" class="allergen-filter-bar">
      <span class="allergen-filter-label"><AlertCircle :size="15" /> {{ t('pantry.view.allergenFiltersLabel') }}</span>
      <label v-for="allergen in allergenFilterOptions" :key="allergen" class="allergen-filter-chip" :class="{ active: selectedAllergens.includes(allergen) }">
        <input type="checkbox" :checked="selectedAllergens.includes(allergen)" @change="toggleAllergenFilter(allergen)" />
        <span>{{ allergen }}</span>
      </label>
      <button v-if="selectedAllergens.length" type="button" class="allergen-filter-clear" @click="selectedAllergens = []">{{ t('pantry.view.clearAllergenFilters') }}</button>
    </div>

    <!-- Empty state distinguishes an actually empty catalogue from active filters. -->
    <div v-if="filteredRecipes.length === 0" class="empty-state glass-panel" data-testid="recipe-empty-state">
      <div class="empty-icon">🍳</div>
      <h3 class="empty-title">{{ hasActiveFilters ? t('pantry.view.noRecipesMatchFilters') : t('pantry.view.noRecipesToDisplay') }}</h3>
      <p class="empty-desc">
        {{ onlyCookable
          ? 'Non ci sono ricette con tutti gli ingredienti presenti in casa al 100%.'
          : hasActiveFilters
            ? t('pantry.view.noRecipesMatchFilters')
            : 'Aggiungi le tue ricette preferite per calcolare in automatico le dosi per i tuoi commensali!' }}
      </p>
      <div v-if="recipeCatalogTotal === 0 && !hasActiveFilters" class="empty-import-callout">
        <p>{{ t('pantry.view.recipeImport.emptyImportHint') }}</p>
        <button
          type="button"
          class="btn btn-import empty-import-button"
          data-testid="recipe-import-empty-open"
          @click="isRecipeImportOpen = true"
        >
          <Upload :size="18" />
          <span>{{ t('pantry.view.recipeImport.openButton') }}</span>
        </button>
      </div>
      <button
        v-if="hasActiveFilters"
        type="button"
        class="btn btn-primary"
        data-testid="recipe-reset-filters"
        @click="clearRecipeFilters"
      >
        <span>{{ t('pantry.view.resetFilters') }}</span>
      </button>
      <button
        v-else-if="recipeCatalogTotal === 0"
        type="button"
        class="btn btn-primary"
        @click="emit('add-recipe')"
      >
        <Plus :size="18" />
        <span>Crea Nuova Ricetta</span>
      </button>
    </div>

    <!-- Compact title-only list for bulk selection -->
    <div v-else-if="viewMode === 'titles'" class="recipe-title-list glass-panel" data-testid="recipe-title-list">
      <div class="recipe-title-list-toolbar">
        <label class="recipe-select-all">
          <input type="checkbox" :checked="allFilteredSelected" @change="toggleAllFilteredRecipes" />
          <span>{{ t('pantry.view.selectAllFilteredRecipes') }}</span>
        </label>
        <span class="recipe-selection-count">{{ t('pantry.view.selectedRecipesCount', { count: selectedRecipeIds.length }) }}</span>
        <button
          type="button"
          class="btn btn-danger"
          data-testid="recipe-bulk-delete"
          :disabled="selectedRecipeIds.length === 0"
          @click="deleteSelectedRecipes"
        >{{ t('pantry.view.deleteSelectedRecipes') }}</button>
      </div>
      <div
        v-for="recipe in filteredRecipes"
        :key="recipe.id"
        class="recipe-title-row"
      >
        <input
          type="checkbox"
          :checked="selectedRecipeIds.includes(recipe.id)"
          :aria-label="t('pantry.view.selectRecipe', { title: recipe.title })"
          @change="toggleRecipeSelection(recipe.id)"
        />
        <button type="button" class="recipe-title-list-open" @click="openedRecipe = recipe">{{ recipe.title }}</button>
        <button type="button" class="recipe-favorite-mini" :aria-label="isFavorite(recipe.id) ? t('pantry.view.removeFavorite') : t('pantry.view.addFavorite')" :aria-pressed="isFavorite(recipe.id)" @click="toggleFavorite(recipe.id)"><Star :size="16" :fill="isFavorite(recipe.id) ? 'currentColor' : 'none'" /></button>
      </div>
      <p v-if="filteredRecipes.length === 0" class="recipe-title-empty">{{ t('pantry.view.noRecipesToDisplay') }}</p>
    </div>

    <!-- Recipe Cards Grid -->
    <div v-else class="recipes-grid">
      <div
        v-for="recipe in filteredRecipes"
        :key="recipe.id"
        class="recipe-card glass-panel"
      >
        <div class="card-header">
          <span class="recipe-cat-badge">{{ getCategoryLabel(recipe.category) }}</span>

          <div class="card-tools">
            <button
              type="button"
              class="icon-btn favorite-btn"
              :class="{ active: isFavorite(recipe.id) }"
              :title="isFavorite(recipe.id) ? t('pantry.view.removeFavorite') : t('pantry.view.addFavorite')"
              :aria-label="isFavorite(recipe.id) ? t('pantry.view.removeFavorite') : t('pantry.view.addFavorite')"
              :aria-pressed="isFavorite(recipe.id)"
              @click.stop="toggleFavorite(recipe.id)"
            ><Star :size="17" :fill="isFavorite(recipe.id) ? 'currentColor' : 'none'" /></button>
            <button
              type="button"
              class="icon-btn"
              title="Modifica ricetta"
              aria-label="Modifica ricetta"
              @click="emit('edit-recipe', recipe)"
            >
              <Edit2 :size="15" />
            </button>
            <button
              type="button"
              class="icon-btn delete-btn"
              title="Elimina ricetta"
              aria-label="Elimina ricetta"
              @click="emit('delete-recipe', recipe.id)"
            >
              <Trash2 :size="15" />
            </button>
          </div>
        </div>

        <h3 class="recipe-title"><button type="button" class="recipe-title-open" @click="openedRecipe = recipe">{{ recipe.title }}</button></h3>

        <!-- Meta: Portions and Times -->
        <div class="recipe-meta">
          <span class="meta-item" title="Porzioni calibrate">
            <Users :size="14" />
            {{ recipe.portions_base }} persone (base)
          </span>
          <span v-if="recipe.prep_time_minutes" class="meta-item">
            <Clock :size="14" />
            Prep: {{ recipe.prep_time_minutes }}m
          </span>
          <span v-if="recipe.cook_time_minutes" class="meta-item">
            <Clock :size="14" />
            Cottura: {{ recipe.cook_time_minutes }}m
          </span>
        </div>

        <!-- Cookable Status from Pantry -->
        <div
          v-if="cookableMap.get(recipe.id)"
          :class="[
            'cookable-banner',
            cookableMap.get(recipe.id)!.is_cookable ? 'cookable-ready' : 'cookable-missing'
          ]"
        >
          <div class="cookable-status-line">
            <CheckCircle2
              v-if="cookableMap.get(recipe.id)!.is_cookable"
              :size="16"
              class="text-success"
            />
            <AlertCircle
              v-else
              :size="16"
              class="text-warning"
            />
            <span class="cookable-text">
              {{
                cookableMap.get(recipe.id)!.is_cookable
                  ? 'Ingredienti al 100% in dispensa!'
                  : `Disponibile al ${Math.round(cookableMap.get(recipe.id)!.available_percent)}%`
              }}
            </span>
          </div>

          <div
            v-if="!cookableMap.get(recipe.id)!.is_cookable && cookableMap.get(recipe.id)!.missing_ingredients?.length"
            class="missing-list"
          >
            <span>Manca: </span>
            <span class="missing-items-names">
              {{ cookableMap.get(recipe.id)!.missing_ingredients!.join(', ') }}
            </span>
          </div>
        </div>

        <div v-if="recipe.allergens?.length || recipe.tags?.length" class="recipe-card-metadata">
          <div v-if="recipe.allergens?.length" class="recipe-card-allergens"><AlertCircle :size="13" /><span>{{ recipe.allergens.join(', ') }}</span></div>
          <div v-if="recipe.tags?.length" class="recipe-card-tags"><span v-for="tag in recipe.tags" :key="tag">#{{ tag }}</span></div>
        </div>

        <!-- Ingredients List -->
        <div class="recipe-ingredients-wrap">
          <span class="section-label">Ingredienti dosati:</span>
          <div class="ingredients-chips">
            <span
              v-for="(ing, idx) in recipe.ingredients"
              :key="idx"
              :class="['ingredient-chip', { 'ingredient-chip-allergen': ing.allergens?.length }]"
              :title="ing.allergens?.join(', ')"
            >
              <strong>{{ ing.quantity }} {{ ing.unit }}</strong> {{ ing.name }}
              <span v-if="ing.allergens?.length" class="ingredient-chip-warning"><AlertCircle :size="11" /> {{ ing.allergens.join(', ') }}</span>
            </span>
          </div>
        </div>

        <!-- Preparation Instructions & Steps -->
        <div v-if="recipe.instructions" class="recipe-instructions-wrap">
          <div v-if="parseRecipeSteps(recipe.instructions)" class="steps-timeline" data-testid="recipe-instruction-steps">
            <div
              v-for="st in parseRecipeSteps(recipe.instructions)"
              :key="st.step"
              class="step-timeline-item"
            >
              <span class="step-num-pill">{{ st.step }}</span>
              <div class="step-content">
                <span class="step-text">{{ st.text }}</span>
                <span v-if="st.time_minutes" class="step-time-pill" title="Tempo passaggio">
                  <Clock :size="11" />
                  {{ st.time_minutes }}m
                </span>
              </div>
            </div>
          </div>
          <p v-else class="instructions-snippet">
            {{ recipe.instructions }}
          </p>
        </div>

        <!-- Actions -->
        <div class="recipe-actions">
          <button type="button" class="btn-cook-now" data-testid="recipe-open-cooking-mode" @click="openedRecipe = recipe"><ChefHat :size="16" /><span>{{ t('pantry.view.recipeCooking.open') }}</span></button>
          <button
            type="button"
            class="btn-schedule"
            @click="emit('schedule-recipe', recipe)"
          >
            <Calendar :size="16" />
            <span>Pianifica nel Calendario Pasti</span>
          </button>
        </div>
      </div>
    </div>
  <PaginationControls
    v-if="recipesTotal > 0"
    :page="recipesPage"
    :page-size="recipesPageSize"
    :total="recipesTotal"
    :loading="props.loading"
    @page-change="(page) => emit('page-change', page)"
    @page-size-change="(size) => emit('page-size-change', size)"
  />
  </div>
  <RecipeCookModal :is-open="!!openedRecipe" :recipe="openedRecipe" @close="openedRecipe = null" />
  <RecipeJsonImportModal
    :is-open="isRecipeImportOpen"
    :existing-titles="existingRecipeTitles"
    @close="isRecipeImportOpen = false"
    @import="(recipes) => emit('import-recipes', recipes)"
  />
</template>

<style scoped>
.recipe-tab-content {
  display: flex;
  flex-direction: column;
  gap: var(--space-4, 16px);
}

.toolbar-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-4, 16px);
  flex-wrap: wrap;
}

.search-box {
  background: var(--surface-card, rgba(255, 255, 255, 0.04));
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.1));
  border-radius: var(--radius-md, 12px);
  padding: 0 14px;
  height: 44px;
  flex: 1;
  min-width: 240px;
  display: flex;
  align-items: center;
}

.search-input {
  background: transparent;
  border: none;
  color: var(--text-main, #f8fafc);
  font-size: 0.92rem;
  width: 100%;
}
.search-input:focus {
  outline: none;
}

.search-clear-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex: 0 0 32px;
  width: 32px;
  height: 32px;
  padding: 0;
  border: 0;
  border-radius: 8px;
  background: transparent;
  color: var(--text-muted, #94a3b8);
  cursor: pointer;
}
.search-clear-btn:hover { background: var(--surface-hover, rgba(148, 163, 184, .14)); color: var(--text-main, #f8fafc); }

.toolbar-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  flex-wrap: wrap;
  gap: 8px;
  min-width: 0;
  max-width: 100%;
}

.switch-control {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  cursor: pointer;
  user-select: none;
  font-size: 0.88rem;
  color: var(--text-main, #f8fafc);
}

.switch-control input {
  position: absolute;
  opacity: 0;
  width: 0;
  height: 0;
}

.switch-slider {
  position: relative;
  display: inline-block;
  width: 44px;
  height: 24px;
  background-color: rgba(255, 255, 255, 0.15);
  border-radius: 24px;
  transition: 0.2s;
}

.switch-slider::before {
  position: absolute;
  content: '';
  height: 18px;
  width: 18px;
  left: 3px;
  bottom: 3px;
  background-color: white;
  border-radius: 50%;
  transition: 0.2s;
}

.switch-control input:checked + .switch-slider {
  background-color: var(--success, #10b981);
}

.switch-control input:checked + .switch-slider::before {
  transform: translateX(20px);
}

.switch-label {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-weight: 500;
}

.categories-row {
  display: flex;
  gap: 8px;
  overflow-x: auto;
  padding-bottom: 4px;
}

.cat-btn {
  padding: 6px 14px;
  border-radius: 20px;
  font-size: 0.85rem;
  background: rgba(255, 255, 255, 0.04);
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.1));
  color: var(--text-muted, #94a3b8);
  cursor: pointer;
  white-space: nowrap;
  transition: all 0.2s;
}

.cat-btn:hover {
  background: rgba(255, 255, 255, 0.08);
  color: var(--text-main, #f8fafc);
}

.cat-btn.active {
  background: var(--primary, #3b82f6);
  border-color: var(--primary, #3b82f6);
  color: #fff;
  font-weight: 500;
}

.recipe-overview {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px;
}
.recipe-overview strong { color: var(--text-main, #f8fafc); font-size: .95rem; }
.recipe-overview-actions { display: flex; align-items: center; gap: 8px; }
.recipe-favorites-filter { display:inline-flex; align-items:center; gap:7px; min-height:38px; padding:7px 11px; border:1px solid var(--border-color,rgba(255,255,255,.12)); border-radius:var(--radius-md,10px); background:transparent; color:var(--text-muted,#94a3b8); cursor:pointer; font:inherit; font-size:.84rem; }
.recipe-favorites-filter.active { color:var(--warning,#fbbf24); border-color:rgba(251,191,36,.4); background:rgba(251,191,36,.08); }
.recipe-favorites-filter span { font-variant-numeric:tabular-nums; }
.recipe-clear-filters { display:inline-flex; align-items:center; justify-content:center; gap:5px; min-height:38px; padding:7px 10px; border:1px solid var(--border-color,rgba(255,255,255,.12)); border-radius:var(--radius-md,10px); background:transparent; color:var(--text-muted,#94a3b8); font:inherit; font-size:.82rem; cursor:pointer; }
.recipe-clear-filters:hover { color:var(--text-main,#f8fafc); border-color:var(--primary,#3b82f6); }
.allergen-filter-bar { display:flex; flex-wrap:wrap; align-items:center; gap:7px; padding:9px 11px; border:1px solid var(--border-color,rgba(255,255,255,.1)); border-radius:12px; background:rgba(245,158,11,.035); }
.allergen-filter-label { display:inline-flex; align-items:center; gap:5px; margin-right:3px; color:var(--text-muted,#94a3b8); font-size:.8rem; font-weight:650; }
.allergen-filter-chip { display:inline-flex; align-items:center; gap:6px; min-height:32px; padding:4px 9px; border:1px solid var(--border-color,rgba(255,255,255,.13)); border-radius:20px; color:var(--text-muted,#94a3b8); font-size:.78rem; cursor:pointer; }
.allergen-filter-chip input { accent-color:var(--warning,#f59e0b); }
.allergen-filter-chip.active { color:var(--warning,#fbbf24); border-color:rgba(245,158,11,.45); background:rgba(245,158,11,.09); }
.allergen-filter-clear { min-height:30px; border:0; background:transparent; color:var(--primary,#60a5fa); font:inherit; font-size:.78rem; cursor:pointer; }
.recipe-card-metadata { display:flex; flex-direction:column; gap:7px; margin:-3px 0 12px; }
.recipe-card-allergens { display:flex; align-items:center; gap:6px; color:var(--warning,#fbbf24); font-size:.78rem; font-weight:650; }
.recipe-card-tags { display:flex; flex-wrap:wrap; gap:5px; }
.recipe-card-tags span { padding:3px 7px; border-radius:7px; background:rgba(59,130,246,.08); color:var(--text-muted,#94a3b8); font-size:.72rem; }
.ingredient-chip-allergen { border-color:rgba(245,158,11,.35); background:rgba(245,158,11,.07); }
.ingredient-chip-warning { display:inline-flex; align-items:center; gap:3px; color:var(--warning,#fbbf24); font-size:.7rem; }
.recipe-view-controls { display: flex; flex-wrap: wrap; gap: 6px; }
.recipe-view-btn {
  min-height: 38px; padding: 7px 12px; border-radius: var(--radius-md, 10px);
  border: 1px solid var(--border-color, rgba(255,255,255,.12));
  background: transparent; color: var(--text-muted, #94a3b8); cursor: pointer;
}
.recipe-view-btn.active { background: var(--primary, #3b82f6); border-color: var(--primary, #3b82f6); color: #fff; }
.recipe-title-list {
  display: flex; flex-direction: column; padding: 10px 14px;
  border: 1px solid var(--border-color, rgba(255,255,255,.1));
  border-radius: var(--radius-lg, 16px);
}
.recipe-title-list-toolbar {
  display: flex; align-items: center; flex-wrap: wrap; gap: 12px;
  padding: 8px 0 12px; border-bottom: 1px solid var(--border-color, rgba(255,255,255,.1));
}
.recipe-select-all, .recipe-title-row { display: flex; align-items: center; gap: 10px; cursor: pointer; }
.recipe-select-all { min-height: 40px; font-size: .86rem; font-weight: 600; }
.recipe-selection-count { color: var(--text-muted, #94a3b8); font-size: .82rem; margin-left: auto; }
.recipe-title-row { display:flex; align-items:center; gap:10px; min-height:46px; border-bottom:1px solid var(--border-color,rgba(255,255,255,.07)); color:var(--text-main,#f8fafc); }
.recipe-title-list-open { flex:1; min-width:0; padding:10px 0; border:0; background:transparent; color:inherit; text-align:left; font:inherit; cursor:pointer; overflow-wrap:anywhere; }
.recipe-favorite-mini { width:38px; height:38px; flex:0 0 38px; border:0; background:transparent; color:var(--text-muted,#94a3b8); cursor:pointer; }
.recipe-favorite-mini[aria-pressed="true"], .favorite-btn.active { color:var(--warning,#fbbf24); }
.recipe-title-row:last-of-type { border-bottom: 0; }
.recipe-title-row span { overflow-wrap: anywhere; }
.recipe-title-list input[type="checkbox"] { width: 18px; height: 18px; accent-color: var(--primary, #3b82f6); flex: 0 0 auto; }
.recipe-title-empty { color: var(--text-muted, #94a3b8); text-align: center; padding: 14px; }
.btn-danger {
  min-height: 38px; padding: 7px 12px; border: 1px solid var(--danger, #ef4444);
  border-radius: var(--radius-md, 10px); background: transparent;
  color: var(--danger, #ef4444); font-weight: 600; cursor: pointer;
}
.btn-danger:disabled { opacity: .45; cursor: not-allowed; }
@media (max-width: 520px) {
  .recipe-title-list-toolbar { align-items: stretch; }
  .recipe-select-all { width: 100%; }
  .recipe-selection-count { margin-left: 0; align-self: center; }
  .recipe-title-list-toolbar .btn-danger { flex: 1; }
}

.recipes-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(320px, 1fr));
  gap: var(--space-4, 16px);
}

.recipe-card {
  display: flex;
  flex-direction: column;
  padding: var(--space-5, 20px);
  border-radius: var(--radius-lg, 16px);
  background: var(--surface-card, rgba(255, 255, 255, 0.03));
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.08));
  transition: transform 0.2s ease, border-color 0.2s ease;
}

.recipe-card:hover {
  transform: translateY(-2px);
  border-color: rgba(255, 255, 255, 0.2);
}
.recipe-title-open { padding:0; border:0; background:transparent; color:inherit; text-align:left; font:inherit; font-weight:700; cursor:pointer; }
.recipe-title-open:hover { color:var(--primary,#60a5fa); text-decoration:underline; text-underline-offset:3px; }
.btn-cook-now { display:inline-flex; align-items:center; justify-content:center; gap:7px; min-height:42px; padding:8px 12px; border:1px solid rgba(59,130,246,.35); border-radius:10px; background:rgba(59,130,246,.1); color:var(--primary,#60a5fa); font:inherit; font-size:.84rem; font-weight:650; cursor:pointer; }

.card-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 8px;
}

.recipe-cat-badge {
  font-size: 0.75rem;
  padding: 3px 8px;
  border-radius: 6px;
  background: rgba(59, 130, 246, 0.15);
  color: var(--primary, #3b82f6);
  font-weight: 600;
  text-transform: uppercase;
  letter-spacing: 0.03em;
}

.card-tools {
  display: flex;
  align-items: center;
  gap: 4px;
}

.icon-btn {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 30px;
  height: 30px;
  border-radius: 6px;
  background: transparent;
  border: none;
  color: var(--text-muted, #94a3b8);
  cursor: pointer;
}
.icon-btn:hover {
  background: rgba(255, 255, 255, 0.1);
  color: var(--text-main, #f8fafc);
}
.delete-btn:hover {
  color: var(--danger, #ef4444);
}

.recipe-title {
  font-size: 1.15rem;
  font-weight: 600;
  color: var(--text-main, #f8fafc);
  margin: 0 0 8px 0;
}

.recipe-meta {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-bottom: 12px;
  flex-wrap: wrap;
}

.meta-item {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 0.8rem;
  color: var(--text-muted, #94a3b8);
}

.cookable-banner {
  padding: 8px 12px;
  border-radius: 8px;
  margin-bottom: 14px;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.cookable-ready {
  background: rgba(16, 185, 129, 0.12);
  border: 1px solid rgba(16, 185, 129, 0.3);
}

.cookable-missing {
  background: rgba(245, 158, 11, 0.1);
  border: 1px solid rgba(245, 158, 11, 0.25);
}

.cookable-status-line {
  display: flex;
  align-items: center;
  gap: 6px;
}

.cookable-text {
  font-size: 0.82rem;
  font-weight: 600;
  color: var(--text-main, #f8fafc);
}

.missing-list {
  font-size: 0.75rem;
  color: var(--warning, #f59e0b);
}

.missing-items-names {
  font-weight: 500;
}

.recipe-ingredients-wrap {
  margin-bottom: 12px;
}

.section-label {
  display: block;
  font-size: 0.78rem;
  color: var(--text-muted, #94a3b8);
  margin-bottom: 6px;
}

.ingredients-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.ingredient-chip {
  padding: 3px 8px;
  border-radius: 6px;
  background: rgba(255, 255, 255, 0.05);
  font-size: 0.78rem;
  color: var(--text-main, #f8fafc);
}

.recipe-instructions-wrap {
  margin: 10px 0;
}

.steps-timeline {
  display: flex;
  flex-direction: column;
  gap: 6px;
  background: rgba(0, 0, 0, 0.2);
  border-radius: 10px;
  padding: 8px 10px;
  border: 1px solid rgba(255, 255, 255, 0.05);
  margin-bottom: 12px;
}

.step-timeline-item {
  display: flex;
  align-items: flex-start;
  gap: 8px;
}

.step-num-pill {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 18px;
  height: 18px;
  border-radius: 50%;
  background: rgba(59, 130, 246, 0.25);
  border: 1px solid rgba(59, 130, 246, 0.4);
  color: var(--primary, #3b82f6);
  font-size: 0.7rem;
  font-weight: 700;
  flex-shrink: 0;
  margin-top: 2px;
}

.step-content {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex: 1;
}

.step-text {
  font-size: 0.82rem;
  color: var(--text-main, #f8fafc);
  line-height: 1.35;
}

.step-time-pill {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  font-size: 0.72rem;
  font-weight: 600;
  color: var(--primary, #38bdf8);
  background: rgba(14, 165, 233, 0.12);
  border: 1px solid rgba(14, 165, 233, 0.25);
  padding: 2px 6px;
  border-radius: 4px;
  white-space: nowrap;
  flex-shrink: 0;
}

.instructions-snippet {
  font-size: 0.82rem;
  color: var(--text-muted, #94a3b8);
  line-height: 1.4;
  margin: 0 0 16px 0;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.recipe-actions {
  margin-top: auto;
  display: grid;
  grid-template-columns: minmax(0, .9fr) minmax(0, 1.1fr);
  align-items: stretch;
  gap: 8px;
  width: 100%;
}
.recipe-actions > button {
  box-sizing: border-box;
  width: 100%;
  min-width: 0;
  min-height: 44px;
  height: auto;
  padding: 9px 10px;
  white-space: normal;
  overflow-wrap: anywhere;
  text-align: center;
  line-height: 1.2;
}

.btn-schedule {
  width: 100%;
  height: 40px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  border-radius: var(--radius-md, 10px);
  background: rgba(59, 130, 246, 0.12);
  border: 1px solid rgba(59, 130, 246, 0.3);
  color: var(--primary, #3b82f6);
  font-size: 0.88rem;
  font-weight: 600;
  cursor: pointer;
  transition: all 0.2s ease;
}

.btn-schedule:hover {
  background: var(--primary, #3b82f6);
  color: #fff;
}

@media (max-width: 620px) {
  .recipes-grid { grid-template-columns: minmax(0, 1fr); }
  .recipe-actions { grid-template-columns: minmax(0, 1fr); }
  .recipe-card { padding: 16px; }
}

.empty-state {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  padding: 48px 24px;
  text-align: center;
  border-radius: var(--radius-xl, 20px);
}

.empty-icon {
  font-size: 3rem;
  margin-bottom: 12px;
}

.empty-title {
  font-size: 1.25rem;
  font-weight: 600;
  margin: 0 0 8px 0;
  color: var(--text-main, #f8fafc);
}

.empty-desc {
  font-size: 0.9rem;
  color: var(--text-muted, #94a3b8);
  max-width: 440px;
  margin: 0 0 20px 0;
}

.empty-import-callout {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 10px;
  width: min(100%, 440px);
  margin: 0 0 18px;
  padding: 14px;
  border: 1px solid var(--primary, #3b82f6);
  border-radius: var(--radius-md, 12px);
  background: color-mix(in srgb, var(--primary, #3b82f6) 8%, transparent);
}

.empty-import-callout p {
  margin: 0;
  color: var(--text-main, #f8fafc);
  font-size: 0.88rem;
  line-height: 1.45;
}

.empty-import-button {
  width: 100%;
  justify-content: center;
}

.btn:focus-visible {
  outline: 2px solid var(--primary, #60a5fa);
  outline-offset: 3px;
}

.btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  min-width: 0;
  min-height: 44px;
  height: auto;
  padding: 8px 16px;
  border-radius: var(--radius-md, 10px);
  font-size: 0.92rem;
  font-weight: 600;
  line-height: 1.25;
  text-align: center;
  cursor: pointer;
  border: none;
}
.btn-import {
  background: var(--bg-surface-hover, rgba(255,255,255,.07));
  color: var(--text-main, #f8fafc);
  border: 1px solid var(--border-card, rgba(255,255,255,.16));
}
.btn-import:hover { border-color: var(--primary, #3b82f6); color: var(--primary, #60a5fa); }
.btn-primary {
  background: var(--primary, #3b82f6);
  color: #fff;
}
.btn-primary:hover {
  background: #2563eb;
}

@media (max-width: 760px) {
  .toolbar-row {
    align-items: stretch;
  }

  .search-box {
    flex: 1 1 100%;
    width: 100%;
    min-width: 0;
  }

  .toolbar-actions {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    width: 100%;
    gap: 8px;
  }

  .switch-control {
    grid-column: 1 / -1;
    min-height: 40px;
  }

  .toolbar-actions .btn {
    width: 100%;
    min-width: 0;
    padding: 8px 10px;
    white-space: normal;
    overflow-wrap: anywhere;
  }

  .empty-import-callout {
    width: 100%;
  }
}

@media (max-width: 400px) {
  .toolbar-actions {
    grid-template-columns: minmax(0, 1fr);
  }

  .switch-control {
    grid-column: auto;
  }
}
</style>
