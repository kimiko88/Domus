<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted, nextTick } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import {
  ShoppingCart,
  Plus,
  Trash2,
  CheckCircle,
  Circle,
  Apple,
  Coffee,
  Sparkles,
  Home,
  Package,
  Layers,
  User,
  Store,
  Building2,
  Filter,
  PackageCheck,
  Receipt,
  X,
  Upload,
  AlertTriangle
} from '@lucide/vue'
import { apiClient } from '../api/client'
import { usePantryStore } from '../stores/pantry'
import TransferShoppingModal, { type ShoppingItemForTransfer } from '../components/pantry/TransferShoppingModal.vue'
import PantryReceiptScannerTab from '../components/pantry/PantryReceiptScannerTab.vue'
import ReceiptHistoryPanel from '../components/pantry/ReceiptHistoryPanel.vue'
import HouseholdJsonImportModal from '../components/pantry/HouseholdJsonImportModal.vue'
import type { HouseholdImportPayload } from '../utils/householdImport'
import type { Receipt as ReceiptData } from '../api/types'

const { t } = useI18n()
const router = useRouter()
const pantryStore = usePantryStore()

interface ShoppingItem {
  id: string
  name: string
  quantity?: string
  category: 'alimentari' | 'frutta_verdura' | 'bevande' | 'igiene' | 'casa' | 'altro'
  supermarket?: string
  completed: boolean
  added_by: string
  completed_by?: string
  created_at: string
  completed_at?: string
  position?: number
}

const items = ref<ShoppingItem[]>([])

const filterStatus = ref<'all' | 'active' | 'completed'>('all')
const filterSupermarket = ref<string>('all')
const shoppingMode = ref(false)
const selectionMode = ref(false)
const selectedItemIds = ref<string[]>([])
const bulkSupermarket = ref('')

const newItemName = ref('')
const newItemQty = ref('')
const newItemCategory = ref<'alimentari' | 'frutta_verdura' | 'bevande' | 'igiene' | 'casa' | 'altro'>('alimentari')
const newItemSupermarket = ref('')

const categories = computed(() => [
  { key: 'alimentari', label: t('shopping.categories.alimentari'), icon: Package },
  { key: 'frutta_verdura', label: t('shopping.categories.frutta_verdura'), icon: Apple },
  { key: 'bevande', label: t('shopping.categories.bevande'), icon: Coffee },
  { key: 'igiene', label: t('shopping.categories.igiene'), icon: Sparkles },
  { key: 'casa', label: t('shopping.categories.casa'), icon: Home },
  { key: 'altro', label: t('shopping.categories.altro'), icon: Layers }
])

const popularSupermarkets = [
  'Esselunga',
  'Coop',
  'Conad',
  'Lidl',
  'Carrefour',
  'Eurospin',
  'Ipercoop',
  'MD'
]

// Available supermarkets in existing list
const availableSupermarkets = computed(() => {
  const set = new Set<string>()
  for (const it of items.value) {
    if (it.supermarket && it.supermarket.trim()) {
      set.add(it.supermarket.trim())
    }
  }
  return Array.from(set).sort()
})

const filteredItems = computed(() => {
  return items.value.filter(it => {
    if (shoppingMode.value && it.completed) return false
    if (filterStatus.value === 'active' && it.completed) return false
    if (filterStatus.value === 'completed' && !it.completed) return false
    if (filterSupermarket.value !== 'all') {
      if ((it.supermarket || '').toLowerCase() !== filterSupermarket.value.toLowerCase()) {
        return false
      }
    }
    return true
  })
})

const pendingCount = computed(() => items.value.filter(i => !i.completed).length)
const purchasedItems = computed(() => items.value.filter(i => i.completed))
const completedCount = computed(() => items.value.filter(i => i.completed).length)
const selectedCount = computed(() => selectedItemIds.value.length)

async function printList() {
  // The print-only list is independent from the interactive, filtered view.
  // Keep the user's filters, shopping mode and current selections untouched.
  await nextTick()
  if (typeof window !== 'undefined' && typeof window.print === 'function') window.print()
}

function toggleShoppingMode() {
  shoppingMode.value = !shoppingMode.value
  selectionMode.value = false
  selectedItemIds.value = []
  if (shoppingMode.value) {
    filterStatus.value = 'active'
    filterSupermarket.value = 'all'
  } else {
    filterStatus.value = 'all'
    filterSupermarket.value = 'all'
  }
}

function toggleSelectionMode() {
  selectionMode.value = !selectionMode.value
  selectedItemIds.value = []
  bulkSupermarket.value = ''
}

function toggleSelectedItem(id: string, event: Event) {
  const checked = (event.target as HTMLInputElement).checked
  const selected = new Set(selectedItemIds.value)
  if (checked) selected.add(id)
  else selected.delete(id)
  selectedItemIds.value = [...selected]
}

function toggleSelectAllVisible() {
  const visibleIds = filteredItems.value.map(item => item.id)
  const allVisibleSelected = visibleIds.length > 0 && visibleIds.every(id => selectedItemIds.value.includes(id))
  const selected = new Set(selectedItemIds.value)
  for (const id of visibleIds) {
    if (allVisibleSelected) selected.delete(id)
    else selected.add(id)
  }
  selectedItemIds.value = [...selected]
}

async function refreshShoppingItems() {
  const refreshed = await apiClient.get<ShoppingItem[]>('/api/v1/shopping')
  if (Array.isArray(refreshed)) items.value = refreshed
}

async function deleteSelectedItems() {
  const ids = [...selectedItemIds.value]
  if (ids.length === 0) return
  const results = await Promise.allSettled(ids.map(id => apiClient.delete(`/api/v1/shopping/${id}`)))
  const failed = results.filter(result => result.status === 'rejected').length
  if (failed > 0) {
    try { await refreshShoppingItems() } catch {}
    transferFeedback.value = { message: t('shopping.view.operationFailed'), type: 'error' }
  } else {
    const deleted = new Set(ids)
    items.value = items.value.filter(item => !deleted.has(item.id))
    transferFeedback.value = { message: t('shopping.view.deletedSelected', { count: ids.length }), type: 'success' }
  }
  selectedItemIds.value = []
}

async function updateSelectedSupermarket(supermarket: string) {
  const ids = [...selectedItemIds.value]
  if (ids.length === 0) return
  const results = await Promise.allSettled(
    ids.map(id => apiClient.put(`/api/v1/shopping/${id}`, { supermarket }))
  )
  const failed = results.filter(result => result.status === 'rejected').length
  if (failed > 0) {
    try { await refreshShoppingItems() } catch {}
    transferFeedback.value = { message: t('shopping.view.operationFailed'), type: 'error' }
  } else {
    const selected = new Set(ids)
    items.value = items.value.map(item => selected.has(item.id) ? { ...item, supermarket } : item)
    transferFeedback.value = { message: t('shopping.view.storeUpdated', { count: ids.length }), type: 'success' }
  }
  selectedItemIds.value = []
  bulkSupermarket.value = ''
}

function applySelectedSupermarket() {
  const supermarket = bulkSupermarket.value.trim()
  if (supermarket) void updateSelectedSupermarket(supermarket)
}

function clearSelectedSupermarket() {
  void updateSelectedSupermarket('')
}

function reorderGroup(group: ShoppingItem[], selected: Set<string>, direction: 'top' | 'up' | 'down' | 'bottom') {
  const result = [...group]
  if (direction === 'top') return [...result.filter(item => selected.has(item.id)), ...result.filter(item => !selected.has(item.id))]
  if (direction === 'bottom') return [...result.filter(item => !selected.has(item.id)), ...result.filter(item => selected.has(item.id))]
  if (direction === 'up') {
    for (let index = 1; index < result.length; index += 1) {
      if (selected.has(result[index].id) && !selected.has(result[index - 1].id)) {
        const previous = result[index - 1]
        result[index - 1] = result[index]
        result[index] = previous
      }
    }
    return result
  }
  for (let index = result.length - 2; index >= 0; index -= 1) {
    if (selected.has(result[index].id) && !selected.has(result[index + 1].id)) {
      const next = result[index + 1]
      result[index + 1] = result[index]
      result[index] = next
    }
  }
  return result
}

async function moveSelectedItems(direction: 'top' | 'up' | 'down' | 'bottom') {
  const selected = new Set(selectedItemIds.value)
  if (selected.size === 0) return
  const ordered = [
    ...reorderGroup(items.value.filter(item => !item.completed), selected, direction),
    ...reorderGroup(items.value.filter(item => item.completed), selected, direction)
  ]
  if (ordered.every((item, index) => item.id === items.value[index]?.id)) return
  items.value = ordered.map((item, position) => ({ ...item, position }))
  try {
    const response = await apiClient.post<ShoppingItem[]>('/api/v1/shopping/reorder', {
      ids: ordered.map(item => item.id)
    })
    if (Array.isArray(response)) items.value = response
  } catch {
    try { await refreshShoppingItems() } catch {}
    transferFeedback.value = { message: t('shopping.view.operationFailed'), type: 'error' }
  }
}

async function addItem() {
  if (!newItemName.value.trim()) return

  const payload = {
    name: newItemName.value.trim(),
    quantity: newItemQty.value.trim() || undefined,
    category: newItemCategory.value,
    supermarket: newItemSupermarket.value.trim() || undefined,
    added_by: 'Io'
  }

  try {
    const created = await apiClient.post<ShoppingItem>('/api/v1/shopping', payload)
    if (created) {
      items.value.unshift(created)
    }
  } catch {
    // Optimistic fallback
    items.value.unshift({
      id: 'shop_' + Date.now(),
      ...payload,
      completed: false,
      created_at: t('shopping.view.justNow')
    })
  }

  newItemName.value = ''
  newItemQty.value = ''
  // keep selected supermarket for easy batch adding
}

function selectSupermarketPreset(name: string) {
  if (newItemSupermarket.value === name) {
    newItemSupermarket.value = ''
  } else {
    newItemSupermarket.value = name
  }
}

async function toggleItem(it: ShoppingItem): Promise<boolean> {
  const previousCompleted = it.completed
  const previousCompletedBy = it.completed_by
  it.completed = !previousCompleted
  it.completed_by = it.completed ? 'Io' : undefined

  try {
    await apiClient.post(`/api/v1/shopping/${it.id}/toggle`, { completed_by: 'Io' })
    if (it.completed) {
      selectedItemIds.value = selectedItemIds.value.filter(id => id !== it.id)
    }
    return true
  } catch {
    it.completed = previousCompleted
    it.completed_by = previousCompletedBy
    return false
  }
}

async function deleteItem(id: string) {
  items.value = items.value.filter(i => i.id !== id)
  try {
    await apiClient.delete(`/api/v1/shopping/${id}`)
  } catch {}
}

async function clearCompleted() {
  items.value = items.value.filter(i => !i.completed)
  try {
    await apiClient.post('/api/v1/shopping/clear-completed', {})
  } catch {}
}

const showTransferModal = ref(false)
const itemsToTransfer = ref<ShoppingItemForTransfer[]>([])
const transferFeedback = ref<{ message: string; type: 'success' | 'error' } | null>(null)
const showHouseholdImportModal = ref(false)

async function handleShoppingJsonImport(payload: HouseholdImportPayload) {
  if (payload.mode !== 'shopping') return

  let createdCount = 0
  let failedCount = 0
  for (const entry of payload.entries) {
    try {
      const created = await apiClient.post<ShoppingItem>('/api/v1/shopping', {
        ...entry,
        added_by: 'Io'
      })
      if (created?.id) {
        items.value.unshift(created)
        createdCount += 1
      } else {
        failedCount += 1
      }
    } catch {
      failedCount += 1
    }
  }

  if (createdCount > 0) {
    try {
      const refreshed = await apiClient.get<ShoppingItem[]>('/api/v1/shopping')
      if (Array.isArray(refreshed)) items.value = refreshed
    } catch {
      // Keep the successfully created response objects visible if refresh fails.
    }
  }

  const message = failedCount > 0
    ? t('pantry.view.householdImport.partial', { created: createdCount, failed: failedCount })
    : t('pantry.view.householdImport.success', { count: createdCount })
  transferFeedback.value = { message, type: failedCount > 0 ? 'error' : 'success' }
  setTimeout(() => {
    if (transferFeedback.value?.message === message) transferFeedback.value = null
  }, 6000)
}

async function openTransferModal() {
  await pantryStore.fetchAllPantryItems().catch(() => {})
  const sourceItems = completedCount.value > 0
    ? items.value.filter(i => i.completed)
    : items.value

  if (sourceItems.length === 0) return

  itemsToTransfer.value = sourceItems.map(i => ({
    id: i.id,
    name: i.name,
    quantity: i.quantity,
    category: i.category,
    supermarket: i.supermarket
  }))
  showTransferModal.value = true
}

async function openTransferSingle(item: ShoppingItem) {
  await pantryStore.fetchAllPantryItems().catch(() => {})
  itemsToTransfer.value = [{
    id: item.id,
    name: item.name,
    quantity: item.quantity,
    category: item.category,
    supermarket: item.supermarket
  }]
  showTransferModal.value = true
}

async function handleTransferConfirm(payload: {
  transfers: Array<{
    shoppingId: string
    name: string
    quantity: number
    unit: any
    category: any
    location: any
    expirationDate?: string
    matchedItemId?: string
  }>
  removeTransferredFromShopping: boolean
}) {
  let added = 0
  let updated = 0

  for (const tr of payload.transfers) {
    try {
      if (tr.matchedItemId) {
        // Sums to existing item in pantry
        await pantryStore.adjustQuantity(tr.matchedItemId, tr.quantity)
        if (tr.expirationDate) {
          await pantryStore.updatePantryItem(tr.matchedItemId, {
            expiration_date: tr.expirationDate
          })
        }
        updated++
      } else {
        // Creates a new item in pantry
        await pantryStore.createPantryItem({
          name: tr.name,
          quantity: tr.quantity,
          unit: tr.unit,
          category: tr.category,
          location: tr.location,
          expiration_date: tr.expirationDate,
          min_threshold: tr.unit === 'g' || tr.unit === 'ml' ? 100 : 1
        })
        added++
      }

      if (payload.removeTransferredFromShopping) {
        await deleteItem(tr.shoppingId)
      }
    } catch (err) {
      console.error('Errore durante trasferimento in dispensa:', err)
    }
  }

  showTransferModal.value = false

  const parts: string[] = []
  if (added > 0) parts.push(t('shopping.view.itemsAdded', { count: added }))
  if (updated > 0) parts.push(t('shopping.view.itemsUpdated', { count: updated }))
  const summary = parts.length > 0 ? parts.join(', ') : t('shopping.view.itemsTransferred')

  const msg = t('shopping.view.transferCompleted', { summary })
  transferFeedback.value = {
    message: msg,
    type: 'success'
  }
  setTimeout(() => {
    if (transferFeedback.value?.message === msg) {
      transferFeedback.value = null
    }
  }, 6000)
}

// --- RECEIPT SCANNER ---
const showReceiptModal = ref(false)
const isParsingReceipt = ref(false)
const selectedReceiptMatches = ref<Record<string, boolean>>({})

function openReceiptModal() {
  selectedReceiptMatches.value = {}
  pantryStore.clearParsedReceipt()
  showReceiptModal.value = true
}

function closeReceiptModal() {
  showReceiptModal.value = false
  selectedReceiptMatches.value = {}
  pantryStore.clearParsedReceipt()
}

function selectReceiptMatches(receipt: { items: Array<{ name: string }> }) {
  const matches: Record<string, boolean> = {}
  for (const receiptItem of receipt.items) {
    const receiptName = receiptItem.name.trim().toLowerCase()
    if (!receiptName) continue
    const match = items.value.find((item) => {
      const itemName = item.name.trim().toLowerCase()
      return !item.completed && (receiptName.includes(itemName) || itemName.includes(receiptName))
    })
    if (match) matches[match.id] = true
  }
  selectedReceiptMatches.value = matches
}

async function handleParseShoppingReceipt(rawText: string) {
  if (!rawText.trim()) return
  isParsingReceipt.value = true
  try {
    const receipt = await pantryStore.parseReceipt(rawText.trim())
    selectReceiptMatches(receipt)
  } catch (err) {
    console.error('Errore parsing scontrino:', err)
    transferFeedback.value = { message: 'Impossibile analizzare lo scontrino. Riprova.', type: 'error' }
  } finally {
    isParsingReceipt.value = false
  }
}

async function handleParseShoppingReceiptImage(file: File) {
  isParsingReceipt.value = true
  try {
    const receipt = await pantryStore.parseReceiptImage(file)
    selectReceiptMatches(receipt)
  } catch (err) {
    console.error('Errore OCR immagine:', err)
    transferFeedback.value = { message: 'Impossibile leggere la fotografia. Prova con una foto più nitida o incolla il testo.', type: 'error' }
  } finally {
    isParsingReceipt.value = false
  }
}

async function handleParseShoppingReceiptPDF(file: File) {
  isParsingReceipt.value = true
  try {
    const receipt = await pantryStore.parseReceiptPDF(file)
    selectReceiptMatches(receipt)
  } catch (err) {
    console.error('Errore lettura PDF:', err)
    transferFeedback.value = { message: 'Impossibile leggere il PDF. Verifica il file e riprova.', type: 'error' }
  } finally {
    isParsingReceipt.value = false
  }
}

const matchedShoppingItems = computed(() => {
  if (!pantryStore.parsedReceipt) return []
  const matches: { shoppingItem: ShoppingItem; receiptName: string; price: number }[] = []
  for (const receiptItem of pantryStore.parsedReceipt.items) {
    const receiptName = receiptItem.name.toLowerCase()
    const match = items.value.find((item) => {
      const itemName = item.name.toLowerCase()
      return !item.completed && (receiptName.includes(itemName) || itemName.includes(receiptName))
    })
    if (match) matches.push({ shoppingItem: match, receiptName: receiptItem.name, price: receiptItem.total_price })
  }
  return matches
})

async function handleImportShoppingReceipt(data: {
  store_name: string
  date: string
  items: ReceiptData['items']
  total_amount: number
  document_type: 'receipt' | 'invoice'
  auto_add_to_finance: boolean
  auto_update_pantry: boolean
}) {
  // Every confirmed document is saved, even when pantry and finance side effects
  // are disabled. The history is independent from the optional stock/finance updates.
  try {
    await pantryStore.importReceipt({
      ...data,
      confidence: pantryStore.parsedReceipt?.confidence ?? 0,
      date: data.date || new Date().toISOString().slice(0, 10)
    })
  } catch (err) {
    console.error('Errore import scontrino:', err)
    transferFeedback.value = { message: 'Salvataggio non riuscito: gli articoli della lista non sono stati modificati.', type: 'error' }
    return
  }

  let count = 0
  let failedCount = 0
  if (data.document_type === 'receipt') {
    for (const [id, selected] of Object.entries(selectedReceiptMatches.value)) {
      if (!selected) continue
      const item = items.value.find((candidate) => candidate.id === id)
      if (item && !item.completed) {
        if (await toggleItem(item)) count++
        else failedCount++
      }
    }
  }

  closeReceiptModal()
  const message = failedCount > 0
    ? `Importazione completata; ${failedCount} articol${failedCount === 1 ? 'o' : 'i'} non sono stati aggiornati nella lista.`
    : data.document_type === 'invoice'
      ? (data.auto_add_to_finance ? 'Fattura registrata nel bilancio familiare.' : 'Fattura analizzata.')
      : `Scontrino applicato: ${count} articol${count === 1 ? 'o' : 'i'} segnati come acquistati.`
  transferFeedback.value = { message, type: failedCount > 0 ? 'error' : 'success' }
  setTimeout(() => {
    if (transferFeedback.value?.message === message) transferFeedback.value = null
  }, 6000)
}

function handleQuickAddCreated(event: Event) {
  const type = (event as CustomEvent<{ type?: string }>).detail?.type
  if (type === 'shopping') void refreshShoppingItems()
}

onMounted(async () => {
  window.addEventListener('domus:resource-created', handleQuickAddCreated)
  try {
    const list = await apiClient.get<ShoppingItem[]>('/api/v1/shopping')
    items.value = list || []
  } catch {
    items.value = []
  }
  // Preload pantry items for instant matching
  pantryStore.fetchPantryItems().catch(() => {})
})

onUnmounted(() => {
  window.removeEventListener('domus:resource-created', handleQuickAddCreated)
})
</script>

<template>
  <div class="shopping-view-container" :class="{ 'shopping-mode-active': shoppingMode }">
    <header class="shopping-header glass-panel">
      <div class="header-title-box">
        <div class="icon-circle">
          <ShoppingCart :size="24" class="text-primary" />
        </div>
        <div>
          <h1 class="page-title">{{ t('shopping.title') }}</h1>
          <p class="page-subtitle">{{ t('shopping.subtitle') }}</p>
        </div>
      </div>

      <div class="header-actions">
        <button type="button" class="btn-shopping-action" data-testid="shopping-mode-toggle" :aria-pressed="shoppingMode" @click="toggleShoppingMode">
          {{ shoppingMode ? t('shopping.view.exitShoppingMode') : t('shopping.view.shoppingMode') }}
        </button>
        <button type="button" class="btn-shopping-action" data-testid="shopping-print" @click="printList">
          {{ t('shopping.view.printList') }}
        </button>
        <button v-if="items.length > 0" type="button" class="btn-shopping-action" data-testid="shopping-selection-toggle" :aria-pressed="selectionMode" @click="toggleSelectionMode">
          {{ selectionMode ? t('shopping.view.doneSelecting') : t('shopping.view.selectItems') }}
        </button>
        <button
          v-if="!shoppingMode"
          class="btn-transfer-pantry"
          data-testid="shopping-json-import-open"
          @click="showHouseholdImportModal = true"
          :title="t('pantry.view.householdImport.openShoppingButton')"
        >
          <Upload :size="16" />
          <span>{{ t('pantry.view.householdImport.openShoppingButton') }}</span>
        </button>
        <button
          v-if="!shoppingMode"
          class="btn-scan-receipt"
          @click="openReceiptModal"
          :title="t('shopping.view.scanReceipt')"
        >
          <Receipt :size="16" />
          <span>{{ t('shopping.view.scanReceipt') }}</span>
        </button>

        <button
          v-if="!shoppingMode && items.length > 0"
          class="btn-transfer-pantry"
          @click="openTransferModal"
          :title="t('shopping.view.moveBoughtToPantry', { count: completedCount })"
        >
          <PackageCheck :size="16" />
          <span>{{ t('shopping.view.moveBoughtToPantry', { count: completedCount }) }}</span>
        </button>

        <button
          v-if="!shoppingMode && completedCount > 0"
          class="btn-clear-completed"
          @click="clearCompleted"
        >
          <Trash2 :size="16" />
          <span>{{ t('shopping.clearCompleted') }} ({{ completedCount }})</span>
        </button>
      </div>
    </header>

    <section v-if="shoppingMode" class="shopping-mode-progress glass-panel" data-testid="shopping-mode-progress">
      <div class="shopping-progress-copy">
        <strong>{{ t('shopping.view.shoppingProgress', { count: pendingCount }) }}</strong>
        <span>{{ completedCount }} / {{ items.length }} {{ t('shopping.completed') }}</span>
      </div>
      <div class="shopping-progress-track" role="progressbar" :aria-valuenow="completedCount" :aria-valuemin="0" :aria-valuemax="items.length">
        <span :style="{ width: (items.length ? completedCount / items.length * 100 : 0) + '%' }"></span>
      </div>
    </section>

    <section class="print-only-heading">
      <h1>{{ t('shopping.view.printHeading') }}</h1>
      <p>{{ t('shopping.view.printGenerated', { date: new Date().toLocaleDateString() }) }}</p>
    </section>
    <ul class="print-only-items" data-testid="shopping-print-items">
      <li v-for="it in items" :key="it.id" class="print-item">
        <span class="print-item-check" aria-hidden="true">{{ it.completed ? '✓' : '○' }}</span>
        <strong class="print-item-name">{{ it.name }}</strong>
        <span v-if="it.quantity" class="print-item-quantity">{{ it.quantity }}</span>
        <span v-if="it.supermarket" class="print-item-store">{{ it.supermarket }}</span>
        <span class="print-item-status">{{ it.completed ? t('shopping.completed') : t('shopping.view.toBuy') }}</span>
      </li>
    </ul>

    <ReceiptHistoryPanel v-if="!shoppingMode" />

    <!-- Quick Add Bar -->
    <div v-if="!shoppingMode" class="add-bar-panel glass-panel">
      <form class="add-form" @submit.prevent="addItem">
        <div class="inputs-row">
          <input
            v-model="newItemName"
            type="text"
            :placeholder="t('shopping.placeholderName')"
            class="input-name"
            required
            :aria-label="t('shopping.view.productName')"
          />
          <input
            v-model="newItemQty"
            type="text"
            :placeholder="t('shopping.placeholderQty')"
            class="input-qty"
            :aria-label="t('shopping.view.quantityAria')"
          />
          <div class="supermarket-input-wrap">
            <Store :size="16" class="store-input-icon" />
            <input
              v-model="newItemSupermarket"
              type="text"
              :placeholder="t('shopping.view.supermarketPlaceholder')"
              class="input-supermarket"
              list="supermarket-suggestions"
              :aria-label="t('shopping.view.supermarketLabel')"
            />
            <datalist id="supermarket-suggestions">
              <option v-for="s in popularSupermarkets" :key="s" :value="s" />
            </datalist>
          </div>
          <button type="submit" class="btn-add" :aria-label="t('shopping.view.addToList')">
            <Plus :size="18" />
            <span>{{ t('shopping.addBtn') }}</span>
          </button>
        </div>

        <!-- Supermarket Quick Chips -->
        <div class="supermarket-presets">
          <span class="preset-label">{{ t('shopping.view.quickSupermarkets') }}</span>
          <button
            v-for="s in popularSupermarkets"
            :key="s"
            type="button"
            class="store-chip"
            :class="{ active: newItemSupermarket === s }"
            @click="selectSupermarketPreset(s)"
          >
            <Building2 :size="12" />
            <span>{{ s }}</span>
          </button>
        </div>

        <!-- Category Picker Pills -->
        <div class="category-pills">
          <button
            v-for="cat in categories"
            :key="cat.key"
            type="button"
            :class="['cat-pill', { active: newItemCategory === cat.key }]"
            @click="newItemCategory = cat.key as any"
          >
            <component :is="cat.icon" :size="14" />
            <span>{{ cat.label }}</span>
          </button>
        </div>
      </form>
    </div>

    <!-- Filters & Counter Bar -->
    <div v-if="!shoppingMode" class="filters-bar">
      <!-- Status Filters -->
      <div class="filter-pills">
        <button
          :class="['pill-btn', { active: filterStatus === 'all' }]"
          @click="filterStatus = 'all'"
        >
          {{ t('shopping.view.allSupermarkets', { count: items.length }) }}
        </button>
        <button
          :class="['pill-btn', { active: filterStatus === 'active' }]"
          @click="filterStatus = 'active'"
        >
          {{ t('shopping.toBuy') }} ({{ pendingCount }})
        </button>
        <button
          :class="['pill-btn', { active: filterStatus === 'completed' }]"
          @click="filterStatus = 'completed'"
        >
          {{ t('shopping.completed') }} ({{ completedCount }})
        </button>
      </div>

      <!-- Supermarket Filter Dropdown / Chips -->
      <div v-if="availableSupermarkets.length > 0" class="supermarket-filter-bar">
        <span class="filter-icon-label">
          <Filter :size="14" />
          <span>{{ t('shopping.view.filterByStore') }}</span>
        </span>
        <button
          class="store-filter-chip"
          :class="{ active: filterSupermarket === 'all' }"
          @click="filterSupermarket = 'all'"
        >
          {{ t('shopping.view.allStores') }}
        </button>
        <button
          v-for="s in availableSupermarkets"
          :key="s"
          class="store-filter-chip"
          :class="{ active: filterSupermarket.toLowerCase() === s.toLowerCase() }"
          @click="filterSupermarket = filterSupermarket.toLowerCase() === s.toLowerCase() ? 'all' : s"
        >
          <Building2 :size="12" />
          <span>{{ s }}</span>
        </button>
      </div>
    </div>

    <!-- Prompt Banner for Completed Items -->
    <div v-if="completedCount > 0 && !shoppingMode" class="completed-prompt-banner glass-panel">
      <div class="prompt-left">
        <div class="prompt-icon-wrap">
          <PackageCheck :size="22" class="text-success" />
        </div>
        <div class="prompt-text">
          <h4 class="prompt-title">Hai completato {{ completedCount }} articol{{ completedCount > 1 ? 'i' : 'o' }} della spesa!</h4>
          <p class="prompt-sub">{{ t('shopping.view.moveCompletedHint') }}</p>
        </div>
      </div>
      <button class="btn-prompt-transfer" @click="openTransferModal">
        <PackageCheck :size="16" />
        <span>{{ t('shopping.view.loadIntoPantry') }}</span>
      </button>
    </div>

    <div v-if="selectionMode" class="bulk-actions-panel glass-panel" data-testid="shopping-bulk-actions">
      <div class="bulk-selection-heading">
        <strong>{{ t('shopping.view.selectedCount', { count: selectedCount }) }}</strong>
        <button type="button" class="bulk-select-all" @click="toggleSelectAllVisible">
          {{ filteredItems.length > 0 && filteredItems.every(item => selectedItemIds.includes(item.id)) ? t('shopping.view.deselectAll') : t('shopping.view.selectAll') }}
        </button>
      </div>
      <div class="bulk-order-actions">
        <button type="button" data-testid="shopping-move-selected-top" :disabled="selectedCount === 0" @click="moveSelectedItems('top')">{{ t('shopping.view.moveToTop') }}</button>
        <button type="button" data-testid="shopping-move-selected-up" :disabled="selectedCount === 0" @click="moveSelectedItems('up')">{{ t('shopping.view.moveUp') }}</button>
        <button type="button" data-testid="shopping-move-selected-down" :disabled="selectedCount === 0" @click="moveSelectedItems('down')">{{ t('shopping.view.moveDown') }}</button>
        <button type="button" data-testid="shopping-move-selected-bottom" :disabled="selectedCount === 0" @click="moveSelectedItems('bottom')">{{ t('shopping.view.moveToBottom') }}</button>
      </div>
      <div class="bulk-store-actions">
        <input v-model="bulkSupermarket" type="text" list="shopping-bulk-supermarkets" :placeholder="t('shopping.view.storeForSelected')" :aria-label="t('shopping.view.storeForSelected')" data-testid="shopping-bulk-supermarket" :disabled="selectedCount === 0" />
        <datalist id="shopping-bulk-supermarkets">
          <option v-for="store in [...popularSupermarkets, ...availableSupermarkets]" :key="store" :value="store" />
        </datalist>
        <button type="button" :disabled="selectedCount === 0 || !bulkSupermarket.trim()" data-testid="shopping-apply-supermarket" @click="applySelectedSupermarket">{{ t('shopping.view.applyStore') }}</button>
        <button type="button" :disabled="selectedCount === 0" @click="clearSelectedSupermarket">{{ t('shopping.view.clearStore') }}</button>
      </div>
      <button type="button" class="bulk-delete-button" :disabled="selectedCount === 0" data-testid="shopping-delete-selected" @click="deleteSelectedItems">
        <Trash2 :size="16" /> {{ t('shopping.view.deleteSelected') }}
      </button>
    </div>

    <!-- Shopping Items List -->
    <div class="items-list" data-testid="shopping-items-to-buy" :class="{ 'shopping-mode-list': shoppingMode }">
      <div
        v-for="it in filteredItems"
        :key="it.id"
        :class="['item-card', 'glass-panel', { completed: it.completed, selected: selectedItemIds.includes(it.id) }]"
        :data-item-id="it.id"
      >
        <input v-if="selectionMode" class="item-selection-checkbox" type="checkbox" :checked="selectedItemIds.includes(it.id)" :aria-label="t('shopping.view.selectItem', { name: it.name })" @change="toggleSelectedItem(it.id, $event)" />
        <div class="item-left">
          <button type="button" class="checkbox-btn" :aria-pressed="it.completed" :aria-label="t('shopping.view.markItem', { name: it.name, status: it.completed ? t('shopping.view.toBuy') : t('shopping.view.bought') })" data-testid="shopping-item-toggle" @click.stop="toggleItem(it)">
            <CheckCircle v-if="it.completed" :size="22" class="text-success check-icon" />
            <Circle v-else :size="22" class="text-muted uncheck-icon" />
          </button>

          <div class="item-info">
            <div class="name-qty-row">
              <span class="item-name">{{ it.name }}</span>
              <span v-if="it.quantity" class="item-qty">{{ it.quantity }}</span>

              <!-- Supermarket Tag -->
              <span
                v-if="it.supermarket"
                class="supermarket-tag"
                @click.stop="!shoppingMode && (filterSupermarket = it.supermarket)"
                :title="t('shopping.view.filterSupermarket', { name: it.supermarket })"
              >
                <Building2 :size="12" />
                <span>{{ it.supermarket }}</span>
              </span>
            </div>

            <div class="item-meta">
              <span class="cat-tag" :class="it.category">{{ it.category.replace('_', ' ') }}</span>
              <span class="added-tag">
                <User :size="12" />
                <span>{{ it.added_by }}</span>
              </span>
              <span v-if="it.completed && it.completed_by" class="completed-tag">
                {{ t('shopping.completedBy') }} {{ it.completed_by }}
              </span>
            </div>
          </div>
        </div>

        <div class="item-card-actions">
          <button
            v-if="!shoppingMode"
            class="btn-transfer-single"
            @click.stop="openTransferSingle(it)"
            :title="t('shopping.view.moveItemToPantry')"
            :aria-label="t('shopping.view.moveItemToPantry')"
          >
            <PackageCheck :size="15" />
            <span class="btn-transfer-label">{{ t('shopping.view.inPantry') }}</span>
          </button>

          <button v-if="!selectionMode" class="btn-delete" @click="deleteItem(it.id)" :title="t('common.delete')" :aria-label="t('shopping.view.removeProduct')">
            <Trash2 :size="16" />
          </button>
        </div>
      </div>

      <!-- Empty State -->
      <div v-if="filteredItems.length === 0" class="empty-state glass-panel">
        <ShoppingCart :size="48" class="text-muted mb-2" />
        <h3>{{ t('shopping.view.noItems') }}</h3>
        <p class="text-dim">
          {{
            filterSupermarket !== 'all'
              ? t('shopping.view.noProductsForStore', { store: filterSupermarket })
              : t('shopping.view.allPurchasedOrEmpty')
          }}
        </p>
      </div>
    </div>

    <section
      v-if="shoppingMode && purchasedItems.length > 0"
      class="shopping-bought-section"
      data-testid="shopping-purchased-section"
      aria-live="polite"
    >
      <div class="shopping-bought-heading">
        <h3>{{ t('shopping.view.boughtProducts') }}</h3>
        <span>{{ purchasedItems.length }}</span>
      </div>
      <div class="items-list shopping-mode-list shopping-bought-list" data-testid="shopping-purchased-list">
        <div
          v-for="it in purchasedItems"
          :key="it.id"
          class="item-card glass-panel completed"
          :data-item-id="it.id"
        >
          <div class="item-left">
            <button
              type="button"
              class="checkbox-btn"
              :aria-pressed="true"
              :aria-label="t('shopping.view.restoreToBuy', { name: it.name })"
              :title="t('shopping.view.restoreToBuy', { name: it.name })"
              data-testid="shopping-item-restore"
              @click.stop="toggleItem(it)"
            >
              <CheckCircle :size="22" class="text-success check-icon" />
            </button>
            <div class="item-info">
              <div class="name-qty-row">
                <span class="item-name">{{ it.name }}</span>
                <span v-if="it.quantity" class="item-qty">{{ it.quantity }}</span>
                <span v-if="it.supermarket" class="supermarket-tag">
                  <Building2 :size="12" />
                  <span>{{ it.supermarket }}</span>
                </span>
              </div>
            </div>
          </div>
          <div class="item-card-actions">
            <button
              class="btn-delete"
              @click="deleteItem(it.id)"
              :title="t('common.delete')"
              :aria-label="t('shopping.view.removeProduct')"
            >
              <Trash2 :size="16" />
            </button>
          </div>
        </div>
      </div>
    </section>

    <HouseholdJsonImportModal
      :is-open="showHouseholdImportModal"
      mode="shopping"
      @close="showHouseholdImportModal = false"
      @import="handleShoppingJsonImport"
    />

    <!-- Transfer to Pantry Modal -->
    <TransferShoppingModal
      :is-open="showTransferModal"
      :shopping-items="itemsToTransfer"
      :existing-pantry-items="pantryStore.items"
      @close="showTransferModal = false"
      @confirm="handleTransferConfirm"
    />

    <!-- Receipt Scanner Modal -->
    <div
      v-if="showReceiptModal"
      class="receipt-modal-backdrop"
      role="dialog"
      aria-modal="true"
      aria-labelledby="receipt-modal-title"
      @click.self="closeReceiptModal"
    >
      <div class="receipt-modal-card glass-panel" @click.stop>
        <header class="receipt-modal-header">
          <div class="modal-header-info">
            <div class="icon-circle-receipt">
              <Receipt :size="22" class="text-primary" />
            </div>
            <div>
              <h2 id="receipt-modal-title" class="receipt-modal-title">{{ t('shopping.view.receiptTitle') }}</h2>
              <p class="receipt-modal-sub">
                {{ t('shopping.view.receiptIntro') }}
              </p>
            </div>
          </div>
          <button class="btn-close-modal" type="button" @click="closeReceiptModal" :aria-label="t('shopping.view.closeScanner')">
            <X :size="20" />
          </button>
        </header>

        <PantryReceiptScannerTab
          :parsed-receipt="pantryStore.parsedReceipt"
          :loading="isParsingReceipt || pantryStore.loading"
          @parse-receipt="handleParseShoppingReceipt"
          @parse-pdf="handleParseShoppingReceiptPDF"
          @parse-image="handleParseShoppingReceiptImage"
          @import-receipt="handleImportShoppingReceipt"
          @clear-parsed="pantryStore.clearParsedReceipt"
        />

        <div v-if="pantryStore.parsedReceipt" class="shopping-receipt-matches">
          <h3>{{ t('shopping.view.compareWithList') }}</h3>
          <p v-if="matchedShoppingItems.length === 0" class="text-dim">
            {{ t('shopping.view.noAutoMatches') }}
          </p>
          <div v-else class="matched-checkboxes">
            <label v-for="match in matchedShoppingItems" :key="match.shoppingItem.id" class="matched-label">
              <input v-model="selectedReceiptMatches[match.shoppingItem.id]" type="checkbox" />
              <span>
                {{ t('shopping.view.markAsBought') }}: <strong>{{ match.shoppingItem.name }}</strong>
                <small>({{ t('shopping.view.recognizedAs', { name: match.receiptName }) }})</small>
              </span>
            </label>
          </div>
        </div>
      </div>
    </div>

    <!-- Toast Notification -->
    <Transition name="toast-slide">
      <div v-if="transferFeedback" class="transfer-feedback-toast glass-panel">
        <div class="toast-left">
          <PackageCheck v-if="transferFeedback.type === 'success'" :size="20" class="text-success" />
          <AlertTriangle v-else :size="20" class="text-danger" />
          <span>{{ transferFeedback.message }}</span>
        </div>
        <div class="toast-right">
          <button class="btn-goto-pantry" @click="router.push('/pantry')">
            {{ t('shopping.view.goToPantry') }}
          </button>
          <button class="btn-toast-close" @click="transferFeedback = null" :aria-label="t('shopping.view.closeNotification')">
            &times;
          </button>
        </div>
      </div>
    </Transition>
  </div>
</template>

<style scoped>
.shopping-view-container {
  display: flex;
  flex-direction: column;
  gap: 20px;
  max-width: 1200px;
  margin: 0 auto;
}

.shopping-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 20px 24px;
  border-radius: 16px;
  background: var(--surface-card, rgba(15, 23, 42, 0.7));
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.12));
}

.header-title-box {
  display: flex;
  align-items: center;
  gap: 16px;
}

.icon-circle {
  width: 48px;
  height: 48px;
  border-radius: 12px;
  background: rgba(16, 185, 129, 0.15);
  display: flex;
  align-items: center;
  justify-content: center;
}

.text-primary {
  color: var(--primary, #10b981);
}

.page-title {
  font-size: 1.4rem;
  font-weight: 700;
  margin: 0;
  color: var(--text-main, #f8fafc);
}

.page-subtitle {
  font-size: 0.85rem;
  color: var(--text-muted, #94a3b8);
  margin: 4px 0 0;
}

.header-actions {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.btn-transfer-pantry {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 16px;
  border-radius: 8px;
  background: rgba(16, 185, 129, 0.15);
  border: 1px solid rgba(16, 185, 129, 0.35);
  color: #10b981;
  font-size: 0.85rem;
  font-weight: 600;
  cursor: pointer;
  transition: all 0.2s ease;
}

.btn-transfer-pantry:hover {
  background: rgba(16, 185, 129, 0.25);
  border-color: #10b981;
  box-shadow: 0 0 12px rgba(16, 185, 129, 0.25);
}

.btn-clear-completed {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 16px;
  border-radius: 8px;
  background: rgba(239, 68, 68, 0.15);
  border: 1px solid rgba(239, 68, 68, 0.3);
  color: #ef4444;
  font-size: 0.85rem;
  font-weight: 600;
  cursor: pointer;
  transition: all 0.2s;
}

.btn-clear-completed:hover {
  background: rgba(239, 68, 68, 0.25);
}

.add-bar-panel {
  padding: 20px;
  border-radius: 16px;
  background: var(--surface-card, rgba(15, 23, 42, 0.7));
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.12));
}

.add-form {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.inputs-row {
  display: flex;
  gap: 12px;
  flex-wrap: wrap;
}

.input-name {
  flex: 2;
  min-width: 200px;
  background: var(--bg-surface, rgba(255, 255, 255, 0.05));
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.15));
  border-radius: 10px;
  padding: 12px 16px;
  color: var(--text-main);
  font-size: 0.95rem;
}

.input-qty {
  flex: 1;
  min-width: 100px;
  background: var(--bg-surface, rgba(255, 255, 255, 0.05));
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.15));
  border-radius: 10px;
  padding: 12px 16px;
  color: var(--text-main);
  font-size: 0.95rem;
}

.supermarket-input-wrap {
  flex: 1.5;
  min-width: 200px;
  position: relative;
  display: flex;
  align-items: center;
}

.store-input-icon {
  position: absolute;
  left: 12px;
  color: var(--text-muted, #94a3b8);
  pointer-events: none;
}

.input-supermarket {
  width: 100%;
  background: var(--bg-surface, rgba(255, 255, 255, 0.05));
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.15));
  border-radius: 10px;
  padding: 12px 16px 12px 38px;
  color: var(--text-main);
  font-size: 0.95rem;
}

.btn-add {
  display: flex;
  align-items: center;
  gap: 8px;
  background: var(--primary, #3b82f6);
  border: none;
  border-radius: 10px;
  padding: 12px 24px;
  color: #fff;
  font-weight: 600;
  cursor: pointer;
  transition: background 0.2s;
  white-space: nowrap;
}

.btn-add:hover {
  background: var(--primary-hover, #2563eb);
}

.supermarket-presets {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.preset-label {
  font-size: 0.75rem;
  color: #94a3b8;
  font-weight: 500;
}

.store-chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 4px 10px;
  border-radius: 16px;
  border: 1px solid rgba(255, 255, 255, 0.1);
  background: rgba(255, 255, 255, 0.04);
  color: #cbd5e1;
  font-size: 0.75rem;
  cursor: pointer;
  transition: all 0.2s;
}

.store-chip:hover {
  background: rgba(255, 255, 255, 0.08);
  border-color: rgba(255, 255, 255, 0.2);
}

.store-chip.active {
  background: rgba(245, 158, 11, 0.2);
  border-color: #f59e0b;
  color: #fbbf24;
  font-weight: 600;
}

.category-pills {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.cat-pill {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 6px 12px;
  border-radius: 20px;
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.12));
  background: transparent;
  color: var(--text-muted, #94a3b8);
  font-size: 0.8rem;
  cursor: pointer;
  transition: all 0.2s;
}

.cat-pill:hover {
  background: rgba(255, 255, 255, 0.05);
}

.cat-pill.active {
  background: rgba(99, 102, 241, 0.2);
  border-color: #818cf8;
  color: #818cf8;
  font-weight: 600;
}

.filters-bar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px;
}

.filter-pills {
  display: flex;
  gap: 8px;
}

.pill-btn {
  padding: 6px 14px;
  border-radius: 8px;
  border: none;
  background: rgba(255, 255, 255, 0.05);
  color: var(--text-muted, #94a3b8);
  font-size: 0.85rem;
  font-weight: 600;
  cursor: pointer;
  transition: all 0.2s;
}

.pill-btn:hover {
  background: rgba(255, 255, 255, 0.08);
}

.pill-btn.active {
  background: var(--primary, #3b82f6);
  color: #fff;
}

.supermarket-filter-bar {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.filter-icon-label {
  display: flex;
  align-items: center;
  gap: 4px;
  font-size: 0.75rem;
  color: #94a3b8;
  margin-right: 4px;
}

.store-filter-chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 4px 10px;
  border-radius: 6px;
  border: 1px solid rgba(255, 255, 255, 0.1);
  background: rgba(255, 255, 255, 0.04);
  color: #94a3b8;
  font-size: 0.75rem;
  cursor: pointer;
  transition: all 0.2s;
}

.store-filter-chip:hover {
  background: rgba(255, 255, 255, 0.08);
  color: #fff;
}

.store-filter-chip.active {
  background: rgba(245, 158, 11, 0.2);
  border-color: #f59e0b;
  color: #fbbf24;
  font-weight: 600;
}

.items-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.item-card {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 14px 18px;
  border-radius: 12px;
  background: var(--surface-card, rgba(15, 23, 42, 0.7));
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.12));
  transition: opacity 0.2s;
}

.item-card:hover {
  border-color: rgba(255, 255, 255, 0.2);
}

.item-card.completed {
  opacity: 0.6;
}

.item-card.completed .item-name {
  text-decoration: line-through;
  color: var(--text-muted, #94a3b8);
}

.item-left {
  display: flex;
  align-items: center;
  gap: 14px;
  flex: 1;
  cursor: pointer;
}

.checkbox-btn {
  background: transparent;
  border: none;
  cursor: pointer;
  padding: 0;
  display: flex;
  align-items: center;
}

.text-success {
  color: #10b981;
}

.text-muted {
  color: #64748b;
}

.item-info {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.name-qty-row {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.item-name {
  font-size: 1rem;
  font-weight: 600;
  color: var(--text-main);
}

.item-qty {
  font-size: 0.85rem;
  color: #818cf8;
  background: rgba(99, 102, 241, 0.15);
  padding: 2px 8px;
  border-radius: 6px;
  font-weight: 600;
}

.supermarket-tag {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 0.75rem;
  color: #fbbf24;
  background: rgba(245, 158, 11, 0.15);
  border: 1px solid rgba(245, 158, 11, 0.3);
  padding: 2px 8px;
  border-radius: 6px;
  font-weight: 600;
  cursor: pointer;
  transition: all 0.2s;
}

.supermarket-tag:hover {
  background: rgba(245, 158, 11, 0.25);
  border-color: #f59e0b;
}

.item-meta {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 0.75rem;
  color: var(--text-muted, #94a3b8);
}

.cat-tag {
  text-transform: capitalize;
  background: rgba(255, 255, 255, 0.08);
  padding: 2px 6px;
  border-radius: 4px;
}

.added-tag {
  display: flex;
  align-items: center;
  gap: 4px;
}

.completed-tag {
  color: #10b981;
  font-weight: 600;
}

.btn-delete {
  background: transparent;
  border: none;
  color: var(--text-muted, #94a3b8);
  cursor: pointer;
  padding: 6px;
  border-radius: 6px;
  transition: color 0.2s;
}

.btn-delete:hover {
  color: #ef4444;
}

.empty-state {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  padding: 48px;
  border-radius: 16px;
  text-align: center;
  background: var(--surface-card, rgba(15, 23, 42, 0.7));
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.12));
}

.text-dim {
  color: #94a3b8;
  font-size: 0.85rem;
}

.mb-2 {
  margin-bottom: 8px;
}

/* Prompt Banner for Completed Items */
.completed-prompt-banner {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 16px;
  padding: 14px 20px;
  border-radius: 12px;
  background: linear-gradient(135deg, rgba(16, 185, 129, 0.12) 0%, rgba(15, 23, 42, 0.7) 100%);
  border: 1px solid rgba(16, 185, 129, 0.3);
  box-shadow: 0 4px 15px rgba(0, 0, 0, 0.2);
}

.prompt-left {
  display: flex;
  align-items: center;
  gap: 14px;
}

.prompt-icon-wrap {
  width: 40px;
  height: 40px;
  border-radius: 10px;
  background: rgba(16, 185, 129, 0.18);
  display: flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}

.prompt-title {
  margin: 0;
  font-size: 0.95rem;
  font-weight: 600;
  color: #f8fafc;
}

.prompt-sub {
  margin: 2px 0 0;
  font-size: 0.8rem;
  color: #94a3b8;
}

.btn-prompt-transfer {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 16px;
  border-radius: 8px;
  background: #10b981;
  border: none;
  color: #0f172a;
  font-size: 0.85rem;
  font-weight: 700;
  cursor: pointer;
  white-space: nowrap;
  transition: all 0.2s;
  min-height: 40px;
}

.btn-prompt-transfer:hover {
  background: #059669;
  box-shadow: 0 0 14px rgba(16, 185, 129, 0.4);
}

/* Item Card Actions */
.item-card-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}

.btn-transfer-single {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 6px 10px;
  border-radius: 6px;
  background: rgba(16, 185, 129, 0.1);
  border: 1px solid rgba(16, 185, 129, 0.25);
  color: #10b981;
  font-size: 0.75rem;
  font-weight: 600;
  cursor: pointer;
  transition: all 0.2s;
  min-height: 32px;
}

.btn-transfer-single:hover {
  background: rgba(16, 185, 129, 0.2);
  border-color: #10b981;
  color: #34d399;
}

@media (max-width: 600px) {
  .btn-transfer-label {
    display: none;
  }
}

/* Toast Notification */
.transfer-feedback-toast {
  position: fixed;
  bottom: 24px;
  right: 24px;
  z-index: 1050;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 12px 18px;
  border-radius: 12px;
  background: rgba(15, 23, 42, 0.95);
  backdrop-filter: blur(12px);
  border: 1px solid rgba(16, 185, 129, 0.4);
  box-shadow: 0 10px 25px -5px rgba(0, 0, 0, 0.6), 0 0 15px rgba(16, 185, 129, 0.2);
  color: #f8fafc;
  max-width: 90vw;
}

.toast-left {
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: 0.88rem;
  font-weight: 500;
}

.toast-right {
  display: flex;
  align-items: center;
  gap: 10px;
}

.btn-goto-pantry {
  background: rgba(16, 185, 129, 0.15);
  border: 1px solid rgba(16, 185, 129, 0.35);
  color: #10b981;
  padding: 5px 10px;
  border-radius: 6px;
  font-size: 0.8rem;
  font-weight: 600;
  cursor: pointer;
  transition: background 0.2s;
  white-space: nowrap;
}

.btn-goto-pantry:hover {
  background: rgba(16, 185, 129, 0.25);
}

.btn-toast-close {
  background: transparent;
  border: none;
  color: #94a3b8;
  font-size: 1.2rem;
  cursor: pointer;
  line-height: 1;
  padding: 0 4px;
}

.btn-toast-close:hover {
  color: #fff;
}

.toast-slide-enter-active,
.toast-slide-leave-active {
  transition: all 0.3s cubic-bezier(0.16, 1, 0.3, 1);
}

.toast-slide-enter-from,
.toast-slide-leave-to {
  opacity: 0;
  transform: translateY(20px) scale(0.95);
}

.btn-scan-receipt {
  display: flex;
  align-items: center;
  gap: 8px;
  background: rgba(14, 165, 233, 0.15);
  color: #38bdf8;
  border: 1px solid rgba(14, 165, 233, 0.35);
  padding: 8px 14px;
  border-radius: 8px;
  font-size: 0.88rem;
  font-weight: 600;
  cursor: pointer;
  transition: all 0.2s ease;
}

.btn-scan-receipt:hover {
  background: rgba(14, 165, 233, 0.25);
  border-color: rgba(14, 165, 233, 0.5);
  transform: translateY(-1px);
}

.receipt-modal-backdrop {
  position: fixed;
  inset: 0;
  background: rgba(0, 0, 0, 0.7);
  backdrop-filter: blur(8px);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: 1000;
  padding: 20px;
}

.receipt-modal-card {
  width: 100%;
  max-width: 940px;
  max-height: 85vh;
  overflow-y: auto;
  border-radius: 16px;
  background: var(--surface-card, #0f172a);
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.12));
  padding: 24px;
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.receipt-modal-header {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
}

.modal-header-info {
  display: flex;
  align-items: center;
  gap: 14px;
}

.icon-circle-receipt {
  width: 44px;
  height: 44px;
  border-radius: 12px;
  background: rgba(14, 165, 233, 0.15);
  display: flex;
  align-items: center;
  justify-content: center;
}

.receipt-modal-title {
  font-size: 1.25rem;
  font-weight: 700;
  margin: 0;
  color: #f8fafc;
}

.receipt-modal-sub {
  font-size: 0.85rem;
  color: #94a3b8;
  margin: 4px 0 0;
}

.btn-close-modal {
  background: transparent;
  border: none;
  color: #94a3b8;
  cursor: pointer;
  padding: 4px;
  border-radius: 6px;
  transition: color 0.2s;
}

.btn-close-modal:hover {
  color: #fff;
}

.receipt-modal-body {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.samples-row {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.samples-label {
  font-size: 0.8rem;
  color: #94a3b8;
}

.chip-sample {
  background: rgba(255, 255, 255, 0.06);
  border: 1px solid rgba(255, 255, 255, 0.12);
  color: #cbd5e1;
  padding: 4px 10px;
  border-radius: 20px;
  font-size: 0.78rem;
  cursor: pointer;
  transition: background 0.2s;
}

.chip-sample:hover {
  background: rgba(255, 255, 255, 0.12);
  color: #fff;
}

.chip-clear {
  background: transparent;
  border: 1px solid rgba(239, 68, 68, 0.3);
  color: #f87171;
  padding: 4px 10px;
  border-radius: 20px;
  font-size: 0.78rem;
  cursor: pointer;
}

.receipt-textarea {
  width: 100%;
  background: rgba(0, 0, 0, 0.25);
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.12));
  border-radius: 10px;
  padding: 12px;
  color: #f8fafc;
  font-family: monospace;
  font-size: 0.85rem;
  resize: vertical;
}

.btn-run-parse {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  background: var(--primary, #10b981);
  color: #000;
  font-weight: 600;
  border: none;
  padding: 10px 18px;
  border-radius: 8px;
  cursor: pointer;
  transition: opacity 0.2s;
}

.btn-run-parse:disabled {
  opacity: 0.4;
  cursor: not-allowed;
}

.parsed-results-panel {
  display: flex;
  flex-direction: column;
  gap: 14px;
  background: rgba(255, 255, 255, 0.03);
  border: 1px solid rgba(255, 255, 255, 0.08);
  border-radius: 12px;
  padding: 16px;
}

.parsed-meta-bar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding-bottom: 10px;
  border-bottom: 1px solid rgba(255, 255, 255, 0.08);
}

.meta-store-name {
  font-weight: 700;
  color: #f8fafc;
  margin-right: 12px;
}

.meta-date {
  font-size: 0.85rem;
  color: #94a3b8;
}

.meta-total {
  font-size: 0.95rem;
  color: var(--primary, #10b981);
}

.matches-title {
  font-size: 0.95rem;
  font-weight: 600;
  color: #e2e8f0;
  margin: 0 0 10px;
}

.parsed-items-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
  max-height: 180px;
  overflow-y: auto;
}

.parsed-item-card {
  display: flex;
  justify-content: space-between;
  align-items: center;
  background: rgba(0, 0, 0, 0.2);
  padding: 8px 12px;
  border-radius: 6px;
  font-size: 0.85rem;
}

.parsed-item-name {
  font-weight: 500;
  color: #f8fafc;
  margin-right: 8px;
}

.parsed-item-qty {
  font-size: 0.78rem;
  color: #94a3b8;
}

.parsed-item-price {
  font-weight: 600;
  color: #cbd5e1;
}

.matched-box {
  margin-top: 12px;
  background: rgba(16, 185, 129, 0.08);
  border: 1px solid rgba(16, 185, 129, 0.25);
  border-radius: 8px;
  padding: 12px;
}

.matched-box-title {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 0.88rem;
  font-weight: 600;
  color: #10b981;
  margin: 0 0 8px;
}

.matched-checkboxes {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.matched-label {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 0.85rem;
  color: #f1f5f9;
  cursor: pointer;
}

.import-options-row {
  margin-top: 6px;
}

.checkbox-option {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 0.85rem;
  color: #94a3b8;
  cursor: pointer;
}

.modal-footer-actions {
  display: flex;
  justify-content: flex-end;
  gap: 12px;
  margin-top: 10px;
}

.btn-cancel-modal {
  background: transparent;
  border: 1px solid rgba(255, 255, 255, 0.2);
  color: #cbd5e1;
  padding: 8px 14px;
  border-radius: 8px;
  font-weight: 500;
  cursor: pointer;
}

.btn-apply-receipt {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  background: var(--primary, #10b981);
  color: #000;
  font-weight: 600;
  border: none;
  padding: 8px 16px;
  border-radius: 8px;
  cursor: pointer;
}

.shopping-receipt-matches {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 14px;
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.12));
  border-radius: 12px;
  background: rgba(255, 255, 255, 0.025);
}

.shopping-receipt-matches h3 {
  font-size: 0.95rem;
  margin: 0;
}

.shopping-receipt-matches .matched-label small {
  display: block;
  color: var(--text-muted, #94a3b8);
  margin-top: 2px;
}

@media (max-width: 768px) {
  .shopping-header {
    align-items: flex-start;
    flex-direction: column;
    gap: 16px;
    padding: 16px;
  }

  .header-title-box {
    min-width: 0;
    width: 100%;
    align-items: flex-start;
  }

  .header-title-box > div:last-child {
    min-width: 0;
  }

  .page-title,
  .page-subtitle {
    overflow-wrap: anywhere;
  }

  .header-actions {
    width: 100%;
    align-items: stretch;
  }

  .header-actions > button {
    flex: 1 1 180px;
    justify-content: center;
    min-height: 44px;
  }

  .add-bar-panel { padding: 14px; }

  .inputs-row {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(0, 0.65fr);
  }

  .inputs-row > *,
  .input-name,
  .input-qty,
  .input-supermarket {
    min-width: 0;
    width: 100%;
  }

  .supermarket-input-wrap {
    min-width: 0;
    grid-column: 1 / -1;
  }

  .btn-add { min-height: 44px; justify-content: center; }

  .filters-bar {
    align-items: stretch;
    flex-direction: column;
  }

  .filter-pills {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    width: 100%;
  }

  .pill-btn {
    min-width: 0;
    padding: 8px 6px;
    overflow-wrap: anywhere;
  }

  .supermarket-filter-bar { min-width: 0; }

  .completed-prompt-banner {
    align-items: stretch;
    flex-direction: column;
    padding: 14px;
  }

  .prompt-left { align-items: flex-start; }
  .btn-prompt-transfer { width: 100%; justify-content: center; min-height: 44px; }

  .item-card { align-items: flex-start; gap: 12px; padding: 12px; }
  .item-left { min-width: 0; align-items: flex-start; gap: 10px; }
  .item-info { min-width: 0; }
  .item-name { overflow-wrap: anywhere; }
  .item-card-actions { flex-shrink: 0; }

  .receipt-modal-backdrop {
    align-items: flex-start;
    padding: max(8px, env(safe-area-inset-top)) 8px max(8px, env(safe-area-inset-bottom));
    overflow-y: auto;
  }

  .receipt-modal-card {
    width: 100%;
    max-width: none;
    max-height: none;
    min-height: 0;
    padding: 14px;
    gap: 14px;
    margin: auto 0;
  }

  .receipt-modal-header,
  .modal-header-info { min-width: 0; }

  .modal-header-info { align-items: flex-start; gap: 10px; }
  .receipt-modal-title { font-size: 1.05rem; overflow-wrap: anywhere; }
  .receipt-modal-sub { line-height: 1.4; }

  .transfer-feedback-toast {
    left: 8px;
    right: 8px;
    bottom: max(8px, env(safe-area-inset-bottom));
    max-width: none;
    flex-wrap: wrap;
    gap: 10px;
    padding: 12px;
  }

  .toast-left { min-width: 0; flex: 1 1 100%; }
  .toast-right { width: 100%; justify-content: flex-end; }
}

@media (max-width: 420px) {
  .shopping-view-container { gap: 14px; }
  .icon-circle { width: 40px; height: 40px; flex: 0 0 40px; }
  .page-title { font-size: 1.15rem; line-height: 1.25; }
  .page-subtitle { font-size: 0.8rem; }
  .header-actions > button { flex-basis: 100%; }
  .filter-pills { grid-template-columns: 1fr; }
  .item-card { flex-wrap: wrap; }
  .item-left { flex: 1 1 100%; }
  .item-card-actions { width: 100%; justify-content: flex-end; }
  .empty-state { padding: 28px 16px; }
}


/* In-store checklist and bulk editing controls. */
.btn-shopping-action {
  min-height: 40px;
  padding: 8px 13px;
  border: 1px solid var(--border-color, rgba(255,255,255,.16));
  border-radius: 9px;
  background: var(--surface-card, rgba(15,23,42,.7));
  color: var(--text-main, #f8fafc);
  font-size: .84rem;
  font-weight: 650;
  cursor: pointer;
}
.btn-shopping-action[aria-pressed="true"] {
  border-color: var(--primary, #10b981);
  background: rgba(16,185,129,.14);
}
.shopping-mode-progress {
  display: grid;
  gap: 10px;
  padding: 14px 18px;
  border: 1px solid var(--border-color, rgba(255,255,255,.12));
  border-radius: 13px;
}
.shopping-progress-copy {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  color: var(--text-main, #f8fafc);
  font-size: .9rem;
}
.shopping-progress-copy span {
  color: var(--text-muted, #94a3b8);
  font-size: .8rem;
}
.shopping-progress-track {
  height: 8px;
  overflow: hidden;
  border-radius: 999px;
  background: var(--surface-hover, rgba(148,163,184,.18));
}
.shopping-progress-track span {
  display: block;
  height: 100%;
  border-radius: inherit;
  background: var(--color-success, #10b981);
  transition: width .2s ease;
}
.print-only-heading, .print-only-items { display: none; }
.print-only-items { list-style: none; margin: 0; padding: 0; }
.bulk-actions-panel {
  display: grid;
  gap: 12px;
  padding: 14px;
  border: 1px solid var(--border-color, rgba(255,255,255,.12));
  border-radius: 13px;
}
.bulk-selection-heading,
.bulk-order-actions,
.bulk-store-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}
.bulk-selection-heading {
  justify-content: space-between;
  color: var(--text-main, #f8fafc);
}
.bulk-selection-heading button,
.bulk-order-actions button,
.bulk-store-actions button {
  min-height: 36px;
  padding: 6px 10px;
  border: 1px solid var(--border-color, rgba(255,255,255,.16));
  border-radius: 8px;
  background: var(--surface-card, rgba(15,23,42,.7));
  color: var(--text-main, #f8fafc);
  cursor: pointer;
}
.bulk-store-actions input {
  flex: 1 1 190px;
  min-width: 0;
  min-height: 38px;
  padding: 7px 10px;
  border: 1px solid var(--border-color, rgba(255,255,255,.16));
  border-radius: 8px;
  background: var(--surface-card, rgba(15,23,42,.7));
  color: var(--text-main, #f8fafc);
}
.bulk-actions-panel button:disabled {
  opacity: .42;
  cursor: not-allowed;
}
.bulk-actions-panel .bulk-delete-button {
  justify-self: start;
  display: inline-flex;
  align-items: center;
  gap: 7px;
  min-height: 38px;
  padding: 7px 12px;
  border: 1px solid rgba(239,68,68,.4);
  border-radius: 8px;
  background: rgba(239,68,68,.1);
  color: var(--color-danger, #ef4444);
  cursor: pointer;
}
.item-selection-checkbox {
  width: 21px;
  height: 21px;
  flex: 0 0 21px;
  margin: 0 10px 0 2px;
  accent-color: var(--primary, #10b981);
  cursor: pointer;
}
.item-card.selected { border-color: var(--primary, #10b981); }
.shopping-mode-list .item-card { padding: 18px 20px; }
.shopping-mode-list .item-name { font-size: 1.08rem; font-weight: 750; }
.shopping-mode-list .item-qty { font-size: .98rem; }
.shopping-mode-list .checkbox-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 44px;
  height: 44px;
  flex: 0 0 44px;
}
.shopping-mode-list .checkbox-btn svg { width: 28px; height: 28px; }
.shopping-mode-list .item-meta .added-tag { display: none; }

@media (max-width: 560px) {
  .shopping-mode-active .shopping-header {
    align-items: flex-start;
    flex-direction: column;
    gap: 12px;
  }
  .shopping-mode-active .header-actions { width: 100%; }
  .shopping-mode-active .header-actions button {
    flex: 1 1 auto;
    justify-content: center;
  }
  .bulk-order-actions button { flex: 1 1 calc(50% - 8px); }
  .bulk-store-actions { align-items: stretch; }
  .bulk-store-actions input { flex-basis: 100%; }
  .bulk-store-actions button { flex: 1 1 auto; }
}


/* Compact in-store rows on phones: keep more products visible and reserve
   the top-right corner of each card for the delete control. */
@media (max-width: 560px) {
  .shopping-mode-list {
    gap: 6px;
  }

  .shopping-mode-list .item-card {
    position: relative;
    flex-wrap: nowrap;
    align-items: center;
    gap: 7px;
    min-height: 52px;
    padding: 6px 46px 6px 8px;
    border-radius: 10px;
  }

  .shopping-mode-list .item-left {
    flex: 1 1 auto;
    min-width: 0;
    align-items: center;
    gap: 8px;
  }

  .shopping-mode-list .checkbox-btn {
    width: 36px;
    height: 36px;
    flex: 0 0 36px;
  }

  .shopping-mode-list .checkbox-btn svg {
    width: 23px;
    height: 23px;
  }

  .shopping-mode-list .item-info {
    flex: 1 1 auto;
    min-width: 0;
    gap: 0;
  }

  .shopping-mode-list .name-qty-row {
    min-width: 0;
    flex-wrap: wrap;
    gap: 5px 6px;
  }

  .shopping-mode-list .item-name {
    flex: 1 1 100%;
    min-width: 0;
    overflow: visible;
    overflow-wrap: anywhere;
    font-size: .92rem;
    line-height: 1.25;
    text-overflow: clip;
    white-space: normal;
  }

  .shopping-mode-list .item-qty {
    flex: 0 1 auto;
    max-width: 100%;
    padding: 2px 6px;
    font-size: .76rem;
    line-height: 1.25;
    overflow-wrap: anywhere;
    white-space: normal;
  }

  .shopping-mode-list .supermarket-tag {
    flex: 0 1 auto;
    max-width: 92px;
    min-width: 0;
    overflow: hidden;
    padding: 2px 5px;
    font-size: .68rem;
    white-space: nowrap;
  }

  .shopping-mode-list .supermarket-tag span {
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .shopping-mode-list .item-meta {
    display: none;
  }

  .shopping-bought-section {
    display: grid;
    gap: 7px;
    margin-top: 4px;
  }

  .shopping-bought-heading {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    padding: 2px 2px 0;
    color: var(--text-main, #f8fafc);
  }

  .shopping-bought-heading h3 {
    margin: 0;
    font-size: .9rem;
    font-weight: 700;
  }

  .shopping-bought-heading span {
    min-width: 26px;
    padding: 2px 7px;
    border-radius: 999px;
    background: var(--surface-hover, rgba(148,163,184,.18));
    color: var(--text-muted, #94a3b8);
    font-size: .75rem;
    text-align: center;
  }

  .shopping-bought-list .item-card {
    opacity: .9;
  }

  .shopping-bought-list .item-name {
    text-decoration: none;
    color: var(--text-main, #f8fafc);
  }

  .shopping-mode-list .item-card-actions {
    position: absolute;
    top: 5px;
    right: 4px;
    width: auto;
    flex: 0 0 auto;
    justify-content: center;
  }

  .shopping-mode-list .btn-delete {
    display: inline-grid;
    place-items: center;
    width: 38px;
    height: 38px;
    padding: 0;
  }
}


@media print {
  @page { margin: 14mm; }
  :global(body) {
    background: #fff !important;
    color: #111 !important;
  }
  :global(body *) {
    visibility: hidden !important;
  }
  .shopping-view-container,
  .shopping-view-container * {
    visibility: visible !important;
  }
  .shopping-view-container {
    position: absolute !important;
    inset: 0 !important;
    display: block !important;
    width: 100% !important;
    max-width: none !important;
    margin: 0 !important;
    color: #111 !important;
  }
  .shopping-view-container > :not(.print-only-heading):not(.print-only-items) {
    display: none !important;
  }
  .print-only-heading {
    display: block !important;
    margin-bottom: 16px;
  }
  .print-only-heading h1 {
    margin: 0 0 4px;
    font-size: 20pt;
    color: #111 !important;
  }
  .print-only-heading p {
    margin: 0;
    color: #555 !important;
    font-size: 9pt;
  }
  .print-only-items {
    display: block !important;
    width: 100% !important;
    font-size: 10pt;
  }
  .print-only-items .print-item {
    display: grid !important;
    grid-template-columns: 14px minmax(0, 1fr) auto auto auto;
    align-items: baseline;
    gap: 7px;
    min-height: 0;
    margin: 0;
    padding: 4px 0;
    border-bottom: 1px solid #e5e5e5;
    color: #111 !important;
    break-inside: avoid;
  }
  .print-item-check { font-size: 11pt; }
  .print-item-name { overflow-wrap: anywhere; }
  .print-item-quantity, .print-item-store, .print-item-status {
    color: #444 !important;
    font-size: 9pt;
  }
  .items-list {
    display: block !important;
    gap: 0 !important;
  }
  .items-list .item-card {
    display: flex !important;
    align-items: center !important;
    gap: 5px !important;
    min-height: 0 !important;
    margin: 0 !important;
    padding: 2px 0 !important;
    border: 0 !important;
    border-bottom: 1px solid #e5e5e5 !important;
    border-radius: 0 !important;
    background: transparent !important;
    box-shadow: none !important;
    color: #111 !important;
    line-height: 1.15 !important;
    break-inside: avoid;
  }
  .items-list .item-card.completed { opacity: .85; }
  .items-list .item-left {
    display: flex !important;
    flex: 1 1 auto !important;
    min-width: 0 !important;
    align-items: center !important;
    gap: 6px !important;
    cursor: default !important;
  }
  .items-list .checkbox-btn {
    width: 12px !important;
    height: 12px !important;
    flex: 0 0 12px !important;
  }
  .items-list .checkbox-btn svg { width: 11px !important; height: 11px !important; }
  .items-list .item-info {
    display: flex !important;
    flex-direction: row !important;
    align-items: baseline !important;
    min-width: 0 !important;
    gap: 6px !important;
  }
  .items-list .name-qty-row {
    display: flex !important;
    flex-wrap: wrap !important;
    align-items: baseline !important;
    gap: 2px 7px !important;
  }
  .items-list .item-name {
    color: #111 !important;
    font-size: 9pt !important;
    font-weight: 600 !important;
    line-height: 1.15 !important;
  }
  .items-list .item-qty {
    padding: 0 !important;
    background: transparent !important;
    color: #333 !important;
    font-size: 8pt !important;
    font-weight: 400 !important;
    line-height: 1.15 !important;
  }
  .items-list .item-meta { display: none !important; }
  .items-list .supermarket-tag {
    padding: 0 !important;
    border: 0 !important;
    background: transparent !important;
    color: #555 !important;
    font-size: 7pt !important;
  }
  .items-list .item-card-actions,
  .items-list .item-selection-checkbox { display: none !important; }
}
</style>
