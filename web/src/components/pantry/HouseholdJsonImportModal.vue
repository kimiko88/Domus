<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ApiError, apiClient } from '../../api/client'
import type { PaginatedResponse, Recipe } from '../../api/types'
import BulkJsonImportDialog from './BulkJsonImportDialog.vue'
import {
  validateHouseholdImportJson,
  type HouseholdImportIssue,
  type HouseholdImportMode,
  type HouseholdImportPayload,
  type HouseholdImportValidation
} from '../../utils/householdImport'

const MAX_FILE_BYTES = 1_000_000
const props = defineProps<{ isOpen: boolean; mode: HouseholdImportMode }>()
const emit = defineEmits<{
  (event: 'close'): void
  (event: 'import', payload: HouseholdImportPayload): void
}>()

const { t } = useI18n()
const fileInput = ref<HTMLInputElement | null>(null)
const jsonText = ref('')
const checkedInput = ref<{ text: string; mode: HouseholdImportMode; validation: HouseholdImportValidation } | null>(null)
const hasCheckedJson = computed(() => checkedInput.value?.text === jsonText.value && checkedInput.value?.mode === props.mode)
const fileError = ref<HouseholdImportIssue | null>(null)
const recipeIssues = ref<HouseholdImportIssue[]>([])
const resolvedRecipeIds = ref<Record<string, string>>({})
const checkingRecipes = ref(false)
let recipeCheckRevision = 0

const validation = computed(() => {
  if (!jsonText.value.trim()) return null
  if (new TextEncoder().encode(jsonText.value).length > MAX_FILE_BYTES) {
    return { payload: null, issues: [{ path: '$', code: 'fileTooLarge' as const }] }
  }
  return validateHouseholdImportJson(jsonText.value, props.mode)
})
const issues = computed(() => [
  ...(fileError.value ? [fileError.value] : []),
  ...(hasCheckedJson.value ? (checkedInput.value?.validation.issues ?? []) : []),
  ...recipeIssues.value
])
const hasVisibleErrors = computed(() => (hasCheckedJson.value || !!fileError.value) && issues.value.length > 0)
const entryCount = computed(() => checkedInput.value?.validation.payload?.entries.length ?? 0)
const canValidate = computed(() => (jsonText.value.trim().length > 0 || !!fileError.value) && !checkingRecipes.value)
const canImport = computed(() => hasCheckedJson.value && !!checkedInput.value?.validation.payload && issues.value.length === 0 && !checkingRecipes.value && entryCount.value > 0)
const title = computed(() => t('pantry.view.householdImport.' + props.mode + '.title'))
const description = computed(() => t('pantry.view.householdImport.' + props.mode + '.description'))
const allowedValues = computed(() => t('pantry.view.householdImport.' + props.mode + '.allowedValues'))
const templateHref = computed(() => '/templates/household-' + props.mode + '-import.template.json')

const placeholder = computed(() => {
  const examples = {
    pantry: [
      '{',
      '  "format": "domus.pantry-import",',
      '  "version": 1,',
      '  "items": [{ "name": "Latte", "category": "dairy", "quantity": 2, "unit": "l", "location": "fridge" }]',
      '}'
    ],
    meals: [
      '{',
      '  "format": "domus.meal-plan-import",',
      '  "version": 1,',
      '  "meal_plans": [{ "plan_date": "2026-12-21", "meal_type": "dinner", "recipe_title": "Lasagne", "persons_count": 2 }]',
      '}'
    ],
    shopping: [
      '{',
      '  "format": "domus.shopping-list-import",',
      '  "version": 1,',
      '  "items": [{ "name": "Pomodori", "quantity": "1 kg", "category": "frutta_verdura", "supermarket": "Coop" }]',
      '}'
    ]
  }
  return examples[props.mode].join('\n')
})

function normalizeRecipeTitle(value: string): string {
  return value.trim().replaceAll('\t', ' ').replaceAll('\n', ' ').replaceAll('\r', ' ')
    .split(' ').filter(Boolean).join(' ').toLocaleLowerCase()
}

function previewTitle(entry: HouseholdImportPayload['entries'][number]): string {
  if ('name' in entry) return entry.name
  if (entry.custom_title) return entry.custom_title
  if (entry.recipe_title) return entry.recipe_title
  return entry.recipe_id ?? ''
}

function invalidateValidation() {
  recipeCheckRevision += 1
  checkedInput.value = null
  recipeIssues.value = []
  resolvedRecipeIds.value = {}
  checkingRecipes.value = false
}

watch(() => props.mode, invalidateValidation, { flush: 'sync' })

async function handleValidate() {
  const revision = ++recipeCheckRevision
  const text = jsonText.value
  const mode = props.mode
  recipeIssues.value = []
  resolvedRecipeIds.value = {}

  // Store the exact input that was checked. The import action must use this
  // snapshot, never a later recomputation from an edited textarea.
  const current = validation.value ?? { payload: null, issues: [] }
  checkedInput.value = { text, mode, validation: current }

  if (!props.isOpen || !current.payload || current.issues.length > 0 || fileError.value) return
  if (current.payload.mode !== 'meals') return

  const lookups = new Map<string, { kind: 'id' | 'title'; value: string; rows: number[] }>()
  current.payload.entries.forEach((entry, index) => {
    const kind = entry.recipe_id ? 'id' : entry.recipe_title ? 'title' : entry.custom_title ? 'custom' : null
    if (!kind) return
    const value = kind === 'id' ? entry.recipe_id! : kind === 'title' ? entry.recipe_title! : entry.custom_title!
    const normalized = kind === 'id' ? value : normalizeRecipeTitle(value)
    const key = kind + ':' + normalized
    const lookup = lookups.get(key) ?? { kind: kind === 'custom' ? 'title' : kind, value, rows: [] }
    lookup.rows.push(index)
    lookups.set(key, lookup)
  })

  const pending = [...lookups.entries()]
  if (pending.length === 0) return

  checkingRecipes.value = true
  const foundIssues: HouseholdImportIssue[] = []
  const foundIds: Record<string, string> = {}
  let next = 0
  await Promise.all(Array.from({ length: Math.min(5, pending.length) }, async () => {
    while (next < pending.length) {
      const [key, lookup] = pending[next++]
      let code: HouseholdImportIssue['code'] | null = null
      try {
        if (lookup.kind === 'id') {
          const recipe = await apiClient.get<Recipe>('/api/v1/recipes/' + encodeURIComponent(lookup.value))
          if (!recipe || recipe.id !== lookup.value) code = 'recipeNotFound'
          else foundIds[key] = recipe.id
        } else {
          const response = await apiClient.get<PaginatedResponse<Recipe>>('/api/v1/recipes', {
            page: 1, page_size: 50, q: lookup.value
          })
          const list = response?.items ?? []
          const matches = list.filter(recipe => normalizeRecipeTitle(recipe.title) === normalizeRecipeTitle(lookup.value))
          if (matches.length === 0) {
            // A custom_title is also a recipe-name candidate: when no exact
            // cookbook match exists, preserve it as a free-form meal.
            if (!key.startsWith('custom:')) code = 'recipeNotFound'
          } else if (matches.length > 1 || (response.total ?? list.length) > list.length) code = 'recipeAmbiguous'
          else foundIds[key] = matches[0].id
        }
      } catch (error) {
        // Matching a custom title is best-effort: a temporary catalogue
        // lookup failure must not block importing a legitimate free-form meal.
        code = key.startsWith('custom:')
          ? null
          : error instanceof ApiError && error.status === 404 ? 'recipeNotFound' : 'recipeCheckFailed'
      }
      if (code) {
        for (const row of lookup.rows) {
          foundIssues.push({
            path: '$.meal_plans[' + row + '].' + (lookup.kind === 'id' ? 'recipe_id' : key.startsWith('custom:') ? 'custom_title' : 'recipe_title'),
            code
          })
        }
      }
    }
  }))

  // Drop results when the user has edited the document or changed its mode.
  if (
    revision !== recipeCheckRevision ||
    !props.isOpen ||
    jsonText.value !== text ||
    props.mode !== mode
  ) return
  resolvedRecipeIds.value = foundIds
  recipeIssues.value = foundIssues
  checkingRecipes.value = false
}
watch(() => props.isOpen, open => {
  if (open) return
  invalidateValidation()
  jsonText.value = ''
  fileError.value = null
  if (fileInput.value) fileInput.value.value = ''
})

async function handleFileChange(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  invalidateValidation()
  fileError.value = null
  jsonText.value = ''
  if (!file.name.toLowerCase().endsWith('.json')) {
    fileError.value = { path: '$', code: 'fileMustBeJson' }
    
    return
  }
  if (file.size > MAX_FILE_BYTES) {
    fileError.value = { path: '$', code: 'fileTooLarge' }
    
    return
  }
  try {
    jsonText.value = await file.text()
  } catch {
    fileError.value = { path: '$', code: 'invalidJson' }
    
  }
}

function handleTextInput(event: Event) {
  const textarea = event.target as HTMLTextAreaElement
  jsonText.value = textarea.value
  fileError.value = null
  invalidateValidation()
}

function handleImport() {
  if (!canImport.value || !checkedInput.value?.validation.payload) return
  const payload = checkedInput.value.validation.payload
  if (payload.mode === 'meals') {
    const entries = payload.entries.map(entry => {
      const { recipe_title, custom_title, ...meal } = entry
      if (recipe_title) return { ...meal, recipe_id: resolvedRecipeIds.value['title:' + normalizeRecipeTitle(recipe_title)]! }
      if (custom_title) {
        const matchedId = resolvedRecipeIds.value['custom:' + normalizeRecipeTitle(custom_title)]
        if (matchedId) return { ...meal, recipe_id: matchedId }
        return { ...meal, custom_title }
      }
      return meal
    })
    emit('import', { mode: 'meals', entries })
  } else {
    emit('import', payload)
  }
  emit('close')
}
</script>

<template>
  <BulkJsonImportDialog
    :is-open="isOpen"
    title-id="household-import-title"
    :title="title"
    :description="description"
    :version-label="t('pantry.view.householdImport.version')"
    :close-label="t('pantry.view.householdImport.close')"
    :cancel-label="t('pantry.view.householdImport.cancel')"
    :validate-label="t('pantry.view.householdImport.validateJson')"
    :validate-disabled="!canValidate"
    :confirm-label="t('pantry.view.householdImport.importCount', { count: entryCount })"
    :confirm-disabled="!canImport"
    :has-errors="hasVisibleErrors"
    @close="emit('close')"
    @validate="handleValidate"
    @confirm="handleImport"
  >
    <template #header-extra>
      <p class="bulk-json-import-allowed">{{ allowedValues }}</p>
    </template>
    <template #errors>
      <strong>{{ t('pantry.view.householdImport.validationFailed') }}</strong>
      <ul>
        <li v-for="(issue, index) in issues.slice(0, 30)" :key="issue.path + '-' + index">
          <code>{{ issue.path }}</code> — {{ t('pantry.view.householdImport.errors.' + issue.code) }}
        </li>
      </ul>
      <p v-if="issues.length > 30">{{ t('pantry.view.householdImport.moreErrors', { count: issues.length - 30 }) }}</p>
    </template>
    <template #tools>
      <div class="bulk-json-import-tools">
        <label class="bulk-json-import-file">
          <span>{{ t('pantry.view.householdImport.chooseFile') }}</span>
          <input ref="fileInput" type="file" accept=".json,application/json" @change="handleFileChange" />
        </label>
        <a class="bulk-json-import-template" data-testid="household-template-download" :href="templateHref"
          :download="'household-' + mode + '-import.template.json'">{{ t('pantry.view.householdImport.downloadTemplate') }}</a>
      </div>
    </template>
    <label class="bulk-json-import-label" for="household-import-json">{{ t('pantry.view.householdImport.pasteLabel') }}</label>
    <textarea id="household-import-json" :value="jsonText" class="bulk-json-import-textarea" rows="11"
      spellcheck="false" :placeholder="placeholder" :aria-invalid="hasVisibleErrors" @input="handleTextInput" />
    <p v-if="!jsonText.trim() && !fileError" class="bulk-json-import-hint">{{ t('pantry.view.householdImport.hint', { max: 100 }) }}</p>
    <p v-if="checkingRecipes" class="bulk-json-import-checking" role="status">{{ t('pantry.view.householdImport.checkingRecipes') }}</p>
    <div v-if="hasCheckedJson && canImport" class="bulk-json-import-valid" role="status">
      {{ t('pantry.view.householdImport.validCount', { count: entryCount }) }}
    </div>
    <template #preview>
      <section v-if="hasCheckedJson && canImport && checkedInput?.validation.payload" class="bulk-json-import-preview">
        <h3>{{ t('pantry.view.householdImport.preview') }}</h3>
        <article v-for="(entry, index) in checkedInput.validation.payload.entries" :key="index" class="bulk-json-import-preview-card">
          <strong>{{ previewTitle(entry) }}</strong>
          <pre>{{ JSON.stringify(entry, null, 2) }}</pre>
        </article>
      </section>
    </template>
  </BulkJsonImportDialog>
</template>
