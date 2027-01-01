<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RECIPE_IMPORT_MAX_FILE_CHARS, validateRecipeImportJson } from '../../utils/recipeImport'
import type { RecipeImportIssueCode, RecipeImportPayload } from '../../utils/recipeImport'
import BulkJsonImportDialog from './BulkJsonImportDialog.vue'

interface Props { isOpen: boolean; existingTitles: string[] }
const props = defineProps<Props>()
const emit = defineEmits<{
  (event: 'close'): void
  (event: 'import', recipes: RecipeImportPayload[]): void
}>()
const { t } = useI18n()
const fileInput = ref<HTMLInputElement | null>(null)
const jsonText = ref('')
const fileError = ref<RecipeImportIssueCode | null>(null)
const validation = computed(() => jsonText.value.trim() ? validateRecipeImportJson(jsonText.value, props.existingTitles) : null)
const checkedInput = ref<{ text: string; validation: ReturnType<typeof validateRecipeImportJson> } | null>(null)
const hasCheckedJson = computed(() => checkedInput.value?.text === jsonText.value)
const issues = computed(() => {
  if (fileError.value) return [{ path: '$', code: fileError.value }]
  return hasCheckedJson.value ? (checkedInput.value?.validation.issues ?? []) : []
})
const hasVisibleErrors = computed(() => (!!fileError.value || hasCheckedJson.value) && issues.value.length > 0)
const validatedRecipes = computed(() => checkedInput.value?.validation.recipes ?? [])
const canValidate = computed(() => jsonText.value.trim().length > 0 || !!fileError.value)
const canImport = computed(() =>
  hasCheckedJson.value && !!checkedInput.value && !fileError.value &&
  checkedInput.value.validation.issues.length === 0 && checkedInput.value.validation.recipes.length > 0
)

watch(() => props.isOpen, (isOpen) => {
  if (isOpen) return
  jsonText.value = ''
  fileError.value = null
  checkedInput.value = null
  if (fileInput.value) fileInput.value.value = ''
})
watch(() => props.existingTitles, () => { checkedInput.value = null }, { deep: true })

function handleValidate() {
  const current = validation.value
  if (!jsonText.value.trim() || !current) {
    checkedInput.value = null
    return
  }
  checkedInput.value = { text: jsonText.value, validation: current }
}

async function handleFileChange(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  checkedInput.value = null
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
  checkedInput.value = null
  fileError.value = null
}

function handleImport() {
  if (!canImport.value || !checkedInput.value) return
  emit('import', checkedInput.value.validation.recipes)
  emit('close')
}
</script>
<template>
  <BulkJsonImportDialog
    :is-open="isOpen"
    title-id="recipe-import-title"
    :title="t('pantry.view.recipeImport.title')"
    :description="t('pantry.view.recipeImport.description')"
    :version-label="t('pantry.view.recipeImport.version')"
    :close-label="t('pantry.view.recipeImport.close')"
    :cancel-label="t('pantry.view.recipeImport.cancel')"
    :validate-label="t('pantry.view.householdImport.validateJson')"
    :validate-disabled="!canValidate"
    :confirm-label="t('pantry.view.recipeImport.importCount', { count: validatedRecipes.length })"
    :confirm-disabled="!canImport"
    :has-errors="hasVisibleErrors"
    @close="emit('close')"
    @validate="handleValidate"
    @confirm="handleImport"
  >
    <template #errors>
      <strong>{{ t('pantry.view.recipeImport.validationFailed') }}</strong>
      <ul>
        <li v-for="(issue, index) in issues.slice(0, 20)" :key="issue.path + '-' + index">
          <code>{{ issue.path }}</code> — {{ t('pantry.view.recipeImport.errors.' + issue.code) }}
        </li>
      </ul>
      <p v-if="issues.length > 20">{{ t('pantry.view.recipeImport.moreErrors', { count: issues.length - 20 }) }}</p>
    </template>
    <template #tools>
      <div class="bulk-json-import-tools">
        <label class="bulk-json-import-file">
          <span>{{ t('pantry.view.recipeImport.chooseFile') }}</span>
          <input ref="fileInput" type="file" accept=".json,application/json" @change="handleFileChange" />
        </label>
        <a class="bulk-json-import-template" data-testid="recipe-template-download"
          href="/templates/recipe-import.template.json" download="recipe-import.template.json">
          {{ t('pantry.view.recipeImport.downloadTemplate') }}
        </a>
      </div>
    </template>
    <label class="bulk-json-import-label" for="recipe-import-json">{{ t('pantry.view.recipeImport.pasteLabel') }}</label>
    <textarea id="recipe-import-json" v-model="jsonText" class="bulk-json-import-textarea" rows="11"
      spellcheck="false" :placeholder="t('pantry.view.recipeImport.placeholder')" :aria-invalid="hasVisibleErrors" @input="handleTextInput" />
    <p v-if="!jsonText.trim() && !fileError" class="bulk-json-import-hint">{{ t('pantry.view.recipeImport.hint') }}</p>
    <div v-if="canImport" class="bulk-json-import-valid" role="status">
      {{ t('pantry.view.recipeImport.validCount', { count: validatedRecipes.length }) }}
    </div>
    <template #preview>
      <section v-if="canImport" class="bulk-json-import-preview">
        <h3>{{ t('pantry.view.recipeImport.preview') }}</h3>
        <article v-for="(recipe, index) in validatedRecipes" :key="index" class="bulk-json-import-preview-card">
          <strong>{{ recipe.title }}</strong>
          <span>{{ recipe.category }} · {{ recipe.portions_base }} · {{ recipe.ingredients.length }} {{ t('pantry.view.recipeImport.ingredients') }}</span>
        </article>
      </section>
    </template>
  </BulkJsonImportDialog>
</template>
