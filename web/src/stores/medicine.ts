import { defineStore } from 'pinia'
import i18n from '../locales'
import { ref, computed } from 'vue'
import { apiClient } from '../api/client'
import type {
  Medicine,
  MedicineLocation,
  MedicineAlert,
  MedicineTherapy,
  MedicineTherapyIntake,
  MedicineTherapyIntakeResolution,
  AIFARecord,
  DatamatrixParseResult,
  PaginatedResponse
} from '../api/types'

export const useMedicineStore = defineStore('medicine', () => {
  const medicines = ref<Medicine[]>([])
  const alerts = ref<MedicineAlert[]>([])
  const therapies = ref<MedicineTherapy[]>([])
  const therapyIntakes = ref<Record<string, MedicineTherapyIntake[]>>({})
  const aifaSearchResults = ref<AIFARecord[]>([])
  const medicinesTotal = ref(0)
  const medicinesPage = ref(1)
  const medicinesPageSize = ref(25)
  const medicineStats = ref({ total: 0, expired: 0, expiring: 0, cold_chain: 0, low_stock: 0 })

  const selectedLocation = ref<MedicineLocation | 'all'>('all')
  const selectedStatus = ref<'all' | 'expired' | 'expiring_7d' | 'expiring_30d' | 'cold_chain' | 'low_stock'>('all')
  const searchQuery = ref('')

  const loading = ref(false)
  const error = ref<string | null>(null)

  // --- COMPUTED ---

  const totalCount = computed(() => medicineStats.value.total || medicinesTotal.value)

  const expiredCount = computed(() => medicineStats.value.expired)

  const expiringCount = computed(() => medicineStats.value.expiring)

  const coldChainCount = computed(() => medicineStats.value.cold_chain)
  const lowStockCount = computed(() => medicineStats.value.low_stock)

  const filteredMedicines = computed(() => medicines.value)

  // --- ACTIONS ---

  async function fetchMedicines(options: { page?: number; pageSize?: number } = {}) {
    loading.value = true
    error.value = null
    try {
      const page = Math.max(1, options.page ?? medicinesPage.value)
      const pageSize = [10, 25, 100].includes(options.pageSize ?? medicinesPageSize.value)
        ? (options.pageSize ?? medicinesPageSize.value)
        : 25
      const params: Record<string, string | number> = { page, page_size: pageSize }
      if (selectedLocation.value !== 'all') params.location = selectedLocation.value
      if (selectedStatus.value !== 'all') params.status = selectedStatus.value
      if (searchQuery.value.trim()) params.q = searchQuery.value.trim()
      const response = await apiClient.get<PaginatedResponse<Medicine>>('/api/v1/medicines', params)
      medicines.value = response?.items ?? []
      medicinesTotal.value = response?.total ?? medicines.value.length
      medicinesPage.value = response?.page ?? page
      medicinesPageSize.value = response?.page_size ?? pageSize
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.loadFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  async function fetchMedicine(id: string): Promise<Medicine> {
    const medicine = await apiClient.get<Medicine>(`/api/v1/medicines/${encodeURIComponent(id)}`)
    const index = medicines.value.findIndex(item => item.id === medicine.id)
    if (index >= 0) medicines.value[index] = medicine
    else medicines.value = [...medicines.value, medicine]
    return medicine
  }

  async function fetchSummary(): Promise<void> {
    try {
      medicineStats.value = (await apiClient.get<typeof medicineStats.value>('/api/v1/medicines/summary')) ?? { total: 0, expired: 0, expiring: 0, cold_chain: 0, low_stock: 0 }
    } catch (err: any) {
      console.warn('Impossibile recuperare il riepilogo farmaci:', err)
    }
  }

  async function refreshMedicinePage(page = medicinesPage.value) {
    const lastPage = Math.max(1, Math.ceil(medicinesTotal.value / medicinesPageSize.value))
    await fetchMedicines({ page: Math.min(page, lastPage), pageSize: medicinesPageSize.value })
    await fetchSummary()
  }

  async function fetchAlerts(fridgeTemp?: number) {
    try {
      const params = fridgeTemp !== undefined ? { fridge_temp: fridgeTemp } : {}
      const data = await apiClient.get<MedicineAlert[]>('/api/v1/medicines/alerts', params)
      alerts.value = data || []
    } catch (err: any) {
      console.warn('Impossibile recuperare gli alert farmaci:', err)
    }
  }

  async function fetchTherapies(medicineId?: string): Promise<MedicineTherapy[]> {
    const params = medicineId ? { medicine_id: medicineId } : {}
    const data = await apiClient.get<MedicineTherapy[]>('/api/v1/medicines/therapies', params)
    const received = Array.isArray(data) ? data : []
    if (medicineId) {
      therapies.value = [...therapies.value.filter(item => item.medicine_id !== medicineId), ...received]
    } else {
      therapies.value = received
    }
    return received
  }

  async function createTherapy(payload: Omit<MedicineTherapy, 'id' | 'medicine_name' | 'assigned_name' | 'created_at' | 'updated_at' | 'created_by'>): Promise<MedicineTherapy> {
    const created = await apiClient.post<MedicineTherapy>('/api/v1/medicines/therapies', payload)
    therapies.value = [...therapies.value.filter(item => item.id !== created.id), created]
    return created
  }

  async function updateTherapy(id: string, payload: Omit<MedicineTherapy, 'medicine_name' | 'assigned_name' | 'created_at' | 'updated_at' | 'created_by'>): Promise<MedicineTherapy> {
    const updated = await apiClient.put<MedicineTherapy>(`/api/v1/medicines/therapies/${encodeURIComponent(id)}`, payload)
    const index = therapies.value.findIndex(item => item.id === id)
    if (index >= 0) therapies.value[index] = updated
    else therapies.value.push(updated)
    return updated
  }

  async function deleteTherapy(id: string): Promise<void> {
    await apiClient.delete(`/api/v1/medicines/therapies/${encodeURIComponent(id)}`)
    therapies.value = therapies.value.filter(item => item.id !== id)
  }

  async function fetchTherapyIntakes(id: string): Promise<MedicineTherapyIntake[]> {
    const data = await apiClient.get<MedicineTherapyIntake[]>(
      `/api/v1/medicines/therapies/${encodeURIComponent(id)}/intakes`
    )
    const received = Array.isArray(data) ? data : []
    therapyIntakes.value[id] = received
    return received
  }

  async function resolveTherapyIntake(therapyId: string, intakeId: string, action: 'taken' | 'not_taken'): Promise<MedicineTherapyIntake> {
    const result = await apiClient.post<MedicineTherapyIntakeResolution>(
      `/api/v1/medicines/therapies/${encodeURIComponent(therapyId)}/intakes/${encodeURIComponent(intakeId)}/action`,
      { action }
    )
    const updated = result.intake
    therapyIntakes.value[therapyId] = (therapyIntakes.value[therapyId] || []).map(item =>
      item.id === updated.id ? updated : item
    )
    const index = medicines.value.findIndex(item => item.id === result.medicine.id)
    if (index >= 0) medicines.value[index] = { ...medicines.value[index], ...result.medicine }
    await fetchSummary()
    return updated
  }

  async function fetchPAODefault(name: string): Promise<{ found: boolean; pao_days: number }> {
    const result = await apiClient.get<{ found: boolean; pao_days: number }>(
      '/api/v1/medicines/pao-default',
      { name }
    )
    return result || { found: false, pao_days: 0 }
  }

  async function createMedicineBatch(
    data: Partial<Medicine> & { pao_days_explicit?: boolean },
    packageCount: number
  ): Promise<Medicine[]> {
    loading.value = true
    error.value = null
    try {
      const created = await apiClient.post<Medicine[]>('/api/v1/medicines/batch', {
        medicine: data,
        package_count: packageCount
      })
      const items = Array.isArray(created) ? created : []
      await refreshMedicinePage(1)
      return items
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.createFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  async function createMedicine(data: Partial<Medicine>): Promise<Medicine> {
    loading.value = true
    error.value = null
    try {
      const created = await apiClient.post<Medicine>('/api/v1/medicines', data)
      await refreshMedicinePage(1)
      return created
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.createFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  async function updateMedicine(id: string, data: Partial<Medicine>): Promise<Medicine> {
    loading.value = true
    error.value = null
    try {
      const updated = await apiClient.put<Medicine>(`/api/v1/medicines/${id}`, data)
      await refreshMedicinePage()
      return updated
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.updateFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  async function deleteMedicine(id: string): Promise<void> {
    loading.value = true
    error.value = null
    try {
      await apiClient.delete(`/api/v1/medicines/${id}`)
      medicinesTotal.value = Math.max(0, medicinesTotal.value - 1)
      await refreshMedicinePage()
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.deleteFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  async function openMedicine(id: string, openedAt?: string): Promise<Medicine> {
    try {
      const updated = await apiClient.post<Medicine>(`/api/v1/medicines/${id}/open`, {
        opened_at: openedAt || new Date().toISOString().slice(0, 10)
      })
      const idx = medicines.value.findIndex((m) => m.id === id)
      if (idx !== -1) medicines.value[idx] = updated
      await fetchSummary()
      return updated
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.actionFailed')
      throw err
    }
  }

  async function consumeDose(id: string, amount: number = 1): Promise<Medicine> {
    try {
      const updated = await apiClient.post<Medicine>(`/api/v1/medicines/${id}/consume`, {
        amount
      })
      const idx = medicines.value.findIndex((m) => m.id === id)
      if (idx !== -1) medicines.value[idx] = updated
      await fetchSummary()
      return updated
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.actionFailed')
      throw err
    }
  }

  async function parseCode(code: string): Promise<DatamatrixParseResult> {
    return await apiClient.post<DatamatrixParseResult>('/api/v1/medicines/parse-code', { code })
  }

  async function lookupAIFA(query?: string, aic?: string): Promise<AIFARecord[]> {
    const params: Record<string, string> = {}
    if (query) params.q = query
    if (aic) params.aic = aic
    const data = await apiClient.get<AIFARecord[]>('/api/v1/medicines/lookup', params)
    aifaSearchResults.value = data || []
    return aifaSearchResults.value
  }

  return {
    medicines,
    alerts,
    therapies,
    therapyIntakes,
    aifaSearchResults,
    medicinesTotal,
    medicinesPage,
    medicinesPageSize,
    medicineStats,
    selectedLocation,
    selectedStatus,
    searchQuery,
    loading,
    error,
    totalCount,
    expiredCount,
    expiringCount,
    coldChainCount,
    lowStockCount,
    filteredMedicines,
    fetchMedicines,
    fetchMedicine,
    fetchSummary,
    fetchAlerts,
    fetchTherapies,
    createTherapy,
    updateTherapy,
    deleteTherapy,
    fetchTherapyIntakes,
    resolveTherapyIntake,
    createMedicine,
    createMedicineBatch,
    fetchPAODefault,
    updateMedicine,
    deleteMedicine,
    openMedicine,
    consumeDose,
    parseCode,
    lookupAIFA
  }
})
