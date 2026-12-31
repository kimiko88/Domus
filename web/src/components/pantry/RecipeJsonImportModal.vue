<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  RECIPE_IMPORT_MAX_FILE_CHARS,
  validateRecipeImportJson
} from '../../utils/recipeImport'
import type { RecipeImportIssueCode, RecipeImportPayload } from '../../utils/recipeImport'
import { useModalScrollLock } from '../../composables/useModalScrollLock'
import { downloadJsonTemplate } from '../../utils/jsonTemplateDownload'

interface Props {
  isOpen: boolean
  existingTitles: string[]
}

const props = defineProps<Props>()
useModalScrollLock(() => props.isOpen)
const emit = defineEmits<{
  (event: 'close'): void
  (event: 'import', recipes: RecipeImportPayload[]): void
}>()
const { t } = useI18n()

const fileInput = ref<HTMLInputElement | null>(null)
const jsonText = ref('')
const fileError = ref<RecipeImportIssueCode | null>(null)
const downloadingTemplate = ref(false)
const templateDownloadError = ref(false)

const validation = computed(() => {
  if (!jsonText.value.trim()) return null
  return validateRecipeImportJson(jsonText.value, props.existingTitles)
})
const issues = computed(() => {
  if (fileError.value) return [{ path: '$', code: fileError.value }]
  return validation.value?.issues ?? []
})
const validatedRecipes = computed(() => validation.value?.recipes ?? [])
const canImport = computed(() =>
  !!validation.value &&
  !fileError.value &&
  validation.value.issues.length === 0 &&
  validation.value.recipes.length > 0
)

async function handleDownloadTemplate() {
  if (downloadingTemplate.value) return
  downloadingTemplate.value = true
  templateDownloadError.value = false
  try {
    await downloadJsonTemplate('/templates/recipe-import.template.json', 'recipe-import.template.json')
  } catch {
    templateDownloadError.value = true
  } finally {
    downloadingTemplate.value = false
  }
}

watch(
  () => props.isOpen,
  (isOpen) => {
    if (!isOpen) {
      jsonText.value = ''
      fileError.value = null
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
    fileError.value = 'fileMustBeJson'
    return
  }
  if (file.size > RECIPE_IMPORT_MAX_FILE_CHARS) {
    fileError.value = 'fileTooLarge'
    return
  }

  try {
    jsonText.value = await file.text()
  } catch {
    fileError.value = 'invalidJson'
  }
}

function handleTextInput() {
  fileError.value = null
}

function handleImport() {
  if (!canImport.value || !validation.value) return
  emit('import', validation.value.recipes)
  emit('close')
}
</script>

<template>
  <Teleport to="body">
    <div v-if="isOpen" class="recipe-import-backdrop" @click.self="emit('close')">
      <section
        class="recipe-import-dialog"
        role="dialog"
        aria-modal="true"
        aria-labelledby="recipe-import-title"
      >
        <header class="recipe-import-header">
          <div>
            <p class="recipe-import-eyebrow">{{ t('pantry.view.recipeImport.version') }}</p>
            <h2 id="recipe-import-title">{{ t('pantry.view.recipeImport.title') }}</h2>
            <p>{{ t('pantry.view.recipeImport.description') }}</p>
          </div>
          <button
            type="button"
            class="recipe-import-close"
            :aria-label="t('pantry.view.recipeImport.close')"
            @click="emit('close')"
          >×</button>
        </header>

        <div class="recipe-import-body" data-modal-scrollable>
          <div class="recipe-import-tools">
            <label class="recipe-import-file">
              <span>{{ t('pantry.view.recipeImport.chooseFile') }}</span>
              <input
                ref="fileInput"
                type="file"
                accept=".json,application/json"
                @change="handleFileChange"
              />
            </label>
            <button
              type="button"
              class="recipe-import-template"
              data-testid="recipe-template-download"
              :disabled="downloadingTemplate"
              @click="handleDownloadTemplate"
            >
              {{ t('pantry.view.recipeImport.downloadTemplate') }}
            </button>
          </div>
          <p v-if="templateDownloadError" class="recipe-import-download-error" role="alert">
            {{ t('pantry.view.recipeImport.templateDownloadFailed') }}
          </p>

          <label class="recipe-import-label" for="recipe-import-json">
            {{ t('pantry.view.recipeImport.pasteLabel') }}
          </label>
          <textarea
            id="recipe-import-json"
            v-model="jsonText"
            class="recipe-import-textarea"
            rows="11"
            spellcheck="false"
            :placeholder="t('pantry.view.recipeImport.placeholder')"
            :aria-invalid="issues.length > 0"
            @input="handleTextInput"
          />

          <p v-if="!jsonText.trim() && !fileError" class="recipe-import-hint">
            {{ t('pantry.view.recipeImport.hint') }}
          </p>

          <div v-if="issues.length > 0" class="recipe-import-errors" role="alert">
            <strong>{{ t('pantry.view.recipeImport.validationFailed') }}</strong>
            <ul>
              <li v-for="(issue, index) in issues.slice(0, 20)" :key="issue.path + '-' + index">
                {{ issue.path }} — {{ t('pantry.view.recipeImport.errors.' + issue.code) }}
              </li>
            </ul>
            <p v-if="issues.length > 20">
              {{ t('pantry.view.recipeImport.moreErrors', { count: issues.length - 20 }) }}
            </p>
          </div>

          <div v-else-if="canImport" class="recipe-import-valid" role="status">
            {{ t('pantry.view.recipeImport.validCount', { count: validatedRecipes.length }) }}
          </div>

          <section v-if="canImport" class="recipe-import-preview">
            <h3>{{ t('pantry.view.recipeImport.preview') }}</h3>
            <article
              v-for="(recipe, index) in validatedRecipes"
              :key="index"
              class="recipe-import-preview-card"
            >
              <strong>{{ recipe.title }}</strong>
              <span>{{ recipe.category }} · {{ recipe.portions_base }} · {{ recipe.ingredients.length }} {{ t('pantry.view.recipeImport.ingredients') }}</span>
            </article>
          </section>
        </div>

        <footer class="recipe-import-footer">
          <button type="button" class="recipe-import-cancel" @click="emit('close')">
            {{ t('pantry.view.recipeImport.cancel') }}
          </button>
          <button
            type="button"
            class="recipe-import-confirm"
            data-testid="recipe-import-confirm"
            :disabled="!canImport"
            @click="handleImport"
          >
            {{ t('pantry.view.recipeImport.importCount', { count: validatedRecipes.length }) }}
          </button>
        </footer>
      </section>
    </div>
  </Teleport>
</template>

<style scoped>
.recipe-import-backdrop {
  position: fixed; inset: 0; z-index: 1090;
  display: flex; align-items: center; justify-content: center;
  padding: 14px; background: rgba(5, 10, 20, .76); overscroll-behavior: contain;
}
.recipe-import-dialog {
  display: flex; flex-direction: column; width: min(760px, 100%);
  max-height: min(92dvh, 900px); overflow: hidden; min-height: 0;
  border: 1px solid var(--border-card, rgba(255,255,255,.14));
  border-radius: 18px; background: var(--bg-surface, #111827);
  color: var(--text-main, #f8fafc); box-shadow: 0 24px 80px rgba(0,0,0,.4);
}
.recipe-import-header {
  display: flex; justify-content: space-between; align-items: flex-start; gap: 16px;
  padding: 20px 22px 14px; border-bottom: 1px solid var(--border-card, rgba(255,255,255,.12));
}
.recipe-import-header h2 { margin: 0; font-size: 1.2rem; }
.recipe-import-header p { margin: 6px 0 0; color: var(--text-muted, #94a3b8); font-size: .88rem; line-height: 1.45; }
.recipe-import-eyebrow { font-size: .72rem !important; font-weight: 700; text-transform: uppercase; letter-spacing: .08em; }
.recipe-import-close {
  width: 40px; height: 40px; flex: 0 0 40px; border: 1px solid var(--border-card, rgba(255,255,255,.15));
  border-radius: 10px; background: transparent; color: inherit; font-size: 24px; cursor: pointer;
}
.recipe-import-body { padding: 18px 22px; overflow-y: auto; min-height: 0; overscroll-behavior: contain; -webkit-overflow-scrolling: touch; }
.recipe-import-tools { display: flex; align-items: center; flex-wrap: wrap; gap: 12px; margin-bottom: 14px; }
.recipe-import-file {
  display: inline-flex; align-items: center; justify-content: center; min-height: 42px; padding: 0 14px;
  border-radius: 10px; background: var(--primary, #3b82f6); color: #fff; font-weight: 650; cursor: pointer;
}
.recipe-import-file input { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0,0,0,0); }
.recipe-import-template { border: 0; padding: 0; background: transparent; color: var(--primary, #60a5fa); font: inherit; font-size: .88rem; text-decoration: underline; text-underline-offset: 3px; cursor: pointer; }
.recipe-import-template:disabled { opacity: .55; cursor: wait; }
.recipe-import-download-error { margin: 0 0 12px; color: var(--danger, #f87171); font-size: .8rem; }
.recipe-import-label { display: block; margin-bottom: 7px; color: var(--text-muted, #cbd5e1); font-size: .85rem; font-weight: 650; }
.recipe-import-textarea {
  box-sizing: border-box; display: block; width: 100%; min-height: 190px; resize: vertical; padding: 12px;
  border: 1px solid var(--border-card, rgba(255,255,255,.16)); border-radius: 10px;
  background: var(--bg-surface-hover, rgba(255,255,255,.05)); color: var(--text-main, #f8fafc);
  font: 12px/1.5 ui-monospace, SFMono-Regular, Menlo, monospace;
}
.recipe-import-textarea:focus-visible { outline: 2px solid var(--primary, #3b82f6); outline-offset: 2px; }
.recipe-import-hint { margin: 8px 0 0; color: var(--text-muted, #94a3b8); font-size: .8rem; }
.recipe-import-errors, .recipe-import-valid { margin-top: 12px; padding: 11px 13px; border-radius: 10px; font-size: .82rem; }
.recipe-import-errors { border: 1px solid rgba(239,68,68,.4); background: rgba(239,68,68,.09); }
.recipe-import-errors ul { margin: 7px 0 0; padding-left: 20px; }
.recipe-import-errors li { margin: 3px 0; overflow-wrap: anywhere; }
.recipe-import-errors p { margin: 7px 0 0; }
.recipe-import-valid { border: 1px solid rgba(16,185,129,.35); background: rgba(16,185,129,.09); }
.recipe-import-preview { display: grid; gap: 7px; margin-top: 14px; }
.recipe-import-preview h3 { margin: 0 0 2px; font-size: .95rem; }
.recipe-import-preview-card {
  display: grid; gap: 3px; padding: 10px 12px;
  border: 1px solid var(--border-card, rgba(255,255,255,.12)); border-radius: 9px;
}
.recipe-import-preview-card strong { font-size: .88rem; }
.recipe-import-preview-card span { color: var(--text-muted, #94a3b8); font-size: .76rem; overflow-wrap: anywhere; }
.recipe-import-footer {
  display: flex; justify-content: flex-end; flex-wrap: wrap; gap: 10px;
  padding: 14px 22px; border-top: 1px solid var(--border-card, rgba(255,255,255,.12));
}
.recipe-import-footer button {
  min-height: 44px; padding: 0 16px; border-radius: 10px;
  font: inherit; font-size: .88rem; font-weight: 650; cursor: pointer;
}
.recipe-import-cancel { border: 1px solid var(--border-card, rgba(255,255,255,.16)); background: transparent; color: inherit; }
.recipe-import-confirm { border: 1px solid var(--primary, #3b82f6); background: var(--primary, #3b82f6); color: #fff; }
.recipe-import-confirm:disabled { opacity: .45; cursor: not-allowed; }
@media (max-width: 560px) {
  .recipe-import-backdrop { inset: 0 0 calc(66px + env(safe-area-inset-bottom, 0px)); z-index: 1090; padding: max(8px, env(safe-area-inset-top, 0px)) 0 0; align-items: flex-end; overflow: hidden; }
  .recipe-import-dialog { width: 100%; max-height: calc(100dvh - 66px - env(safe-area-inset-top, 0px) - env(safe-area-inset-bottom, 0px)); border-radius: 18px 18px 0 0; }
  .recipe-import-header, .recipe-import-body, .recipe-import-footer { padding-left: 16px; padding-right: 16px; }
  .recipe-import-footer button { flex: 1; }
}
</style>
