<script setup lang="ts">
import { ref, computed, watch, onMounted, onUnmounted } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  X,
  Save,
  Plus,
  Trash2,
  AlertCircle,
  Clock,
  ArrowUp,
  ArrowDown,
  ListOrdered
} from '@lucide/vue'
import type { Recipe, RecipeCategory, PantryUnit } from '../../api/types'
import { useModalScrollLock } from '../../composables/useModalScrollLock'

interface Props {
  isOpen: boolean
  recipeToEdit?: Recipe | null
}

const { t } = useI18n()

const props = defineProps<Props>()
useModalScrollLock(() => props.isOpen)

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'save', payload: Partial<Recipe>): void
}>()

interface RecipeStep {
  id: string
  step: number
  text: string
  time_minutes: number
  image_url?: string
  prep_ahead?: boolean
}

const title = ref('')
const category = ref<RecipeCategory>('first_course')
const portionsBase = ref<number>(2)
const prepTimeMinutes = ref<number>(10)
const cookTimeMinutes = ref<number>(15)
const ingredients = ref<Array<{ name: string; quantity: number; unit: PantryUnit; is_optional: boolean; allergensText: string; substitutionsText: string }>>([])
const appliancesText = ref('')
const equipmentText = ref('')
const allergensText = ref('')
const tagsText = ref('')
const prepAheadText = ref('')
const personalNotes = ref('')
const familyRating = ref(0)
const caloriesKcal = ref<number | null>(null)
const proteinG = ref<number | null>(null)
const carbsG = ref<number | null>(null)
const fatG = ref<number | null>(null)
const fiberG = ref<number | null>(null)
const fridgeDays = ref(0)
const freezerDays = ref(0)
const storageNotes = ref('')
const steps = ref<RecipeStep[]>([])
const errorMessage = ref<string | null>(null)

const categories = computed<{ key: RecipeCategory; label: string }[]>(() => [
  { key: 'first_course', label: t('pantry.view.recipeEditor.categories.firstCourse') },
  { key: 'main_course', label: t('pantry.view.recipeEditor.categories.mainCourse') },
  { key: 'side_dish', label: t('pantry.view.recipeEditor.categories.sideDish') },
  { key: 'single_dish', label: t('pantry.view.recipeEditor.categories.singleDish') },
  { key: 'breakfast', label: t('pantry.view.recipeEditor.categories.breakfast') },
  { key: 'dessert', label: t('pantry.view.recipeEditor.categories.dessert') },
  { key: 'snack', label: t('pantry.view.recipeEditor.categories.snack') }
])

const units = computed<{ key: PantryUnit; label: string }[]>(() => [
  { key: 'g', label: t('pantry.view.recipeEditor.units.grams') },
  { key: 'kg', label: t('pantry.view.recipeEditor.units.kilograms') },
  { key: 'pz', label: t('pantry.view.recipeEditor.units.pieces') },
  { key: 'ml', label: t('pantry.view.recipeEditor.units.milliliters') },
  { key: 'l', label: t('pantry.view.recipeEditor.units.liters') },
  { key: 'pack', label: t('pantry.view.recipeEditor.units.pack') }
])

function isSafeRecipeImageURL(value: string): boolean {
  const candidate = value.trim()
  if (candidate.startsWith('/') && !candidate.startsWith('//')) return true
  try {
    const url = new URL(candidate)
    return url.protocol === 'https:' || url.protocol === 'http:'
  } catch {
    return false
  }
}

function parseInstructionsToSteps(raw: string): RecipeStep[] {
  if (!raw || !raw.trim()) {
    return [
      { id: 'step_1', step: 1, text: '', time_minutes: 5 }
    ]
  }
  const trimmed = raw.trim()
  if (trimmed.startsWith('[') && trimmed.endsWith(']')) {
    try {
      const parsed = JSON.parse(trimmed)
      if (Array.isArray(parsed) && parsed.length > 0) {
        return parsed.map((s, idx) => ({
          id: 'step_' + (idx + 1) + '_' + Math.random().toString(36).substring(2, 7),
          step: idx + 1,
          text: s.text || s.instruction || '',
          time_minutes: Number(s.time_minutes || s.time || s.duration) || 0,
          image_url: typeof s.image_url === 'string' ? s.image_url : '',
          prep_ahead: s.prep_ahead === true
        }))
      }
    } catch {}
  }

  // Fallback: parse lines
  const lines = trimmed.split('\n').filter((l) => l.trim().length > 0)
  if (lines.length > 1) {
    return lines.map((line, idx) => {
      let time = 0
      const timeMatch = line.match(/\((\d+)\s*(?:min|m)?\)/i)
      if (timeMatch) time = parseInt(timeMatch[1], 10)
      const cleanText = line
        .replace(/^\d+[\.\)\-]\s*/, '')
        .replace(/\(\d+\s*(?:min|m)?\)/i, '')
        .trim()
      return {
        id: 'step_' + (idx + 1) + '_' + Math.random().toString(36).substring(2, 7),
        step: idx + 1,
        text: cleanText,
        time_minutes: time
      }
    })
  }

  return [
    {
      id: 'step_1',
      step: 1,
      text: trimmed,
      time_minutes: 0
    }
  ]
}

watch(
  () => props.isOpen,
  (val) => {
    if (val) {
      errorMessage.value = null
      if (props.recipeToEdit) {
        title.value = props.recipeToEdit.title
        category.value = props.recipeToEdit.category
        portionsBase.value = props.recipeToEdit.portions_base || 2
        prepTimeMinutes.value = props.recipeToEdit.prep_time_minutes || 10
        cookTimeMinutes.value = props.recipeToEdit.cook_time_minutes || 15
        steps.value = parseInstructionsToSteps(props.recipeToEdit.instructions || '')
        ingredients.value = (props.recipeToEdit.ingredients || []).map((ing) => ({
          name: ing.name,
          quantity: ing.quantity,
          unit: ing.unit,
          is_optional: !!ing.is_optional,
          allergensText: (ing.allergens || []).join(', '),
          substitutionsText: (ing.substitutions || []).map(item => [item.name, item.quantity, item.unit, item.note || '', (item.allergens || []).join(', ')].join(' | ')).join('\n')
        }))
        appliancesText.value = (props.recipeToEdit.appliances || []).join('\n')
        equipmentText.value = (props.recipeToEdit.equipment || []).join('\n')
        allergensText.value = (props.recipeToEdit.allergens || []).join(', ')
        tagsText.value = (props.recipeToEdit.tags || []).join(', ')
        prepAheadText.value = (props.recipeToEdit.prep_ahead || []).map(task => [task.title, task.duration_minutes || 0, task.notes || ''].join(' | ')).join('\n')
        personalNotes.value = props.recipeToEdit.personal_notes || ''
        familyRating.value = props.recipeToEdit.family_rating || 0
        caloriesKcal.value = props.recipeToEdit.nutrition?.calories_kcal ?? null
        proteinG.value = props.recipeToEdit.nutrition?.protein_g ?? null
        carbsG.value = props.recipeToEdit.nutrition?.carbs_g ?? null
        fatG.value = props.recipeToEdit.nutrition?.fat_g ?? null
        fiberG.value = props.recipeToEdit.nutrition?.fiber_g ?? null
        fridgeDays.value = props.recipeToEdit.storage?.fridge_days || 0
        freezerDays.value = props.recipeToEdit.storage?.freezer_days || 0
        storageNotes.value = props.recipeToEdit.storage?.notes || ''
      } else {
        title.value = ''
        category.value = 'first_course'
        portionsBase.value = 2
        prepTimeMinutes.value = 10
        cookTimeMinutes.value = 15
        ingredients.value = [
          { name: '', quantity: 100, unit: 'g', is_optional: false, allergensText: '', substitutionsText: '' }
        ]
        steps.value = [
          { id: 'step_1', step: 1, text: '', time_minutes: 5, image_url: '', prep_ahead: false },
          { id: 'step_2', step: 2, text: '', time_minutes: 10, image_url: '', prep_ahead: false }
        ]
        appliancesText.value = ''
        equipmentText.value = ''
        allergensText.value = ''
        tagsText.value = ''
        prepAheadText.value = ''
        personalNotes.value = ''
        familyRating.value = 0
        caloriesKcal.value = proteinG.value = carbsG.value = fatG.value = fiberG.value = null
        fridgeDays.value = 0
        freezerDays.value = 0
        storageNotes.value = ''
      }
    }
  },
  { immediate: true }
)

function onKeyDown(e: KeyboardEvent) {
  if (e.key === 'Escape' && props.isOpen) {
    emit('close')
  }
}

onMounted(() => {
  window.addEventListener('keydown', onKeyDown)
})

onUnmounted(() => {
  window.removeEventListener('keydown', onKeyDown)
})

function addIngredient() {
  ingredients.value.push({
    name: '',
    quantity: 100,
    unit: 'g',
    is_optional: false,
    allergensText: '',
    substitutionsText: ''
  })
}

function removeIngredient(index: number) {
  ingredients.value.splice(index, 1)
}

function addStep() {
  steps.value.push({
    id: 'step_' + (steps.value.length + 1) + '_' + Math.random().toString(36).substring(2, 7),
    step: steps.value.length + 1,
    text: '',
    time_minutes: 5,
    image_url: '',
    prep_ahead: false
  })
}

function removeStep(index: number) {
  steps.value.splice(index, 1)
  steps.value.forEach((s, i) => {
    s.step = i + 1
  })
}

function moveStep(index: number, direction: -1 | 1) {
  const target = index + direction
  if (target < 0 || target >= steps.value.length) return
  const temp = steps.value[index]
  steps.value[index] = steps.value[target]
  steps.value[target] = temp
  steps.value.forEach((s, i) => {
    s.step = i + 1
  })
}

const totalStepsTime = computed(() => {
  return steps.value.reduce((acc, s) => acc + (Number(s.time_minutes) || 0), 0)
})

function applyStepsTotalToCookTime() {
  if (totalStepsTime.value > 0) {
    cookTimeMinutes.value = totalStepsTime.value
  }
}

function parseKitchenList(value: string): string[] {
  const unique = new Map<string, string>()
  value.split(/[\n,;]+/).map(item => item.trim()).filter(Boolean).forEach(item => {
    const normalized = item.slice(0, 80)
    const key = normalized.toLocaleLowerCase()
    if (!unique.has(key) && unique.size < 20) unique.set(key, normalized)
  })
  return [...unique.values()]
}

function parseDelimitedList(value: string): string[] {
  return [...new Set(value.split(/[\n,;]+/).map(item => item.trim()).filter(Boolean).map(item => item.slice(0, 80)))]
    .slice(0, 20)
}

function parseSubstitutions(value: string) {
  return value.split(/\r?\n/).map(line => line.split('|').map(part => part.trim())).filter(parts => parts.length >= 3 && parts[0] && Number(parts[1]) > 0 && units.value.some(unit => unit.key === parts[2])).slice(0, 10).map(parts => ({
    name: parts[0].slice(0, 100),
    quantity: Number(parts[1]),
    unit: parts[2] as PantryUnit,
    ...(parts[3] ? { note: parts[3].slice(0, 240) } : {}),
    ...(parts[4] ? { allergens: parseDelimitedList(parts[4]) } : {})
  }))
}

function parsePrepAhead(value: string) {
  return value.split(/\r?\n/).map(line => line.split('|').map(part => part.trim())).filter(parts => parts[0]).slice(0, 20).map(parts => ({
    title: parts[0].slice(0, 120),
    duration_minutes: Math.min(1440, Math.max(0, Number(parts[1]) || 0)),
    ...(parts[2] ? { notes: parts[2].slice(0, 500) } : {})
  }))
}

function handleSubmit() {
  const trimmedTitle = title.value.trim()
  if (!trimmedTitle) {
    errorMessage.value = t('pantry.view.recipeEditor.titleRequired')
    return
  }
  if (portionsBase.value < 1) {
    errorMessage.value = t('pantry.view.recipeEditor.portionsRequired')
    return
  }
  const hasInvalidIngredientQuantity = ingredients.value.some((ingredient) =>
    ingredient.name.trim().length > 0 &&
    (!Number.isFinite(Number(ingredient.quantity)) || Number(ingredient.quantity) <= 0)
  )
  if (hasInvalidIngredientQuantity) {
    errorMessage.value = t('pantry.view.recipeEditor.ingredientQuantityRequired')
    return
  }

  const validIngredients = ingredients.value
    .filter((i) => i.name.trim().length > 0)
    .map((i) => ({
      name: i.name.trim(),
      quantity: Number(i.quantity) || 0,
      unit: i.unit,
      is_optional: i.is_optional,
      allergens: parseDelimitedList(i.allergensText),
      substitutions: parseSubstitutions(i.substitutionsText)
    }))

  if (validIngredients.length === 0) {
    errorMessage.value = t('pantry.view.recipeEditor.ingredientRequired')
    return
  }

  const validSteps = steps.value
    .filter((s) => s.text.trim().length > 0)
    .map((s, idx) => ({
      step: idx + 1,
      text: s.text.trim(),
      time_minutes: Number(s.time_minutes) || 0,
      ...(s.image_url?.trim() && isSafeRecipeImageURL(s.image_url) ? { image_url: s.image_url.trim().slice(0, 500) } : {}),
      prep_ahead: s.prep_ahead === true
    }))

  const serializedInstructions = validSteps.length > 0
    ? JSON.stringify(validSteps)
    : ''

  emit('save', {
    title: trimmedTitle,
    category: category.value,
    portions_base: Number(portionsBase.value),
    prep_time_minutes: Number(prepTimeMinutes.value) || 0,
    cook_time_minutes: Number(cookTimeMinutes.value) || 0,
    instructions: serializedInstructions,
    appliances: parseKitchenList(appliancesText.value),
    equipment: parseKitchenList(equipmentText.value),
    allergens: parseDelimitedList(allergensText.value),
    tags: parseDelimitedList(tagsText.value),
    prep_ahead: parsePrepAhead(prepAheadText.value),
    personal_notes: personalNotes.value.trim().slice(0, 2000),
    family_rating: Math.min(5, Math.max(0, Number(familyRating.value) || 0)),
    ...(caloriesKcal.value !== null || proteinG.value !== null || carbsG.value !== null || fatG.value !== null || fiberG.value !== null ? {
      nutrition: {
        calories_kcal: Math.max(0, Number(caloriesKcal.value) || 0),
        protein_g: Math.max(0, Number(proteinG.value) || 0),
        carbs_g: Math.max(0, Number(carbsG.value) || 0),
        fat_g: Math.max(0, Number(fatG.value) || 0),
        fiber_g: Math.max(0, Number(fiberG.value) || 0)
      }
    } : {}),
    storage: { fridge_days: Math.min(365, Math.max(0, Number(fridgeDays.value) || 0)), freezer_days: Math.min(730, Math.max(0, Number(freezerDays.value) || 0)), notes: storageNotes.value.trim().slice(0, 500) },
    ingredients: validIngredients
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
        :aria-labelledby="recipeToEdit ? 'edit-recipe-title' : 'create-recipe-title'"
        @click.stop
      >
        <div class="modal-header">
          <h2 :id="recipeToEdit ? 'edit-recipe-title' : 'create-recipe-title'" class="modal-title">
            {{ recipeToEdit ? t('pantry.view.recipeEditor.editTitle') : t('pantry.view.recipeEditor.newTitle') }}
          </h2>
          <button
            type="button"
            class="icon-btn"
            :aria-label="t('pantry.view.recipeEditor.close')"
            @click="emit('close')"
          >
            <X :size="20" />
          </button>
        </div>

        <form class="modal-body scrollable" data-modal-scrollable @submit.prevent="handleSubmit">
          <div v-if="errorMessage" class="error-banner" role="alert">
            <AlertCircle :size="18" />
            <span>{{ errorMessage }}</span>
          </div>

          <!-- Title -->
          <div class="form-group">
            <label for="recipe-title" class="form-label">{{ t('pantry.view.recipeEditor.title') }} *</label>
            <input
              id="recipe-title"
              v-model="title"
              type="text"
              class="form-control"
              :placeholder="t('pantry.view.recipeEditor.titlePlaceholder')"
              required
              autofocus
            />
          </div>

          <!-- Category & Portions Base -->
          <div class="form-row">
            <div class="form-group">
              <label for="recipe-cat" class="form-label">{{ t('pantry.view.recipeEditor.category') }}</label>
              <select id="recipe-cat" v-model="category" class="form-control select-dark">
                <option v-for="c in categories" :key="c.key" :value="c.key">
                  {{ c.label }}
                </option>
              </select>
            </div>

            <div class="form-group">
              <label for="recipe-portions" class="form-label">{{ t('pantry.view.recipeEditor.basePortions') }} *</label>
              <input
                id="recipe-portions"
                v-model.number="portionsBase"
                type="number"
                min="1"
                class="form-control"
                required
                :title="t('pantry.view.recipeEditor.portionsHint')"
              />
            </div>
          </div>

          <!-- Prep & Cook Time -->
          <div class="form-row">
            <div class="form-group">
              <label for="recipe-prep" class="form-label">{{ t('pantry.view.recipeEditor.preparationMinutes') }}</label>
              <input
                id="recipe-prep"
                v-model.number="prepTimeMinutes"
                type="number"
                min="0"
                class="form-control"
              />
            </div>

            <div class="form-group">
              <label for="recipe-cook" class="form-label">{{ t('pantry.view.recipeEditor.cookingMinutes') }}</label>
              <input
                id="recipe-cook"
                v-model.number="cookTimeMinutes"
                type="number"
                min="0"
                class="form-control"
              />
            </div>
          </div>

          <!-- Ingredients List -->
          <div class="ingredients-section">
            <div class="section-header">
              <span class="form-label section-title">{{ t('pantry.view.recipeEditor.ingredientsFor', { count: portionsBase }) }}</span>
              <button
                type="button"
                class="btn-sm btn-ghost"
                @click="addIngredient"
              >
                <Plus :size="16" />
                <span>{{ t('pantry.view.recipeEditor.addIngredient') }}</span>
              </button>
            </div>

            <div class="ingredients-list">
              <div
                v-for="(ing, idx) in ingredients"
                :key="idx"
                class="ingredient-row"
              >
                <input
                  v-model="ing.name"
                  type="text"
                  class="form-control ing-name"
                  :placeholder="t('pantry.view.recipeEditor.ingredientPlaceholder')"
                  required
                />

                <input
                  v-model.number="ing.quantity"
                  type="number"
                  step="any"
                  min="0"
                  class="form-control ing-qty"
                  :placeholder="t('pantry.view.recipeEditor.quantityPlaceholder')"
                  required
                />

                <select v-model="ing.unit" class="form-control ing-unit select-dark">
                  <option v-for="u in units" :key="u.key" :value="u.key">
                    {{ u.key }}
                  </option>
                </select>

                <label class="optional-label" :title="t('pantry.view.recipeEditor.optional')">
                  <input v-model="ing.is_optional" type="checkbox" />
                  <span>{{ t('pantry.view.recipeEditor.optionalShort') }}</span>
                </label>

                <button
                  type="button"
                  class="icon-btn-danger"
                  :aria-label="t('pantry.view.recipeEditor.removeIngredient')"
                  @click="removeIngredient(idx)"
                >
                  <Trash2 :size="16" />
                </button>
                <div class="ingredient-extra-fields">
                  <label class="form-group">
                    <span class="form-label">{{ t('pantry.view.recipeEditor.ingredientAllergensLabel') }}</span>
                    <input v-model="ing.allergensText" class="form-control" :placeholder="t('pantry.view.recipeEditor.ingredientAllergensPlaceholder')" />
                  </label>
                  <label class="form-group">
                    <span class="form-label">{{ t('pantry.view.recipeEditor.substitutionsLabel') }}</span>
                    <textarea v-model="ing.substitutionsText" class="form-control kitchen-list-textarea" rows="2" :placeholder="t('pantry.view.recipeEditor.substitutionsPlaceholder')"></textarea>
                  </label>
                  <p class="kitchen-equipment-hint">{{ t('pantry.view.recipeEditor.substitutionsHint') }}</p>
                </div>
              </div>
            </div>
          </div>

          <!-- Kitchen appliances and utensils -->
          <div class="kitchen-equipment-section">
            <div class="form-group">
              <label for="recipe-appliances" class="form-label">{{ t('pantry.view.recipeEditor.appliancesLabel') }}</label>
              <textarea
                id="recipe-appliances"
                v-model="appliancesText"
                class="form-control kitchen-list-textarea"
                rows="2"
                :placeholder="t('pantry.view.recipeEditor.appliancesPlaceholder')"
              ></textarea>
            </div>
            <div class="form-group">
              <label for="recipe-equipment" class="form-label">{{ t('pantry.view.recipeEditor.equipmentLabel') }}</label>
              <textarea
                id="recipe-equipment"
                v-model="equipmentText"
                class="form-control kitchen-list-textarea"
                rows="2"
                :placeholder="t('pantry.view.recipeEditor.equipmentPlaceholder')"
              ></textarea>
            </div>
            <p class="kitchen-equipment-hint">{{ t('pantry.view.recipeEditor.equipmentHint') }}</p>
          </div>

          <!-- Recipe allergens, nutrition, storage and household notes -->
          <section class="recipe-enrichment-section">
            <h3>{{ t('pantry.view.recipeEditor.recipeMetadataTitle') }}</h3>
            <div class="form-group">
              <label for="recipe-allergens" class="form-label">{{ t('pantry.view.recipeEditor.allergensLabel') }}</label>
              <input id="recipe-allergens" v-model="allergensText" class="form-control" :placeholder="t('pantry.view.recipeEditor.allergensPlaceholder')" />
              <p class="kitchen-equipment-hint">{{ t('pantry.view.recipeEditor.allergensHint') }}</p>
            </div>
            <div class="form-group">
              <label for="recipe-tags" class="form-label">{{ t('pantry.view.recipeEditor.tagsLabel') }}</label>
              <input id="recipe-tags" v-model="tagsText" class="form-control" :placeholder="t('pantry.view.recipeEditor.tagsPlaceholder')" />
            </div>
            <div class="nutrition-editor">
              <h4>{{ t('pantry.view.recipeEditor.nutritionSection') }}</h4>
              <p class="kitchen-equipment-hint">{{ t('pantry.view.recipeEditor.nutritionPerPortionHint') }}</p>
              <label class="form-group"><span class="form-label">{{ t('pantry.view.recipeEditor.caloriesLabel') }}</span><input v-model.number="caloriesKcal" type="number" min="0" step="any" class="form-control" /></label>
              <label class="form-group"><span class="form-label">{{ t('pantry.view.recipeEditor.proteinLabel') }}</span><input v-model.number="proteinG" type="number" min="0" step="any" class="form-control" /></label>
              <label class="form-group"><span class="form-label">{{ t('pantry.view.recipeEditor.carbsLabel') }}</span><input v-model.number="carbsG" type="number" min="0" step="any" class="form-control" /></label>
              <label class="form-group"><span class="form-label">{{ t('pantry.view.recipeEditor.fatLabel') }}</span><input v-model.number="fatG" type="number" min="0" step="any" class="form-control" /></label>
              <label class="form-group"><span class="form-label">{{ t('pantry.view.recipeEditor.fiberLabel') }}</span><input v-model.number="fiberG" type="number" min="0" step="any" class="form-control" /></label>
            </div>
            <div class="storage-editor">
              <h4>{{ t('pantry.view.recipeEditor.storageSection') }}</h4>
              <label class="form-group"><span class="form-label">{{ t('pantry.view.recipeEditor.fridgeDaysLabel') }}</span><input v-model.number="fridgeDays" type="number" min="0" max="365" class="form-control" /></label>
              <label class="form-group"><span class="form-label">{{ t('pantry.view.recipeEditor.freezerDaysLabel') }}</span><input v-model.number="freezerDays" type="number" min="0" max="730" class="form-control" /></label>
              <label class="form-group storage-notes"><span class="form-label">{{ t('pantry.view.recipeEditor.storageNotesLabel') }}</span><textarea v-model="storageNotes" rows="2" class="form-control kitchen-list-textarea"></textarea></label>
            </div>
            <div class="form-group">
              <label for="recipe-prep-ahead" class="form-label">{{ t('pantry.view.recipeEditor.prepAheadLabel') }}</label>
              <textarea id="recipe-prep-ahead" v-model="prepAheadText" rows="3" class="form-control kitchen-list-textarea" :placeholder="t('pantry.view.recipeEditor.prepAheadPlaceholder')"></textarea>
            </div>
            <div class="form-group">
              <label for="recipe-personal-notes" class="form-label">{{ t('pantry.view.recipeEditor.personalNotesLabel') }}</label>
              <textarea id="recipe-personal-notes" v-model="personalNotes" rows="3" maxlength="2000" class="form-control kitchen-list-textarea" :placeholder="t('pantry.view.recipeEditor.personalNotesPlaceholder')"></textarea>
            </div>
            <label class="form-group">
              <span class="form-label">{{ t('pantry.view.recipeEditor.familyRatingLabel') }} · {{ familyRating.toFixed(1) }}/5</span>
              <input v-model.number="familyRating" type="range" min="0" max="5" step="0.5" class="rating-range" />
            </label>
          </section>

          <!-- Recipe Steps & Timers Section -->
          <div class="steps-section">
            <div class="section-header">
              <div class="steps-title-group">
                <ListOrdered :size="18" class="text-primary" />
                <span class="form-label section-title">{{ t('pantry.view.recipeEditor.stepsTitle') }}</span>
                <span v-if="totalStepsTime > 0" class="steps-total-badge">
                  {{ t('pantry.view.recipeEditor.stepsTotal', { minutes: totalStepsTime }) }}
                </span>
              </div>
              <div class="steps-header-actions">
                <button
                  v-if="totalStepsTime > 0 && totalStepsTime !== cookTimeMinutes"
                  type="button"
                  class="btn-sm btn-outline-timer"
                  :title="t('pantry.view.recipeEditor.applyStepsTimeTitle')"
                  @click="applyStepsTotalToCookTime"
                >
                  <Clock :size="14" />
                  <span>{{ t('pantry.view.recipeEditor.useAsCookTime') }}</span>
                </button>
                <button
                  type="button"
                  class="btn-sm btn-ghost"
                  @click="addStep"
                >
                  <Plus :size="16" />
                  <span>{{ t('pantry.view.recipeEditor.addStep') }}</span>
                </button>
              </div>
            </div>

            <div v-if="steps.length === 0" class="steps-empty">
              {{ t('pantry.view.recipeEditor.noSteps') }}
            </div>

            <div v-else class="steps-list">
              <div
                v-for="(st, idx) in steps"
                :key="st.id"
                class="step-card"
              >
                <div class="step-card-header">
                  <div class="step-badge">
                    <span>{{ t('pantry.view.recipeEditor.stepNumber', { number: idx + 1 }) }}</span>
                  </div>

                  <div class="step-timer-field">
                    <Clock :size="14" class="text-muted" />
                    <label :for="'step-time-' + idx" class="sr-only">{{ t('pantry.view.recipeEditor.stepMinutesLabel', { number: idx + 1 }) }}</label>
                    <input
                      :id="'step-time-' + idx"
                      v-model.number="st.time_minutes"
                      type="number"
                      min="0"
                      class="step-time-input"
                       :placeholder="t('pantry.view.recipeEditor.zeroPlaceholder')"
                      :title="t('pantry.view.recipeEditor.stepTimerHint')"
                    />
                    <span class="step-time-unit">{{ t('pantry.view.recipeEditor.minutesShort') }}</span>
                  </div>

                  <div class="step-actions">
                    <button
                      type="button"
                      class="step-reorder-btn"
                      :disabled="idx === 0"
                      :title="t('pantry.view.recipeEditor.moveUp')"
                      :aria-label="t('pantry.view.recipeEditor.moveUp')"
                      @click="moveStep(idx, -1)"
                    >
                      <ArrowUp :size="14" />
                    </button>
                    <button
                      type="button"
                      class="step-reorder-btn"
                      :disabled="idx === steps.length - 1"
                      :title="t('pantry.view.recipeEditor.moveDown')"
                      :aria-label="t('pantry.view.recipeEditor.moveDown')"
                      @click="moveStep(idx, 1)"
                    >
                      <ArrowDown :size="14" />
                    </button>
                    <button
                      type="button"
                      class="step-delete-btn"
                      :title="t('pantry.view.recipeEditor.removeStep')"
                      :aria-label="t('pantry.view.recipeEditor.removeStep')"
                      @click="removeStep(idx)"
                    >
                      <Trash2 :size="14" />
                    </button>
                  </div>
                </div>

                <div class="step-card-body">
                  <textarea
                    v-model="st.text"
                    rows="2"
                    class="form-control step-textarea"
                    :placeholder="t('pantry.view.recipeEditor.stepPlaceholder', { number: idx + 1 })"
                  ></textarea>
                  <div class="step-extra-fields">
                    <label class="form-group">
                      <span class="form-label">{{ t('pantry.view.recipeEditor.stepImageURLLabel') }}</span>
                      <input v-model="st.image_url" type="url" class="form-control" placeholder="https://…" />
                    </label>
                    <label class="prep-ahead-step-label">
                      <input v-model="st.prep_ahead" type="checkbox" />
                      <span>{{ t('pantry.view.recipeEditor.stepPrepAheadLabel') }}</span>
                    </label>
                  </div>
                </div>
              </div>
            </div>
          </div>

          <div class="modal-footer">
            <button
              type="button"
              class="btn btn-secondary"
              @click="emit('close')"
            >
              {{ t('common.cancel') }}
            </button>
            <button
              type="submit"
              class="btn btn-primary"
            >
              <Save :size="18" />
              <span>{{ recipeToEdit ? t('pantry.view.recipeEditor.save') : t('pantry.view.recipeEditor.create') }}</span>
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
  background: rgba(0, 0, 0, 0.7);
  backdrop-filter: blur(8px);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: 1000;
  padding: var(--space-4, 16px);
  overflow-y: auto;
}

.modal-dialog {
  width: 95vw;
  max-width: 760px;
  max-height: min(90dvh, 900px);
  display: flex;
  flex-direction: column;
  background: var(--surface-card, #1e293b);
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.12));
  border-radius: var(--radius-xl, 20px);
  box-shadow: 0 25px 50px rgba(0, 0, 0, 0.5);
  overflow: hidden;
  box-sizing: border-box;
}

.modal-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 16px 24px;
  border-bottom: 1px solid var(--border-color, rgba(255, 255, 255, 0.08));
  flex-shrink: 0;
}

.modal-title {
  font-size: 1.15rem;
  font-weight: 600;
  color: var(--text-main, #f8fafc);
  margin: 0;
}

.modal-body.scrollable {
  padding: 20px 24px;
  display: flex;
  flex-direction: column;
  gap: 16px;
  overflow-y: auto;
  overflow-x: hidden;
  flex: 1 1 auto;
  min-height: 0;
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
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 14px;
}

.form-label {
  font-size: 0.85rem;
  font-weight: 500;
  color: var(--text-muted, #94a3b8);
}

.form-control {
  height: 44px;
  padding: 0 14px;
  border-radius: var(--radius-md, 10px);
  background: rgba(255, 255, 255, 0.04);
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.14));
  color: var(--text-main, #f8fafc);
  font-size: 0.95rem;
  transition: border-color 0.2s ease, box-shadow 0.2s ease;
  min-width: 0;
  width: 100%;
  box-sizing: border-box;
}

.form-control:focus {
  outline: none;
  border-color: var(--primary, #3b82f6);
  box-shadow: 0 0 0 2px rgba(59, 130, 246, 0.25);
}

/* Ensure native select and option readability in dark mode */
select.form-control,
.select-dark {
  color-scheme: dark;
}

select.form-control option,
.select-dark option {
  background-color: #1e293b !important;
  color: #f8fafc !important;
}

.recipe-enrichment-section { display:flex; flex-direction:column; gap:14px; padding:16px; border:1px dashed var(--border-color,rgba(255,255,255,.14)); border-radius:var(--radius-lg,14px); background:rgba(255,255,255,.02); }
.recipe-enrichment-section h3, .nutrition-editor h4, .storage-editor h4 { margin:0; color:var(--text-main,#f8fafc); font-size:.98rem; }
.nutrition-editor, .storage-editor { display:grid; grid-template-columns:repeat(2,minmax(0,1fr)); gap:10px; padding-top:8px; border-top:1px solid var(--border-color,rgba(255,255,255,.1)); }
.nutrition-editor h4, .storage-editor h4, .nutrition-editor > .kitchen-equipment-hint { grid-column:1 / -1; }
.storage-notes { grid-column:1 / -1; }
.rating-range { width:100%; accent-color:var(--warning,#fbbf24); }
.ingredient-extra-fields { display:grid; grid-column:1 / -1; grid-template-columns:1fr 1.2fr; gap:10px; padding:8px 0 14px 34px; }
.ingredient-extra-fields .kitchen-equipment-hint { grid-column:1 / -1; margin:0; }
.step-extra-fields { display:grid; grid-template-columns:minmax(0,1fr) auto; align-items:end; gap:10px; margin-top:10px; }
.prep-ahead-step-label { display:flex; align-items:center; gap:7px; min-height:42px; color:var(--text-muted,#94a3b8); font-size:.82rem; }
.prep-ahead-step-label input { accent-color:var(--primary,#3b82f6); }
.kitchen-equipment-section {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
  padding: 16px;
  background: rgba(255, 255, 255, 0.02);
  border: 1px dashed var(--border-color, rgba(255, 255, 255, 0.14));
  border-radius: var(--radius-lg, 14px);
}
.kitchen-list-textarea { height: auto; min-height: 72px; padding: 10px 12px; resize: vertical; line-height: 1.4; }
.kitchen-equipment-hint { grid-column: 1 / -1; margin: -4px 0 0; color: var(--text-muted, #94a3b8); font-size: .78rem; }

.ingredients-section,
.steps-section {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 16px;
  background: rgba(255, 255, 255, 0.02);
  border: 1px dashed var(--border-color, rgba(255, 255, 255, 0.14));
  border-radius: var(--radius-lg, 14px);
  box-sizing: border-box;
  width: 100%;
}

.section-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
}

.section-title {
  font-weight: 600;
  color: var(--text-main, #f8fafc);
}

.ingredients-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
  width: 100%;
}

.ingredient-row {
  display: grid;
  grid-template-columns: 1fr 100px 90px auto 38px;
  align-items: center;
  gap: 8px;
  width: 100%;
  box-sizing: border-box;
}

.ingredient-row input,
.ingredient-row select {
  min-width: 0;
}

.optional-label {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 0.8rem;
  color: var(--text-muted, #94a3b8);
  cursor: pointer;
  white-space: nowrap;
  user-select: none;
}

.icon-btn-danger {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 38px;
  height: 38px;
  border-radius: 8px;
  background: transparent;
  border: none;
  color: var(--danger, #ef4444);
  cursor: pointer;
  transition: background 0.2s;
  flex-shrink: 0;
}
.icon-btn-danger:hover {
  background: rgba(239, 68, 68, 0.15);
}

/* Steps Section Styling */
.steps-title-group {
  display: flex;
  align-items: center;
  gap: 8px;
}

.steps-total-badge {
  font-size: 0.78rem;
  font-weight: 600;
  color: var(--primary, #38bdf8);
  background: rgba(14, 165, 233, 0.15);
  padding: 3px 8px;
  border-radius: 6px;
}

.steps-header-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}

.btn-outline-timer {
  color: var(--primary, #38bdf8);
  border-color: rgba(14, 165, 233, 0.3);
  background: rgba(14, 165, 233, 0.08);
}
.btn-outline-timer:hover {
  background: rgba(14, 165, 233, 0.18);
}

.steps-empty {
  padding: 16px;
  text-align: center;
  font-size: 0.85rem;
  color: var(--text-muted, #94a3b8);
  border: 1px dashed rgba(255, 255, 255, 0.08);
  border-radius: 8px;
}

.steps-list {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.step-card {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 12px;
  background: rgba(255, 255, 255, 0.03);
  border: 1px solid rgba(255, 255, 255, 0.08);
  border-radius: 10px;
}

.step-card-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}

.step-badge {
  font-size: 0.82rem;
  font-weight: 700;
  color: #fff;
  background: rgba(59, 130, 246, 0.3);
  border: 1px solid rgba(59, 130, 246, 0.5);
  padding: 3px 10px;
  border-radius: 6px;
}

.step-timer-field {
  display: flex;
  align-items: center;
  gap: 6px;
  background: rgba(0, 0, 0, 0.25);
  padding: 2px 8px;
  border-radius: 6px;
  border: 1px solid rgba(255, 255, 255, 0.1);
}

.step-time-input {
  width: 50px;
  height: 28px;
  background: transparent;
  border: none;
  color: #fff;
  font-weight: 600;
  text-align: center;
  font-size: 0.9rem;
}
.step-time-input:focus {
  outline: none;
}

.step-time-unit {
  font-size: 0.75rem;
  color: var(--text-muted, #94a3b8);
}

.step-actions {
  display: flex;
  align-items: center;
  gap: 4px;
}

.step-reorder-btn {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  border-radius: 6px;
  background: rgba(255, 255, 255, 0.05);
  border: 1px solid rgba(255, 255, 255, 0.1);
  color: var(--text-muted, #94a3b8);
  cursor: pointer;
}
.step-reorder-btn:disabled {
  opacity: 0.3;
  cursor: not-allowed;
}
.step-reorder-btn:not(:disabled):hover {
  background: rgba(255, 255, 255, 0.12);
  color: #fff;
}

.step-delete-btn {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  border-radius: 6px;
  background: rgba(239, 68, 68, 0.1);
  border: 1px solid rgba(239, 68, 68, 0.2);
  color: var(--danger, #ef4444);
  cursor: pointer;
}
.step-delete-btn:hover {
  background: rgba(239, 68, 68, 0.25);
}

.step-textarea {
  min-height: 60px;
  height: auto;
  padding: 10px;
  font-size: 0.9rem;
  line-height: 1.4;
  resize: vertical;
}

.btn-sm {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 6px 12px;
  border-radius: 8px;
  font-size: 0.82rem;
  font-weight: 500;
  cursor: pointer;
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.15));
  background: rgba(255, 255, 255, 0.05);
  color: var(--text-main, #f8fafc);
  transition: all 0.2s;
}
.btn-sm:hover {
  background: rgba(255, 255, 255, 0.1);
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
  gap: 12px;
  margin-top: 8px;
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
  transition: all 0.2s ease;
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

@media (max-width: 640px) {
  .form-row {
    grid-template-columns: 1fr;
    gap: 10px;
  }
  .ingredient-row {
    grid-template-columns: 1fr 80px 75px auto 34px;
    gap: 6px;
  }
  .section-header {
    flex-direction: column;
    align-items: flex-start;
  }
  .steps-header-actions {
    width: 100%;
    justify-content: space-between;
  }
}

/* Mobile recipe editor: larger touch targets and ingredient fields that fit 320px screens. */
@media (max-width: 640px) {
  .modal-backdrop { inset: 0 0 calc(66px + env(safe-area-inset-bottom, 0px)); z-index: 1090; align-items: flex-end; padding: max(8px, env(safe-area-inset-top, 0px)) 0 0; overflow: hidden; overscroll-behavior: contain; }
  .modal-dialog { width: 100%; max-width: none; max-height: calc(100dvh - 66px - env(safe-area-inset-top, 0px) - env(safe-area-inset-bottom, 0px)); border-radius: 18px 18px 0 0; }
  .modal-header { padding: 12px 14px; gap: 10px; }
  .modal-title { min-width: 0; font-size: 1rem; overflow-wrap: anywhere; }
  .modal-body.scrollable { min-height: 0; padding: 14px; }
  .ingredients-section, .steps-section, .kitchen-equipment-section { padding: 12px; }
  .kitchen-equipment-section, .nutrition-editor, .storage-editor, .ingredient-extra-fields, .step-extra-fields { grid-template-columns: 1fr; }
  .ingredient-extra-fields { padding-left:0; }
  .step-extra-fields { align-items:stretch; }
  .recipe-enrichment-section { padding:12px; }
  .nutrition-editor h4, .storage-editor h4, .nutrition-editor > .kitchen-equipment-hint, .storage-notes { grid-column:auto; }
  .kitchen-equipment-hint { grid-column: auto; }
  .ingredient-row { grid-template-columns: minmax(0, 1fr) 78px 72px 40px; gap: 6px; }
  .ing-name { grid-column: 1 / -1; }
  .ing-qty { grid-column: 1; }
  .ing-unit { grid-column: 2; }
  .optional-label { grid-column: 3; white-space: normal; }
  .icon-btn-danger { grid-column: 4; grid-row: 2; width: 40px; height: 40px; }
  .steps-header-actions { flex-wrap: wrap; }
  .modal-footer { flex-wrap: wrap; }
  .modal-footer > * { flex: 1 1 130px; justify-content: center; }
}

</style>