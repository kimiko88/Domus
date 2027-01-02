import { defineStore } from 'pinia'
import i18n from '../locales'
import { ref, computed } from 'vue'
import { apiClient } from '../api/client'
import type {
  PantryItem,
  PantryCategory,
  PantryLocation,
  Recipe,
  RecipeCategory,
  CookableRecipeResult,
  MealPlan,
  Receipt,
  ReceiptImportResult,
  PaginatedResponse
} from '../api/types'

export const usePantryStore = defineStore('pantry', () => {
  const items = ref<PantryItem[]>([])
  const expiringItems = ref<PantryItem[]>([])
  const lowStockItems = ref<PantryItem[]>([])
  const recipes = ref<Recipe[]>([])
  const cookableRecipes = ref<CookableRecipeResult[]>([])
  const mealPlans = ref<MealPlan[]>([])
  const parsedReceipt = ref<Receipt | null>(null)
  const receiptHistory = ref<Receipt[]>([])
  const itemsTotal = ref(0)
  // Unfiltered pantry catalogue size for the main KPI; itemsTotal remains
  // aware of the current search/category/location filters.
  const inventoryCatalogTotal = ref<number | null>(null)
  const itemsPage = ref(1)
  const itemsPageSize = ref(25)
  const recipesTotal = ref(0)
  // Unfiltered catalogue size for navigation badges; recipesTotal remains filter-aware.
  const recipesCatalogTotal = ref(0)
  const recipesCatalogCountLoading = ref(false)
  // Full server-side count; null means the initial aggregate has not loaded yet.
  const cookableRecipesTotal = ref<number | null>(null)
  let cookableRecipeCountRequest = 0
  const recipesPage = ref(1)
  const recipesPageSize = ref(25)
  const recipesTotalPages = ref(0)
  let currentRecipeQuery: {
    category?: string
    search?: string
    excludeAllergens?: string[]
    ids?: string[]
    onlyCookable?: boolean
    page?: number
    pageSize?: number
  } = {}

  const selectedCategory = ref<PantryCategory | 'all'>('all')
  const selectedLocation = ref<PantryLocation | 'all'>('all')
  const selectedRecipeCategory = ref<RecipeCategory | 'all'>('all')

  const loading = ref(false)
  const error = ref<string | null>(null)

  // Keep the same idempotency key after a timeout/error so a retry of the
  // same receipt cannot create a second finance expense or add stock twice.
  let pendingReceiptImportKey: string | null = null
  let pendingReceiptImportSignature = ''

  function createReceiptImportKey(): string {
    if (typeof globalThis.crypto?.randomUUID === 'function') {
      return globalThis.crypto.randomUUID()
    }
    const bytes = new Uint8Array(16)
    globalThis.crypto.getRandomValues(bytes)
    return Array.from(bytes, value => value.toString(16).padStart(2, '0')).join('')
  }

  // --- COMPUTED ---

  const totalItemsCount = computed(() => inventoryCatalogTotal.value ?? itemsTotal.value)
  const lowStockCount = computed(() => lowStockItems.value.length)
  const expiringCount = computed(() => expiringItems.value.length)
  const cookableCount = computed(() => cookableRecipesTotal.value ?? cookableRecipes.value.filter((c) => c.is_cookable).length)

  const filteredItems = computed(() => {
    return items.value.filter((it) => {
      if (selectedCategory.value !== 'all' && it.category !== selectedCategory.value) {
        return false
      }
      if (selectedLocation.value !== 'all' && it.location !== selectedLocation.value) {
        return false
      }
      return true
    })
  })

  const filteredRecipes = computed(() => {
    if (selectedRecipeCategory.value === 'all') {
      return recipes.value
    }
    return recipes.value.filter((r) => r.category === selectedRecipeCategory.value)
  })

  const mealPlansByDate = computed(() => {
    const map = new Map<string, MealPlan[]>()
    for (const plan of mealPlans.value) {
      const arr = map.get(plan.plan_date) ?? []
      arr.push(plan)
      map.set(plan.plan_date, arr)
    }
    return map
  })

  // --- PANTRY ACTIONS ---

  async function fetchPantryItems(
    category?: string,
    location?: string,
    options: { search?: string; page?: number; pageSize?: number } = {}
  ): Promise<PantryItem[]> {
    try {
      loading.value = true
      error.value = null
      const page = Math.max(1, options.page ?? itemsPage.value)
      const pageSize = [10, 25, 100].includes(options.pageSize ?? itemsPageSize.value)
        ? (options.pageSize ?? itemsPageSize.value)
        : 25
      const params: Record<string, string | number> = { page, page_size: pageSize }
      if (category && category !== 'all') params.category = category
      if (location && location !== 'all') params.location = location
      if (options.search?.trim()) params.q = options.search.trim()

      const response = await apiClient.get<PaginatedResponse<PantryItem>>('/api/v1/pantry/items', params)
      items.value = response?.items ?? []
      itemsTotal.value = response?.total ?? items.value.length
      const isUnfilteredCatalogueRequest =
        (!category || category === 'all') &&
        (!location || location === 'all') &&
        !options.search?.trim()
      if (isUnfilteredCatalogueRequest) {
        inventoryCatalogTotal.value = itemsTotal.value
      }
      itemsPage.value = response?.page ?? page
      itemsPageSize.value = response?.page_size ?? pageSize
      return items.value
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.loadFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  // Explicit bulk workflows (e.g. moving completed shopping items into stock)
  // can request the complete inventory. Ordinary page entry never calls this.
  async function fetchAllPantryItems(): Promise<PantryItem[]> {
    try {
      loading.value = true
      error.value = null
      const allItems: PantryItem[] = []
      let total = 0
      let page = 1
      do {
        const response = await apiClient.get<PaginatedResponse<PantryItem>>('/api/v1/pantry/items', {
          page,
          page_size: 100
        })
        const received = response.items ?? []
        allItems.push(...received)
        total = response.total ?? allItems.length
        if (received.length === 0) break
        page += 1
      } while (allItems.length < total)
      items.value = allItems
      itemsTotal.value = total
      inventoryCatalogTotal.value = total
      itemsPage.value = 1
      itemsPageSize.value = 100
      return items.value
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.loadFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  async function fetchExpiringItems(days: number = 3): Promise<PantryItem[]> {
    try {
      const data = await apiClient.get<PantryItem[]>('/api/v1/pantry/expiring', { days })
      expiringItems.value = data ?? []
      return expiringItems.value
    } catch (err: any) {
      console.warn('Errore nel caricamento alimenti in scadenza', err)
      return []
    }
  }

  async function fetchLowStockItems(): Promise<PantryItem[]> {
    try {
      const data = await apiClient.get<PantryItem[]>('/api/v1/pantry/low-stock')
      lowStockItems.value = data ?? []
      return lowStockItems.value
    } catch (err: any) {
      console.warn('Errore nel caricamento scorte basse', err)
      return []
    }
  }

  async function createPantryItem(item: Partial<PantryItem>): Promise<PantryItem> {
    try {
      loading.value = true
      error.value = null
      const created = await apiClient.post<PantryItem>('/api/v1/pantry/items', item)
      items.value.unshift(created)
      itemsTotal.value += 1
      if (inventoryCatalogTotal.value !== null) inventoryCatalogTotal.value += 1
      if (created.quantity <= created.min_threshold) {
        lowStockItems.value.unshift(created)
      }
      return created
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.createFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  async function updatePantryItem(id: string, item: Partial<PantryItem>): Promise<PantryItem> {
    try {
      loading.value = true
      error.value = null
      const current = items.value.find((entry) => entry.id === id)
      if (!current) throw new Error(i18n.global.t('common.errors.notFound'))
      const payload = { ...current, ...item }
      const updated = await apiClient.put<PantryItem>(`/api/v1/pantry/items/${id}`, payload)
      const idx = items.value.findIndex((i) => i.id === id)
      if (idx !== -1) items.value[idx] = updated

      // Update low stock list
      const lowIdx = lowStockItems.value.findIndex((i) => i.id === id)
      if (updated.quantity <= updated.min_threshold) {
        if (lowIdx === -1) lowStockItems.value.push(updated)
        else lowStockItems.value[lowIdx] = updated
      } else if (lowIdx !== -1) {
        lowStockItems.value.splice(lowIdx, 1)
      }

      return updated
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.updateFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  async function deletePantryItem(id: string): Promise<void> {
    try {
      loading.value = true
      error.value = null
      await apiClient.delete(`/api/v1/pantry/items/${id}`)
      items.value = items.value.filter((i) => i.id !== id)
      itemsTotal.value = Math.max(0, itemsTotal.value - 1)
      if (inventoryCatalogTotal.value !== null) inventoryCatalogTotal.value = Math.max(0, inventoryCatalogTotal.value - 1)
      lowStockItems.value = lowStockItems.value.filter((i) => i.id !== id)
      expiringItems.value = expiringItems.value.filter((i) => i.id !== id)
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.deleteFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  async function adjustQuantity(id: string, delta: number): Promise<PantryItem> {
    try {
      const updated = await apiClient.post<PantryItem>(`/api/v1/pantry/items/${id}/adjust`, { delta })
      const idx = items.value.findIndex((i) => i.id === id)
      if (idx !== -1) items.value[idx] = updated

      const lowIdx = lowStockItems.value.findIndex((i) => i.id === id)
      if (updated.quantity <= updated.min_threshold) {
        if (lowIdx === -1) lowStockItems.value.push(updated)
        else lowStockItems.value[lowIdx] = updated
      } else if (lowIdx !== -1) {
        lowStockItems.value.splice(lowIdx, 1)
      }

      return updated
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.updateFailed')
      throw err
    }
  }

  // --- RECIPE ACTIONS ---

  let recipeCountRequest = 0

  async function fetchRecipeCount(): Promise<number> {
    const requestId = ++recipeCountRequest
    recipesCatalogCountLoading.value = true
    try {
      const response = await apiClient.get<PaginatedResponse<Recipe> | Recipe[]>(
        '/api/v1/recipes',
        { page: 1, page_size: 100 }
      )
      let count: number
      if (Array.isArray(response)) {
        count = response.length
      } else if (typeof response?.total === 'number' && Number.isFinite(response.total)) {
        count = response.total
      } else {
        // Compatibility fallback for deployments whose paginated envelope omits total.
        const collected = new Set((response?.items ?? []).map(recipe => recipe.id))
        let page = 2
        let received = response?.items?.length ?? 0
        while (received === 100) {
          const next = await apiClient.get<PaginatedResponse<Recipe> | Recipe[]>(
            '/api/v1/recipes',
            { page, page_size: 100 }
          )
          const nextItems = Array.isArray(next) ? next : (next?.items ?? [])
          nextItems.forEach(recipe => collected.add(recipe.id))
          if (Array.isArray(next) || nextItems.length === 0) break
          received = nextItems.length
          page += 1
        }
        count = collected.size
      }
      if (requestId === recipeCountRequest) {
        recipesCatalogTotal.value = Math.max(0, Number(count) || 0)
      }
      return recipesCatalogTotal.value
    } catch (err) {
      // The badge is informational; a count failure must not block pantry use.
      console.warn('Errore nel caricamento del totale ricette', err)
      return recipesCatalogTotal.value
    } finally {
      if (requestId === recipeCountRequest) recipesCatalogCountLoading.value = false
    }
  }

  async function fetchCookableRecipeCount(): Promise<number> {
    const requestId = ++cookableRecipeCountRequest
    try {
      const response = await apiClient.get<PaginatedResponse<Recipe> | Recipe[]>(
        '/api/v1/recipes',
        { page: 1, page_size: 10, cookable: true }
      )
      const count = Array.isArray(response)
        ? response.length
        : (response?.total ?? response?.items?.length ?? 0)
      if (requestId === cookableRecipeCountRequest) {
        cookableRecipesTotal.value = Math.max(0, Number(count) || 0)
      }
      return cookableCount.value
    } catch (err) {
      console.warn('Errore nel caricamento del totale ricette cucinabili', err)
      return cookableCount.value
    }
  }

  async function fetchRecipes(options: string | {
    category?: string
    search?: string
    excludeAllergens?: string[]
    ids?: string[]
    onlyCookable?: boolean
    page?: number
    pageSize?: number
  } = {}): Promise<Recipe[]> {
    try {
      loading.value = true
      error.value = null
      const query = typeof options === 'string' ? { category: options } : options
      currentRecipeQuery = { ...currentRecipeQuery, ...query }
      const page = Math.max(1, query.page ?? recipesPage.value)
      const pageSize = [10, 25, 100].includes(query.pageSize ?? recipesPageSize.value)
        ? (query.pageSize ?? recipesPageSize.value)
        : 25
      const params: Record<string, string | number> = { page, page_size: pageSize }
      if (query.category && query.category !== 'all') params.category = query.category
      if (query.search?.trim()) params.q = query.search.trim()
      if (query.excludeAllergens?.length) params.exclude_allergen = query.excludeAllergens.join(',')
      if (query.ids) params.ids = query.ids.join(',')
      if (query.onlyCookable) params.cookable = 'true'

      const response = await apiClient.get<PaginatedResponse<Recipe>>('/api/v1/recipes', params)
      recipes.value = response?.items ?? []
      recipesTotal.value = response?.total ?? recipes.value.length
      recipesPage.value = response?.page ?? page
      recipesPageSize.value = response?.page_size ?? pageSize
      recipesTotalPages.value = response?.total_pages ?? Math.ceil(recipesTotal.value / recipesPageSize.value)
      return recipes.value
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.loadFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  async function fetchCookableRecipes(recipeIds?: string[]): Promise<CookableRecipeResult[]> {
    try {
      if (recipeIds && recipeIds.length === 0) {
        cookableRecipes.value = []
        return cookableRecipes.value
      }
      const params: Record<string, string> = {}
      if (recipeIds) params.ids = recipeIds.join(',')
      const data = await apiClient.get<CookableRecipeResult[]>('/api/v1/recipes/cookable', params)
      cookableRecipes.value = data ?? []
      return cookableRecipes.value
    } catch (err: any) {
      console.warn('Errore nel calcolo ricette cucinabili', err)
      return []
    }
  }

  async function refreshCurrentPageCookable(): Promise<CookableRecipeResult[]> {
    return fetchCookableRecipes(recipes.value.map(recipe => recipe.id))
  }

  async function refreshRecipePageAfterMutation(): Promise<void> {
    const lastPage = Math.max(1, Math.ceil(recipesTotal.value / recipesPageSize.value))
    const page = Math.min(recipesPage.value, lastPage)
    await Promise.all([
      fetchRecipes({ ...currentRecipeQuery, page, pageSize: recipesPageSize.value }),
      fetchRecipeCount(),
      fetchCookableRecipeCount()
    ])
    await refreshCurrentPageCookable()
  }

  async function createRecipe(recipe: Partial<Recipe>): Promise<Recipe> {
    try {
      loading.value = true
      error.value = null
      const created = await apiClient.post<Recipe>('/api/v1/recipes', recipe)
      await refreshRecipePageAfterMutation()
      return created
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.createFailed')
      throw err
    } finally {
      loading.value = false
    }
  }


  async function createRecipesBulk(drafts: Partial<Recipe>[]): Promise<{ created: Recipe[]; failedTitle?: string }> {
    const created: Recipe[] = []
    let failedTitle: string | undefined
    loading.value = true
    error.value = null
    try {
      for (const draft of drafts) {
        try {
          const recipe = await apiClient.post<Recipe>('/api/v1/recipes', draft)
          created.push(recipe)
        } catch {
          failedTitle = draft.title || i18n.global.t('pantry.view.recipeImport.unknownRecipe')
          error.value = i18n.global.t('common.errors.createFailed')
          break
        }
      }

      // Reconcile only the selected page. Never re-read the complete recipe catalogue.
      await refreshRecipePageAfterMutation()
      return { created, failedTitle }
    } finally {
      loading.value = false
    }
  }

  async function updateRecipe(id: string, recipe: Partial<Recipe>): Promise<Recipe> {
    try {
      loading.value = true
      error.value = null
      const updated = await apiClient.put<Recipe>(`/api/v1/recipes/${id}`, recipe)
      await refreshRecipePageAfterMutation()
      return updated
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.updateFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  async function deleteRecipesBulk(ids: string[]): Promise<{ deletedCount: number; failedIds: string[] }> {
    const uniqueIds = [...new Set(ids.filter(Boolean))]
    const failedIds: string[] = []
    let deletedCount = 0
    loading.value = true
    error.value = null
    try {
      for (const id of uniqueIds) {
        try {
          await apiClient.delete(`/api/v1/recipes/${id}`)
          recipes.value = recipes.value.filter((recipe) => recipe.id !== id)
          cookableRecipes.value = cookableRecipes.value.filter((result) => result.recipe.id !== id)
          deletedCount += 1
        } catch {
          failedIds.push(id)
        }
      }
      recipesTotal.value = Math.max(0, recipesTotal.value - deletedCount)
      await refreshRecipePageAfterMutation()
      if (failedIds.length > 0) error.value = i18n.global.t('common.errors.deleteFailed')
      return { deletedCount, failedIds }
    } finally {
      loading.value = false
    }
  }

  async function deleteRecipe(id: string): Promise<void> {
    try {
      loading.value = true
      error.value = null
      await apiClient.delete(`/api/v1/recipes/${id}`)
      recipesTotal.value = Math.max(0, recipesTotal.value - 1)
      await refreshRecipePageAfterMutation()
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.deleteFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  // --- MEAL PLANNING ACTIONS ---

  async function fetchMealPlans(startDate?: string, endDate?: string): Promise<MealPlan[]> {
    try {
      loading.value = true
      error.value = null
      const params: Record<string, string> = {}
      if (startDate) params.start_date = startDate
      if (endDate) params.end_date = endDate

      const data = await apiClient.get<MealPlan[]>('/api/v1/meals', params)
      mealPlans.value = data ?? []
      return mealPlans.value
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.loadFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  async function createMealPlan(plan: Partial<MealPlan>): Promise<MealPlan> {
    try {
      loading.value = true
      error.value = null
      const created = await apiClient.post<MealPlan>('/api/v1/meals', plan)
      mealPlans.value.push(created)
      return created
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.actionFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  async function updateMealPlan(id: string, plan: Partial<MealPlan>): Promise<MealPlan> {
    try {
      loading.value = true
      error.value = null
      const updated = await apiClient.put<MealPlan>(`/api/v1/meals/${id}`, plan)
      const idx = mealPlans.value.findIndex((m) => m.id === id)
      if (idx !== -1) mealPlans.value[idx] = updated
      return updated
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.updateFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  async function deleteMealPlan(id: string): Promise<void> {
    try {
      loading.value = true
      error.value = null
      await apiClient.delete(`/api/v1/meals/${id}`)
      mealPlans.value = mealPlans.value.filter((m) => m.id !== id)
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.deleteFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  async function consumeMealPlan(id: string): Promise<MealPlan> {
    try {
      loading.value = true
      error.value = null
      const consumed = await apiClient.post<MealPlan>(`/api/v1/meals/${id}/consume`)
      const idx = mealPlans.value.findIndex((m) => m.id === id)
      if (idx !== -1) mealPlans.value[idx] = consumed

      // Re-fetch pantry & low stock since quantities were proportionally decremented
      await Promise.all([fetchPantryItems(), fetchLowStockItems(), refreshCurrentPageCookable()])
      return consumed
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.actionFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  // --- RECEIPT OCR & SMART IMPORT ---

  async function parseReceipt(rawText: string): Promise<Receipt> {
    try {
      loading.value = true
      error.value = null
      const result = await apiClient.post<Receipt>('/api/v1/receipts/parse', { raw_text: rawText })
      parsedReceipt.value = result
      return result
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.actionFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  async function parseReceiptPDF(file: File): Promise<Receipt> {
    try {
      loading.value = true
      error.value = null
      if (file.size > 3 * 1024 * 1024) throw new Error(i18n.global.t('common.errors.pdfTooLarge'))
      const result = await apiClient.request<Receipt>('/api/v1/receipts/parse-pdf', {
        method: 'POST',
        body: file,
        headers: { 'Content-Type': 'application/pdf' },
        timeoutMs: 30_000
      })
      parsedReceipt.value = result
      return result
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.actionFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  async function parseReceiptImage(file: File): Promise<Receipt> {
    try {
      loading.value = true
      error.value = null
      if (file.size > 4 * 1024 * 1024) throw new Error(i18n.global.t('common.errors.imageTooLarge'))
      const result = await apiClient.request<Receipt>('/api/v1/receipts/parse-image', {
        method: 'POST',
        body: file,
        headers: { 'Content-Type': file.type || 'application/octet-stream' },
        timeoutMs: 30_000
      })
      parsedReceipt.value = result
      return result
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.actionFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  async function fetchReceiptHistory(limit = 50): Promise<Receipt[]> {
    const boundedLimit = Math.min(200, Math.max(1, Math.trunc(limit)))
    const result = await apiClient.get<Receipt[]>(`/api/v1/receipts?limit=${boundedLimit}`)
    receiptHistory.value = result || []
    return receiptHistory.value
  }

  async function updateReceipt(id: string, data: {
    store_name: string
    date: string
    document_type: 'receipt' | 'invoice'
    items: Receipt['items']
    total_amount: number
  }): Promise<Receipt> {
    const updated = await apiClient.put<Receipt>(`/api/v1/receipts/${encodeURIComponent(id)}`, data)
    const index = receiptHistory.value.findIndex(receipt => receipt.id === id)
    if (index >= 0) receiptHistory.value[index] = updated
    else receiptHistory.value.unshift(updated)
    return updated
  }
  async function importReceipt(data: {
    store_name: string
    date: string
    items: Receipt['items']
    total_amount: number
    confidence?: number
    document_type: 'receipt' | 'invoice'
    auto_add_to_finance: boolean
    auto_update_pantry: boolean
  }): Promise<ReceiptImportResult> {
    try {
      loading.value = true
      error.value = null
      const signature = JSON.stringify(data)
      if (!pendingReceiptImportKey || pendingReceiptImportSignature !== signature) {
        pendingReceiptImportKey = createReceiptImportKey()
        pendingReceiptImportSignature = signature
      }
      const res = await apiClient.post<ReceiptImportResult>('/api/v1/receipts/import', data, {
        headers: {
          'Content-Type': 'application/json',
          'X-Idempotency-Key': pendingReceiptImportKey
        }
      })
      pendingReceiptImportKey = null
      pendingReceiptImportSignature = ''
      parsedReceipt.value = null
      // The server has already committed the import. Refresh failures must not
      // make the caller retry the POST and create a duplicate expense.
      await Promise.allSettled([fetchPantryItems(), fetchLowStockItems(), refreshCurrentPageCookable(), fetchReceiptHistory()])
      return res
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.syncFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  function clearParsedReceipt() {
    parsedReceipt.value = null
  }

  return {
    items,
    itemsTotal,
    inventoryCatalogTotal,
    itemsPage,
    itemsPageSize,
    expiringItems,
    lowStockItems,
    recipes,
    recipesTotal,
    recipesCatalogTotal,
    recipesCatalogCountLoading,
    cookableRecipesTotal,
    recipesPage,
    recipesPageSize,
    recipesTotalPages,
    cookableRecipes,
    mealPlans,
    parsedReceipt,
    receiptHistory,
    selectedCategory,
    selectedLocation,
    selectedRecipeCategory,
    loading,
    error,
    totalItemsCount,
    lowStockCount,
    expiringCount,
    cookableCount,
    filteredItems,
    filteredRecipes,
    mealPlansByDate,
    fetchPantryItems,
    fetchAllPantryItems,
    fetchExpiringItems,
    fetchLowStockItems,
    createPantryItem,
    updatePantryItem,
    deletePantryItem,
    adjustQuantity,
    fetchRecipes,
    fetchRecipeCount,
    fetchCookableRecipeCount,
    fetchCookableRecipes,
    createRecipe,
    createRecipesBulk,
    updateRecipe,
    deleteRecipe,
    deleteRecipesBulk,
    fetchMealPlans,
    createMealPlan,
    updateMealPlan,
    deleteMealPlan,
    consumeMealPlan,
    parseReceipt,
    parseReceiptPDF,
    parseReceiptImage,
    importReceipt,
    fetchReceiptHistory,
    updateReceipt,
    clearParsedReceipt
  }
})
