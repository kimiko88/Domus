<script setup lang="ts">
import { ref, computed, watch, onBeforeUnmount } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  Plus,
  Search,
  Minus,
  Edit2,
  Trash2,
  AlertTriangle,
  Clock,
  ShoppingCart,
  ChefHat,
  MapPin,
  Check,
  X
} from '@lucide/vue'
import type { PantryItem, PantryCategory, PantryLocation, Recipe } from '../../api/types'
import { apiClient } from '../../api/client'
import PaginationControls from '../ui/PaginationControls.vue'

const { t } = useI18n()

interface Props {
  items: PantryItem[]
  recipes?: Recipe[]
  itemsTotal?: number
  itemsPage?: number
  itemsPageSize?: number
  filters?: { category: PantryCategory | 'all'; location: PantryLocation | 'all'; search: string }
  quickFilterLabel?: string
  loading?: boolean
}

const props = defineProps<Props>()

const emit = defineEmits<{
  (e: 'add-item'): void
  (e: 'edit-item', item: PantryItem): void
  (e: 'delete-item', id: string): void
  (e: 'adjust-qty', id: string, delta: number): void
  (e: 'set-qty', id: string, quantity: number): void
  (e: 'toast', msg: string): void
  (e: 'filter-change', filters: { category: PantryCategory | 'all'; location: PantryLocation | 'all'; search: string }): void
  (e: 'clear-quick-filter'): void
  (e: 'page-change', page: number): void
  (e: 'page-size-change', pageSize: number): void
}>()

const searchQuery = ref(props.filters?.search ?? '')
const selectedCategory = ref<PantryCategory | 'all'>(props.filters?.category ?? 'all')
const selectedLocation = ref<PantryLocation | 'all'>(props.filters?.location ?? 'all')
const editingQuantityId = ref<string | null>(null)
const quantityDraft = ref('')

const categories: { key: PantryCategory | 'all'; label: string; icon: string }[] = [
  { key: 'all', label: 'Tutte', icon: '🧺' },
  { key: 'produce', label: 'Ortofrutta', icon: '🍎' },
  { key: 'dairy', label: 'Latticini', icon: '🧀' },
  { key: 'meat_fish', label: 'Carne & Pesce', icon: '🥩' },
  { key: 'bakery', label: 'Forno', icon: '🥖' },
  { key: 'pantry', label: 'Dispensa', icon: '🍝' },
  { key: 'frozen', label: 'Surgelati', icon: '❄️' },
  { key: 'drinks', label: 'Bevande', icon: '🥤' },
  { key: 'condiments', label: 'Condimenti', icon: '🫒' },
  { key: 'snacks', label: 'Snack', icon: '🍪' },
  { key: 'household', label: 'Cura Casa', icon: '🧼' }
]

const locations: { key: PantryLocation | 'all'; label: string }[] = [
  { key: 'all', label: 'Tutti i Luoghi' },
  { key: 'fridge', label: 'Frigo' },
  { key: 'freezer', label: 'Freezer' },
  { key: 'pantry', label: 'Dispensa' },
  { key: 'cellar', label: 'Cantina' }
]

function getSourceRecipeTitle(recipeId: string): string {
  return props.recipes?.find(recipe => recipe.id === recipeId)?.title || t('pantry.view.sourceRecipeUnavailable')
}

const filteredItems = computed(() => props.items)
const hasActiveFilters = computed(() =>
  selectedCategory.value !== 'all' || selectedLocation.value !== 'all' || !!searchQuery.value.trim()
)

watch(() => props.filters, filters => {
  if (!filters) return
  searchQuery.value = filters.search ?? ''
  selectedCategory.value = filters.category ?? 'all'
  selectedLocation.value = filters.location ?? 'all'
}, { deep: true })

function clearInventoryFilters() {
  searchQuery.value = ''
  selectedCategory.value = 'all'
  selectedLocation.value = 'all'
  emit('clear-quick-filter')
}

let filterTimer: ReturnType<typeof setTimeout> | undefined
watch([searchQuery, selectedCategory, selectedLocation], () => {
  if (filterTimer) clearTimeout(filterTimer)
  filterTimer = setTimeout(() => {
    emit('filter-change', {
      category: selectedCategory.value,
      location: selectedLocation.value,
      search: searchQuery.value.trim()
    })
  }, 250)
})
onBeforeUnmount(() => {
  if (filterTimer) clearTimeout(filterTimer)
})

function getCategoryBadge(cat: PantryCategory): { label: string; emoji: string } {
  switch (cat) {
    case 'produce':
      return { label: 'Ortofrutta', emoji: '🍎' }
    case 'dairy':
      return { label: 'Latticini', emoji: '🧀' }
    case 'meat_fish':
      return { label: 'Carne/Pesce', emoji: '🥩' }
    case 'bakery':
      return { label: 'Forno', emoji: '🥖' }
    case 'pantry':
      return { label: 'Dispensa', emoji: '🍝' }
    case 'frozen':
      return { label: 'Surgelati', emoji: '❄️' }
    case 'drinks':
      return { label: 'Bevande', emoji: '🥤' }
    case 'condiments':
      return { label: 'Condimenti', emoji: '🫒' }
    case 'snacks':
      return { label: 'Snack', emoji: '🍪' }
    case 'household':
      return { label: 'Casa', emoji: '🧼' }
    default:
      return { label: 'Altro', emoji: '📦' }
  }
}

function getLocationLabel(loc: PantryLocation): string {
  switch (loc) {
    case 'fridge':
      return 'Frigorifero'
    case 'freezer':
      return 'Freezer'
    case 'pantry':
      return 'Dispensa'
    case 'cellar':
      return 'Cantina'
    default:
      return 'Altro'
  }
}

function getExpiryStatus(expiryStr?: string): { isExpired: boolean; isSoon: boolean; text: string } {
  if (!expiryStr) return { isExpired: false, isSoon: false, text: '' }
  const expiry = new Date(expiryStr)
  if (isNaN(expiry.getTime())) return { isExpired: false, isSoon: false, text: '' }

  const today = new Date()
  today.setHours(0, 0, 0, 0)
  expiry.setHours(0, 0, 0, 0)

  const diffDays = Math.round((expiry.getTime() - today.getTime()) / (1000 * 60 * 60 * 24))

  if (diffDays < 0) {
    return { isExpired: true, isSoon: false, text: `Scaduto da ${Math.abs(diffDays)} gg` }
  } else if (diffDays === 0) {
    return { isExpired: false, isSoon: true, text: 'Scade oggi!' }
  } else if (diffDays <= 3) {
    return { isExpired: false, isSoon: true, text: `Scade tra ${diffDays} gg` }
  }
  return { isExpired: false, isSoon: false, text: `Scade il ${expiryStr}` }
}

function startQuantityEdit(item: PantryItem) {
  editingQuantityId.value = item.id
  quantityDraft.value = String(item.quantity)
}

function cancelQuantityEdit() {
  editingQuantityId.value = null
  quantityDraft.value = ''
}

function saveQuantity(item: PantryItem) {
  if (editingQuantityId.value !== item.id) return
  const quantity = Number(quantityDraft.value)
  if (!Number.isFinite(quantity) || quantity < 0 || quantity > 1000000) {
    emit('toast', t('pantry.view.invalidQuantity'))
    cancelQuantityEdit()
    return
  }
  editingQuantityId.value = null
  quantityDraft.value = ''
  if (quantity !== item.quantity) emit('set-qty', item.id, quantity)
}
const addedToShopping = ref<Record<string, boolean>>({})
const addingToShopping = ref<Record<string, boolean>>({})
const addingShoppingNames = ref<Record<string, boolean>>({})

function normalizeShoppingName(value: string): string {
  return value.trim().normalize('NFKC').replace(/\s+/g, ' ').toLocaleLowerCase()
}

async function addToShoppingList(item: PantryItem) {
  if (addedToShopping.value[item.id] || addingToShopping.value[item.id]) return
  const normalizedName = normalizeShoppingName(item.name)
  if (addingShoppingNames.value[normalizedName]) {
    emit('toast', t('pantry.view.shoppingItemAlreadyAdding', { name: item.name }))
    return
  }
  addingToShopping.value[item.id] = true
  addingShoppingNames.value[normalizedName] = true
  try {
    const existing = await apiClient.get<Array<{ name: string; completed: boolean }>>('/api/v1/shopping')
    const alreadyActive = (existing ?? []).some(entry =>
      !entry.completed && normalizeShoppingName(entry.name) === normalizedName
    )
    if (alreadyActive) {
      addedToShopping.value[item.id] = true
      emit('toast', t('pantry.view.shoppingItemAlreadyInList', { name: item.name }))
      return
    }

    const qty = `${Math.max(1, item.min_threshold * 2 - item.quantity)} ${item.unit}`
    await apiClient.post('/api/v1/shopping', {
      name: item.name,
      quantity: qty,
      category: 'alimentari',
      added_by: 'Dispensa Automatica'
    })
    addedToShopping.value[item.id] = true
    emit('toast', t('pantry.view.shoppingItemAdded', { name: item.name }))
  } catch (err) {
    console.warn('Errore aggiunta lista spesa', err)
    emit('toast', t('pantry.view.shoppingItemAddFailed', { name: item.name }))
  } finally {
    delete addingToShopping.value[item.id]
    delete addingShoppingNames.value[normalizedName]
  }
}
</script>

<template>
  <div class="pantry-tab-content">
    <!-- Action and Search Bar -->
    <div class="toolbar-row">
      <div class="search-box">
        <Search :size="18" class="search-icon" />
        <input
          v-model="searchQuery"
          type="text"
          class="search-input"
          placeholder="Cerca alimenti per nome o barcode..."
          aria-label="Cerca alimenti"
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

      <div class="toolbar-actions">
        <select
          v-model="selectedLocation"
          class="location-select"
          aria-label="Filtra per posizione"
        >
          <option v-for="l in locations" :key="l.key" :value="l.key">
            {{ l.label }}
          </option>
        </select>

        <button
          v-if="hasActiveFilters"
          type="button"
          class="inventory-reset-filter-btn"
          data-testid="inventory-clear-filters"
          @click="clearInventoryFilters"
        >{{ t('pantry.view.resetFilters') }}</button>

        <button
          type="button"
          class="btn btn-primary"
          @click="emit('add-item')"
        >
          <Plus :size="18" />
          <span>Nuovo Alimento</span>
        </button>
      </div>
    </div>

    <!-- Category Pills -->
    <div class="categories-carousel" role="tablist" aria-label="Categorie dispensa">
      <button
        v-for="cat in categories"
        :key="cat.key"
        type="button"
        :class="['cat-pill', { active: selectedCategory === cat.key }]"
        role="tab"
        :aria-selected="selectedCategory === cat.key"
        @click="selectedCategory = cat.key"
      >
        <span>{{ cat.icon }}</span>
        <span>{{ cat.label }}</span>
      </button>
    </div>

    <div v-if="props.quickFilterLabel" class="inventory-quick-filter-banner" data-testid="inventory-quick-filter" role="status">
      <span>{{ t('pantry.view.inventoryQuickFilter', { filter: props.quickFilterLabel }) }}</span>
      <button type="button" @click="clearInventoryFilters">{{ t('pantry.view.showAllInventory') }}</button>
    </div>

    <!-- Inventory Cards Grid -->
    <div v-if="filteredItems.length === 0" class="empty-state glass-panel">
      <div class="empty-icon">🧺</div>
      <h3 class="empty-title">{{ hasActiveFilters || props.quickFilterLabel ? t('pantry.view.noPantryItemsMatchFilters') : 'Dispensa vuota' }}</h3>
      <p class="empty-desc">
        {{ hasActiveFilters || props.quickFilterLabel ? t('pantry.view.noPantryItemsMatchFilters') : 'Aggiungi i tuoi cibi manualmente o scansiona un nuovo scontrino nella sezione Scanner!' }}
      </p>
      <button v-if="hasActiveFilters || props.quickFilterLabel" type="button" class="btn btn-primary" data-testid="inventory-reset-filters" @click="clearInventoryFilters">{{ t('pantry.view.resetFilters') }}</button>
      <button v-else type="button" class="btn btn-primary" @click="emit('add-item')">
        <Plus :size="18" />
        <span>Aggiungi Alimento</span>
      </button>
    </div>

    <div v-else class="items-grid">
      <div
        v-for="item in filteredItems"
        :key="item.id"
        :class="[
          'item-card glass-panel',
          {
            'is-low-stock': item.quantity <= item.min_threshold,
            'is-expired': getExpiryStatus(item.expiration_date).isExpired
          }
        ]"
      >
        <div class="card-top">
          <div class="cat-tag">
            <span class="cat-emoji">{{ getCategoryBadge(item.category).emoji }}</span>
            <span class="cat-name">{{ getCategoryBadge(item.category).label }}</span>
          </div>

          <div class="card-actions">
            <button
              type="button"
              class="icon-action-btn"
              title="Modifica alimento"
              aria-label="Modifica alimento"
              @click="emit('edit-item', item)"
            >
              <Edit2 :size="16" />
            </button>
            <button
              type="button"
              class="icon-action-btn delete-btn"
              title="Elimina alimento"
              aria-label="Elimina alimento"
              @click="emit('delete-item', item.id)"
            >
              <Trash2 :size="16" />
            </button>
          </div>
        </div>

        <h4 class="item-title">{{ item.name }}</h4>
        <div v-if="item.source_recipe_id" class="source-recipe-label">
          <ChefHat :size="13" />
          <span>{{ t('pantry.view.leftoverFromRecipe', { title: getSourceRecipeTitle(item.source_recipe_id) }) }}</span>
        </div>

        <div class="meta-row">
          <span class="location-tag">
            <MapPin :size="13" />
            {{ getLocationLabel(item.location) }}
          </span>

          <span
            v-if="item.expiration_date"
            :class="[
              'expiry-badge',
              {
                'expired-red': getExpiryStatus(item.expiration_date).isExpired,
                'soon-orange': getExpiryStatus(item.expiration_date).isSoon
              }
            ]"
          >
            <Clock :size="13" />
            {{ getExpiryStatus(item.expiration_date).text }}
          </span>
        </div>

        <!-- Quantity Adjuster -->
        <div class="quantity-control-wrap">
          <div class="quantity-adjuster">
            <button
              type="button"
              class="adjust-btn"
              title="Riduci quantità"
              aria-label="Riduci quantità"
              :disabled="item.quantity <= 0"
              @click="emit('adjust-qty', item.id, item.unit === 'g' || item.unit === 'ml' ? -50 : -1)"
            >
              <Minus :size="16" />
            </button>

            <div class="quantity-display">
              <template v-if="editingQuantityId === item.id">
                <input
                  v-model="quantityDraft"
                  class="quantity-inline-input"
                  type="number"
                  min="0"
                  max="1000000"
                  step="any"
                  :aria-label="t('pantry.view.editQuantity')"
                  @keydown.enter.prevent="saveQuantity(item)"
                  @keydown.esc.prevent="cancelQuantityEdit"
                  @blur="saveQuantity(item)"
                />
                <span class="qty-unit">{{ item.unit }}</span>
              </template>
              <button v-else type="button" class="quantity-value-button" :aria-label="t('pantry.view.editQuantity')" @click="startQuantityEdit(item)">
                <span class="qty-num">{{ item.quantity }}</span>
                <span class="qty-unit">{{ item.unit }}</span>
                <Edit2 :size="12" />
              </button>
            </div>

            <button
              type="button"
              class="adjust-btn"
              title="Aumenta quantità"
              aria-label="Aumenta quantità"
              @click="emit('adjust-qty', item.id, item.unit === 'g' || item.unit === 'ml' ? 50 : 1)"
            >
              <Plus :size="16" />
            </button>
          </div>

          <!-- Low stock alert & Add to Shopping -->
          <div v-if="item.quantity <= item.min_threshold" class="low-stock-bar">
            <span class="low-stock-text">
              <AlertTriangle :size="14" />
              Sotto soglia (min: {{ item.min_threshold }} {{ item.unit }})
            </span>
            <button
              type="button"
              :class="['shopping-quick-btn', { 'is-added': addedToShopping[item.id] }]"
              :disabled="addedToShopping[item.id] || addingToShopping[item.id]"
              :aria-busy="!!addingToShopping[item.id]"
              @click="addToShoppingList(item)"
            >
              <Check v-if="addedToShopping[item.id]" :size="14" />
              <ShoppingCart v-else :size="14" />
              <span>{{ addedToShopping[item.id] ? t('pantry.view.shoppingItemInListLabel') : addingToShopping[item.id] ? t('pantry.view.shoppingItemAddingLabel') : t('pantry.view.shoppingItemAddLabel') }}</span>
            </button>
          </div>
        </div>
      </div>
    </div>
    <PaginationControls
      v-if="(props.itemsTotal ?? props.items.length) > 0"
      :page="props.itemsPage ?? 1"
      :page-size="props.itemsPageSize ?? 25"
      :total="props.itemsTotal ?? props.items.length"
      :loading="props.loading"
      @page-change="(page) => emit('page-change', page)"
      @page-size-change="(size) => emit('page-size-change', size)"
    />
  </div>
</template>

<style scoped>
.pantry-tab-content {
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
  display: flex;
  align-items: center;
  gap: 10px;
  background: var(--surface-card, rgba(255, 255, 255, 0.04));
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.1));
  border-radius: var(--radius-md, 12px);
  padding: 0 14px;
  height: 44px;
  flex: 1;
  min-width: 260px;
}

.search-icon {
  color: var(--text-muted, #94a3b8);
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

.inventory-reset-filter-btn {
  min-height: 42px;
  padding: 0 11px;
  border: 1px solid var(--border-color, rgba(255,255,255,.14));
  border-radius: var(--radius-md, 10px);
  background: transparent;
  color: var(--text-muted, #94a3b8);
  font: inherit;
  font-size: .82rem;
  cursor: pointer;
}
.inventory-reset-filter-btn:hover { border-color: var(--primary, #3b82f6); color: var(--text-main, #f8fafc); }

.toolbar-actions {
  display: flex;
  align-items: center;
  gap: var(--space-3, 12px);
}

.location-select {
  height: 44px;
  padding: 0 14px;
  background: var(--surface-card, rgba(255, 255, 255, 0.04));
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.1));
  border-radius: var(--radius-md, 12px);
  color: var(--text-main, #f8fafc);
  font-size: 0.88rem;
  color-scheme: dark;
}

.location-select option {
  background-color: #1e293b !important;
  color: #f8fafc !important;
}

.categories-carousel {
  display: flex;
  gap: 8px;
  overflow-x: auto;
  padding-bottom: 4px;
  scrollbar-width: thin;
}

.cat-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 38px;
  padding: 0 14px;
  border-radius: 20px;
  background: rgba(255, 255, 255, 0.04);
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.1));
  color: var(--text-muted, #94a3b8);
  font-size: 0.85rem;
  white-space: nowrap;
  cursor: pointer;
  transition: all 0.2s ease;
}

.cat-pill:hover {
  background: rgba(255, 255, 255, 0.08);
  color: var(--text-main, #f8fafc);
}

.cat-pill.active {
  background: var(--primary, #3b82f6);
  border-color: var(--primary, #3b82f6);
  color: #fff;
  font-weight: 500;
  box-shadow: 0 4px 12px rgba(59, 130, 246, 0.3);
}

.inventory-quick-filter-banner{display:flex;align-items:center;justify-content:space-between;gap:12px;flex-wrap:wrap;padding:10px 14px;border:1px solid var(--primary);border-radius:10px;background:var(--surface-card,rgba(59,130,246,.08));color:var(--text-main)}
.inventory-quick-filter-banner button{border:0;background:transparent;color:var(--primary);font:inherit;font-weight:650;cursor:pointer}
.items-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
  gap: var(--space-4, 16px);
}

.item-card {
  display: flex;
  flex-direction: column;
  padding: var(--space-4, 16px);
  border-radius: var(--radius-lg, 16px);
  background: var(--surface-card, rgba(255, 255, 255, 0.03));
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.08));
  position: relative;
  transition: transform 0.2s ease, border-color 0.2s ease;
}

.item-card:hover {
  transform: translateY(-2px);
  border-color: rgba(255, 255, 255, 0.2);
}

.item-card.is-low-stock {
  border-color: rgba(245, 158, 11, 0.4);
}

.item-card.is-expired {
  border-color: rgba(239, 68, 68, 0.5);
}

.card-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 8px;
}

.cat-tag {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 4px 8px;
  background: rgba(255, 255, 255, 0.05);
  border-radius: 6px;
  font-size: 0.78rem;
  color: var(--text-muted, #94a3b8);
}

.card-actions {
  display: flex;
  align-items: center;
  gap: 4px;
}

.icon-action-btn {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 32px;
  height: 32px;
  border-radius: 6px;
  background: transparent;
  border: none;
  color: var(--text-muted, #94a3b8);
  cursor: pointer;
  transition: all 0.2s;
}

.icon-action-btn:hover {
  background: rgba(255, 255, 255, 0.1);
  color: var(--text-main, #f8fafc);
}

.delete-btn:hover {
  color: var(--danger, #ef4444);
}

.source-recipe-label { display:flex; align-items:center; gap:5px; margin:-5px 0 10px; color:var(--primary,#60a5fa); font-size:.75rem; line-height:1.35; }
.item-title {
  font-size: 1.05rem;
  font-weight: 600;
  color: var(--text-main, #f8fafc);
  margin: 0 0 8px 0;
}

.meta-row {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  margin-bottom: 14px;
}

.location-tag {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 0.78rem;
  color: var(--text-muted, #94a3b8);
}

.expiry-badge {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 0.75rem;
  padding: 2px 8px;
  border-radius: 4px;
  background: rgba(255, 255, 255, 0.06);
  color: var(--text-muted, #94a3b8);
}

.expired-red {
  background: rgba(239, 68, 68, 0.15);
  color: var(--danger, #ef4444);
  font-weight: 600;
}

.soon-orange {
  background: rgba(245, 158, 11, 0.15);
  color: var(--warning, #f59e0b);
  font-weight: 500;
}

.quantity-control-wrap {
  margin-top: auto;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.quantity-adjuster {
  display: flex;
  align-items: center;
  justify-content: space-between;
  background: rgba(0, 0, 0, 0.25);
  border-radius: var(--radius-md, 10px);
  padding: 4px;
}

.adjust-btn {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 36px;
  height: 36px;
  border-radius: 8px;
  background: rgba(255, 255, 255, 0.08);
  border: none;
  color: var(--text-main, #f8fafc);
  cursor: pointer;
  transition: background 0.2s;
}

.adjust-btn:hover:not(:disabled) {
  background: rgba(255, 255, 255, 0.18);
}

.adjust-btn:disabled {
  opacity: 0.3;
  cursor: not-allowed;
}

.quantity-display {
  display: flex;
  align-items: baseline;
  gap: 4px;
}

.qty-num {
  font-size: 1.25rem;
  font-weight: 700;
  color: var(--text-main, #f8fafc);
}

.qty-unit {
  font-size: 0.82rem;
  color: var(--text-muted, #94a3b8);
}

.low-stock-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 6px 10px;
  background: rgba(245, 158, 11, 0.12);
  border-radius: 8px;
}

.low-stock-text {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 0.76rem;
  color: var(--warning, #f59e0b);
  font-weight: 500;
}

.shopping-quick-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 4px 8px;
  border-radius: 6px;
  background: var(--warning, #f59e0b);
  color: #000;
  font-size: 0.75rem;
  font-weight: 600;
  border: none;
  cursor: pointer;
  transition: transform 0.15s ease;
}

.shopping-quick-btn:hover:not(:disabled) {
  transform: scale(1.04);
}

.shopping-quick-btn.is-added {
  background: rgba(16, 185, 129, 0.2);
  color: var(--success, #10b981);
  cursor: default;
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

.btn-primary {
  background: var(--primary, #3b82f6);
  color: #fff;
}
.btn-primary:hover {
  background: #2563eb;
}
.quantity-value-button{display:inline-flex;align-items:center;gap:5px;border:0;background:transparent;color:inherit;padding:2px 4px;border-radius:6px;cursor:pointer}.quantity-value-button:hover{background:var(--surface-2)}.quantity-inline-input{width:78px;min-width:0;padding:5px;border:1px solid var(--border);border-radius:6px;background:var(--surface-1);color:inherit;font:inherit;font-variant-numeric:tabular-nums}
</style>
