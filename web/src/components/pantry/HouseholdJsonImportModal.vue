<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ApiError, apiClient } from '../../api/client'
import type { PaginatedResponse, Recipe } from '../../api/types'
import { useModalScrollLock } from '../../composables/useModalScrollLock'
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
useModalScrollLock(() => props.isOpen)

const { t } = useI18n()
const fileInput = ref<HTMLInputElement | null>(null)
const scrollBody = ref<HTMLDivElement | null>(null)
const errorsPanel = ref<HTMLDivElement | null>(null)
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

async function revealValidationErrors() {
  await nextTick()
  scrollBody.value?.scrollTo({ top: 0, behavior: 'auto' })
  errorsPanel.value?.focus({ preventScroll: true })
}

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

  if (!props.isOpen || !current.payload || current.issues.length > 0 || fileError.value) {
    if (props.isOpen && (current.issues.length > 0 || fileError.value)) await revealValidationErrors()
    return
  }
  if (current.payload.mode !== 'meals') return

  const lookups = new Map<string, { kind: 'id' | 'title'; value: string; rows: number[] }>()
  current.payload.entries.forEach((entry, index) => {
    const kind = entry.recipe_id ? 'id' : entry.recipe_title ? 'title' : null
    if (!kind) return
    const value = kind === 'id' ? entry.recipe_id! : entry.recipe_title!
    const normalized = kind === 'title' ? normalizeRecipeTitle(value) : value
    const key = kind + ':' + normalized
    const lookup = lookups.get(key) ?? { kind, value, rows: [] }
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
          if (matches.length === 0) code = 'recipeNotFound'
          else if (matches.length > 1 || (response.total ?? list.length) > list.length) code = 'recipeAmbiguous'
          else foundIds[key] = matches[0].id
        }
      } catch (error) {
        code = error instanceof ApiError && error.status === 404 ? 'recipeNotFound' : 'recipeCheckFailed'
      }
      if (code) {
        for (const row of lookup.rows) {
          foundIssues.push({
            path: '$.meal_plans[' + row + '].' + (lookup.kind === 'id' ? 'recipe_id' : 'recipe_title'),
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
  if (foundIssues.length > 0) await revealValidationErrors()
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
    await revealValidationErrors()
    return
  }
  if (file.size > MAX_FILE_BYTES) {
    fileError.value = { path: '$', code: 'fileTooLarge' }
    await revealValidationErrors()
    return
  }
  try {
    jsonText.value = await file.text()
  } catch {
    fileError.value = { path: '$', code: 'invalidJson' }
    await revealValidationErrors()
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
      const { recipe_title, ...meal } = entry
      if (!recipe_title) return meal
      return { ...meal, recipe_id: resolvedRecipeIds.value['title:' + normalizeRecipeTitle(recipe_title)]! }
    })
    emit('import', { mode: 'meals', entries })
  } else {
    emit('import', payload)
  }
  emit('close')
}
</script>

<template>
  <Teleport to="body">
    <div v-if="isOpen" class="household-import-backdrop" @click.self="emit('close')">
      <section class="household-import-dialog" role="dialog" aria-modal="true" aria-labelledby="household-import-title" data-testid="household-import-dialog">
        <header class="household-import-header">
          <div>
            <p class="household-import-eyebrow">{{ t('pantry.view.householdImport.version') }}</p>
            <h2 id="household-import-title">{{ title }}</h2>
            <p>{{ description }}</p>
            <p class="household-import-allowed">{{ allowedValues }}</p>
          </div>
          <button type="button" class="household-import-close" :aria-label="t('pantry.view.householdImport.close')" @click="emit('close')">×</button>
        </header>

        <div ref="scrollBody" class="household-import-body" data-testid="household-import-body" data-modal-scrollable>
          <div
            v-if="(hasCheckedJson || !!fileError) && issues.length > 0"
            ref="errorsPanel"
            class="household-import-errors"
            role="alert"
            aria-live="assertive"
            tabindex="-1"
            data-testid="household-import-errors"
          >
            <strong>{{ t('pantry.view.householdImport.validationFailed') }}</strong>
            <ul>
              <li v-for="(issue, index) in issues.slice(0, 30)" :key="issue.path + '-' + index">
                <code>{{ issue.path }}</code> — {{ t('pantry.view.householdImport.errors.' + issue.code) }}
              </li>
            </ul>
            <p v-if="issues.length > 30">{{ t('pantry.view.householdImport.moreErrors', { count: issues.length - 30 }) }}</p>
          </div>
          <div class="household-import-tools">
            <label class="household-import-file">
              <span>{{ t('pantry.view.householdImport.chooseFile') }}</span>
              <input ref="fileInput" type="file" accept=".json,application/json" @change="handleFileChange" />
            </label>
            <a
              class="household-import-template"
              data-testid="household-template-download"
              :href="templateHref"
              :download="'household-' + mode + '-import.template.json'"
            >{{ t('pantry.view.householdImport.downloadTemplate') }}</a>
          </div>

          <label class="household-import-label" for="household-import-json">{{ t('pantry.view.householdImport.pasteLabel') }}</label>
          <textarea
            id="household-import-json"
            :value="jsonText"
            class="household-import-textarea"
            rows="11"
            spellcheck="false"
            :placeholder="placeholder"
            :aria-invalid="(hasCheckedJson || !!fileError) && issues.length > 0"
            @input="handleTextInput"
          />

          <p v-if="!jsonText.trim() && !fileError" class="household-import-hint">{{ t('pantry.view.householdImport.hint', { max: 100 }) }}</p>
          <p v-if="checkingRecipes" class="household-import-checking" role="status">{{ t('pantry.view.householdImport.checkingRecipes') }}</p>

          <div v-if="hasCheckedJson && canImport" class="household-import-valid" role="status">
            {{ t('pantry.view.householdImport.validCount', { count: entryCount }) }}
          </div>

          <section v-if="hasCheckedJson && canImport && checkedInput?.validation.payload" class="household-import-preview">
            <h3>{{ t('pantry.view.householdImport.preview') }}</h3>
            <article v-for="(entry, index) in checkedInput.validation.payload.entries" :key="index" class="household-import-preview-card">
              <strong>{{ previewTitle(entry) }}</strong>
              <pre>{{ JSON.stringify(entry, null, 2) }}</pre>
            </article>
          </section>
        </div>

        <footer class="household-import-footer">
          <button type="button" class="household-import-cancel" @click="emit('close')">{{ t('pantry.view.householdImport.cancel') }}</button>
          <button type="button" class="household-import-validate" data-testid="household-import-validate" :disabled="!canValidate" @click="handleValidate">{{ t('pantry.view.householdImport.validateJson') }}</button>
          <button
            type="button"
            class="household-import-confirm"
            data-testid="household-import-confirm"
            :disabled="!canImport"
            @click="handleImport"
          >
            {{ t('pantry.view.householdImport.importCount', { count: entryCount }) }}
          </button>
        </footer>
      </section>
    </div>
  </Teleport>
</template>

<style scoped>
.household-import-backdrop{position:fixed;inset:0;z-index:1090;display:flex;align-items:center;justify-content:center;padding:14px;background:rgba(5,10,20,.76);overscroll-behavior:contain}
.household-import-dialog{box-sizing:border-box;display:flex;flex-direction:column;width:min(760px,100%);height:min(92dvh,900px);max-height:min(92dvh,900px);overflow:hidden;min-height:0;border:1px solid var(--border-card,rgba(255,255,255,.14));border-radius:18px;background:var(--bg-surface,#111827);color:var(--text-main,#f8fafc);box-shadow:0 24px 80px rgba(0,0,0,.4)}
.household-import-header{display:flex;flex:0 0 auto;justify-content:space-between;align-items:flex-start;gap:16px;padding:20px 22px 14px;border-bottom:1px solid var(--border-card,rgba(255,255,255,.12))}
.household-import-header h2{margin:0;font-size:1.2rem}
.household-import-header p{margin:6px 0 0;color:var(--text-muted,#94a3b8);font-size:.88rem;line-height:1.45}
.household-import-eyebrow{font-size:.72rem!important;font-weight:700;text-transform:uppercase;letter-spacing:.08em}
.household-import-allowed{font-size:.77rem!important;opacity:.82}
.household-import-close{width:40px;height:40px;flex:0 0 40px;border:1px solid var(--border-card,rgba(255,255,255,.15));border-radius:10px;background:transparent;color:inherit;font-size:24px;cursor:pointer}
.household-import-body{box-sizing:border-box;flex:1 1 0%;min-height:0;padding:18px 22px;overflow-x:hidden;overflow-y:auto;overscroll-behavior:contain;-webkit-overflow-scrolling:touch}
.household-import-tools{display:flex;align-items:center;flex-wrap:wrap;gap:12px;margin-bottom:14px}
.household-import-file{display:inline-flex;align-items:center;justify-content:center;min-height:42px;padding:0 14px;border-radius:10px;background:var(--primary,#3b82f6);color:#fff;font-weight:650;cursor:pointer}
.household-import-file input{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0,0,0,0)}
.household-import-template{color:var(--primary,#60a5fa);font-size:.88rem;text-decoration:underline;text-underline-offset:3px}
.household-import-label{display:block;margin-bottom:7px;color:var(--text-muted,#cbd5e1);font-size:.85rem;font-weight:650}
.household-import-textarea{box-sizing:border-box;display:block;width:100%;min-height:190px;resize:vertical;padding:12px;border:1px solid var(--border-card,rgba(255,255,255,.16));border-radius:10px;background:var(--bg-surface-hover,rgba(255,255,255,.05));color:var(--text-main,#f8fafc);font:12px/1.5 ui-monospace,SFMono-Regular,Menlo,monospace}
.household-import-textarea:focus-visible{outline:2px solid var(--primary,#3b82f6);outline-offset:2px}
.household-import-hint,.household-import-checking{margin:8px 0 0;color:var(--text-muted,#94a3b8);font-size:.8rem}
.household-import-checking{color:var(--primary,#60a5fa)}
.household-import-errors,.household-import-valid{margin-top:12px;padding:11px 13px;border-radius:10px;font-size:.82rem}
.household-import-errors{border:1px solid rgba(239,68,68,.4);background:var(--bg-surface,#111827);background:color-mix(in srgb,var(--bg-surface,#111827) 94%,#ef4444 6%);scroll-margin-top:8px;overflow-wrap:anywhere}
.household-import-errors:focus{outline:2px solid rgba(239,68,68,.55);outline-offset:2px}
.household-import-errors ul{margin:7px 0 0;padding-left:20px}
.household-import-errors li{margin:3px 0;overflow-wrap:anywhere}
.household-import-errors p{margin:7px 0 0}
.household-import-valid{border:1px solid rgba(16,185,129,.35);background:rgba(16,185,129,.09)}
.household-import-preview{display:grid;gap:7px;margin-top:14px}
.household-import-preview h3{margin:0 0 2px;font-size:.95rem}
.household-import-preview-card{display:grid;gap:3px;padding:10px 12px;border:1px solid var(--border-card,rgba(255,255,255,.12));border-radius:9px}
.household-import-preview-card strong{font-size:.88rem}
.household-import-preview-card pre{margin:0;color:var(--text-muted,#94a3b8);font:11px/1.5 ui-monospace,SFMono-Regular,Menlo,monospace;white-space:pre-wrap;overflow-wrap:anywhere}
.household-import-footer{display:flex;flex:0 0 auto;justify-content:flex-end;flex-wrap:wrap;gap:10px;padding:14px 22px;border-top:1px solid var(--border-card,rgba(255,255,255,.12))}
.household-import-footer button{min-height:44px;padding:0 16px;border-radius:10px;font:inherit;font-size:.88rem;font-weight:650;cursor:pointer}
.household-import-cancel{border:1px solid var(--border-card,rgba(255,255,255,.16));background:transparent;color:inherit}
.household-import-validate{border:1px solid var(--border-card,rgba(255,255,255,.16));background:var(--bg-surface-hover,rgba(255,255,255,.08));color:inherit}
.household-import-validate:disabled{opacity:.45;cursor:not-allowed}
.household-import-confirm{border:1px solid var(--primary,#3b82f6);background:var(--primary,#3b82f6);color:#fff}
.household-import-confirm:disabled{opacity:.45;cursor:not-allowed}
@media(max-width:560px){
.household-import-backdrop{inset:0 0 calc(66px + env(safe-area-inset-bottom,0px));z-index:1090;padding:max(8px,env(safe-area-inset-top,0px)) 0 0;align-items:flex-end;overflow:hidden}
.household-import-dialog{width:100%;height:calc(100dvh - 66px - max(8px,env(safe-area-inset-top,0px)) - env(safe-area-inset-bottom,0px));max-height:calc(100dvh - 66px - max(8px,env(safe-area-inset-top,0px)) - env(safe-area-inset-bottom,0px));border-radius:18px 18px 0 0}
.household-import-header,.household-import-body,.household-import-footer{padding-left:16px;padding-right:16px}
.household-import-footer{display:grid;grid-template-columns:minmax(0,1fr) minmax(0,1.35fr);gap:8px}
.household-import-footer button{width:100%;min-width:0}
.household-import-cancel{grid-column:1 / -1}
}
</style>
