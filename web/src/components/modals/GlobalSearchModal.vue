<script setup lang="ts">
import { computed, onBeforeUnmount, ref, toRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { Search, X, LoaderCircle, Lightbulb, ChefHat, Pill, CheckSquare, BookOpen, ArrowUpRight } from '@lucide/vue'
import { apiClient } from '../../api/client'
import { useModalA11y } from '../../composables/useModalA11y'
import type {
  Device, Recipe, Medicine, Chore, HomeCareDocument,
  PaginatedResponse
} from '../../api/types'

type ResultKind = 'device' | 'recipe' | 'medicine' | 'chore' | 'manual'
interface SearchResult {
  id: string
  title: string
  subtitle: string
  kind: ResultKind
  route: string
}

const props = defineProps<{ isOpen: boolean }>()
const emit = defineEmits<{ (event: 'close'): void }>()
const { t } = useI18n()
const router = useRouter()
const dialogRef = ref<HTMLElement | null>(null)
const query = ref('')
const searching = ref(false)
const results = ref<SearchResult[]>([])
const searchError = ref('')
let debounceHandle: ReturnType<typeof setTimeout> | null = null
let activeRequest = 0

useModalA11y({
  isOpen: toRef(props, 'isOpen'),
  modalRef: dialogRef,
  onClose: () => emit('close')
})

const groups = computed(() => {
  const keys: ResultKind[] = ['device', 'recipe', 'medicine', 'chore', 'manual']
  return keys.map(kind => ({
    kind,
    title: t(`globalSearch.groups.${kind}`),
    items: results.value.filter(item => item.kind === kind)
  })).filter(group => group.items.length > 0)
})

const hasQuery = computed(() => query.value.trim().length >= 2)

function extractItems<T>(response: T[] | PaginatedResponse<T> | null | undefined): T[] {
  if (Array.isArray(response)) return response
  return response?.items ?? []
}

function normal(value: unknown): string {
  return String(value ?? '').toLocaleLowerCase()
}

function matches(queryText: string, ...values: unknown[]): boolean {
  const needle = queryText.toLocaleLowerCase()
  return values.some(value => normal(value).includes(needle))
}

async function runSearch(searchText: string) {
  const term = searchText.trim()
  const requestId = ++activeRequest
  if (term.length < 2) {
    results.value = []
    searchError.value = ''
    searching.value = false
    return
  }

  searching.value = true
  searchError.value = ''
  const requests = await Promise.allSettled([
    apiClient.get<Device[]>('/api/v1/devices'),
    apiClient.get<PaginatedResponse<Recipe>>('/api/v1/recipes', { page: 1, page_size: 100, q: term }),
    apiClient.get<PaginatedResponse<Medicine>>('/api/v1/medicines', { page: 1, page_size: 100, q: term }),
    apiClient.get<PaginatedResponse<Chore>>('/api/v1/chores', { page: 1, page_size: 100, q: term }),
    apiClient.get<HomeCareDocument[]>('/api/v1/home-care/documents')
  ])

  if (requestId !== activeRequest) return
  const next: SearchResult[] = []

  const devices = requests[0].status === 'fulfilled' ? extractItems(requests[0].value) : []
  for (const device of devices) {
    if (matches(term, device.name, device.manufacturer, device.model, device.integration_id, device.external_id)) {
      next.push({ id: device.id, title: device.name, subtitle: [device.manufacturer, device.model].filter(Boolean).join(' · ') || device.integration_id, kind: 'device', route: '/devices' })
    }
  }

  const recipes = requests[1].status === 'fulfilled' ? extractItems(requests[1].value) : []
  for (const recipe of recipes) {
    if (matches(term, recipe.title, recipe.description, ...(recipe.tags ?? []))) {
      next.push({ id: recipe.id, title: recipe.title, subtitle: recipe.category, kind: 'recipe', route: '/pantry' })
    }
  }

  const medicines = requests[2].status === 'fulfilled' ? extractItems(requests[2].value) : []
  for (const medicine of medicines) {
    if (matches(term, medicine.name, medicine.active_ingredient, medicine.aic, medicine.dosage)) {
      next.push({ id: medicine.id, title: medicine.name, subtitle: [medicine.active_ingredient, medicine.dosage].filter(Boolean).join(' · '), kind: 'medicine', route: '/medicines' })
    }
  }

  const chores = requests[3].status === 'fulfilled' ? extractItems(requests[3].value) : []
  for (const chore of chores) {
    if (matches(term, chore.title, chore.description)) {
      next.push({ id: chore.id, title: chore.title, subtitle: chore.due_date ? new Date(chore.due_date).toLocaleDateString() : chore.status, kind: 'chore', route: '/chores' })
    }
  }

  const documents = requests[4].status === 'fulfilled' ? extractItems(requests[4].value) : []
  for (const document of documents) {
    if (document.category !== 'manual') continue
    if (matches(term, document.title, document.filename)) {
      next.push({ id: document.id, title: document.title, subtitle: document.filename, kind: 'manual', route: '/manuals' })
    }
  }

  results.value = next.slice(0, 40)
  const failed = requests.filter(request => request.status === 'rejected').length
  if (failed === requests.length) searchError.value = t('globalSearch.unavailable')
  searching.value = false
}

watch([() => props.isOpen, query], ([isOpen, value]) => {
  if (debounceHandle) clearTimeout(debounceHandle)
  if (!isOpen) {
    activeRequest += 1
    results.value = []
    searching.value = false
    return
  }
  if (String(value).trim().length < 2) {
    results.value = []
    searchError.value = ''
    searching.value = false
    return
  }
  debounceHandle = setTimeout(() => { void runSearch(String(value)) }, 250)
}, { immediate: true })

onBeforeUnmount(() => {
  if (debounceHandle) clearTimeout(debounceHandle)
  activeRequest += 1
})

function openResult(item: SearchResult) {
  emit('close')
  void router.push(item.route)
}

function iconFor(kind: ResultKind) {
  switch (kind) {
    case 'device': return Lightbulb
    case 'recipe': return ChefHat
    case 'medicine': return Pill
    case 'chore': return CheckSquare
    case 'manual': return BookOpen
  }
}
</script>

<template>
  <Teleport to="body">
    <div v-if="isOpen" class="global-search-backdrop" @click.self="emit('close')">
      <section ref="dialogRef" class="global-search-dialog glass-panel" role="dialog" aria-modal="true" aria-labelledby="global-search-title">
        <header class="global-search-header">
          <div class="global-search-title">
            <Search :size="19" />
            <h2 id="global-search-title">{{ t('globalSearch.title') }}</h2>
          </div>
          <button type="button" class="global-search-close" :aria-label="t('common.close')" @click="emit('close')"><X :size="18" /></button>
        </header>
        <label class="global-search-input-wrap">
          <Search :size="18" />
          <input v-model="query" type="search" autofocus autocomplete="off" :placeholder="t('globalSearch.placeholder')" aria-label="global-search" />
          <span class="global-search-shortcut">ESC</span>
        </label>
        <div class="global-search-body" aria-live="polite">
          <p v-if="!hasQuery" class="global-search-hint">{{ t('globalSearch.minimumChars') }}</p>
          <p v-else-if="searching" class="global-search-hint"><LoaderCircle :size="16" class="animate-spin" /> {{ t('globalSearch.searching') }}</p>
          <p v-else-if="searchError" class="global-search-error" role="alert">{{ searchError }}</p>
          <p v-else-if="results.length === 0" class="global-search-hint">{{ t('globalSearch.noResults') }}</p>
          <section v-for="group in groups" :key="group.kind" class="global-search-group">
            <h3>{{ group.title }}</h3>
            <button v-for="item in group.items" :key="`${item.kind}:${item.id}`" type="button" class="global-search-result" @click="openResult(item)">
              <span class="global-search-result-icon"><component :is="iconFor(item.kind)" :size="17" /></span>
              <span class="global-search-result-copy"><strong>{{ item.title }}</strong><small>{{ item.subtitle || group.title }}</small></span>
              <ArrowUpRight :size="15" class="global-search-open-icon" />
            </button>
          </section>
        </div>
      </section>
    </div>
  </Teleport>
</template>

<style scoped>
.global-search-backdrop{position:fixed;inset:0;z-index:12010;display:flex;justify-content:center;align-items:flex-start;padding:clamp(18px,10vh,90px) 16px 16px;background:var(--bg-overlay,rgba(0,0,0,.7));backdrop-filter:blur(8px)}
.global-search-dialog{width:min(680px,100%);max-height:min(78dvh,760px);display:flex;flex-direction:column;overflow:hidden;border:1px solid var(--border-card);border-radius:18px;background:var(--bg-surface);color:var(--text-main);box-shadow:var(--shadow-lg)}
.global-search-header{display:flex;justify-content:space-between;align-items:center;padding:15px 18px;border-bottom:1px solid var(--border-card)}
.global-search-title{display:flex;align-items:center;gap:10px;color:var(--primary)}.global-search-title h2{margin:0;color:var(--text-main);font-size:1.04rem}
.global-search-close{display:inline-flex;align-items:center;justify-content:center;width:40px;height:40px;border:1px solid var(--border-card);border-radius:10px;background:transparent;color:var(--text-main)}
.global-search-input-wrap{display:flex;align-items:center;gap:11px;margin:14px 16px;padding:0 12px;border:1px solid var(--primary);border-radius:12px;background:var(--bg-secondary);color:var(--primary)}
.global-search-input-wrap input{width:100%;min-width:0;height:48px;border:0;outline:0;background:transparent;color:var(--text-main);font:inherit}
.global-search-input-wrap input::placeholder{color:var(--text-muted)}
.global-search-shortcut{padding:3px 6px;border:1px solid var(--border-card);border-radius:5px;color:var(--text-muted);font-size:.64rem}
.global-search-body{overflow:auto;padding:0 16px 18px;min-height:120px}
.global-search-hint,.global-search-error{display:flex;align-items:center;justify-content:center;gap:8px;min-height:100px;margin:0;color:var(--text-muted);font-size:.85rem;text-align:center}
.global-search-error{color:var(--color-danger)}
.global-search-group{margin-top:12px}.global-search-group h3{margin:0 0 6px;color:var(--text-muted);font-size:.72rem;font-weight:750;letter-spacing:.06em;text-transform:uppercase}
.global-search-result{display:flex;align-items:center;gap:11px;width:100%;min-height:56px;padding:8px 10px;border:0;border-bottom:1px solid var(--border-subtle);border-radius:9px;background:transparent;color:var(--text-main);text-align:left;cursor:pointer}
.global-search-result:hover,.global-search-result:focus-visible{background:var(--bg-surface-hover);outline:0}
.global-search-result-icon{display:inline-flex;align-items:center;justify-content:center;width:34px;height:34px;flex:0 0 34px;border-radius:9px;background:var(--primary-light);color:var(--primary)}
.global-search-result-copy{display:grid;gap:2px;min-width:0;flex:1}.global-search-result-copy strong{overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-size:.86rem}.global-search-result-copy small{color:var(--text-muted);font-size:.73rem}
.global-search-open-icon{color:var(--text-muted)}
@media(max-width:600px){.global-search-backdrop{align-items:flex-start;padding:calc(env(safe-area-inset-top) + 10px) 8px 8px}.global-search-dialog{max-height:calc(90dvh - env(safe-area-inset-top));border-radius:15px}.global-search-header{padding:12px 13px}.global-search-input-wrap{margin:11px 12px}.global-search-body{padding:0 12px 14px}}
</style>
