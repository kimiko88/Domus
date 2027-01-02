<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { X, Clock, Users, RotateCcw, CheckCircle2, Play, Pause, Timer, AlertTriangle } from '@lucide/vue'
import type { PantryItem, PantryUnit, PaginatedResponse, Recipe, RecipeIngredient } from '../../api/types'
import { apiClient } from '../../api/client'
import { usePantryStore } from '../../stores/pantry'
import { useModalScrollLock } from '../../composables/useModalScrollLock'

interface Props { isOpen: boolean; recipe?: Recipe | null; initialPortions?: number }
interface CookingStep { step: number; text: string; time_minutes: number; image_url?: string; prep_ahead?: boolean }
const props = defineProps<Props>()
const emit = defineEmits<{ (event: 'close'): void }>()
const { t } = useI18n()
const pantryStore = usePantryStore()
useModalScrollLock(() => props.isOpen)

const portions = ref(2)
watch(portions, (next, previous) => {
  if (next !== previous) preparedIngredientKeys.value = []
})
const completedSteps = ref<number[]>([])
const preparedIngredientKeys = ref<string[]>([])
const kitchenPhase = ref<'prep' | 'steps'>('prep')
const ingredientsPanelVisible = ref(true)
const activeStepIndex = ref(0)
const remainingSeconds = ref<Record<number, number>>({})
const runningTimers = new Map<number, ReturnType<typeof setInterval>>()
const activeTimers = ref<number[]>([])
const finishedTimers = ref<number[]>([])
const substitutionSelections = ref<Record<string, string | null>>({})
const leftoverPortions = ref(0)
const leftoverLocation = ref<'fridge' | 'freezer'>('fridge')
const leftoverSaving = ref(false)
const leftoverSaved = ref(false)
const leftoverError = ref('')

function safeRecipeImageURL(value: string | undefined): string | undefined {
  const candidate = value?.trim()
  if (!candidate || candidate.length > 500) return undefined
  if (candidate.startsWith('/') && !candidate.startsWith('//')) return candidate
  try {
    const url = new URL(candidate)
    return url.protocol === 'https:' || url.protocol === 'http:' ? candidate : undefined
  } catch {
    return undefined
  }
}

function parseRecipeCookingSteps(instructions?: string): CookingStep[] {
  if (!instructions?.trim()) return []
  const trimmed = instructions.trim()
  if (trimmed.startsWith('[') && trimmed.endsWith(']')) {
    try {
      const parsed: unknown = JSON.parse(trimmed)
      if (Array.isArray(parsed)) return parsed.flatMap((item, index) => {
        if (!item || typeof item !== 'object') return []
        const record = item as Record<string, unknown>
        const text = typeof record.text === 'string' ? record.text.trim() : typeof record.instruction === 'string' ? record.instruction.trim() : ''
        if (!text) return []
        const rawTime = Number(record.time_minutes ?? record.time ?? record.duration ?? 0)
        return [{
          step: index + 1, text,
          time_minutes: Number.isFinite(rawTime) ? Math.min(1440, Math.max(0, rawTime)) : 0,
          image_url: safeRecipeImageURL(typeof record.image_url === 'string' ? record.image_url : undefined),
          prep_ahead: record.prep_ahead === true
        }]
      })
    } catch { /* Older recipes may contain plain text. */ }
  }
  return trimmed.split(/\r?\n/).map(line => line.trim()).filter(Boolean).map((text, index) => ({
    step: index + 1, text: text.replace(/^\d+[.)-]\s*/, ''), time_minutes: 0
  }))
}

const steps = computed(() => parseRecipeCookingSteps(props.recipe?.instructions))
const activeStep = computed(() => steps.value[activeStepIndex.value] ?? null)
const completedCount = computed(() => completedSteps.value.length)
const preparedIngredientCount = computed(() =>
  scaledIngredients.value.filter(ingredient => preparedIngredientKeys.value.includes(ingredient.prepKey)).length
)
const progress = computed(() => steps.value.length > 0 ? Math.round(completedCount.value / steps.value.length * 100) : 0)
const unitFactors: Record<PantryUnit, { dimension: string; factor: number }> = {
  g: { dimension: 'mass', factor: 1 }, kg: { dimension: 'mass', factor: 1000 },
  ml: { dimension: 'volume', factor: 1 }, l: { dimension: 'volume', factor: 1000 },
  pz: { dimension: 'count', factor: 1 }, pack: { dimension: 'pack', factor: 1 }
}
function convertQuantity(quantity: number, from: PantryUnit, to: PantryUnit): number | null {
  const source = unitFactors[from], target = unitFactors[to]
  if (!source || !target || source.dimension !== target.dimension) return from === to ? quantity : null
  return quantity * source.factor / target.factor
}
function normalizeName(value: string): string {
  return value.trim().toLocaleLowerCase().normalize('NFD').replace(/[\u0300-\u036f]/g, '')
}
// The Pinia inventory list is deliberately paginated. Resolve ingredient stock
// with targeted server searches so a batch on page 2+ is not reported as missing.
const recipePantryItems = ref<PantryItem[]>([])
const stockLookupStatus = ref<'idle' | 'loading' | 'ready' | 'unavailable'>('idle')
let stockLookupGeneration = 0

async function loadRecipePantryItems(recipe: Recipe | null | undefined) {
  const generation = ++stockLookupGeneration
  recipePantryItems.value = [...pantryStore.items]
  if (!recipe) {
    stockLookupStatus.value = 'idle'
    return
  }

  const ingredients = recipe.ingredients ?? []
  const names = [...new Set(ingredients.flatMap(ingredient => [
    ingredient.name,
    ...(ingredient.substitutions ?? []).map(substitution => substitution.name)
  ]).map(name => name.trim()).filter(Boolean))]
  const linkedIds = [...new Set(ingredients
    .map(ingredient => ingredient.pantry_item_id)
    .filter((id): id is string => !!id))]
  const collected = new Map<string, PantryItem>(pantryStore.items.map(item => [item.id, item]))
  stockLookupStatus.value = names.length || linkedIds.length ? 'loading' : 'ready'
  let lookupFailed = false

  await Promise.all(names.map(async name => {
      let page = 1
      let total = 0
      let receivedCount = 0
      try {
        do {
          const response = await apiClient.get<PaginatedResponse<PantryItem>>('/api/v1/pantry/items', {
            q: name,
            page,
            page_size: 100
          })
          const received = response?.items ?? []
          received.forEach(item => collected.set(item.id, item))
          receivedCount += received.length
          total = response?.total ?? receivedCount
          if (received.length === 0) break
          page += 1
        } while (receivedCount < total)
      } catch (error) {
        lookupFailed = true
        // Keep locally available stock usable even if an individual lookup fails.
        console.warn('Errore nella ricerca delle scorte per ingrediente', { name, error })
      }
    }))
  await Promise.all(linkedIds.filter(id => !collected.has(id)).map(async id => {
    try {
      const item = await apiClient.get<PantryItem>(`/api/v1/pantry/items/${encodeURIComponent(id)}`)
      if (item?.id) collected.set(item.id, item)
    } catch (error) {
      lookupFailed = true
      console.warn('Errore nel recupero della scorta collegata alla ricetta', { id, error })
    }
  }))

  if (generation === stockLookupGeneration) {
    recipePantryItems.value = [...collected.values()]
    stockLookupStatus.value = lookupFailed ? 'unavailable' : 'ready'
  }
}

function findPantryItems(name: string, linkedItemId?: string): PantryItem[] {
  const linked = linkedItemId ? recipePantryItems.value.find(item => item.id === linkedItemId) : undefined
  const normalized = normalizeName(linked?.name ?? name)
  const matchingBatches = recipePantryItems.value.filter(item => normalizeName(item.name) === normalized)
  if (matchingBatches.length > 0) return matchingBatches
  return linked ? [linked] : []
}

function summarizePantryStock(items: typeof pantryStore.items, requestedUnit: PantryUnit, requiredQuantity: number) {
  let availableQuantity = 0
  let weightedUnitCost = 0
  let pricedQuantity = 0
  let unpricedQuantity = 0

  for (const item of items) {
    if (item.quantity <= 0) continue
    const quantity = convertQuantity(item.quantity, item.unit, requestedUnit)
    if (quantity === null) continue
    availableQuantity += quantity
    if (typeof item.unit_cost === 'number' && item.unit_cost > 0) {
      const requestedUnitInStockUnit = convertQuantity(1, requestedUnit, item.unit)
      if (requestedUnitInStockUnit === null) {
        unpricedQuantity += quantity
        continue
      }
      weightedUnitCost += item.unit_cost * requestedUnitInStockUnit * quantity
      pricedQuantity += quantity
    } else {
      unpricedQuantity += quantity
    }
  }

  return {
    available: availableQuantity + 1e-9 >= requiredQuantity,
    availableQuantity,
    unitCost: pricedQuantity > 0 ? weightedUnitCost / pricedQuantity : 0,
    priceComplete: pricedQuantity > 0 && unpricedQuantity <= 1e-9
  }
}

const scaledIngredients = computed(() => {
  const recipe = props.recipe
  if (!recipe) return []
  const multiplier = Math.max(1, portions.value) / Math.max(1, recipe.portions_base || 1)
  return (recipe.ingredients ?? []).map((ingredient, index) => {
    const prepKey = ingredient.id || `${normalizeName(ingredient.name)}-${index}`
    const scaledQuantity = Math.round(ingredient.quantity * multiplier * 100) / 100
    const originalStock = summarizePantryStock(findPantryItems(ingredient.name, ingredient.pantry_item_id), ingredient.unit, scaledQuantity)
    const alternatives = (ingredient.substitutions ?? []).map(substitution => {
      const quantity = Math.round(substitution.quantity * multiplier * 100) / 100
      const stock = summarizePantryStock(findPantryItems(substitution.name), substitution.unit, quantity)
      return { ...substitution, scaledQuantity: quantity, available: stock.available, unitCost: stock.unitCost, priceComplete: stock.priceComplete }
    })
    const selectionKey = ingredient.id || ingredient.name
    const hasExplicitSelection = Object.prototype.hasOwnProperty.call(substitutionSelections.value, selectionKey)
    const explicitlySelected = substitutionSelections.value[selectionKey]
    const selectedAlternative = typeof explicitlySelected === 'string'
      ? alternatives.find(item => item.name === explicitlySelected)
      : undefined
    const suggestedAlternative = !hasExplicitSelection && !originalStock.available
      ? alternatives.find(item => item.available)
      : undefined
    const chosenSubstitution = selectedAlternative || suggestedAlternative
    return {
      ...ingredient,
      prepKey,
      scaledQuantity,
      available: chosenSubstitution ? chosenSubstitution.available : originalStock.available,
      originalAvailable: originalStock.available,
      selectionKey,
      alternatives,
      chosenSubstitution,
      usedName: chosenSubstitution?.name ?? ingredient.name,
      usedAllergens: chosenSubstitution ? (chosenSubstitution.allergens ?? []) : (ingredient.allergens ?? []),
      hasUnknownSubstitutionAllergens: !!chosenSubstitution && !(chosenSubstitution.allergens?.length),
      usedQuantity: chosenSubstitution?.scaledQuantity ?? scaledQuantity,
      usedUnit: chosenSubstitution?.unit ?? ingredient.unit,
      usedUnitCost: chosenSubstitution?.unitCost ?? originalStock.unitCost,
      usedPriceComplete: chosenSubstitution?.priceComplete ?? originalStock.priceComplete
    }
  })
})

const allRecipeAllergens = computed(() => [...new Set([
  ...(props.recipe?.allergens ?? []),
  ...scaledIngredients.value.flatMap(item => item.usedAllergens)
])])
const hasUnknownSubstitutionAllergens = computed(() => scaledIngredients.value.some(item => item.hasUnknownSubstitutionAllergens))

const costEstimate = computed(() => {
  let total = 0, pricedCount = 0, complete = true
  for (const ingredient of scaledIngredients.value) {
    if (ingredient.is_optional) continue
    if (ingredient.usedUnitCost <= 0 || !ingredient.usedPriceComplete) { complete = false; continue }
    total += ingredient.usedQuantity * ingredient.usedUnitCost
    pricedCount += 1
  }
  return { total, perPortion: portions.value > 0 ? total / portions.value : 0, complete: complete && pricedCount > 0, pricedCount, requiredCount: scaledIngredients.value.filter(item => !item.is_optional).length }
})
const totalStepMinutes = computed(() => steps.value.reduce((sum, step) => sum + step.time_minutes, 0))

function clearTimers() {
  for (const interval of runningTimers.values()) clearInterval(interval)
  runningTimers.clear()
  activeTimers.value = []
}
function initializeCooking() {
  clearTimers()
  const requestedPortions = Number(props.initialPortions ?? props.recipe?.portions_base ?? 2)
  portions.value = Math.min(100, Math.max(1, Number.isFinite(requestedPortions) ? requestedPortions : 2))
  completedSteps.value = []
  preparedIngredientKeys.value = []
  kitchenPhase.value = 'prep'
  ingredientsPanelVisible.value = true
  activeStepIndex.value = 0
  finishedTimers.value = []
  substitutionSelections.value = {}
  leftoverPortions.value = 0
  leftoverLocation.value = 'fridge'
  leftoverSaved.value = false
  leftoverError.value = ''
  remainingSeconds.value = Object.fromEntries(steps.value.filter(step => step.time_minutes > 0).map(step => [step.step, step.time_minutes * 60]))
}
watch(
  () => [props.isOpen, props.recipe?.id, props.initialPortions] as const,
  ([open]) => {
    if (open) {
      initializeCooking()
      void loadRecipePantryItems(props.recipe)
    } else {
      stockLookupGeneration += 1
      clearTimers()
    }
  },
  { immediate: true }
)

interface ScreenWakeLockSentinelLike {
  release: () => Promise<void>
  addEventListener: (type: 'release', listener: EventListener, options?: AddEventListenerOptions | boolean) => void
}

interface ScreenWakeLockApiLike {
  request: (type: 'screen') => Promise<ScreenWakeLockSentinelLike>
}

let screenWakeLock: ScreenWakeLockSentinelLike | null = null
let screenWakeLockRequestInFlight = false
let screenWakeLockGeneration = 0
let visibilityListenerRegistered = false

async function releaseScreenWakeLock() {
  const sentinel = screenWakeLock
  screenWakeLock = null
  if (!sentinel) return
  try {
    await sentinel.release()
  } catch {
    // The browser may already have released the lock.
  }
}

async function requestScreenWakeLock() {
  if (
    typeof navigator === 'undefined' ||
    typeof document === 'undefined' ||
    !props.isOpen ||
    !props.recipe ||
    document.visibilityState !== 'visible' ||
    screenWakeLock ||
    screenWakeLockRequestInFlight
  ) return

  const wakeLockApi = (navigator as Navigator & { wakeLock?: ScreenWakeLockApiLike }).wakeLock
  if (!wakeLockApi?.request) return

  const requestGeneration = screenWakeLockGeneration
  screenWakeLockRequestInFlight = true
  try {
    const sentinel = await wakeLockApi.request('screen')
    if (
      requestGeneration !== screenWakeLockGeneration ||
      !props.isOpen ||
      !props.recipe ||
      document.visibilityState !== 'visible'
    ) {
      try {
        await sentinel.release()
      } catch {
        // Ignore a stale lock that the browser has already released.
      }
      return
    }

    screenWakeLock = sentinel
    sentinel.addEventListener('release', () => {
      if (screenWakeLock === sentinel) screenWakeLock = null
    }, { once: true })
  } catch {
    // Wake Lock is optional: unsupported browsers and denied requests keep working normally.
  } finally {
    screenWakeLockRequestInFlight = false
    if (
      requestGeneration !== screenWakeLockGeneration &&
      props.isOpen &&
      props.recipe &&
      typeof document !== 'undefined' &&
      document.visibilityState === 'visible' &&
      !screenWakeLock
    ) {
      void requestScreenWakeLock()
    }
  }
}

function handleWakeLockVisibilityChange() {
  if (typeof document === 'undefined') return
  if (document.visibilityState === 'visible') {
    void requestScreenWakeLock()
  } else {
    screenWakeLockGeneration += 1
    void releaseScreenWakeLock()
  }
}

watch(
  () => props.isOpen && !!props.recipe,
  (active) => {
    if (typeof document === 'undefined') return
    if (active) {
      if (!visibilityListenerRegistered) {
        document.addEventListener('visibilitychange', handleWakeLockVisibilityChange)
        visibilityListenerRegistered = true
      }
      void requestScreenWakeLock()
    } else {
      if (visibilityListenerRegistered) {
        document.removeEventListener('visibilitychange', handleWakeLockVisibilityChange)
        visibilityListenerRegistered = false
      }
      screenWakeLockGeneration += 1
      void releaseScreenWakeLock()
    }
  },
  { immediate: true }
)

function chooseSubstitution(ingredientKey: string, substituteName: string | null, preparationKey: string) {
  // A different product must be prepared from scratch: never carry its checkbox state over.
  preparedIngredientKeys.value = preparedIngredientKeys.value.filter(key => key !== preparationKey)
  substitutionSelections.value = {
    ...substitutionSelections.value,
    [ingredientKey]: substituteName
  }
}

function toggleStep(step: number, checked: boolean) {
  completedSteps.value = checked ? [...new Set([...completedSteps.value, step])] : completedSteps.value.filter(item => item !== step)
}
function handleStepChange(step: number, event: Event) { toggleStep(step, (event.target as HTMLInputElement).checked) }
function toggleIngredientPrepared(key: string, checked: boolean) {
  preparedIngredientKeys.value = checked
    ? [...new Set([...preparedIngredientKeys.value, key])]
    : preparedIngredientKeys.value.filter(item => item !== key)
}
function handleIngredientPrepared(key: string, event: Event) {
  toggleIngredientPrepared(key, (event.target as HTMLInputElement).checked)
}
function resetPreparedIngredients() {
  preparedIngredientKeys.value = []
}
function resetSteps() { completedSteps.value = [] }
function startKitchenSteps() {
  activeStepIndex.value = 0
  ingredientsPanelVisible.value = true
  kitchenPhase.value = 'steps'
}
function toggleIngredientsPanel() {
  ingredientsPanelVisible.value = !ingredientsPanelVisible.value
}
function previousKitchenStep() {
  if (activeStepIndex.value <= 0) {
    kitchenPhase.value = 'prep'
    return
  }
  activeStepIndex.value -= 1
}
function nextKitchenStep() {
  if (activeStepIndex.value < steps.value.length - 1) activeStepIndex.value += 1
}

let stepTouchStart: { x: number; y: number; ignored: boolean } | null = null

function isInteractiveStepTarget(target: EventTarget | null): boolean {
  return target instanceof Element && !!target.closest('button, input, select, textarea, a, [role="button"]')
}

function handleStepTouchStart(event: TouchEvent) {
  if (event.touches.length !== 1) {
    stepTouchStart = null
    return
  }
  const touch = event.touches[0]
  stepTouchStart = {
    x: touch.clientX,
    y: touch.clientY,
    ignored: isInteractiveStepTarget(event.target)
  }
}

function handleStepTouchEnd(event: TouchEvent) {
  const start = stepTouchStart
  stepTouchStart = null
  if (!start || start.ignored || event.changedTouches.length !== 1) return

  const touch = event.changedTouches[0]
  const deltaX = touch.clientX - start.x
  const deltaY = touch.clientY - start.y
  const horizontalDistance = Math.abs(deltaX)
  const verticalDistance = Math.abs(deltaY)

  // Require a deliberate horizontal gesture; vertical reading/scrolling stays native.
  if (horizontalDistance < 60 || horizontalDistance < verticalDistance * 1.25) return
  if (deltaX < 0) nextKitchenStep()
  else previousKitchenStep()
}

function handleStepTouchCancel() {
  stepTouchStart = null
}

function handleCookingKeydown(event: KeyboardEvent) {
  if (
    kitchenPhase.value !== 'steps' ||
    event.defaultPrevented ||
    event.isComposing ||
    event.altKey ||
    event.ctrlKey ||
    event.metaKey ||
    event.shiftKey
  ) return

  const target = event.target
  if (
    target instanceof Element &&
    target.closest('input, textarea, select, [contenteditable=""], [contenteditable="true"], [role="textbox"], [role="spinbutton"], [role="slider"], [role="combobox"], [role="listbox"]')
  ) return

  if (event.key === 'ArrowLeft') {
    event.preventDefault()
    previousKitchenStep()
  } else if (event.key === 'ArrowRight') {
    event.preventDefault()
    nextKitchenStep()
  }
}

function toggleTimer(step: CookingStep) {
  const existing = runningTimers.get(step.step)
  if (existing) {
    clearInterval(existing)
    runningTimers.delete(step.step)
    activeTimers.value = activeTimers.value.filter(item => item !== step.step)
    return
  }
  if (step.time_minutes <= 0 || finishedTimers.value.includes(step.step)) return
  if (remainingSeconds.value[step.step] === undefined || remainingSeconds.value[step.step] <= 0) remainingSeconds.value[step.step] = step.time_minutes * 60
  const interval = setInterval(() => {
    const next = Math.max(0, (remainingSeconds.value[step.step] ?? 0) - 1)
    remainingSeconds.value[step.step] = next
    if (next === 0) {
      clearInterval(interval)
      runningTimers.delete(step.step)
      activeTimers.value = activeTimers.value.filter(item => item !== step.step)
      finishedTimers.value = [...new Set([...finishedTimers.value, step.step])]
    }
  }, 1000)
  runningTimers.set(step.step, interval)
  activeTimers.value = [...new Set([...activeTimers.value, step.step])]
}
function resetTimer(step: CookingStep) {
  const interval = runningTimers.get(step.step)
  if (interval) clearInterval(interval)
  runningTimers.delete(step.step)
  activeTimers.value = activeTimers.value.filter(item => item !== step.step)
  finishedTimers.value = finishedTimers.value.filter(item => item !== step.step)
  remainingSeconds.value[step.step] = step.time_minutes * 60
}
function localDateAfterDays(days: number): string | undefined {
  if (days <= 0) return undefined
  const date = new Date()
  date.setDate(date.getDate() + days)
  return [date.getFullYear(), String(date.getMonth() + 1).padStart(2, '0'), String(date.getDate()).padStart(2, '0')].join('-')
}

async function saveLeftovers() {
  const recipe = props.recipe
  if (!recipe || leftoverPortions.value <= 0 || leftoverSaving.value) return
  leftoverSaving.value = true
  leftoverError.value = ''
  try {
    const days = leftoverLocation.value === 'fridge'
      ? (recipe.storage?.fridge_days ?? 0)
      : (recipe.storage?.freezer_days ?? 0)
    await pantryStore.createPantryItem({
      name: recipe.title + ' — ' + t('pantry.view.recipeCooking.leftoversSuffix'),
      category: 'other',
      quantity: Math.min(100, Math.max(0.1, Number(leftoverPortions.value))),
      unit: 'pz',
      min_threshold: 0,
      location: leftoverLocation.value,
      cost: 0,
      unit_cost: 0,
      source_recipe_id: recipe.id,
      ...(localDateAfterDays(days) ? { expiration_date: localDateAfterDays(days) } : {})
    })
    void Promise.allSettled([
      pantryStore.fetchLowStockItems(),
      pantryStore.fetchExpiringItems(),
      pantryStore.fetchCookableRecipeCount()
    ])
    leftoverSaved.value = true
    leftoverPortions.value = 0
  } catch {
    leftoverError.value = t('pantry.view.recipeCooking.leftoversSaveFailed')
  } finally {
    leftoverSaving.value = false
  }
}

function formatTimer(step: CookingStep): string {
  const seconds = remainingSeconds.value[step.step] ?? step.time_minutes * 60
  return Math.floor(seconds / 60).toString().padStart(2, '0') + ':' + (seconds % 60).toString().padStart(2, '0')
}
onBeforeUnmount(() => {
  stockLookupGeneration += 1
  clearTimers()
  if (visibilityListenerRegistered && typeof document !== 'undefined') {
    document.removeEventListener('visibilitychange', handleWakeLockVisibilityChange)
    visibilityListenerRegistered = false
  }
  screenWakeLockGeneration += 1
  void releaseScreenWakeLock()
})
</script>

<template>
  <Teleport to="body">
    <div v-if="isOpen && recipe" class="recipe-cook-backdrop" @click.self="emit('close')">
      <section class="recipe-cook-dialog" role="dialog" aria-modal="true" aria-labelledby="recipe-cook-title" aria-keyshortcuts="ArrowLeft ArrowRight" @keydown="handleCookingKeydown">
        <header class="recipe-cook-header">
          <div class="recipe-cook-title-group">
            <p class="recipe-cook-eyebrow">{{ t('pantry.view.recipeCooking.mode') }}</p>
            <h2 id="recipe-cook-title">{{ recipe.title }}</h2>
            <div class="recipe-cook-meta">
              <span v-if="recipe.prep_time_minutes"><Clock :size="14" /> {{ t('pantry.view.recipeCooking.prepTime', { minutes: recipe.prep_time_minutes }) }}</span>
              <span v-if="recipe.cook_time_minutes"><Clock :size="14" /> {{ t('pantry.view.recipeCooking.cookTime', { minutes: recipe.cook_time_minutes }) }}</span>
              <span><Users :size="14" /> {{ portions }} {{ t('pantry.view.recipeCooking.portions') }}</span>
            </div>
            <ul v-if="recipe.tags?.length" class="recipe-cook-chip-list recipe-cook-tags"><li v-for="tag in recipe.tags" :key="tag">#{{ tag }}</li></ul>
          </div>
          <button type="button" class="recipe-cook-close" :aria-label="t('pantry.view.recipeCooking.close')" @click="emit('close')"><X :size="20" /></button>
        </header>

        <div class="recipe-cook-body" :class="{ 'recipe-cook-body--prep': kitchenPhase === 'prep', 'recipe-cook-body--guided': kitchenPhase === 'steps', 'recipe-cook-body--guided-ingredients-hidden': kitchenPhase === 'steps' && !ingredientsPanelVisible }" data-modal-scrollable>
          <div v-if="allRecipeAllergens.length || hasUnknownSubstitutionAllergens" class="recipe-cook-allergens" role="alert">
            <div class="allergen-heading"><AlertTriangle :size="18" /><strong>{{ t('pantry.view.recipeCooking.allergenWarning') }}</strong></div>
            <ul v-if="allRecipeAllergens.length" class="recipe-cook-chip-list"><li v-for="allergen in allRecipeAllergens" :key="allergen">{{ allergen }}</li></ul>
            <p>{{ t('pantry.view.recipeCooking.allergenHint') }}</p>
            <p v-if="hasUnknownSubstitutionAllergens" class="recipe-cook-allergen-unknown">{{ t('pantry.view.recipeCooking.substitutionAllergensUnknown') }}</p>
          </div>

          <div class="recipe-cook-progress" role="status" aria-live="polite">
            <div class="recipe-cook-progress-top"><strong>{{ t('pantry.view.recipeCooking.progress') }}</strong><span>{{ completedCount }}/{{ steps.length }} · {{ progress }}%</span></div>
            <div class="recipe-cook-progress-track"><span :style="{ width: progress + '%' }"></span></div>
          </div>

          <div v-if="kitchenPhase === 'prep'" class="recipe-cook-prep">
          <section class="recipe-cook-section recipe-cook-portions">
            <label for="recipe-cook-portions">{{ t('pantry.view.recipeCooking.adjustPortions') }}</label>
            <input id="recipe-cook-portions" v-model.number="portions" type="number" min="1" max="100" inputmode="numeric" />
          </section>

          <section v-if="recipe.appliances?.length" class="recipe-cook-section" data-testid="recipe-cook-appliances"><h3>{{ t('pantry.view.recipeCooking.appliances') }}</h3><ul class="recipe-cook-chip-list"><li v-for="item in recipe.appliances" :key="item">{{ item }}</li></ul></section>
          <section v-if="recipe.equipment?.length" class="recipe-cook-section"><h3>{{ t('pantry.view.recipeCooking.equipment') }}</h3><ul class="recipe-cook-chip-list"><li v-for="item in recipe.equipment" :key="item">{{ item }}</li></ul></section>

          <section v-if="recipe.prep_ahead?.length" class="recipe-cook-section">
            <h3>{{ t('pantry.view.recipeCooking.prepAhead') }}</h3>
            <div v-for="task in recipe.prep_ahead" :key="task.title" class="recipe-cook-info-card">
              <strong>{{ task.title }}</strong><small v-if="task.duration_minutes">{{ t('pantry.view.recipeCooking.stepTime', { minutes: task.duration_minutes }) }}</small><p v-if="task.notes">{{ task.notes }}</p>
            </div>
          </section>



          <section v-if="recipe.nutrition" class="recipe-cook-section">
            <h3>{{ t('pantry.view.recipeCooking.nutrition') }}</h3>
            <p class="recipe-cook-muted">{{ t('pantry.view.recipeCooking.nutritionPerPortion') }}</p>
            <div class="recipe-cook-nutrition-grid">
              <div><strong>{{ recipe.nutrition.calories_kcal }}</strong><small>kcal</small></div>
              <div><strong>{{ recipe.nutrition.protein_g }} g</strong><small>{{ t('pantry.view.recipeCooking.protein') }}</small></div>
              <div><strong>{{ recipe.nutrition.carbs_g }} g</strong><small>{{ t('pantry.view.recipeCooking.carbs') }}</small></div>
              <div><strong>{{ recipe.nutrition.fat_g }} g</strong><small>{{ t('pantry.view.recipeCooking.fat') }}</small></div>
              <div><strong>{{ recipe.nutrition.fiber_g }} g</strong><small>{{ t('pantry.view.recipeCooking.fiber') }}</small></div>
            </div>
            <p class="recipe-cook-muted">{{ t('pantry.view.recipeCooking.nutritionDisclaimer') }}</p>
          </section>

          <section v-if="recipe.storage && (recipe.storage.fridge_days || recipe.storage.freezer_days || recipe.storage.notes)" class="recipe-cook-section">
            <h3>{{ t('pantry.view.recipeCooking.storage') }}</h3>
            <div class="recipe-cook-info-card">
              <p v-if="recipe.storage.fridge_days">{{ t('pantry.view.recipeCooking.fridgeStorage', { days: recipe.storage.fridge_days }) }}</p>
              <p v-if="recipe.storage.freezer_days">{{ t('pantry.view.recipeCooking.freezerStorage', { days: recipe.storage.freezer_days }) }}</p>
              <p v-if="recipe.storage.notes">{{ recipe.storage.notes }}</p>
            </div>
            <p class="recipe-cook-muted">{{ t('pantry.view.recipeCooking.storageDisclaimer') }}</p>
          </section>

          <section class="recipe-cook-section recipe-leftovers-section">
            <h3>{{ t('pantry.view.recipeCooking.leftoversTitle') }}</h3>
            <p class="recipe-cook-muted">{{ t('pantry.view.recipeCooking.leftoversDescription') }}</p>
            <div class="recipe-leftovers-controls">
              <label>
                <span>{{ t('pantry.view.recipeCooking.leftoverPortions') }}</span>
                <input v-model.number="leftoverPortions" type="number" min="0" max="100" step="0.5" inputmode="decimal" />
              </label>
              <label>
                <span>{{ t('pantry.view.recipeCooking.leftoverLocation') }}</span>
                <select v-model="leftoverLocation">
                  <option value="fridge">{{ t('pantry.view.recipeCooking.fridge') }}</option>
                  <option value="freezer">{{ t('pantry.view.recipeCooking.freezer') }}</option>
                </select>
              </label>
              <button type="button" class="recipe-leftover-save" :disabled="leftoverPortions <= 0 || leftoverSaving" @click="saveLeftovers">
                {{ leftoverSaving ? t('pantry.view.recipeCooking.savingLeftovers') : t('pantry.view.recipeCooking.saveLeftovers') }}
              </button>
            </div>
            <p v-if="leftoverLocation === 'fridge' && !recipe.storage?.fridge_days || leftoverLocation === 'freezer' && !recipe.storage?.freezer_days" class="recipe-cook-muted">{{ t('pantry.view.recipeCooking.leftoverExpiryManual') }}</p>
            <p v-if="leftoverSaved" class="recipe-leftover-success" role="status">{{ t('pantry.view.recipeCooking.leftoversSaved') }}</p>
            <p v-if="leftoverError" class="recipe-cook-error" role="alert">{{ leftoverError }}</p>
          </section>

          <section class="recipe-cook-section">
            <div class="recipe-cook-section-heading"><h3>{{ t('pantry.view.recipeCooking.cost') }}</h3><span v-if="costEstimate.complete" class="recipe-cook-cost-value">{{ costEstimate.perPortion.toLocaleString(undefined, { style: 'currency', currency: 'EUR' }) }} / {{ t('pantry.view.recipeCooking.portion') }}</span></div>
            <p v-if="costEstimate.complete" class="recipe-cook-muted">{{ t('pantry.view.recipeCooking.costTotal', { total: costEstimate.total.toLocaleString(undefined, { style: 'currency', currency: 'EUR' }), count: portions }) }}</p>
            <p v-else class="recipe-cook-muted">{{ t('pantry.view.recipeCooking.costIncomplete') }}</p>
            <p class="recipe-cook-muted">{{ t('pantry.view.recipeCooking.costDisclaimer') }}</p>
          </section>

          </div>
          <section v-if="kitchenPhase !== 'steps' || ingredientsPanelVisible" class="recipe-cook-section recipe-cook-ingredients-panel" data-testid="recipe-cook-ingredients-panel">
            <div class="recipe-cook-ingredients-heading">
              <h3>{{ t('pantry.view.recipeCooking.ingredients') }}</h3>
              <span data-testid="ingredients-prep-progress" role="status" aria-live="polite">{{ t('pantry.view.recipeCooking.ingredientsPreparedCount', { count: preparedIngredientCount, total: scaledIngredients.length }) }}</span>
              <button v-if="preparedIngredientCount > 0" type="button" class="recipe-cook-reset recipe-cook-reset-ingredients" data-testid="reset-prepared-ingredients" @click="resetPreparedIngredients">
                <RotateCcw :size="13" /> {{ t('pantry.view.recipeCooking.resetIngredients') }}
              </button>
            </div>
            <ul class="recipe-cook-ingredients">
              <li v-for="(ingredient, index) in scaledIngredients" :key="ingredient.id || ingredient.name + index" :class="{ 'ingredient-has-allergen': ingredient.usedAllergens.length, 'is-prepared': preparedIngredientKeys.includes(ingredient.prepKey) }">
                <div class="recipe-cook-ingredient-name">
                  <label class="recipe-cook-ingredient-check">
                    <input
                      type="checkbox"
                      :checked="preparedIngredientKeys.includes(ingredient.prepKey)"
                      :aria-label="t('pantry.view.recipeCooking.markIngredientPrepared', { name: ingredient.usedName })"
                      @change="handleIngredientPrepared(ingredient.prepKey, $event)"
                    />
                    <span class="recipe-cook-ingredient-label">{{ ingredient.usedName }}<small v-if="ingredient.is_optional"> · {{ t('pantry.view.recipeCooking.optional') }}</small></span>
                  </label>
                  <span v-if="ingredient.usedAllergens.length" class="ingredient-allergen-label"><AlertTriangle :size="12" /> {{ ingredient.usedAllergens.join(', ') }}</span>
                  <span v-else-if="ingredient.hasUnknownSubstitutionAllergens" class="ingredient-allergen-unknown">{{ t('pantry.view.recipeCooking.substitutionAllergensUnknown') }}</span>
                  <span
                    :class="['ingredient-stock-label', stockLookupStatus !== 'ready' ? 'stock-checking' : ingredient.available ? 'stock-available' : 'stock-missing']"
                    :data-stock-status="stockLookupStatus"
                  >{{ stockLookupStatus === 'loading'
                    ? t('pantry.view.recipeCooking.stockChecking')
                    : stockLookupStatus === 'unavailable'
                      ? t('pantry.view.recipeCooking.stockCheckUnavailable')
                      : ingredient.available
                        ? t('pantry.view.recipeCooking.stockAvailable')
                        : t('pantry.view.recipeCooking.stockMissing') }}</span>
                  <div v-if="ingredient.alternatives.length" class="ingredient-substitutions">
                    <span class="substitution-heading">{{ t('pantry.view.recipeCooking.substitutions') }}:</span>
                    <button v-if="ingredient.chosenSubstitution" type="button" class="substitution-choice" @click="chooseSubstitution(ingredient.selectionKey, null, ingredient.prepKey)">{{ t('pantry.view.recipeCooking.useOriginalIngredient') }}</button>
                    <button v-for="sub in ingredient.alternatives" :key="sub.name" type="button" :class="['substitution-choice', { 'substitution-available': sub.available, selected: ingredient.chosenSubstitution?.name === sub.name }]" :aria-pressed="ingredient.chosenSubstitution?.name === sub.name" @click="chooseSubstitution(ingredient.selectionKey, sub.name, ingredient.prepKey)">
                      {{ sub.name }} ({{ sub.scaledQuantity }} {{ sub.unit }}) · {{ sub.available ? t('pantry.view.recipeCooking.stockAvailable') : t('pantry.view.recipeCooking.stockMissing') }}
                    </button>
                  </div>
                </div>
                <strong>{{ ingredient.usedQuantity }} {{ ingredient.usedUnit }}</strong>
              </li>
            </ul>
          </section>
          <section v-if="kitchenPhase === 'steps'" class="recipe-cook-section recipe-cook-guided-steps" data-testid="guided-cooking-steps">
            <div class="recipe-cook-section-heading"><button type="button" class="recipe-cook-ingredients-toggle" data-testid="toggle-cooking-ingredients" :aria-expanded="ingredientsPanelVisible" @click="toggleIngredientsPanel">{{ ingredientsPanelVisible ? t('pantry.view.recipeCooking.hideIngredients') : t('pantry.view.recipeCooking.showIngredients') }}</button><h3>{{ t('pantry.view.recipeCooking.steps') }} · {{ activeStepIndex + 1 }}/{{ steps.length }}</h3><button v-if="completedCount" type="button" class="recipe-cook-reset" @click="resetSteps"><RotateCcw :size="14" /> {{ t('pantry.view.recipeCooking.reset') }}</button></div>
            <p v-if="!activeStep" class="recipe-cook-empty">{{ t('pantry.view.recipeCooking.noSteps') }}</p>
            <article v-else :class="['recipe-cook-step', { completed: completedSteps.includes(activeStep.step) }]" data-testid="recipe-cook-step-card" @touchstart.passive="handleStepTouchStart" @touchend.passive="handleStepTouchEnd" @touchcancel.passive="handleStepTouchCancel">
              <label class="recipe-cook-step-main">
                <input type="checkbox" :checked="completedSteps.includes(activeStep.step)" @change="handleStepChange(activeStep.step, $event)" />
                <span class="recipe-cook-step-number">{{ activeStep.step }}</span>
                <span class="recipe-cook-step-content"><span class="recipe-cook-step-text">{{ activeStep.text }}</span><small v-if="activeStep.prep_ahead" class="prep-ahead-badge">{{ t('pantry.view.recipeCooking.prepAheadStep') }}</small></span>
                <CheckCircle2 v-if="completedSteps.includes(activeStep.step)" :size="19" class="recipe-cook-step-done" />
              </label>
              <img v-if="activeStep.image_url" :src="activeStep.image_url" :alt="t('pantry.view.recipeCooking.stepPhoto', { number: activeStep.step })" class="recipe-cook-step-image" />
              <div v-if="activeStep.time_minutes > 0" class="recipe-step-timer">
                <span><Clock :size="13" /> {{ t('pantry.view.recipeCooking.stepTime', { minutes: activeStep.time_minutes }) }}</span>
                <strong :class="{ 'timer-finished': finishedTimers.includes(activeStep.step) }">{{ finishedTimers.includes(activeStep.step) ? t('pantry.view.recipeCooking.timerDone') : formatTimer(activeStep) }}</strong>
                <button type="button" @click="toggleTimer(activeStep)">
                  <Pause v-if="activeTimers.includes(activeStep.step)" :size="14" /><Play v-else :size="14" />
                  {{ activeTimers.includes(activeStep.step) ? t('pantry.view.recipeCooking.pauseTimer') : t('pantry.view.recipeCooking.startTimer') }}
                </button>
                <button type="button" class="timer-reset" :aria-label="t('pantry.view.recipeCooking.resetTimer')" @click="resetTimer(activeStep)"><RotateCcw :size="14" /></button>
              </div>
            </article>
            <p v-if="steps.length > 1" class="recipe-cook-swipe-hint" data-testid="recipe-cook-swipe-hint">{{ t('pantry.view.recipeCooking.swipeStepsHint') }}</p>
            <p v-if="steps.length && progress === 100" class="recipe-cook-finished" role="status">{{ t('pantry.view.recipeCooking.allDone') }}</p>
          </section>
          <section v-if="kitchenPhase === 'prep' && recipe.personal_notes" class="recipe-cook-section" data-testid="recipe-cook-personal-notes"><h3>{{ t('pantry.view.recipeCooking.personalNotes') }}</h3><p class="recipe-cook-notes">{{ recipe.personal_notes }}</p></section>
          <section v-if="kitchenPhase === 'prep' && recipe.family_rating" class="recipe-cook-section"><h3>{{ t('pantry.view.recipeCooking.familyRating') }}</h3><p class="recipe-cook-rating">★ {{ recipe.family_rating.toFixed(1) }}/5</p></section>
        </div>

        <footer class="recipe-cook-footer">
          <span v-if="totalStepMinutes > 0"><Timer :size="14" /> {{ t('pantry.view.recipeCooking.stepTimeTotal', { minutes: totalStepMinutes }) }}</span>
          <div v-if="kitchenPhase === 'prep'" class="recipe-cook-navigation">
            <button type="button" class="recipe-cook-close-action recipe-cook-secondary" data-testid="recipe-cook-close-action" @click="emit('close')">{{ t('pantry.view.recipeCooking.close') }}</button>
            <button type="button" class="recipe-cook-close-action" data-testid="recipe-cook-start-steps" @click="startKitchenSteps">{{ t('pantry.view.recipeCooking.startSteps') }}</button>
          </div>
          <div v-else class="recipe-cook-navigation">
            <button type="button" class="recipe-cook-close-action recipe-cook-secondary" @click="previousKitchenStep">{{ t('pantry.view.recipeCooking.previousStep') }}</button>
            <button v-if="activeStepIndex < steps.length - 1" type="button" class="recipe-cook-close-action" @click="nextKitchenStep">{{ t('pantry.view.recipeCooking.nextStep') }}</button>
            <button v-else type="button" class="recipe-cook-close-action" @click="emit('close')">{{ t('pantry.view.recipeCooking.close') }}</button>
          </div>
        </footer>
      </section>
    </div>
  </Teleport>
</template>

<style scoped>
.recipe-cook-backdrop{position:fixed;inset:0;z-index:1090;display:flex;align-items:center;justify-content:center;padding:16px;background:rgba(3,8,18,.78);overscroll-behavior:contain}
.recipe-cook-dialog{width:min(820px,100%);max-height:min(92dvh,960px);min-height:0;display:flex;flex-direction:column;overflow:hidden;border:1px solid var(--border-card,rgba(255,255,255,.14));border-radius:20px;background:var(--bg-surface,#111827);color:var(--text-main,#f8fafc);box-shadow:0 24px 80px rgba(0,0,0,.45)}
.recipe-cook-header{display:flex;align-items:flex-start;justify-content:space-between;gap:14px;padding:20px 22px 16px;border-bottom:1px solid var(--border-card,rgba(255,255,255,.12));flex:0 0 auto}
.recipe-cook-title-group{min-width:0}.recipe-cook-eyebrow{margin:0 0 5px;color:var(--primary,#60a5fa);font-size:.72rem;font-weight:750;letter-spacing:.08em;text-transform:uppercase}
.recipe-cook-header h2{margin:0;font-size:1.35rem;overflow-wrap:anywhere}
.recipe-cook-meta{display:flex;flex-wrap:wrap;gap:10px 16px;margin-top:10px;color:var(--text-muted,#94a3b8);font-size:.82rem}
.recipe-cook-meta span{display:inline-flex;align-items:center;gap:5px}
.recipe-cook-close{width:42px;height:42px;flex:0 0 42px;border:1px solid var(--border-card,rgba(255,255,255,.14));border-radius:11px;background:transparent;color:inherit;cursor:pointer}
.recipe-cook-body{min-height:0;flex:1 1 auto;overflow-y:auto;overscroll-behavior:contain;-webkit-overflow-scrolling:touch;padding:18px 22px;display:flex;flex-direction:column;gap:16px}
.recipe-cook-progress{padding:13px 15px;border:1px solid var(--border-card,rgba(255,255,255,.12));border-radius:13px}
.recipe-cook-progress-top{display:flex;justify-content:space-between;gap:12px;font-size:.86rem}
.recipe-cook-progress-top span{color:var(--text-muted,#94a3b8);font-variant-numeric:tabular-nums}
.recipe-cook-progress-track{height:8px;margin-top:10px;overflow:hidden;border-radius:10px;background:rgba(148,163,184,.18)}
.recipe-cook-progress-track span{display:block;height:100%;border-radius:inherit;background:var(--success,#10b981);transition:width .2s ease}
.recipe-cook-section{display:flex;flex:0 0 auto;flex-direction:column;gap:9px;width:100%;min-width:0;align-self:stretch}.recipe-cook-section h3{margin:0;font-size:.98rem;line-height:1.35;overflow-wrap:anywhere}
.recipe-cook-portions{display:grid;grid-template-columns:minmax(0,1fr) 88px;align-items:center;column-gap:12px}.recipe-cook-portions label{min-width:0;font-weight:650;font-size:.9rem;line-height:1.35;overflow-wrap:anywhere;white-space:normal}
.recipe-cook-portions input{width:100%;min-width:0;min-height:42px;box-sizing:border-box;padding:5px 10px;border:1px solid var(--border-card,rgba(255,255,255,.16));border-radius:9px;background:rgba(255,255,255,.04);color:inherit;font:inherit;justify-self:end}
.recipe-cook-chip-list{display:flex;flex-wrap:wrap;gap:7px;padding:0;margin:0;list-style:none;min-width:0;max-width:100%}
.recipe-cook-chip-list li{flex:0 1 auto;min-width:0;max-width:100%;padding:7px 10px;border-radius:9px;background:rgba(59,130,246,.11);border:1px solid rgba(59,130,246,.22);font-size:.83rem;line-height:1.4;white-space:normal;overflow-wrap:anywhere}
.recipe-cook-tags{margin-top:10px}.recipe-cook-allergens{display:flex;flex-direction:column;gap:8px;padding:13px 14px;border:1px solid rgba(245,158,11,.45);border-radius:13px;background:rgba(245,158,11,.08)}
.allergen-heading{display:flex;align-items:center;gap:8px;color:var(--warning,#fbbf24)}
.recipe-cook-allergens p{margin:0;color:var(--text-muted,#94a3b8);font-size:.8rem}
.ingredient-allergen-unknown{color:var(--warning,#fbbf24);font-size:.76rem;font-weight:650}
.recipe-cook-ingredients-heading{display:flex;align-items:center;flex-wrap:wrap;gap:7px 12px}.recipe-cook-ingredients-heading h3{margin-right:auto}.recipe-cook-ingredients-heading>[data-testid="ingredients-prep-progress"]{color:var(--text-muted,#94a3b8);font-size:.76rem;font-variant-numeric:tabular-nums}.recipe-cook-reset-ingredients{min-height:32px;padding:3px 6px;font-size:.74rem}
.recipe-cook-ingredients{display:grid;gap:0;padding:0;margin:0;list-style:none;border:1px solid var(--border-card,rgba(255,255,255,.12));border-radius:12px;overflow:hidden}
.recipe-cook-ingredients li{display:flex;align-items:flex-start;justify-content:space-between;gap:12px;padding:10px 13px;border-bottom:1px solid var(--border-card,rgba(255,255,255,.08));font-size:.86rem}
.recipe-cook-ingredients li:last-child{border-bottom:0}.recipe-cook-ingredients li.ingredient-has-allergen{background:rgba(245,158,11,.06)}
.recipe-cook-ingredient-name{display:flex;flex-direction:column;gap:4px;min-width:0}.recipe-cook-ingredient-check{display:flex;align-items:flex-start;gap:8px;min-width:0;cursor:pointer}.recipe-cook-ingredient-check input{width:22px;height:22px;flex:0 0 22px;margin:0;accent-color:var(--success,#10b981)}.recipe-cook-ingredient-label{min-width:0;line-height:1.4;overflow-wrap:anywhere}.recipe-cook-ingredients li.is-prepared .recipe-cook-ingredient-label{text-decoration:line-through;color:var(--text-muted,#94a3b8)}
.recipe-cook-ingredients small{color:var(--text-muted,#94a3b8)}.recipe-cook-ingredients strong{flex:0 0 auto;font-variant-numeric:tabular-nums}
.ingredient-allergen-label{display:inline-flex;align-items:center;gap:4px;color:var(--warning,#fbbf24);font-size:.76rem;font-weight:650}
.ingredient-stock-label{width:max-content;padding:2px 6px;border-radius:6px;font-size:.73rem;font-weight:650}
.ingredient-stock-label.stock-available{color:var(--success,#10b981);background:rgba(16,185,129,.08)}
.ingredient-stock-label.stock-missing{color:var(--warning,#fbbf24);background:rgba(245,158,11,.08)}.ingredient-stock-label.stock-checking{color:var(--text-muted,#94a3b8);background:rgba(148,163,184,.12)}
.ingredient-substitutions{display:flex;flex-wrap:wrap;align-items:center;gap:5px;color:var(--text-muted,#94a3b8);font-size:.76rem}
.substitution-choice{padding:4px 7px;border:1px solid var(--border-card,rgba(255,255,255,.12));border-radius:7px;background:rgba(255,255,255,.04);color:inherit;font:inherit;font-size:.74rem;cursor:pointer}
.substitution-choice.substitution-available{color:var(--success,#10b981);border-color:rgba(16,185,129,.28)}
.substitution-choice.selected{outline:2px solid var(--primary,#3b82f6);outline-offset:1px}
.recipe-cook-nutrition-grid{display:grid;grid-template-columns:repeat(5,minmax(0,1fr));gap:8px}
.recipe-cook-nutrition-grid>div{display:flex;flex-direction:column;gap:3px;align-items:center;padding:10px 7px;border-radius:10px;background:rgba(255,255,255,.045);text-align:center}
.recipe-cook-nutrition-grid strong{font-size:.95rem}.recipe-cook-nutrition-grid small,.recipe-cook-muted{color:var(--text-muted,#94a3b8);font-size:.76rem}
.recipe-cook-info-card,.recipe-cook-notes{display:block;flex:0 0 auto;width:100%;min-width:0;box-sizing:border-box;padding:12px;margin:0;border:1px solid var(--border-card,rgba(255,255,255,.1));border-radius:11px;background:rgba(255,255,255,.035)}
.recipe-cook-notes{line-height:1.55;white-space:pre-wrap;overflow-wrap:anywhere;word-break:normal}
.recipe-cook-info-card p{margin:4px 0;font-size:.86rem;line-height:1.45}.recipe-cook-info-card small{color:var(--text-muted,#94a3b8)}
.recipe-leftovers-section{padding:13px;border:1px dashed var(--border-card,rgba(255,255,255,.16));border-radius:12px}
.recipe-leftovers-controls{display:grid;grid-template-columns:1fr 1fr auto;align-items:end;gap:9px}
.recipe-leftovers-controls label{display:flex;flex-direction:column;gap:5px;color:var(--text-muted,#94a3b8);font-size:.78rem}
.recipe-leftovers-controls input,.recipe-leftovers-controls select{width:100%;min-height:40px;padding:7px 9px;border:1px solid var(--border-card,rgba(255,255,255,.16));border-radius:8px;background:var(--bg-surface,#111827);color:inherit;font:inherit}
.recipe-leftover-save{min-height:40px;padding:7px 11px;border:0;border-radius:8px;background:var(--primary,#3b82f6);color:#fff;font:inherit;font-size:.8rem;font-weight:650;cursor:pointer}
.recipe-leftover-save:disabled{opacity:.5;cursor:not-allowed}
.recipe-leftover-success{margin:0;color:var(--success,#10b981);font-size:.82rem;font-weight:650}
.recipe-cook-error{margin:0;color:var(--danger,#f87171);font-size:.82rem}
.recipe-cook-prep{display:flex;flex:0 0 auto;flex-direction:column;gap:16px;width:100%;min-width:0}
.recipe-cook-body>.recipe-cook-section{flex:0 0 auto;width:100%;min-width:0}
.recipe-cook-section-heading{display:flex;align-items:center;justify-content:space-between;gap:12px}.recipe-cook-cost-value{color:var(--success,#10b981);font-weight:750;font-variant-numeric:tabular-nums}
.recipe-cook-reset{display:inline-flex;align-items:center;gap:6px;min-height:36px;border:0;background:transparent;color:var(--primary,#60a5fa);cursor:pointer;font:inherit;font-size:.8rem}
.recipe-cook-empty{margin:0;color:var(--text-muted,#94a3b8);font-size:.86rem}
.recipe-cook-step{display:flex;flex-direction:column;gap:10px;padding:12px;border:1px solid var(--border-card,rgba(255,255,255,.12));border-radius:12px;transition:background .15s,border-color .15s;touch-action:pan-y}
.recipe-cook-swipe-hint{display:none;margin:0;color:var(--text-muted,#94a3b8);font-size:.76rem;text-align:center}
.recipe-cook-step-main{display:flex;align-items:flex-start;gap:11px;min-height:30px;cursor:pointer}
.recipe-cook-step-main input{width:20px;height:20px;flex:0 0 20px;margin:2px 0 0;accent-color:var(--success,#10b981)}
.recipe-cook-step-number{display:grid;place-items:center;width:27px;height:27px;flex:0 0 27px;border-radius:9px;background:rgba(59,130,246,.16);color:var(--primary,#60a5fa);font-size:.82rem;font-weight:750}
.recipe-cook-step-content{display:flex;flex:1;min-width:0;flex-direction:column;gap:6px;font-size:.9rem;line-height:1.45}
.recipe-cook-step.completed{border-color:rgba(16,185,129,.35);background:rgba(16,185,129,.07)}
.recipe-cook-step.completed .recipe-cook-step-text{color:var(--text-muted,#94a3b8);text-decoration:line-through}
.recipe-cook-step-done{flex:0 0 auto;color:var(--success,#10b981)}
.recipe-cook-step-image{max-width:min(100%,520px);max-height:320px;object-fit:contain;align-self:center;border-radius:10px}
.prep-ahead-badge{width:max-content;padding:3px 7px;border-radius:6px;color:var(--primary,#60a5fa);background:rgba(59,130,246,.1);font-size:.74rem}
.recipe-step-timer{display:flex;align-items:center;flex-wrap:wrap;gap:9px;padding-top:9px;border-top:1px solid var(--border-card,rgba(255,255,255,.08));color:var(--text-muted,#94a3b8);font-size:.8rem}
.recipe-step-timer>span{display:inline-flex;align-items:center;gap:4px}.recipe-step-timer strong{color:var(--text-main,#f8fafc);font-variant-numeric:tabular-nums}
.recipe-step-timer strong.timer-finished{color:var(--success,#10b981)}
.recipe-step-timer button{display:inline-flex;align-items:center;gap:5px;min-height:34px;padding:5px 9px;border:1px solid var(--border-card,rgba(255,255,255,.14));border-radius:8px;background:rgba(255,255,255,.04);color:inherit;cursor:pointer}
.recipe-step-timer button.timer-reset{width:34px;justify-content:center;padding:0}
.recipe-cook-finished{margin:0;color:var(--success,#10b981);font-weight:650;font-size:.9rem}
.recipe-cook-rating{margin:0;color:var(--warning,#fbbf24);font-weight:750}
.recipe-cook-footer{display:flex;align-items:center;justify-content:space-between;gap:12px;padding:13px 22px max(13px,env(safe-area-inset-bottom));border-top:1px solid var(--border-card,rgba(255,255,255,.12));color:var(--text-muted,#94a3b8);font-size:.82rem;flex:0 0 auto}
.recipe-cook-footer span{display:inline-flex;align-items:center;gap:6px}.recipe-cook-navigation{display:flex;align-items:center;gap:8px;margin-left:auto}.recipe-cook-secondary{background:transparent;border:1px solid var(--border-card,rgba(255,255,255,.16));color:var(--text-main,#f8fafc)}.recipe-cook-guided-steps{flex:1;justify-content:center}.recipe-cook-ingredients-toggle{min-height:40px;padding:7px 11px;border:1px solid var(--border-card,rgba(255,255,255,.16));border-radius:9px;background:rgba(59,130,246,.1);color:var(--primary,#60a5fa);font:inherit;font-size:.82rem;font-weight:650;cursor:pointer;white-space:nowrap}.recipe-cook-ingredients-toggle:focus-visible{outline:2px solid var(--primary,#3b82f6);outline-offset:2px}.recipe-cook-guided-steps .recipe-cook-step{padding:clamp(18px,4vw,36px);min-height:180px;justify-content:center}.recipe-cook-guided-steps .recipe-cook-step-text{font-size:clamp(1.05rem,3vw,1.35rem);line-height:1.6}
.recipe-cook-close-action{min-height:44px;padding:0 18px;border:0;border-radius:10px;background:var(--primary,#3b82f6);color:#fff;font:inherit;font-weight:700;cursor:pointer}
/* Tablet landscape cooking workspace: keep ingredients visible beside the
   active instruction, with enough width and type size to read at arm's length. */
@media (min-width: 768px) and (orientation: landscape) {
  .recipe-cook-dialog {
    width: min(1240px, 96vw);
    max-height: 94dvh;
  }

  .recipe-cook-header {
    padding: 18px 28px 15px;
  }

  .recipe-cook-header h2 {
    font-size: clamp(1.35rem, 2vw, 1.8rem);
  }

  .recipe-cook-body {
    padding: clamp(20px, 2.2vw, 32px);
    gap: clamp(16px, 1.8vw, 22px);
  }

  .recipe-cook-body--prep,
  .recipe-cook-body--guided {
    display: grid;
    grid-template-columns: minmax(0, .92fr) minmax(0, 1.08fr);
    align-content: start;
    align-items: start;
    gap: clamp(16px, 2vw, 24px);
  }

  .recipe-cook-body--prep > .recipe-cook-allergens,
  .recipe-cook-body--prep > .recipe-cook-progress,
  .recipe-cook-body--guided > .recipe-cook-allergens,
  .recipe-cook-body--guided > .recipe-cook-progress {
    grid-column: 1 / -1;
  }

  .recipe-cook-body--prep > .recipe-cook-prep {
    grid-column: 1;
    align-self: start;
  }

  .recipe-cook-body--prep > .recipe-cook-ingredients-panel {
    grid-column: 2;
    grid-row: 3;
    align-self: start;
  }

  .recipe-cook-body--guided > .recipe-cook-ingredients-panel {
    grid-column: 1;
    align-self: start;
  }

  .recipe-cook-body--guided-ingredients-hidden > .recipe-cook-guided-steps {
    grid-column: 1 / -1;
  }

  .recipe-cook-body--guided > .recipe-cook-guided-steps {
    grid-column: 2;
    align-self: stretch;
    min-width: 0;
  }

  .recipe-cook-body--guided .recipe-cook-ingredients li {
    padding: 13px 15px;
    font-size: clamp(1rem, 1.15vw, 1.2rem);
    line-height: 1.45;
    gap: 14px;
  }

  .recipe-cook-body--guided .recipe-cook-ingredient-name {
    gap: 7px;
  }

  .recipe-cook-body--guided .recipe-cook-ingredients strong {
    font-size: 1.08em;
  }

  .recipe-cook-body--guided .recipe-cook-ingredients-panel h3,
  .recipe-cook-body--prep .recipe-cook-section h3 {
    font-size: clamp(1.05rem, 1.35vw, 1.25rem);
  }

  .recipe-cook-body--prep .recipe-cook-chip-list li {
    padding: 9px 12px;
    font-size: .94rem;
  }

  .recipe-cook-body--guided .recipe-cook-guided-steps .recipe-cook-step {
    min-height: clamp(280px, 44dvh, 480px);
    padding: clamp(22px, 2.5vw, 38px);
    gap: 18px;
    justify-content: center;
  }

  .recipe-cook-body--guided .recipe-cook-step-main {
    gap: 16px;
    min-height: 44px;
  }

  .recipe-cook-body--guided .recipe-cook-step-main input {
    width: 26px;
    height: 26px;
    flex-basis: 26px;
  }

  .recipe-cook-body--guided .recipe-cook-step-number {
    width: 38px;
    height: 38px;
    flex-basis: 38px;
    border-radius: 11px;
    font-size: 1rem;
  }

  .recipe-cook-body--guided .recipe-cook-step-content {
    gap: 10px;
    font-size: 1.08rem;
  }

  .recipe-cook-body--guided .recipe-cook-guided-steps .recipe-cook-step-text {
    font-size: clamp(1.35rem, 2.1vw, 2rem);
    line-height: 1.65;
  }

  .recipe-cook-body--guided .recipe-step-timer {
    gap: 12px;
    padding-top: 14px;
    font-size: .95rem;
  }

  .recipe-cook-body--guided .recipe-step-timer button {
    min-height: 42px;
    padding: 8px 12px;
  }

  .recipe-cook-footer {
    padding: 14px 28px max(14px, env(safe-area-inset-bottom));
  }

  .recipe-cook-close-action {
    min-height: 48px;
    padding-inline: 22px;
    font-size: .96rem;
  }

  .recipe-cook-navigation {
    gap: 12px;
  }
}

/* Short landscape viewports (common on tablets with split-screen or toolbars). */
@media (min-width: 768px) and (orientation: landscape) and (max-height: 700px) {
  .recipe-cook-dialog {
    max-height: 96dvh;
  }

  .recipe-cook-header {
    padding-block: 10px;
  }

  .recipe-cook-body {
    padding-block: 14px;
  }

  .recipe-cook-body--guided .recipe-cook-guided-steps .recipe-cook-step {
    min-height: 240px;
  }
}

@media (orientation:landscape) and (hover:none){.recipe-cook-swipe-hint{display:block}}
@media (max-width:768px){.recipe-cook-backdrop{inset:0 0 calc(66px + env(safe-area-inset-bottom,0px));z-index:1090;align-items:flex-end;padding:max(8px,env(safe-area-inset-top,0px)) 0 0;overflow:hidden}.recipe-cook-dialog{width:100%;max-height:calc(100dvh - 66px - env(safe-area-inset-top,0px) - env(safe-area-inset-bottom,0px));border-radius:18px 18px 0 0}.recipe-cook-header{padding:13px 15px 11px}.recipe-cook-header h2{font-size:1.08rem}.recipe-cook-body{padding:14px 15px;gap:13px}.recipe-cook-footer{padding:10px 15px}.recipe-cook-nutrition-grid{grid-template-columns:repeat(3,minmax(0,1fr))}.recipe-leftovers-controls{grid-template-columns:1fr 1fr}.recipe-leftover-save{grid-column:1 / -1}}
/* Compact landscape workspace for phones and shorter tablet viewports.
   It covers both narrow phone landscape (including the space otherwise reserved
   for the mobile bottom bar) and split-screen tablet layouts. */
@media (orientation: landscape) and (max-width: 1100px) and (max-height: 650px) {
  .recipe-cook-backdrop {
    inset: 0;
    align-items: stretch;
    justify-content: center;
    padding: max(4px, env(safe-area-inset-top, 0px)) max(4px, env(safe-area-inset-right, 0px)) max(4px, env(safe-area-inset-bottom, 0px)) max(4px, env(safe-area-inset-left, 0px));
    overflow: hidden;
  }

  .recipe-cook-dialog {
    width: min(1240px, 100%);
    height: 100%;
    max-height: 100dvh;
    border-radius: 12px;
  }

  .recipe-cook-header {
    align-items: center;
    gap: 10px;
    padding: 7px 12px;
  }

  .recipe-cook-eyebrow,
  .recipe-cook-tags {
    display: none;
  }

  .recipe-cook-header h2 {
    font-size: clamp(.95rem, 2.2vw, 1.2rem);
    line-height: 1.2;
  }

  .recipe-cook-meta {
    gap: 5px 12px;
    margin-top: 5px;
    font-size: .72rem;
  }

  .recipe-cook-close {
    width: 38px;
    height: 38px;
    flex-basis: 38px;
  }

  .recipe-cook-body {
    min-height: 0;
    padding: 9px 12px;
    gap: 9px;
  }

  .recipe-cook-body--prep,
  .recipe-cook-body--guided {
    display: grid;
    grid-template-columns: minmax(0, .9fr) minmax(0, 1.1fr);
    align-content: start;
    align-items: start;
    gap: 10px;
  }

  .recipe-cook-body--prep > .recipe-cook-allergens,
  .recipe-cook-body--prep > .recipe-cook-progress,
  .recipe-cook-body--guided > .recipe-cook-allergens,
  .recipe-cook-body--guided > .recipe-cook-progress {
    grid-column: 1 / -1;
  }

  .recipe-cook-body--prep > .recipe-cook-prep {
    grid-column: 1;
    min-width: 0;
    gap: 10px;
  }

  .recipe-cook-body--prep > .recipe-cook-ingredients-panel {
    grid-column: 2;
    grid-row: 3;
    align-self: start;
    max-height: calc(100dvh - 150px);
    overflow-y: auto;
    overscroll-behavior: contain;
  }

  .recipe-cook-body--guided > .recipe-cook-ingredients-panel {
    grid-column: 1;
    align-self: start;
    max-height: calc(100dvh - 150px);
    overflow-y: auto;
    overscroll-behavior: contain;
  }

  .recipe-cook-body--guided-ingredients-hidden > .recipe-cook-guided-steps {
    grid-column: 1 / -1;
  }

  .recipe-cook-body--guided > .recipe-cook-guided-steps {
    grid-column: 2;
    min-width: 0;
    align-self: stretch;
    justify-content: flex-start;
  }

  .recipe-cook-body--guided .recipe-cook-guided-steps .recipe-cook-step {
    min-height: min(36dvh, 220px);
    padding: clamp(11px, 1.8vw, 20px);
    gap: 10px;
    justify-content: center;
  }

  .recipe-cook-body--guided .recipe-cook-step-main {
    gap: 8px;
    min-height: 38px;
  }

  .recipe-cook-body--guided .recipe-cook-step-main input {
    width: 22px;
    height: 22px;
    flex-basis: 22px;
  }

  .recipe-cook-body--guided .recipe-cook-step-number {
    width: 31px;
    height: 31px;
    flex-basis: 31px;
  }

  .recipe-cook-body--guided .recipe-cook-step-content {
    gap: 5px;
    font-size: .9rem;
  }

  .recipe-cook-body--guided .recipe-cook-guided-steps .recipe-cook-step-text {
    font-size: clamp(1rem, 2.3vw, 1.35rem);
    line-height: 1.45;
  }

  .recipe-cook-body--guided .recipe-cook-step-image {
    max-height: 18dvh;
  }

  .recipe-cook-body--guided .recipe-step-timer {
    gap: 6px;
    padding-top: 7px;
    font-size: .72rem;
  }

  .recipe-cook-body--guided .recipe-step-timer button {
    min-height: 38px;
    padding: 5px 8px;
  }

  .recipe-cook-ingredients li {
    gap: 7px;
    padding: 7px 8px;
    font-size: .78rem;
  }

  .recipe-cook-ingredients-panel h3,
  .recipe-cook-body--prep .recipe-cook-section h3 {
    font-size: .88rem;
  }

  .recipe-cook-progress {
    padding: 7px 10px;
  }

  .recipe-cook-progress-track {
    height: 5px;
    margin-top: 6px;
  }

  .recipe-cook-footer {
    min-height: 48px;
    padding: 5px 12px max(5px, env(safe-area-inset-bottom, 0px));
    gap: 8px;
    font-size: .72rem;
  }

  .recipe-cook-navigation {
    gap: 7px;
  }

  .recipe-cook-close-action {
    min-height: 40px;
    padding: 0 13px;
    font-size: .82rem;
  }
}
</style>
