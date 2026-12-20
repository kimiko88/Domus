<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ApiError, apiClient } from '../../api/client'
import type { PaginatedResponse, Recipe } from '../../api/types'
import { useModalScrollLock } from '../../composables/useModalScrollLock'
import {
  validateHouseholdImportJson,
  type HouseholdImportIssue,
  type HouseholdImportMode,
  type HouseholdImportPayload
} from '../../utils/householdImport'

const MAX_FILE_BYTES = 1_000_000

interface Props {
  isOpen: boolean
  mode: HouseholdImportMode
}

const props = defineProps<Props>()
useModalScrollLock(() => props.isOpen)

const emit = defineEmits<{
  (event: 'close'): void
  (event: 'import', payload: HouseholdImportPayload): void
}>()

const { t } = useI18n()
const resolvedRecipeIds = ref<Record<string, string>>({})
const fileInput = ref<HTMLInputElement | null>(null)
const jsonText = ref('')
const fileError = ref<HouseholdImportIssue | null>(null)
const recipeIssues = ref<HouseholdImportIssue[]>([])
const checkingRecipes = ref(false)
let recipeCheckRevision = 0

const validation = computed(() => {
  if (!jsonText.value.trim()) return null
  if (new TextEncoder().encode(jsonText.value).length > MAX_FILE_BYTES) {
    return {
      payload: null,
      issues: [{ path: '

const issues = computed(() => [
  ...(fileError.value ? [fileError.value] : []),
  ...(validation.value?.issues ?? []),
  ...recipeIssues.value
])

const entryCount = computed(() => validation.value?.payload?.entries.length ?? 0)
const canImport = computed(() =>
  !!validation.value?.payload &&
  issues.value.length === 0 &&
  !checkingRecipes.value &&
  entryCount.value > 0
)

const title = computed(() => t(`pantry.view.householdImport.${props.mode}.title`))
const description = computed(() => t(`pantry.view.householdImport.${props.mode}.description`))
function previewTitle(entry: HouseholdImportPayload['entries'][number]): string {
  if ('name' in entry) return entry.name
  if ('custom_title' in entry && entry.custom_title) return entry.custom_title
  if ('recipe_title' in entry && entry.recipe_title) return entry.recipe_title
  return 'recipe_id' in entry ? entry.recipe_id ?? '' : ''
}

const templateHref = computed(() => `/templates/household-${props.mode}-import.template.json`)
const templateLabel = computed(() => t('pantry.view.householdImport.downloadTemplate'))
const placeholder = computed(() => {
  if (props.mode === 'pantry') {
    return '{\n  "format": "domus.pantry-import",\n  "version": 1,\n  "items": [{ "name": "Latte", "category": "dairy", "quantity": 2, "unit": "l", "location": "fridge" }]\n}'
  }
  if (props.mode === 'meals') {
    return '{\n  "format": "domus.meal-plan-import",\n  "version": 1,\n  "meal_plans": [{ "plan_date": "2026-12-21", "meal_type": "dinner", "recipe_id": "ID-RICETTA", "persons_count": 2 }]\n}'
  }
  return '{\n  "format": "domus.shopping-list-import",\n  "version": 1,\n  "items": [{ "name": "Pomodori", "quantity": "1 kg", "category": "frutta_verdura", "supermarket": "Coop" }]\n}'
})

watch(
  [jsonText, () => props.isOpen, () => props.mode],
  async () => {
    const revision = ++recipeCheckRevision
    recipeIssues.value = []
    resolvedRecipeIds.value = {}
    checkingRecipes.value = false
    const currentValidation = validation.value
    if (!props.isOpen || props.mode !== 'meals' || !currentValidation?.payload || currentValidation.issues.length > 0) return
    if (currentValidation.payload.mode !== 'meals') return

    const recipeLookups = new Map<string, { kind: 'id' | 'title'; value: string; rows: number[] }>()
    currentValidation.payload.entries.forEach((entry, index) => {
      const kind = entry.recipe_id ? 'id' : entry.recipe_title ? 'title' : null
      if (!kind) return
      const value = kind === 'id' ? entry.recipe_id! : entry.recipe_title!
      const normalizedTitle = kind === 'title' ? normalizeRecipeTitle(value) : value
      const key = `${kind}:${normalizedTitle}`
      const lookup = recipeLookups.get(key) ?? { kind, value, rows: [] }
      lookup.rows.push(index)
      recipeLookups.set(key, lookup)
    })
    const lookupEntries = [...recipeLookups.entries()]
    if (lookupEntries.length === 0) return

    checkingRecipes.value = true
    const checkedIssues: HouseholdImportIssue[] = []
    const resolved: Record<string, string> = {}
    let nextRecipeIndex = 0
    const workerCount = Math.min(5, lookupEntries.length)
    await Promise.all(Array.from({ length: workerCount }, async () => {
      while (nextRecipeIndex < lookupEntries.length) {
        const [key, lookup] = lookupEntries[nextRecipeIndex++]
        let issueCode: HouseholdImportIssue['code'] | null = null
        try {
          if (lookup.kind === 'id') {
            const recipe = await apiClient.get<Recipe>(`/api/v1/recipes/${encodeURIComponent(lookup.value)}`)
            if (!recipe || recipe.id !== lookup.value) issueCode = 'recipeNotFound'
            else resolved[key] = recipe.id
          } else {
            const response = await apiClient.get<PaginatedResponse<Recipe>>('/api/v1/recipes', {
              page: 1,
              page_size: 50,
              q: lookup.value
            })
            const matches = (response?.items ?? []).filter(recipe =>
              normalizeRecipeTitle(recipe.title) === normalizeRecipeTitle(lookup.value)
            )
            if (matches.length === 0) issueCode = 'recipeNotFound'
            else if (matches.length > 1) issueCode = 'recipeAmbiguous'
            else resolved[key] = matches[0].id
          }
        } catch (error) {
          issueCode = error instanceof ApiError && error.status === 404 ? 'recipeNotFound' : 'recipeCheckFailed'
        }
        if (issueCode) {
          for (const rowIndex of lookup.rows) {
            checkedIssues.push({
              path: `$.meal_plans[${rowIndex}].${lookup.kind === 'id' ? 'recipe_id' : 'recipe_title'}`,
              code: issueCode
            })
          }
        }
      }
    }))
    if (revision !== recipeCheckRevision) return
    resolvedRecipeIds.value = resolved
    recipeIssues.value = checkedIssues
    checkingRecipes.value = false
  },
  { immediate: true }
)

watch(
  () => props.isOpen,
  isOpen => {
    if (!isOpen) {
      recipeCheckRevision += 1
      jsonText.value = ''
      fileError.value = null
      recipeIssues.value = []
      checkingRecipes.value = false
      if (fileInput.value) fileInput.value.value = ''
    }
  }
)

async function handleFileChange(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return

  fileError.value = null
  jsonText.value = ''
  if (!file.name.toLowerCase().endsWith('.json') && file.type !== 'application/json') {
    fileError.value = { path: '
    return
  }
  if (file.size > MAX_FILE_BYTES) {
    fileError.value = { path: '
    return
  }

  try {
    jsonText.value = await file.text()
  } catch {
    fileError.value = { path: '$', code: 'invalidJson' }
  }
}

function handleTextInput() {
  fileError.value = null
}

function normalizeRecipeTitle(title: string): string {
  return title.trim().replace(/\\s+/g, ' ').toLocaleLowerCase()
}

function handleImport() {
  if (!canImport.value || !validation.value?.payload) return
  const payload = validation.value.payload
  if (payload.mode === 'meals') {
    const entries = payload.entries.map(({ recipe_title, ...entry }) => ({
      ...entry,
      ...(recipe_title ? {
        recipe_id: resolvedRecipeIds.value[`title:${normalizeRecipeTitle(recipe_title)}`]
      } : {})
    }))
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
      <section
        class="household-import-dialog"
        role="dialog"
        aria-modal="true"
        aria-labelledby="household-import-title"
        data-testid="household-import-dialog"
      >
        <header class="household-import-header">
          <div>
            <p class="household-import-eyebrow">{{ t('pantry.view.householdImport.version') }}</p>
            <h2 id="household-import-title">{{ title }}</h2>
            <p>{{ description }}</p>
          </div>
          <button type="button" class="household-import-close" :aria-label="t('pantry.view.householdImport.close')" @click="emit('close')">×</button>
        </header>

        <div class="household-import-body" data-modal-scrollable>
          <div class="household-import-tools">
            <label class="household-import-file">
              <span>{{ t('pantry.view.householdImport.chooseFile') }}</span>
              <input ref="fileInput" type="file" accept=".json,application/json" @change="handleFileChange" />
            </label>
            <a class="household-import-template" :href="templateHref" download>{{ templateLabel }}</a>
          </div>

          <label class="household-import-label" for="household-import-json">
            {{ t('pantry.view.householdImport.pasteLabel') }}
          </label>
          <textarea
            id="household-import-json"
            v-model="jsonText"
            class="household-import-textarea"
            rows="11"
            spellcheck="false"
            :placeholder="placeholder"
            :aria-invalid="issues.length > 0"
            @input="handleTextInput"
          />

          <p v-if="!jsonText.trim() && !fileError" class="household-import-hint">
            {{ t('pantry.view.householdImport.hint', { max: 100 }) }}
          </p>

          <p v-if="checkingRecipes" class="household-import-checking" role="status">
            {{ t('pantry.view.householdImport.checkingRecipes') }}
          </p>

          <div v-if="issues.length > 0" class="household-import-errors" role="alert" data-testid="household-import-errors">
            <strong>{{ t('pantry.view.householdImport.validationFailed') }}</strong>
            <ul>
              <li v-for="(issue, index) in issues.slice(0, 30)" :key="issue.path + '-' + index">
                <code>{{ issue.path }}</code> — {{ t('pantry.view.householdImport.errors.' + issue.code) }}
              </li>
            </ul>
            <p v-if="issues.length > 30">{{ t('pantry.view.householdImport.moreErrors', { count: issues.length - 30 }) }}</p>
          </div>

          <div v-else-if="canImport" class="household-import-valid" role="status">
            {{ t('pantry.view.householdImport.validCount', { count: entryCount }) }}
          </div>

          <section v-if="canImport && validation?.payload" class="household-import-preview">
            <h3>{{ t('pantry.view.householdImport.preview') }}</h3>
            <article
              v-for="(entry, index) in validation.payload.entries"
              :key="index"
              class="household-import-preview-card"
            >
              <strong>{{ previewTitle(entry) }}</strong>
              <span>{{ JSON.stringify(entry) }}</span>
            </article>
          </section>
        </div>

        <footer class="household-import-footer">
          <button type="button" class="household-import-cancel" @click="emit('close')">{{ t('pantry.view.householdImport.cancel') }}</button>
          <button
            type="button"
            class="household-import-confirm"
            data-testid="household-import-confirm"
            :disabled="!canImport"
            @click="handleImport"
          >{{ t('pantry.view.householdImport.importCount', { count: entryCount }) }}</button>
        </footer>
      </section>
    </div>
  </Teleport>
</template>

<style scoped>
.household-import-backdrop {
  position: fixed; inset: 0; z-index: 1090;
  display: flex; align-items: center; justify-content: center;
  padding: 14px; background: rgba(5, 10, 20, .76); overscroll-behavior: contain;
}
.household-import-dialog {
  display: flex; flex-direction: column; width: min(760px, 100%);
  max-height: min(92dvh, 900px); overflow: hidden; min-height: 0;
  border: 1px solid var(--border-card, rgba(255,255,255,.14));
  border-radius: 18px; background: var(--bg-surface, #111827);
  color: var(--text-main, #f8fafc); box-shadow: 0 24px 80px rgba(0,0,0,.4);
}
.household-import-header {
  display: flex; justify-content: space-between; align-items: flex-start; gap: 16px;
  padding: 20px 22px 14px; border-bottom: 1px solid var(--border-card, rgba(255,255,255,.12));
}
.household-import-header h2 { margin: 0; font-size: 1.2rem; }
.household-import-header p { margin: 6px 0 0; color: var(--text-muted, #94a3b8); font-size: .88rem; line-height: 1.45; }
.household-import-eyebrow { font-size: .72rem !important; font-weight: 700; text-transform: uppercase; letter-spacing: .08em; }
.household-import-close {
  width: 40px; height: 40px; flex: 0 0 40px; border: 1px solid var(--border-card, rgba(255,255,255,.15));
  border-radius: 10px; background: transparent; color: inherit; font-size: 24px; cursor: pointer;
}
.household-import-body { padding: 18px 22px; overflow-y: auto; min-height: 0; overscroll-behavior: contain; -webkit-overflow-scrolling: touch; }
.household-import-tools { display: flex; align-items: center; flex-wrap: wrap; gap: 12px; margin-bottom: 14px; }
.household-import-file {
  display: inline-flex; align-items: center; justify-content: center; min-height: 42px; padding: 0 14px;
  border-radius: 10px; background: var(--primary, #3b82f6); color: #fff; font-weight: 650; cursor: pointer;
}
.household-import-file input { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0,0,0,0); }
.household-import-template { color: var(--primary, #60a5fa); font-size: .88rem; text-decoration: underline; text-underline-offset: 3px; }
.household-import-label { display: block; margin-bottom: 7px; color: var(--text-muted, #cbd5e1); font-size: .85rem; font-weight: 650; }
.household-import-textarea {
  box-sizing: border-box; display: block; width: 100%; min-height: 190px; resize: vertical; padding: 12px;
  border: 1px solid var(--border-card, rgba(255,255,255,.16)); border-radius: 10px;
  background: var(--bg-surface-hover, rgba(255,255,255,.05)); color: var(--text-main, #f8fafc);
  font: 12px/1.5 ui-monospace, SFMono-Regular, Menlo, monospace;
}
.household-import-textarea:focus-visible { outline: 2px solid var(--primary, #3b82f6); outline-offset: 2px; }
.household-import-hint, .household-import-checking { margin: 8px 0 0; color: var(--text-muted, #94a3b8); font-size: .8rem; }
.household-import-checking { color: var(--primary, #60a5fa); }
.household-import-errors, .household-import-valid { margin-top: 12px; padding: 11px 13px; border-radius: 10px; font-size: .82rem; }
.household-import-errors { border: 1px solid rgba(239,68,68,.4); background: rgba(239,68,68,.09); }
.household-import-errors ul { margin: 7px 0 0; padding-left: 20px; }
.household-import-errors li { margin: 3px 0; overflow-wrap: anywhere; }
.household-import-errors p { margin: 7px 0 0; }
.household-import-valid { border: 1px solid rgba(16,185,129,.35); background: rgba(16,185,129,.09); }
.household-import-preview { display: grid; gap: 7px; margin-top: 14px; }
.household-import-preview h3 { margin: 0 0 2px; font-size: .95rem; }
.household-import-preview-card {
  display: grid; gap: 3px; padding: 10px 12px;
  border: 1px solid var(--border-card, rgba(255,255,255,.12)); border-radius: 9px;
}
.household-import-preview-card strong { font-size: .88rem; }
.household-import-preview-card span { color: var(--text-muted, #94a3b8); font-size: .76rem; overflow-wrap: anywhere; }
.household-import-footer {
  display: flex; justify-content: flex-end; flex-wrap: wrap; gap: 10px;
  padding: 14px 22px; border-top: 1px solid var(--border-card, rgba(255,255,255,.12));
}
.household-import-footer button {
  min-height: 44px; padding: 0 16px; border-radius: 10px;
  font: inherit; font-size: .88rem; font-weight: 650; cursor: pointer;
}
.household-import-cancel { border: 1px solid var(--border-card, rgba(255,255,255,.16)); background: transparent; color: inherit; }
.household-import-confirm { border: 1px solid var(--primary, #3b82f6); background: var(--primary, #3b82f6); color: #fff; }
.household-import-confirm:disabled { opacity: .45; cursor: not-allowed; }
@media (max-width: 560px) {
  .household-import-backdrop { inset: 0 0 calc(66px + env(safe-area-inset-bottom, 0px)); z-index: 1090; padding: max(8px, env(safe-area-inset-top, 0px)) 0 0; align-items: flex-end; overflow: hidden; }
  .household-import-dialog { width: 100%; max-height: calc(100dvh - 66px - env(safe-area-inset-top, 0px) - env(safe-area-inset-bottom, 0px)); border-radius: 18px 18px 0 0; }
  .household-import-header, .household-import-body, .household-import-footer { padding-left: 16px; padding-right: 16px; }
  .household-import-footer button { flex: 1; }
}
</style>
, code: 'fileMustBeJson' }
    return
  }
  if (file.size > MAX_FILE_BYTES) {
    fileError.value = { path: '$', code: 'fileTooLarge' as HouseholdImportIssue['code'] }
    return
  }

  try {
    jsonText.value = await file.text()
  } catch {
    fileError.value = { path: '$', code: 'invalidJson' }
  }
}

function handleTextInput() {
  fileError.value = null
}

function handleImport() {
  if (!canImport.value || !validation.value?.payload) return
  emit('import', validation.value.payload)
  emit('close')
}
</script>

<template>
  <Teleport to="body">
    <div v-if="isOpen" class="household-import-backdrop" @click.self="emit('close')">
      <section
        class="household-import-dialog"
        role="dialog"
        aria-modal="true"
        aria-labelledby="household-import-title"
        data-testid="household-import-dialog"
      >
        <header class="household-import-header">
          <div>
            <p class="household-import-eyebrow">{{ t('pantry.view.householdImport.version') }}</p>
            <h2 id="household-import-title">{{ title }}</h2>
            <p>{{ description }}</p>
          </div>
          <button type="button" class="household-import-close" :aria-label="t('pantry.view.householdImport.close')" @click="emit('close')">×</button>
        </header>

        <div class="household-import-body" data-modal-scrollable>
          <div class="household-import-tools">
            <label class="household-import-file">
              <span>{{ t('pantry.view.householdImport.chooseFile') }}</span>
              <input ref="fileInput" type="file" accept=".json,application/json" @change="handleFileChange" />
            </label>
            <a class="household-import-template" :href="templateHref" download>{{ templateLabel }}</a>
          </div>

          <label class="household-import-label" for="household-import-json">
            {{ t('pantry.view.householdImport.pasteLabel') }}
          </label>
          <textarea
            id="household-import-json"
            v-model="jsonText"
            class="household-import-textarea"
            rows="11"
            spellcheck="false"
            :placeholder="placeholder"
            :aria-invalid="issues.length > 0"
            @input="handleTextInput"
          />

          <p v-if="!jsonText.trim() && !fileError" class="household-import-hint">
            {{ t('pantry.view.householdImport.hint', { max: 100 }) }}
          </p>

          <p v-if="checkingRecipes" class="household-import-checking" role="status">
            {{ t('pantry.view.householdImport.checkingRecipes') }}
          </p>

          <div v-if="issues.length > 0" class="household-import-errors" role="alert" data-testid="household-import-errors">
            <strong>{{ t('pantry.view.householdImport.validationFailed') }}</strong>
            <ul>
              <li v-for="(issue, index) in issues.slice(0, 30)" :key="issue.path + '-' + index">
                <code>{{ issue.path }}</code> — {{ t('pantry.view.householdImport.errors.' + issue.code) }}
              </li>
            </ul>
            <p v-if="issues.length > 30">{{ t('pantry.view.householdImport.moreErrors', { count: issues.length - 30 }) }}</p>
          </div>

          <div v-else-if="canImport" class="household-import-valid" role="status">
            {{ t('pantry.view.householdImport.validCount', { count: entryCount }) }}
          </div>

          <section v-if="canImport && validation?.payload" class="household-import-preview">
            <h3>{{ t('pantry.view.householdImport.preview') }}</h3>
            <article
              v-for="(entry, index) in validation.payload.entries"
              :key="index"
              class="household-import-preview-card"
            >
              <strong>{{ entry.mode === 'unused' ? '' : ('name' in entry ? entry.name : ('custom_title' in entry ? entry.custom_title : entry.recipe_id)) }}</strong>
              <span>{{ JSON.stringify(entry) }}</span>
            </article>
          </section>
        </div>

        <footer class="household-import-footer">
          <button type="button" class="household-import-cancel" @click="emit('close')">{{ t('pantry.view.householdImport.cancel') }}</button>
          <button
            type="button"
            class="household-import-confirm"
            data-testid="household-import-confirm"
            :disabled="!canImport"
            @click="handleImport"
          >{{ t('pantry.view.householdImport.importCount', { count: entryCount }) }}</button>
        </footer>
      </section>
    </div>
  </Teleport>
</template>

<style scoped>
.household-import-backdrop {
  position: fixed; inset: 0; z-index: 1090;
  display: flex; align-items: center; justify-content: center;
  padding: 14px; background: rgba(5, 10, 20, .76); overscroll-behavior: contain;
}
.household-import-dialog {
  display: flex; flex-direction: column; width: min(760px, 100%);
  max-height: min(92dvh, 900px); overflow: hidden; min-height: 0;
  border: 1px solid var(--border-card, rgba(255,255,255,.14));
  border-radius: 18px; background: var(--bg-surface, #111827);
  color: var(--text-main, #f8fafc); box-shadow: 0 24px 80px rgba(0,0,0,.4);
}
.household-import-header {
  display: flex; justify-content: space-between; align-items: flex-start; gap: 16px;
  padding: 20px 22px 14px; border-bottom: 1px solid var(--border-card, rgba(255,255,255,.12));
}
.household-import-header h2 { margin: 0; font-size: 1.2rem; }
.household-import-header p { margin: 6px 0 0; color: var(--text-muted, #94a3b8); font-size: .88rem; line-height: 1.45; }
.household-import-eyebrow { font-size: .72rem !important; font-weight: 700; text-transform: uppercase; letter-spacing: .08em; }
.household-import-close {
  width: 40px; height: 40px; flex: 0 0 40px; border: 1px solid var(--border-card, rgba(255,255,255,.15));
  border-radius: 10px; background: transparent; color: inherit; font-size: 24px; cursor: pointer;
}
.household-import-body { padding: 18px 22px; overflow-y: auto; min-height: 0; overscroll-behavior: contain; -webkit-overflow-scrolling: touch; }
.household-import-tools { display: flex; align-items: center; flex-wrap: wrap; gap: 12px; margin-bottom: 14px; }
.household-import-file {
  display: inline-flex; align-items: center; justify-content: center; min-height: 42px; padding: 0 14px;
  border-radius: 10px; background: var(--primary, #3b82f6); color: #fff; font-weight: 650; cursor: pointer;
}
.household-import-file input { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0,0,0,0); }
.household-import-template { color: var(--primary, #60a5fa); font-size: .88rem; text-decoration: underline; text-underline-offset: 3px; }
.household-import-label { display: block; margin-bottom: 7px; color: var(--text-muted, #cbd5e1); font-size: .85rem; font-weight: 650; }
.household-import-textarea {
  box-sizing: border-box; display: block; width: 100%; min-height: 190px; resize: vertical; padding: 12px;
  border: 1px solid var(--border-card, rgba(255,255,255,.16)); border-radius: 10px;
  background: var(--bg-surface-hover, rgba(255,255,255,.05)); color: var(--text-main, #f8fafc);
  font: 12px/1.5 ui-monospace, SFMono-Regular, Menlo, monospace;
}
.household-import-textarea:focus-visible { outline: 2px solid var(--primary, #3b82f6); outline-offset: 2px; }
.household-import-hint, .household-import-checking { margin: 8px 0 0; color: var(--text-muted, #94a3b8); font-size: .8rem; }
.household-import-checking { color: var(--primary, #60a5fa); }
.household-import-errors, .household-import-valid { margin-top: 12px; padding: 11px 13px; border-radius: 10px; font-size: .82rem; }
.household-import-errors { border: 1px solid rgba(239,68,68,.4); background: rgba(239,68,68,.09); }
.household-import-errors ul { margin: 7px 0 0; padding-left: 20px; }
.household-import-errors li { margin: 3px 0; overflow-wrap: anywhere; }
.household-import-errors p { margin: 7px 0 0; }
.household-import-valid { border: 1px solid rgba(16,185,129,.35); background: rgba(16,185,129,.09); }
.household-import-preview { display: grid; gap: 7px; margin-top: 14px; }
.household-import-preview h3 { margin: 0 0 2px; font-size: .95rem; }
.household-import-preview-card {
  display: grid; gap: 3px; padding: 10px 12px;
  border: 1px solid var(--border-card, rgba(255,255,255,.12)); border-radius: 9px;
}
.household-import-preview-card strong { font-size: .88rem; }
.household-import-preview-card span { color: var(--text-muted, #94a3b8); font-size: .76rem; overflow-wrap: anywhere; }
.household-import-footer {
  display: flex; justify-content: flex-end; flex-wrap: wrap; gap: 10px;
  padding: 14px 22px; border-top: 1px solid var(--border-card, rgba(255,255,255,.12));
}
.household-import-footer button {
  min-height: 44px; padding: 0 16px; border-radius: 10px;
  font: inherit; font-size: .88rem; font-weight: 650; cursor: pointer;
}
.household-import-cancel { border: 1px solid var(--border-card, rgba(255,255,255,.16)); background: transparent; color: inherit; }
.household-import-confirm { border: 1px solid var(--primary, #3b82f6); background: var(--primary, #3b82f6); color: #fff; }
.household-import-confirm:disabled { opacity: .45; cursor: not-allowed; }
@media (max-width: 560px) {
  .household-import-backdrop { inset: 0 0 calc(66px + env(safe-area-inset-bottom, 0px)); z-index: 1090; padding: max(8px, env(safe-area-inset-top, 0px)) 0 0; align-items: flex-end; overflow: hidden; }
  .household-import-dialog { width: 100%; max-height: calc(100dvh - 66px - env(safe-area-inset-top, 0px) - env(safe-area-inset-bottom, 0px)); border-radius: 18px 18px 0 0; }
  .household-import-header, .household-import-body, .household-import-footer { padding-left: 16px; padding-right: 16px; }
  .household-import-footer button { flex: 1; }
}
</style>
, code: 'fileTooLarge' }
    return
  }

  try {
    jsonText.value = await file.text()
  } catch {
    fileError.value = { path: '$', code: 'invalidJson' }
  }
}

function handleTextInput() {
  fileError.value = null
}

function handleImport() {
  if (!canImport.value || !validation.value?.payload) return
  emit('import', validation.value.payload)
  emit('close')
}
</script>

<template>
  <Teleport to="body">
    <div v-if="isOpen" class="household-import-backdrop" @click.self="emit('close')">
      <section
        class="household-import-dialog"
        role="dialog"
        aria-modal="true"
        aria-labelledby="household-import-title"
        data-testid="household-import-dialog"
      >
        <header class="household-import-header">
          <div>
            <p class="household-import-eyebrow">{{ t('pantry.view.householdImport.version') }}</p>
            <h2 id="household-import-title">{{ title }}</h2>
            <p>{{ description }}</p>
          </div>
          <button type="button" class="household-import-close" :aria-label="t('pantry.view.householdImport.close')" @click="emit('close')">×</button>
        </header>

        <div class="household-import-body" data-modal-scrollable>
          <div class="household-import-tools">
            <label class="household-import-file">
              <span>{{ t('pantry.view.householdImport.chooseFile') }}</span>
              <input ref="fileInput" type="file" accept=".json,application/json" @change="handleFileChange" />
            </label>
            <a class="household-import-template" :href="templateHref" download>{{ templateLabel }}</a>
          </div>

          <label class="household-import-label" for="household-import-json">
            {{ t('pantry.view.householdImport.pasteLabel') }}
          </label>
          <textarea
            id="household-import-json"
            v-model="jsonText"
            class="household-import-textarea"
            rows="11"
            spellcheck="false"
            :placeholder="placeholder"
            :aria-invalid="issues.length > 0"
            @input="handleTextInput"
          />

          <p v-if="!jsonText.trim() && !fileError" class="household-import-hint">
            {{ t('pantry.view.householdImport.hint', { max: 100 }) }}
          </p>

          <p v-if="checkingRecipes" class="household-import-checking" role="status">
            {{ t('pantry.view.householdImport.checkingRecipes') }}
          </p>

          <div v-if="issues.length > 0" class="household-import-errors" role="alert" data-testid="household-import-errors">
            <strong>{{ t('pantry.view.householdImport.validationFailed') }}</strong>
            <ul>
              <li v-for="(issue, index) in issues.slice(0, 30)" :key="issue.path + '-' + index">
                <code>{{ issue.path }}</code> — {{ t('pantry.view.householdImport.errors.' + issue.code) }}
              </li>
            </ul>
            <p v-if="issues.length > 30">{{ t('pantry.view.householdImport.moreErrors', { count: issues.length - 30 }) }}</p>
          </div>

          <div v-else-if="canImport" class="household-import-valid" role="status">
            {{ t('pantry.view.householdImport.validCount', { count: entryCount }) }}
          </div>

          <section v-if="canImport && validation?.payload" class="household-import-preview">
            <h3>{{ t('pantry.view.householdImport.preview') }}</h3>
            <article
              v-for="(entry, index) in validation.payload.entries"
              :key="index"
              class="household-import-preview-card"
            >
              <strong>{{ entry.mode === 'unused' ? '' : ('name' in entry ? entry.name : ('custom_title' in entry ? entry.custom_title : entry.recipe_id)) }}</strong>
              <span>{{ JSON.stringify(entry) }}</span>
            </article>
          </section>
        </div>

        <footer class="household-import-footer">
          <button type="button" class="household-import-cancel" @click="emit('close')">{{ t('pantry.view.householdImport.cancel') }}</button>
          <button
            type="button"
            class="household-import-confirm"
            data-testid="household-import-confirm"
            :disabled="!canImport"
            @click="handleImport"
          >{{ t('pantry.view.householdImport.importCount', { count: entryCount }) }}</button>
        </footer>
      </section>
    </div>
  </Teleport>
</template>

<style scoped>
.household-import-backdrop {
  position: fixed; inset: 0; z-index: 1090;
  display: flex; align-items: center; justify-content: center;
  padding: 14px; background: rgba(5, 10, 20, .76); overscroll-behavior: contain;
}
.household-import-dialog {
  display: flex; flex-direction: column; width: min(760px, 100%);
  max-height: min(92dvh, 900px); overflow: hidden; min-height: 0;
  border: 1px solid var(--border-card, rgba(255,255,255,.14));
  border-radius: 18px; background: var(--bg-surface, #111827);
  color: var(--text-main, #f8fafc); box-shadow: 0 24px 80px rgba(0,0,0,.4);
}
.household-import-header {
  display: flex; justify-content: space-between; align-items: flex-start; gap: 16px;
  padding: 20px 22px 14px; border-bottom: 1px solid var(--border-card, rgba(255,255,255,.12));
}
.household-import-header h2 { margin: 0; font-size: 1.2rem; }
.household-import-header p { margin: 6px 0 0; color: var(--text-muted, #94a3b8); font-size: .88rem; line-height: 1.45; }
.household-import-eyebrow { font-size: .72rem !important; font-weight: 700; text-transform: uppercase; letter-spacing: .08em; }
.household-import-close {
  width: 40px; height: 40px; flex: 0 0 40px; border: 1px solid var(--border-card, rgba(255,255,255,.15));
  border-radius: 10px; background: transparent; color: inherit; font-size: 24px; cursor: pointer;
}
.household-import-body { padding: 18px 22px; overflow-y: auto; min-height: 0; overscroll-behavior: contain; -webkit-overflow-scrolling: touch; }
.household-import-tools { display: flex; align-items: center; flex-wrap: wrap; gap: 12px; margin-bottom: 14px; }
.household-import-file {
  display: inline-flex; align-items: center; justify-content: center; min-height: 42px; padding: 0 14px;
  border-radius: 10px; background: var(--primary, #3b82f6); color: #fff; font-weight: 650; cursor: pointer;
}
.household-import-file input { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0,0,0,0); }
.household-import-template { color: var(--primary, #60a5fa); font-size: .88rem; text-decoration: underline; text-underline-offset: 3px; }
.household-import-label { display: block; margin-bottom: 7px; color: var(--text-muted, #cbd5e1); font-size: .85rem; font-weight: 650; }
.household-import-textarea {
  box-sizing: border-box; display: block; width: 100%; min-height: 190px; resize: vertical; padding: 12px;
  border: 1px solid var(--border-card, rgba(255,255,255,.16)); border-radius: 10px;
  background: var(--bg-surface-hover, rgba(255,255,255,.05)); color: var(--text-main, #f8fafc);
  font: 12px/1.5 ui-monospace, SFMono-Regular, Menlo, monospace;
}
.household-import-textarea:focus-visible { outline: 2px solid var(--primary, #3b82f6); outline-offset: 2px; }
.household-import-hint, .household-import-checking { margin: 8px 0 0; color: var(--text-muted, #94a3b8); font-size: .8rem; }
.household-import-checking { color: var(--primary, #60a5fa); }
.household-import-errors, .household-import-valid { margin-top: 12px; padding: 11px 13px; border-radius: 10px; font-size: .82rem; }
.household-import-errors { border: 1px solid rgba(239,68,68,.4); background: rgba(239,68,68,.09); }
.household-import-errors ul { margin: 7px 0 0; padding-left: 20px; }
.household-import-errors li { margin: 3px 0; overflow-wrap: anywhere; }
.household-import-errors p { margin: 7px 0 0; }
.household-import-valid { border: 1px solid rgba(16,185,129,.35); background: rgba(16,185,129,.09); }
.household-import-preview { display: grid; gap: 7px; margin-top: 14px; }
.household-import-preview h3 { margin: 0 0 2px; font-size: .95rem; }
.household-import-preview-card {
  display: grid; gap: 3px; padding: 10px 12px;
  border: 1px solid var(--border-card, rgba(255,255,255,.12)); border-radius: 9px;
}
.household-import-preview-card strong { font-size: .88rem; }
.household-import-preview-card span { color: var(--text-muted, #94a3b8); font-size: .76rem; overflow-wrap: anywhere; }
.household-import-footer {
  display: flex; justify-content: flex-end; flex-wrap: wrap; gap: 10px;
  padding: 14px 22px; border-top: 1px solid var(--border-card, rgba(255,255,255,.12));
}
.household-import-footer button {
  min-height: 44px; padding: 0 16px; border-radius: 10px;
  font: inherit; font-size: .88rem; font-weight: 650; cursor: pointer;
}
.household-import-cancel { border: 1px solid var(--border-card, rgba(255,255,255,.16)); background: transparent; color: inherit; }
.household-import-confirm { border: 1px solid var(--primary, #3b82f6); background: var(--primary, #3b82f6); color: #fff; }
.household-import-confirm:disabled { opacity: .45; cursor: not-allowed; }
@media (max-width: 560px) {
  .household-import-backdrop { inset: 0 0 calc(66px + env(safe-area-inset-bottom, 0px)); z-index: 1090; padding: max(8px, env(safe-area-inset-top, 0px)) 0 0; align-items: flex-end; overflow: hidden; }
  .household-import-dialog { width: 100%; max-height: calc(100dvh - 66px - env(safe-area-inset-top, 0px) - env(safe-area-inset-bottom, 0px)); border-radius: 18px 18px 0 0; }
  .household-import-header, .household-import-body, .household-import-footer { padding-left: 16px; padding-right: 16px; }
  .household-import-footer button { flex: 1; }
}
</style>
, code: 'fileMustBeJson' }
    return
  }
  if (file.size > MAX_FILE_BYTES) {
    fileError.value = { path: '$', code: 'fileTooLarge' as HouseholdImportIssue['code'] }
    return
  }

  try {
    jsonText.value = await file.text()
  } catch {
    fileError.value = { path: '$', code: 'invalidJson' }
  }
}

function handleTextInput() {
  fileError.value = null
}

function handleImport() {
  if (!canImport.value || !validation.value?.payload) return
  emit('import', validation.value.payload)
  emit('close')
}
</script>

<template>
  <Teleport to="body">
    <div v-if="isOpen" class="household-import-backdrop" @click.self="emit('close')">
      <section
        class="household-import-dialog"
        role="dialog"
        aria-modal="true"
        aria-labelledby="household-import-title"
        data-testid="household-import-dialog"
      >
        <header class="household-import-header">
          <div>
            <p class="household-import-eyebrow">{{ t('pantry.view.householdImport.version') }}</p>
            <h2 id="household-import-title">{{ title }}</h2>
            <p>{{ description }}</p>
          </div>
          <button type="button" class="household-import-close" :aria-label="t('pantry.view.householdImport.close')" @click="emit('close')">×</button>
        </header>

        <div class="household-import-body" data-modal-scrollable>
          <div class="household-import-tools">
            <label class="household-import-file">
              <span>{{ t('pantry.view.householdImport.chooseFile') }}</span>
              <input ref="fileInput" type="file" accept=".json,application/json" @change="handleFileChange" />
            </label>
            <a class="household-import-template" :href="templateHref" download>{{ templateLabel }}</a>
          </div>

          <label class="household-import-label" for="household-import-json">
            {{ t('pantry.view.householdImport.pasteLabel') }}
          </label>
          <textarea
            id="household-import-json"
            v-model="jsonText"
            class="household-import-textarea"
            rows="11"
            spellcheck="false"
            :placeholder="placeholder"
            :aria-invalid="issues.length > 0"
            @input="handleTextInput"
          />

          <p v-if="!jsonText.trim() && !fileError" class="household-import-hint">
            {{ t('pantry.view.householdImport.hint', { max: 100 }) }}
          </p>

          <p v-if="checkingRecipes" class="household-import-checking" role="status">
            {{ t('pantry.view.householdImport.checkingRecipes') }}
          </p>

          <div v-if="issues.length > 0" class="household-import-errors" role="alert" data-testid="household-import-errors">
            <strong>{{ t('pantry.view.householdImport.validationFailed') }}</strong>
            <ul>
              <li v-for="(issue, index) in issues.slice(0, 30)" :key="issue.path + '-' + index">
                <code>{{ issue.path }}</code> — {{ t('pantry.view.householdImport.errors.' + issue.code) }}
              </li>
            </ul>
            <p v-if="issues.length > 30">{{ t('pantry.view.householdImport.moreErrors', { count: issues.length - 30 }) }}</p>
          </div>

          <div v-else-if="canImport" class="household-import-valid" role="status">
            {{ t('pantry.view.householdImport.validCount', { count: entryCount }) }}
          </div>

          <section v-if="canImport && validation?.payload" class="household-import-preview">
            <h3>{{ t('pantry.view.householdImport.preview') }}</h3>
            <article
              v-for="(entry, index) in validation.payload.entries"
              :key="index"
              class="household-import-preview-card"
            >
              <strong>{{ entry.mode === 'unused' ? '' : ('name' in entry ? entry.name : ('custom_title' in entry ? entry.custom_title : entry.recipe_id)) }}</strong>
              <span>{{ JSON.stringify(entry) }}</span>
            </article>
          </section>
        </div>

        <footer class="household-import-footer">
          <button type="button" class="household-import-cancel" @click="emit('close')">{{ t('pantry.view.householdImport.cancel') }}</button>
          <button
            type="button"
            class="household-import-confirm"
            data-testid="household-import-confirm"
            :disabled="!canImport"
            @click="handleImport"
          >{{ t('pantry.view.householdImport.importCount', { count: entryCount }) }}</button>
        </footer>
      </section>
    </div>
  </Teleport>
</template>

<style scoped>
.household-import-backdrop {
  position: fixed; inset: 0; z-index: 1090;
  display: flex; align-items: center; justify-content: center;
  padding: 14px; background: rgba(5, 10, 20, .76); overscroll-behavior: contain;
}
.household-import-dialog {
  display: flex; flex-direction: column; width: min(760px, 100%);
  max-height: min(92dvh, 900px); overflow: hidden; min-height: 0;
  border: 1px solid var(--border-card, rgba(255,255,255,.14));
  border-radius: 18px; background: var(--bg-surface, #111827);
  color: var(--text-main, #f8fafc); box-shadow: 0 24px 80px rgba(0,0,0,.4);
}
.household-import-header {
  display: flex; justify-content: space-between; align-items: flex-start; gap: 16px;
  padding: 20px 22px 14px; border-bottom: 1px solid var(--border-card, rgba(255,255,255,.12));
}
.household-import-header h2 { margin: 0; font-size: 1.2rem; }
.household-import-header p { margin: 6px 0 0; color: var(--text-muted, #94a3b8); font-size: .88rem; line-height: 1.45; }
.household-import-eyebrow { font-size: .72rem !important; font-weight: 700; text-transform: uppercase; letter-spacing: .08em; }
.household-import-close {
  width: 40px; height: 40px; flex: 0 0 40px; border: 1px solid var(--border-card, rgba(255,255,255,.15));
  border-radius: 10px; background: transparent; color: inherit; font-size: 24px; cursor: pointer;
}
.household-import-body { padding: 18px 22px; overflow-y: auto; min-height: 0; overscroll-behavior: contain; -webkit-overflow-scrolling: touch; }
.household-import-tools { display: flex; align-items: center; flex-wrap: wrap; gap: 12px; margin-bottom: 14px; }
.household-import-file {
  display: inline-flex; align-items: center; justify-content: center; min-height: 42px; padding: 0 14px;
  border-radius: 10px; background: var(--primary, #3b82f6); color: #fff; font-weight: 650; cursor: pointer;
}
.household-import-file input { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0,0,0,0); }
.household-import-template { color: var(--primary, #60a5fa); font-size: .88rem; text-decoration: underline; text-underline-offset: 3px; }
.household-import-label { display: block; margin-bottom: 7px; color: var(--text-muted, #cbd5e1); font-size: .85rem; font-weight: 650; }
.household-import-textarea {
  box-sizing: border-box; display: block; width: 100%; min-height: 190px; resize: vertical; padding: 12px;
  border: 1px solid var(--border-card, rgba(255,255,255,.16)); border-radius: 10px;
  background: var(--bg-surface-hover, rgba(255,255,255,.05)); color: var(--text-main, #f8fafc);
  font: 12px/1.5 ui-monospace, SFMono-Regular, Menlo, monospace;
}
.household-import-textarea:focus-visible { outline: 2px solid var(--primary, #3b82f6); outline-offset: 2px; }
.household-import-hint, .household-import-checking { margin: 8px 0 0; color: var(--text-muted, #94a3b8); font-size: .8rem; }
.household-import-checking { color: var(--primary, #60a5fa); }
.household-import-errors, .household-import-valid { margin-top: 12px; padding: 11px 13px; border-radius: 10px; font-size: .82rem; }
.household-import-errors { border: 1px solid rgba(239,68,68,.4); background: rgba(239,68,68,.09); }
.household-import-errors ul { margin: 7px 0 0; padding-left: 20px; }
.household-import-errors li { margin: 3px 0; overflow-wrap: anywhere; }
.household-import-errors p { margin: 7px 0 0; }
.household-import-valid { border: 1px solid rgba(16,185,129,.35); background: rgba(16,185,129,.09); }
.household-import-preview { display: grid; gap: 7px; margin-top: 14px; }
.household-import-preview h3 { margin: 0 0 2px; font-size: .95rem; }
.household-import-preview-card {
  display: grid; gap: 3px; padding: 10px 12px;
  border: 1px solid var(--border-card, rgba(255,255,255,.12)); border-radius: 9px;
}
.household-import-preview-card strong { font-size: .88rem; }
.household-import-preview-card span { color: var(--text-muted, #94a3b8); font-size: .76rem; overflow-wrap: anywhere; }
.household-import-footer {
  display: flex; justify-content: flex-end; flex-wrap: wrap; gap: 10px;
  padding: 14px 22px; border-top: 1px solid var(--border-card, rgba(255,255,255,.12));
}
.household-import-footer button {
  min-height: 44px; padding: 0 16px; border-radius: 10px;
  font: inherit; font-size: .88rem; font-weight: 650; cursor: pointer;
}
.household-import-cancel { border: 1px solid var(--border-card, rgba(255,255,255,.16)); background: transparent; color: inherit; }
.household-import-confirm { border: 1px solid var(--primary, #3b82f6); background: var(--primary, #3b82f6); color: #fff; }
.household-import-confirm:disabled { opacity: .45; cursor: not-allowed; }
@media (max-width: 560px) {
  .household-import-backdrop { inset: 0 0 calc(66px + env(safe-area-inset-bottom, 0px)); z-index: 1090; padding: max(8px, env(safe-area-inset-top, 0px)) 0 0; align-items: flex-end; overflow: hidden; }
  .household-import-dialog { width: 100%; max-height: calc(100dvh - 66px - env(safe-area-inset-top, 0px) - env(safe-area-inset-bottom, 0px)); border-radius: 18px 18px 0 0; }
  .household-import-header, .household-import-body, .household-import-footer { padding-left: 16px; padding-right: 16px; }
  .household-import-footer button { flex: 1; }
}
</style>
, code: 'fileTooLarge' as const }]
    }
  }
  return validateHouseholdImportJson(jsonText.value, props.mode)
})

const issues = computed(() => [
  ...(fileError.value ? [fileError.value] : []),
  ...(validation.value?.issues ?? []),
  ...recipeIssues.value
])

const entryCount = computed(() => validation.value?.payload?.entries.length ?? 0)
const canImport = computed(() =>
  !!validation.value?.payload &&
  issues.value.length === 0 &&
  !checkingRecipes.value &&
  entryCount.value > 0
)

const title = computed(() => t(`pantry.view.householdImport.${props.mode}.title`))
const description = computed(() => t(`pantry.view.householdImport.${props.mode}.description`))
function previewTitle(entry: HouseholdImportPayload['entries'][number]): string {
  if ('name' in entry) return entry.name
  if ('custom_title' in entry && entry.custom_title) return entry.custom_title
  return 'recipe_id' in entry ? entry.recipe_id ?? '' : ''
}

const templateHref = computed(() => `/templates/household-${props.mode}-import.template.json`)
const templateLabel = computed(() => t('pantry.view.householdImport.downloadTemplate'))
const placeholder = computed(() => {
  if (props.mode === 'pantry') {
    return '{\n  "format": "domus.pantry-import",\n  "version": 1,\n  "items": [{ "name": "Latte", "category": "dairy", "quantity": 2, "unit": "l", "location": "fridge" }]\n}'
  }
  if (props.mode === 'meals') {
    return '{\n  "format": "domus.meal-plan-import",\n  "version": 1,\n  "meal_plans": [{ "plan_date": "2026-12-21", "meal_type": "dinner", "recipe_id": "ID-RICETTA", "persons_count": 2 }]\n}'
  }
  return '{\n  "format": "domus.shopping-list-import",\n  "version": 1,\n  "items": [{ "name": "Pomodori", "quantity": "1 kg", "category": "frutta_verdura", "supermarket": "Coop" }]\n}'
})

watch(
  [jsonText, () => props.isOpen, () => props.mode],
  async () => {
    const revision = ++recipeCheckRevision
    recipeIssues.value = []
    checkingRecipes.value = false
    const currentValidation = validation.value
    if (!props.isOpen || props.mode !== 'meals' || !currentValidation?.payload || currentValidation.issues.length > 0) return
    if (currentValidation.payload.mode !== 'meals') return

    const recipeIds = [...new Set(currentValidation.payload.entries
      .map(entry => entry.recipe_id)
      .filter((id): id is string => !!id))]
    if (recipeIds.length === 0) return

    checkingRecipes.value = true
    const checkedIssues: Array<HouseholdImportIssue | null> = new Array(recipeIds.length).fill(null)
    let nextRecipeIndex = 0
    const workerCount = Math.min(5, recipeIds.length)
    await Promise.all(Array.from({ length: workerCount }, async () => {
      while (nextRecipeIndex < recipeIds.length) {
        const index = nextRecipeIndex++
        const id = recipeIds[index]
        try {
          const recipe = await apiClient.get<{ id: string }>(`/api/v1/recipes/${encodeURIComponent(id)}`)
          if (!recipe || recipe.id !== id) {
            checkedIssues[index] = { path: `$.meal_plans[*].recipe_id (${id})`, code: 'recipeNotFound' }
          }
        } catch (error) {
          checkedIssues[index] = {
            path: `$.meal_plans[*].recipe_id (${id})`,
            code: error instanceof ApiError && error.status === 404 ? 'recipeNotFound' : 'recipeCheckFailed'
          }
        }
      }
    }))
    if (revision !== recipeCheckRevision) return
    recipeIssues.value = checkedIssues.filter((issue): issue is HouseholdImportIssue => issue !== null)
    checkingRecipes.value = false
  },
  { immediate: true }
)

watch(
  () => props.isOpen,
  isOpen => {
    if (!isOpen) {
      recipeCheckRevision += 1
      jsonText.value = ''
      fileError.value = null
      recipeIssues.value = []
      checkingRecipes.value = false
      if (fileInput.value) fileInput.value.value = ''
    }
  }
)

async function handleFileChange(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return

  fileError.value = null
  jsonText.value = ''
  if (!file.name.toLowerCase().endsWith('.json') && file.type !== 'application/json') {
    fileError.value = { path: '
    return
  }
  if (file.size > MAX_FILE_BYTES) {
    fileError.value = { path: '
    return
  }

  try {
    jsonText.value = await file.text()
  } catch {
    fileError.value = { path: '$', code: 'invalidJson' }
  }
}

function handleTextInput() {
  fileError.value = null
}

function handleImport() {
  if (!canImport.value || !validation.value?.payload) return
  emit('import', validation.value.payload)
  emit('close')
}
</script>

<template>
  <Teleport to="body">
    <div v-if="isOpen" class="household-import-backdrop" @click.self="emit('close')">
      <section
        class="household-import-dialog"
        role="dialog"
        aria-modal="true"
        aria-labelledby="household-import-title"
        data-testid="household-import-dialog"
      >
        <header class="household-import-header">
          <div>
            <p class="household-import-eyebrow">{{ t('pantry.view.householdImport.version') }}</p>
            <h2 id="household-import-title">{{ title }}</h2>
            <p>{{ description }}</p>
          </div>
          <button type="button" class="household-import-close" :aria-label="t('pantry.view.householdImport.close')" @click="emit('close')">×</button>
        </header>

        <div class="household-import-body" data-modal-scrollable>
          <div class="household-import-tools">
            <label class="household-import-file">
              <span>{{ t('pantry.view.householdImport.chooseFile') }}</span>
              <input ref="fileInput" type="file" accept=".json,application/json" @change="handleFileChange" />
            </label>
            <a class="household-import-template" :href="templateHref" download>{{ templateLabel }}</a>
          </div>

          <label class="household-import-label" for="household-import-json">
            {{ t('pantry.view.householdImport.pasteLabel') }}
          </label>
          <textarea
            id="household-import-json"
            v-model="jsonText"
            class="household-import-textarea"
            rows="11"
            spellcheck="false"
            :placeholder="placeholder"
            :aria-invalid="issues.length > 0"
            @input="handleTextInput"
          />

          <p v-if="!jsonText.trim() && !fileError" class="household-import-hint">
            {{ t('pantry.view.householdImport.hint', { max: 100 }) }}
          </p>

          <p v-if="checkingRecipes" class="household-import-checking" role="status">
            {{ t('pantry.view.householdImport.checkingRecipes') }}
          </p>

          <div v-if="issues.length > 0" class="household-import-errors" role="alert" data-testid="household-import-errors">
            <strong>{{ t('pantry.view.householdImport.validationFailed') }}</strong>
            <ul>
              <li v-for="(issue, index) in issues.slice(0, 30)" :key="issue.path + '-' + index">
                <code>{{ issue.path }}</code> — {{ t('pantry.view.householdImport.errors.' + issue.code) }}
              </li>
            </ul>
            <p v-if="issues.length > 30">{{ t('pantry.view.householdImport.moreErrors', { count: issues.length - 30 }) }}</p>
          </div>

          <div v-else-if="canImport" class="household-import-valid" role="status">
            {{ t('pantry.view.householdImport.validCount', { count: entryCount }) }}
          </div>

          <section v-if="canImport && validation?.payload" class="household-import-preview">
            <h3>{{ t('pantry.view.householdImport.preview') }}</h3>
            <article
              v-for="(entry, index) in validation.payload.entries"
              :key="index"
              class="household-import-preview-card"
            >
              <strong>{{ previewTitle(entry) }}</strong>
              <span>{{ JSON.stringify(entry) }}</span>
            </article>
          </section>
        </div>

        <footer class="household-import-footer">
          <button type="button" class="household-import-cancel" @click="emit('close')">{{ t('pantry.view.householdImport.cancel') }}</button>
          <button
            type="button"
            class="household-import-confirm"
            data-testid="household-import-confirm"
            :disabled="!canImport"
            @click="handleImport"
          >{{ t('pantry.view.householdImport.importCount', { count: entryCount }) }}</button>
        </footer>
      </section>
    </div>
  </Teleport>
</template>

<style scoped>
.household-import-backdrop {
  position: fixed; inset: 0; z-index: 1090;
  display: flex; align-items: center; justify-content: center;
  padding: 14px; background: rgba(5, 10, 20, .76); overscroll-behavior: contain;
}
.household-import-dialog {
  display: flex; flex-direction: column; width: min(760px, 100%);
  max-height: min(92dvh, 900px); overflow: hidden; min-height: 0;
  border: 1px solid var(--border-card, rgba(255,255,255,.14));
  border-radius: 18px; background: var(--bg-surface, #111827);
  color: var(--text-main, #f8fafc); box-shadow: 0 24px 80px rgba(0,0,0,.4);
}
.household-import-header {
  display: flex; justify-content: space-between; align-items: flex-start; gap: 16px;
  padding: 20px 22px 14px; border-bottom: 1px solid var(--border-card, rgba(255,255,255,.12));
}
.household-import-header h2 { margin: 0; font-size: 1.2rem; }
.household-import-header p { margin: 6px 0 0; color: var(--text-muted, #94a3b8); font-size: .88rem; line-height: 1.45; }
.household-import-eyebrow { font-size: .72rem !important; font-weight: 700; text-transform: uppercase; letter-spacing: .08em; }
.household-import-close {
  width: 40px; height: 40px; flex: 0 0 40px; border: 1px solid var(--border-card, rgba(255,255,255,.15));
  border-radius: 10px; background: transparent; color: inherit; font-size: 24px; cursor: pointer;
}
.household-import-body { padding: 18px 22px; overflow-y: auto; min-height: 0; overscroll-behavior: contain; -webkit-overflow-scrolling: touch; }
.household-import-tools { display: flex; align-items: center; flex-wrap: wrap; gap: 12px; margin-bottom: 14px; }
.household-import-file {
  display: inline-flex; align-items: center; justify-content: center; min-height: 42px; padding: 0 14px;
  border-radius: 10px; background: var(--primary, #3b82f6); color: #fff; font-weight: 650; cursor: pointer;
}
.household-import-file input { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0,0,0,0); }
.household-import-template { color: var(--primary, #60a5fa); font-size: .88rem; text-decoration: underline; text-underline-offset: 3px; }
.household-import-label { display: block; margin-bottom: 7px; color: var(--text-muted, #cbd5e1); font-size: .85rem; font-weight: 650; }
.household-import-textarea {
  box-sizing: border-box; display: block; width: 100%; min-height: 190px; resize: vertical; padding: 12px;
  border: 1px solid var(--border-card, rgba(255,255,255,.16)); border-radius: 10px;
  background: var(--bg-surface-hover, rgba(255,255,255,.05)); color: var(--text-main, #f8fafc);
  font: 12px/1.5 ui-monospace, SFMono-Regular, Menlo, monospace;
}
.household-import-textarea:focus-visible { outline: 2px solid var(--primary, #3b82f6); outline-offset: 2px; }
.household-import-hint, .household-import-checking { margin: 8px 0 0; color: var(--text-muted, #94a3b8); font-size: .8rem; }
.household-import-checking { color: var(--primary, #60a5fa); }
.household-import-errors, .household-import-valid { margin-top: 12px; padding: 11px 13px; border-radius: 10px; font-size: .82rem; }
.household-import-errors { border: 1px solid rgba(239,68,68,.4); background: rgba(239,68,68,.09); }
.household-import-errors ul { margin: 7px 0 0; padding-left: 20px; }
.household-import-errors li { margin: 3px 0; overflow-wrap: anywhere; }
.household-import-errors p { margin: 7px 0 0; }
.household-import-valid { border: 1px solid rgba(16,185,129,.35); background: rgba(16,185,129,.09); }
.household-import-preview { display: grid; gap: 7px; margin-top: 14px; }
.household-import-preview h3 { margin: 0 0 2px; font-size: .95rem; }
.household-import-preview-card {
  display: grid; gap: 3px; padding: 10px 12px;
  border: 1px solid var(--border-card, rgba(255,255,255,.12)); border-radius: 9px;
}
.household-import-preview-card strong { font-size: .88rem; }
.household-import-preview-card span { color: var(--text-muted, #94a3b8); font-size: .76rem; overflow-wrap: anywhere; }
.household-import-footer {
  display: flex; justify-content: flex-end; flex-wrap: wrap; gap: 10px;
  padding: 14px 22px; border-top: 1px solid var(--border-card, rgba(255,255,255,.12));
}
.household-import-footer button {
  min-height: 44px; padding: 0 16px; border-radius: 10px;
  font: inherit; font-size: .88rem; font-weight: 650; cursor: pointer;
}
.household-import-cancel { border: 1px solid var(--border-card, rgba(255,255,255,.16)); background: transparent; color: inherit; }
.household-import-confirm { border: 1px solid var(--primary, #3b82f6); background: var(--primary, #3b82f6); color: #fff; }
.household-import-confirm:disabled { opacity: .45; cursor: not-allowed; }
@media (max-width: 560px) {
  .household-import-backdrop { inset: 0 0 calc(66px + env(safe-area-inset-bottom, 0px)); z-index: 1090; padding: max(8px, env(safe-area-inset-top, 0px)) 0 0; align-items: flex-end; overflow: hidden; }
  .household-import-dialog { width: 100%; max-height: calc(100dvh - 66px - env(safe-area-inset-top, 0px) - env(safe-area-inset-bottom, 0px)); border-radius: 18px 18px 0 0; }
  .household-import-header, .household-import-body, .household-import-footer { padding-left: 16px; padding-right: 16px; }
  .household-import-footer button { flex: 1; }
}
</style>
, code: 'fileMustBeJson' }
    return
  }
  if (file.size > MAX_FILE_BYTES) {
    fileError.value = { path: '$', code: 'fileTooLarge' as HouseholdImportIssue['code'] }
    return
  }

  try {
    jsonText.value = await file.text()
  } catch {
    fileError.value = { path: '$', code: 'invalidJson' }
  }
}

function handleTextInput() {
  fileError.value = null
}

function handleImport() {
  if (!canImport.value || !validation.value?.payload) return
  emit('import', validation.value.payload)
  emit('close')
}
</script>

<template>
  <Teleport to="body">
    <div v-if="isOpen" class="household-import-backdrop" @click.self="emit('close')">
      <section
        class="household-import-dialog"
        role="dialog"
        aria-modal="true"
        aria-labelledby="household-import-title"
        data-testid="household-import-dialog"
      >
        <header class="household-import-header">
          <div>
            <p class="household-import-eyebrow">{{ t('pantry.view.householdImport.version') }}</p>
            <h2 id="household-import-title">{{ title }}</h2>
            <p>{{ description }}</p>
          </div>
          <button type="button" class="household-import-close" :aria-label="t('pantry.view.householdImport.close')" @click="emit('close')">×</button>
        </header>

        <div class="household-import-body" data-modal-scrollable>
          <div class="household-import-tools">
            <label class="household-import-file">
              <span>{{ t('pantry.view.householdImport.chooseFile') }}</span>
              <input ref="fileInput" type="file" accept=".json,application/json" @change="handleFileChange" />
            </label>
            <a class="household-import-template" :href="templateHref" download>{{ templateLabel }}</a>
          </div>

          <label class="household-import-label" for="household-import-json">
            {{ t('pantry.view.householdImport.pasteLabel') }}
          </label>
          <textarea
            id="household-import-json"
            v-model="jsonText"
            class="household-import-textarea"
            rows="11"
            spellcheck="false"
            :placeholder="placeholder"
            :aria-invalid="issues.length > 0"
            @input="handleTextInput"
          />

          <p v-if="!jsonText.trim() && !fileError" class="household-import-hint">
            {{ t('pantry.view.householdImport.hint', { max: 100 }) }}
          </p>

          <p v-if="checkingRecipes" class="household-import-checking" role="status">
            {{ t('pantry.view.householdImport.checkingRecipes') }}
          </p>

          <div v-if="issues.length > 0" class="household-import-errors" role="alert" data-testid="household-import-errors">
            <strong>{{ t('pantry.view.householdImport.validationFailed') }}</strong>
            <ul>
              <li v-for="(issue, index) in issues.slice(0, 30)" :key="issue.path + '-' + index">
                <code>{{ issue.path }}</code> — {{ t('pantry.view.householdImport.errors.' + issue.code) }}
              </li>
            </ul>
            <p v-if="issues.length > 30">{{ t('pantry.view.householdImport.moreErrors', { count: issues.length - 30 }) }}</p>
          </div>

          <div v-else-if="canImport" class="household-import-valid" role="status">
            {{ t('pantry.view.householdImport.validCount', { count: entryCount }) }}
          </div>

          <section v-if="canImport && validation?.payload" class="household-import-preview">
            <h3>{{ t('pantry.view.householdImport.preview') }}</h3>
            <article
              v-for="(entry, index) in validation.payload.entries"
              :key="index"
              class="household-import-preview-card"
            >
              <strong>{{ entry.mode === 'unused' ? '' : ('name' in entry ? entry.name : ('custom_title' in entry ? entry.custom_title : entry.recipe_id)) }}</strong>
              <span>{{ JSON.stringify(entry) }}</span>
            </article>
          </section>
        </div>

        <footer class="household-import-footer">
          <button type="button" class="household-import-cancel" @click="emit('close')">{{ t('pantry.view.householdImport.cancel') }}</button>
          <button
            type="button"
            class="household-import-confirm"
            data-testid="household-import-confirm"
            :disabled="!canImport"
            @click="handleImport"
          >{{ t('pantry.view.householdImport.importCount', { count: entryCount }) }}</button>
        </footer>
      </section>
    </div>
  </Teleport>
</template>

<style scoped>
.household-import-backdrop {
  position: fixed; inset: 0; z-index: 1090;
  display: flex; align-items: center; justify-content: center;
  padding: 14px; background: rgba(5, 10, 20, .76); overscroll-behavior: contain;
}
.household-import-dialog {
  display: flex; flex-direction: column; width: min(760px, 100%);
  max-height: min(92dvh, 900px); overflow: hidden; min-height: 0;
  border: 1px solid var(--border-card, rgba(255,255,255,.14));
  border-radius: 18px; background: var(--bg-surface, #111827);
  color: var(--text-main, #f8fafc); box-shadow: 0 24px 80px rgba(0,0,0,.4);
}
.household-import-header {
  display: flex; justify-content: space-between; align-items: flex-start; gap: 16px;
  padding: 20px 22px 14px; border-bottom: 1px solid var(--border-card, rgba(255,255,255,.12));
}
.household-import-header h2 { margin: 0; font-size: 1.2rem; }
.household-import-header p { margin: 6px 0 0; color: var(--text-muted, #94a3b8); font-size: .88rem; line-height: 1.45; }
.household-import-eyebrow { font-size: .72rem !important; font-weight: 700; text-transform: uppercase; letter-spacing: .08em; }
.household-import-close {
  width: 40px; height: 40px; flex: 0 0 40px; border: 1px solid var(--border-card, rgba(255,255,255,.15));
  border-radius: 10px; background: transparent; color: inherit; font-size: 24px; cursor: pointer;
}
.household-import-body { padding: 18px 22px; overflow-y: auto; min-height: 0; overscroll-behavior: contain; -webkit-overflow-scrolling: touch; }
.household-import-tools { display: flex; align-items: center; flex-wrap: wrap; gap: 12px; margin-bottom: 14px; }
.household-import-file {
  display: inline-flex; align-items: center; justify-content: center; min-height: 42px; padding: 0 14px;
  border-radius: 10px; background: var(--primary, #3b82f6); color: #fff; font-weight: 650; cursor: pointer;
}
.household-import-file input { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0,0,0,0); }
.household-import-template { color: var(--primary, #60a5fa); font-size: .88rem; text-decoration: underline; text-underline-offset: 3px; }
.household-import-label { display: block; margin-bottom: 7px; color: var(--text-muted, #cbd5e1); font-size: .85rem; font-weight: 650; }
.household-import-textarea {
  box-sizing: border-box; display: block; width: 100%; min-height: 190px; resize: vertical; padding: 12px;
  border: 1px solid var(--border-card, rgba(255,255,255,.16)); border-radius: 10px;
  background: var(--bg-surface-hover, rgba(255,255,255,.05)); color: var(--text-main, #f8fafc);
  font: 12px/1.5 ui-monospace, SFMono-Regular, Menlo, monospace;
}
.household-import-textarea:focus-visible { outline: 2px solid var(--primary, #3b82f6); outline-offset: 2px; }
.household-import-hint, .household-import-checking { margin: 8px 0 0; color: var(--text-muted, #94a3b8); font-size: .8rem; }
.household-import-checking { color: var(--primary, #60a5fa); }
.household-import-errors, .household-import-valid { margin-top: 12px; padding: 11px 13px; border-radius: 10px; font-size: .82rem; }
.household-import-errors { border: 1px solid rgba(239,68,68,.4); background: rgba(239,68,68,.09); }
.household-import-errors ul { margin: 7px 0 0; padding-left: 20px; }
.household-import-errors li { margin: 3px 0; overflow-wrap: anywhere; }
.household-import-errors p { margin: 7px 0 0; }
.household-import-valid { border: 1px solid rgba(16,185,129,.35); background: rgba(16,185,129,.09); }
.household-import-preview { display: grid; gap: 7px; margin-top: 14px; }
.household-import-preview h3 { margin: 0 0 2px; font-size: .95rem; }
.household-import-preview-card {
  display: grid; gap: 3px; padding: 10px 12px;
  border: 1px solid var(--border-card, rgba(255,255,255,.12)); border-radius: 9px;
}
.household-import-preview-card strong { font-size: .88rem; }
.household-import-preview-card span { color: var(--text-muted, #94a3b8); font-size: .76rem; overflow-wrap: anywhere; }
.household-import-footer {
  display: flex; justify-content: flex-end; flex-wrap: wrap; gap: 10px;
  padding: 14px 22px; border-top: 1px solid var(--border-card, rgba(255,255,255,.12));
}
.household-import-footer button {
  min-height: 44px; padding: 0 16px; border-radius: 10px;
  font: inherit; font-size: .88rem; font-weight: 650; cursor: pointer;
}
.household-import-cancel { border: 1px solid var(--border-card, rgba(255,255,255,.16)); background: transparent; color: inherit; }
.household-import-confirm { border: 1px solid var(--primary, #3b82f6); background: var(--primary, #3b82f6); color: #fff; }
.household-import-confirm:disabled { opacity: .45; cursor: not-allowed; }
@media (max-width: 560px) {
  .household-import-backdrop { inset: 0 0 calc(66px + env(safe-area-inset-bottom, 0px)); z-index: 1090; padding: max(8px, env(safe-area-inset-top, 0px)) 0 0; align-items: flex-end; overflow: hidden; }
  .household-import-dialog { width: 100%; max-height: calc(100dvh - 66px - env(safe-area-inset-top, 0px) - env(safe-area-inset-bottom, 0px)); border-radius: 18px 18px 0 0; }
  .household-import-header, .household-import-body, .household-import-footer { padding-left: 16px; padding-right: 16px; }
  .household-import-footer button { flex: 1; }
}
</style>
, code: 'fileTooLarge' }
    return
  }

  try {
    jsonText.value = await file.text()
  } catch {
    fileError.value = { path: '$', code: 'invalidJson' }
  }
}

function handleTextInput() {
  fileError.value = null
}

function handleImport() {
  if (!canImport.value || !validation.value?.payload) return
  emit('import', validation.value.payload)
  emit('close')
}
</script>

<template>
  <Teleport to="body">
    <div v-if="isOpen" class="household-import-backdrop" @click.self="emit('close')">
      <section
        class="household-import-dialog"
        role="dialog"
        aria-modal="true"
        aria-labelledby="household-import-title"
        data-testid="household-import-dialog"
      >
        <header class="household-import-header">
          <div>
            <p class="household-import-eyebrow">{{ t('pantry.view.householdImport.version') }}</p>
            <h2 id="household-import-title">{{ title }}</h2>
            <p>{{ description }}</p>
          </div>
          <button type="button" class="household-import-close" :aria-label="t('pantry.view.householdImport.close')" @click="emit('close')">×</button>
        </header>

        <div class="household-import-body" data-modal-scrollable>
          <div class="household-import-tools">
            <label class="household-import-file">
              <span>{{ t('pantry.view.householdImport.chooseFile') }}</span>
              <input ref="fileInput" type="file" accept=".json,application/json" @change="handleFileChange" />
            </label>
            <a class="household-import-template" :href="templateHref" download>{{ templateLabel }}</a>
          </div>

          <label class="household-import-label" for="household-import-json">
            {{ t('pantry.view.householdImport.pasteLabel') }}
          </label>
          <textarea
            id="household-import-json"
            v-model="jsonText"
            class="household-import-textarea"
            rows="11"
            spellcheck="false"
            :placeholder="placeholder"
            :aria-invalid="issues.length > 0"
            @input="handleTextInput"
          />

          <p v-if="!jsonText.trim() && !fileError" class="household-import-hint">
            {{ t('pantry.view.householdImport.hint', { max: 100 }) }}
          </p>

          <p v-if="checkingRecipes" class="household-import-checking" role="status">
            {{ t('pantry.view.householdImport.checkingRecipes') }}
          </p>

          <div v-if="issues.length > 0" class="household-import-errors" role="alert" data-testid="household-import-errors">
            <strong>{{ t('pantry.view.householdImport.validationFailed') }}</strong>
            <ul>
              <li v-for="(issue, index) in issues.slice(0, 30)" :key="issue.path + '-' + index">
                <code>{{ issue.path }}</code> — {{ t('pantry.view.householdImport.errors.' + issue.code) }}
              </li>
            </ul>
            <p v-if="issues.length > 30">{{ t('pantry.view.householdImport.moreErrors', { count: issues.length - 30 }) }}</p>
          </div>

          <div v-else-if="canImport" class="household-import-valid" role="status">
            {{ t('pantry.view.householdImport.validCount', { count: entryCount }) }}
          </div>

          <section v-if="canImport && validation?.payload" class="household-import-preview">
            <h3>{{ t('pantry.view.householdImport.preview') }}</h3>
            <article
              v-for="(entry, index) in validation.payload.entries"
              :key="index"
              class="household-import-preview-card"
            >
              <strong>{{ entry.mode === 'unused' ? '' : ('name' in entry ? entry.name : ('custom_title' in entry ? entry.custom_title : entry.recipe_id)) }}</strong>
              <span>{{ JSON.stringify(entry) }}</span>
            </article>
          </section>
        </div>

        <footer class="household-import-footer">
          <button type="button" class="household-import-cancel" @click="emit('close')">{{ t('pantry.view.householdImport.cancel') }}</button>
          <button
            type="button"
            class="household-import-confirm"
            data-testid="household-import-confirm"
            :disabled="!canImport"
            @click="handleImport"
          >{{ t('pantry.view.householdImport.importCount', { count: entryCount }) }}</button>
        </footer>
      </section>
    </div>
  </Teleport>
</template>

<style scoped>
.household-import-backdrop {
  position: fixed; inset: 0; z-index: 1090;
  display: flex; align-items: center; justify-content: center;
  padding: 14px; background: rgba(5, 10, 20, .76); overscroll-behavior: contain;
}
.household-import-dialog {
  display: flex; flex-direction: column; width: min(760px, 100%);
  max-height: min(92dvh, 900px); overflow: hidden; min-height: 0;
  border: 1px solid var(--border-card, rgba(255,255,255,.14));
  border-radius: 18px; background: var(--bg-surface, #111827);
  color: var(--text-main, #f8fafc); box-shadow: 0 24px 80px rgba(0,0,0,.4);
}
.household-import-header {
  display: flex; justify-content: space-between; align-items: flex-start; gap: 16px;
  padding: 20px 22px 14px; border-bottom: 1px solid var(--border-card, rgba(255,255,255,.12));
}
.household-import-header h2 { margin: 0; font-size: 1.2rem; }
.household-import-header p { margin: 6px 0 0; color: var(--text-muted, #94a3b8); font-size: .88rem; line-height: 1.45; }
.household-import-eyebrow { font-size: .72rem !important; font-weight: 700; text-transform: uppercase; letter-spacing: .08em; }
.household-import-close {
  width: 40px; height: 40px; flex: 0 0 40px; border: 1px solid var(--border-card, rgba(255,255,255,.15));
  border-radius: 10px; background: transparent; color: inherit; font-size: 24px; cursor: pointer;
}
.household-import-body { padding: 18px 22px; overflow-y: auto; min-height: 0; overscroll-behavior: contain; -webkit-overflow-scrolling: touch; }
.household-import-tools { display: flex; align-items: center; flex-wrap: wrap; gap: 12px; margin-bottom: 14px; }
.household-import-file {
  display: inline-flex; align-items: center; justify-content: center; min-height: 42px; padding: 0 14px;
  border-radius: 10px; background: var(--primary, #3b82f6); color: #fff; font-weight: 650; cursor: pointer;
}
.household-import-file input { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0,0,0,0); }
.household-import-template { color: var(--primary, #60a5fa); font-size: .88rem; text-decoration: underline; text-underline-offset: 3px; }
.household-import-label { display: block; margin-bottom: 7px; color: var(--text-muted, #cbd5e1); font-size: .85rem; font-weight: 650; }
.household-import-textarea {
  box-sizing: border-box; display: block; width: 100%; min-height: 190px; resize: vertical; padding: 12px;
  border: 1px solid var(--border-card, rgba(255,255,255,.16)); border-radius: 10px;
  background: var(--bg-surface-hover, rgba(255,255,255,.05)); color: var(--text-main, #f8fafc);
  font: 12px/1.5 ui-monospace, SFMono-Regular, Menlo, monospace;
}
.household-import-textarea:focus-visible { outline: 2px solid var(--primary, #3b82f6); outline-offset: 2px; }
.household-import-hint, .household-import-checking { margin: 8px 0 0; color: var(--text-muted, #94a3b8); font-size: .8rem; }
.household-import-checking { color: var(--primary, #60a5fa); }
.household-import-errors, .household-import-valid { margin-top: 12px; padding: 11px 13px; border-radius: 10px; font-size: .82rem; }
.household-import-errors { border: 1px solid rgba(239,68,68,.4); background: rgba(239,68,68,.09); }
.household-import-errors ul { margin: 7px 0 0; padding-left: 20px; }
.household-import-errors li { margin: 3px 0; overflow-wrap: anywhere; }
.household-import-errors p { margin: 7px 0 0; }
.household-import-valid { border: 1px solid rgba(16,185,129,.35); background: rgba(16,185,129,.09); }
.household-import-preview { display: grid; gap: 7px; margin-top: 14px; }
.household-import-preview h3 { margin: 0 0 2px; font-size: .95rem; }
.household-import-preview-card {
  display: grid; gap: 3px; padding: 10px 12px;
  border: 1px solid var(--border-card, rgba(255,255,255,.12)); border-radius: 9px;
}
.household-import-preview-card strong { font-size: .88rem; }
.household-import-preview-card span { color: var(--text-muted, #94a3b8); font-size: .76rem; overflow-wrap: anywhere; }
.household-import-footer {
  display: flex; justify-content: flex-end; flex-wrap: wrap; gap: 10px;
  padding: 14px 22px; border-top: 1px solid var(--border-card, rgba(255,255,255,.12));
}
.household-import-footer button {
  min-height: 44px; padding: 0 16px; border-radius: 10px;
  font: inherit; font-size: .88rem; font-weight: 650; cursor: pointer;
}
.household-import-cancel { border: 1px solid var(--border-card, rgba(255,255,255,.16)); background: transparent; color: inherit; }
.household-import-confirm { border: 1px solid var(--primary, #3b82f6); background: var(--primary, #3b82f6); color: #fff; }
.household-import-confirm:disabled { opacity: .45; cursor: not-allowed; }
@media (max-width: 560px) {
  .household-import-backdrop { inset: 0 0 calc(66px + env(safe-area-inset-bottom, 0px)); z-index: 1090; padding: max(8px, env(safe-area-inset-top, 0px)) 0 0; align-items: flex-end; overflow: hidden; }
  .household-import-dialog { width: 100%; max-height: calc(100dvh - 66px - env(safe-area-inset-top, 0px) - env(safe-area-inset-bottom, 0px)); border-radius: 18px 18px 0 0; }
  .household-import-header, .household-import-body, .household-import-footer { padding-left: 16px; padding-right: 16px; }
  .household-import-footer button { flex: 1; }
}
</style>
, code: 'fileMustBeJson' }
    return
  }
  if (file.size > MAX_FILE_BYTES) {
    fileError.value = { path: '$', code: 'fileTooLarge' as HouseholdImportIssue['code'] }
    return
  }

  try {
    jsonText.value = await file.text()
  } catch {
    fileError.value = { path: '$', code: 'invalidJson' }
  }
}

function handleTextInput() {
  fileError.value = null
}

function handleImport() {
  if (!canImport.value || !validation.value?.payload) return
  emit('import', validation.value.payload)
  emit('close')
}
</script>

<template>
  <Teleport to="body">
    <div v-if="isOpen" class="household-import-backdrop" @click.self="emit('close')">
      <section
        class="household-import-dialog"
        role="dialog"
        aria-modal="true"
        aria-labelledby="household-import-title"
        data-testid="household-import-dialog"
      >
        <header class="household-import-header">
          <div>
            <p class="household-import-eyebrow">{{ t('pantry.view.householdImport.version') }}</p>
            <h2 id="household-import-title">{{ title }}</h2>
            <p>{{ description }}</p>
          </div>
          <button type="button" class="household-import-close" :aria-label="t('pantry.view.householdImport.close')" @click="emit('close')">×</button>
        </header>

        <div class="household-import-body" data-modal-scrollable>
          <div class="household-import-tools">
            <label class="household-import-file">
              <span>{{ t('pantry.view.householdImport.chooseFile') }}</span>
              <input ref="fileInput" type="file" accept=".json,application/json" @change="handleFileChange" />
            </label>
            <a class="household-import-template" :href="templateHref" download>{{ templateLabel }}</a>
          </div>

          <label class="household-import-label" for="household-import-json">
            {{ t('pantry.view.householdImport.pasteLabel') }}
          </label>
          <textarea
            id="household-import-json"
            v-model="jsonText"
            class="household-import-textarea"
            rows="11"
            spellcheck="false"
            :placeholder="placeholder"
            :aria-invalid="issues.length > 0"
            @input="handleTextInput"
          />

          <p v-if="!jsonText.trim() && !fileError" class="household-import-hint">
            {{ t('pantry.view.householdImport.hint', { max: 100 }) }}
          </p>

          <p v-if="checkingRecipes" class="household-import-checking" role="status">
            {{ t('pantry.view.householdImport.checkingRecipes') }}
          </p>

          <div v-if="issues.length > 0" class="household-import-errors" role="alert" data-testid="household-import-errors">
            <strong>{{ t('pantry.view.householdImport.validationFailed') }}</strong>
            <ul>
              <li v-for="(issue, index) in issues.slice(0, 30)" :key="issue.path + '-' + index">
                <code>{{ issue.path }}</code> — {{ t('pantry.view.householdImport.errors.' + issue.code) }}
              </li>
            </ul>
            <p v-if="issues.length > 30">{{ t('pantry.view.householdImport.moreErrors', { count: issues.length - 30 }) }}</p>
          </div>

          <div v-else-if="canImport" class="household-import-valid" role="status">
            {{ t('pantry.view.householdImport.validCount', { count: entryCount }) }}
          </div>

          <section v-if="canImport && validation?.payload" class="household-import-preview">
            <h3>{{ t('pantry.view.householdImport.preview') }}</h3>
            <article
              v-for="(entry, index) in validation.payload.entries"
              :key="index"
              class="household-import-preview-card"
            >
              <strong>{{ entry.mode === 'unused' ? '' : ('name' in entry ? entry.name : ('custom_title' in entry ? entry.custom_title : entry.recipe_id)) }}</strong>
              <span>{{ JSON.stringify(entry) }}</span>
            </article>
          </section>
        </div>

        <footer class="household-import-footer">
          <button type="button" class="household-import-cancel" @click="emit('close')">{{ t('pantry.view.householdImport.cancel') }}</button>
          <button
            type="button"
            class="household-import-confirm"
            data-testid="household-import-confirm"
            :disabled="!canImport"
            @click="handleImport"
          >{{ t('pantry.view.householdImport.importCount', { count: entryCount }) }}</button>
        </footer>
      </section>
    </div>
  </Teleport>
</template>

<style scoped>
.household-import-backdrop {
  position: fixed; inset: 0; z-index: 1090;
  display: flex; align-items: center; justify-content: center;
  padding: 14px; background: rgba(5, 10, 20, .76); overscroll-behavior: contain;
}
.household-import-dialog {
  display: flex; flex-direction: column; width: min(760px, 100%);
  max-height: min(92dvh, 900px); overflow: hidden; min-height: 0;
  border: 1px solid var(--border-card, rgba(255,255,255,.14));
  border-radius: 18px; background: var(--bg-surface, #111827);
  color: var(--text-main, #f8fafc); box-shadow: 0 24px 80px rgba(0,0,0,.4);
}
.household-import-header {
  display: flex; justify-content: space-between; align-items: flex-start; gap: 16px;
  padding: 20px 22px 14px; border-bottom: 1px solid var(--border-card, rgba(255,255,255,.12));
}
.household-import-header h2 { margin: 0; font-size: 1.2rem; }
.household-import-header p { margin: 6px 0 0; color: var(--text-muted, #94a3b8); font-size: .88rem; line-height: 1.45; }
.household-import-eyebrow { font-size: .72rem !important; font-weight: 700; text-transform: uppercase; letter-spacing: .08em; }
.household-import-close {
  width: 40px; height: 40px; flex: 0 0 40px; border: 1px solid var(--border-card, rgba(255,255,255,.15));
  border-radius: 10px; background: transparent; color: inherit; font-size: 24px; cursor: pointer;
}
.household-import-body { padding: 18px 22px; overflow-y: auto; min-height: 0; overscroll-behavior: contain; -webkit-overflow-scrolling: touch; }
.household-import-tools { display: flex; align-items: center; flex-wrap: wrap; gap: 12px; margin-bottom: 14px; }
.household-import-file {
  display: inline-flex; align-items: center; justify-content: center; min-height: 42px; padding: 0 14px;
  border-radius: 10px; background: var(--primary, #3b82f6); color: #fff; font-weight: 650; cursor: pointer;
}
.household-import-file input { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0,0,0,0); }
.household-import-template { color: var(--primary, #60a5fa); font-size: .88rem; text-decoration: underline; text-underline-offset: 3px; }
.household-import-label { display: block; margin-bottom: 7px; color: var(--text-muted, #cbd5e1); font-size: .85rem; font-weight: 650; }
.household-import-textarea {
  box-sizing: border-box; display: block; width: 100%; min-height: 190px; resize: vertical; padding: 12px;
  border: 1px solid var(--border-card, rgba(255,255,255,.16)); border-radius: 10px;
  background: var(--bg-surface-hover, rgba(255,255,255,.05)); color: var(--text-main, #f8fafc);
  font: 12px/1.5 ui-monospace, SFMono-Regular, Menlo, monospace;
}
.household-import-textarea:focus-visible { outline: 2px solid var(--primary, #3b82f6); outline-offset: 2px; }
.household-import-hint, .household-import-checking { margin: 8px 0 0; color: var(--text-muted, #94a3b8); font-size: .8rem; }
.household-import-checking { color: var(--primary, #60a5fa); }
.household-import-errors, .household-import-valid { margin-top: 12px; padding: 11px 13px; border-radius: 10px; font-size: .82rem; }
.household-import-errors { border: 1px solid rgba(239,68,68,.4); background: rgba(239,68,68,.09); }
.household-import-errors ul { margin: 7px 0 0; padding-left: 20px; }
.household-import-errors li { margin: 3px 0; overflow-wrap: anywhere; }
.household-import-errors p { margin: 7px 0 0; }
.household-import-valid { border: 1px solid rgba(16,185,129,.35); background: rgba(16,185,129,.09); }
.household-import-preview { display: grid; gap: 7px; margin-top: 14px; }
.household-import-preview h3 { margin: 0 0 2px; font-size: .95rem; }
.household-import-preview-card {
  display: grid; gap: 3px; padding: 10px 12px;
  border: 1px solid var(--border-card, rgba(255,255,255,.12)); border-radius: 9px;
}
.household-import-preview-card strong { font-size: .88rem; }
.household-import-preview-card span { color: var(--text-muted, #94a3b8); font-size: .76rem; overflow-wrap: anywhere; }
.household-import-footer {
  display: flex; justify-content: flex-end; flex-wrap: wrap; gap: 10px;
  padding: 14px 22px; border-top: 1px solid var(--border-card, rgba(255,255,255,.12));
}
.household-import-footer button {
  min-height: 44px; padding: 0 16px; border-radius: 10px;
  font: inherit; font-size: .88rem; font-weight: 650; cursor: pointer;
}
.household-import-cancel { border: 1px solid var(--border-card, rgba(255,255,255,.16)); background: transparent; color: inherit; }
.household-import-confirm { border: 1px solid var(--primary, #3b82f6); background: var(--primary, #3b82f6); color: #fff; }
.household-import-confirm:disabled { opacity: .45; cursor: not-allowed; }
@media (max-width: 560px) {
  .household-import-backdrop { inset: 0 0 calc(66px + env(safe-area-inset-bottom, 0px)); z-index: 1090; padding: max(8px, env(safe-area-inset-top, 0px)) 0 0; align-items: flex-end; overflow: hidden; }
  .household-import-dialog { width: 100%; max-height: calc(100dvh - 66px - env(safe-area-inset-top, 0px) - env(safe-area-inset-bottom, 0px)); border-radius: 18px 18px 0 0; }
  .household-import-header, .household-import-body, .household-import-footer { padding-left: 16px; padding-right: 16px; }
  .household-import-footer button { flex: 1; }
}
</style>
