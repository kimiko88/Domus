import { describe, it, expect, beforeEach, vi } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import { useMedicineStore } from './medicine'
import { apiClient } from '../api/client'
import type { Medicine, DatamatrixParseResult, AIFARecord } from '../api/types'

vi.mock('../api/client', () => ({
  apiClient: {
    get: vi.fn(),
    post: vi.fn(),
    put: vi.fn(),
    delete: vi.fn()
  }
}))

describe('Medicine Store', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
  })

  const mockMed: Medicine = {
    id: 'med_1',
    name: 'Tachipirina 1000 mg',
    active_ingredient: 'Paracetamolo',
    dosage: '1000 mg',
    form: 'compresse',
    aic: '034234035',
    expiration_date: '2028-10-31',
    package_number: 1,
    package_total: 1,
    pao_days: 0,
    effective_expiration_date: '2028-10-31',
    location: 'armadietto_bagno',
    requires_cold_chain: false,
    quantity: 16,
    unit: 'compresse',
    min_threshold: 4,
    prescription_required: false,
    created_at: '2026-10-18T00:00:00Z',
    updated_at: '2026-10-18T00:00:00Z'
  }

  const mockDrops: Medicine = {
    id: 'med_2',
    name: 'Tobral Collirio 5ml',
    active_ingredient: 'Tobramicina',
    dosage: '0.3%',
    form: 'collirio',
    expiration_date: '2028-12-31',
    package_number: 1,
    package_total: 1,
    pao_days: 28,
    opened_at: '2026-10-01',
    effective_expiration_date: '2026-10-29',
    location: 'frigo',
    requires_cold_chain: true,
    quantity: 1,
    unit: 'ml',
    min_threshold: 0,
    prescription_required: true,
    created_at: '2026-10-18T00:00:00Z',
    updated_at: '2026-10-18T00:00:00Z'
  }

  it('fetches bounded medicine pages and sends filters to the server', async () => {
    const page = (items: Medicine[], total: number) => ({
      items, total, page: 1, page_size: 25, total_pages: Math.ceil(total / 25)
    })
    vi.mocked(apiClient.get)
      .mockResolvedValueOnce(page([mockMed, mockDrops], 2))
      .mockResolvedValueOnce({ total: 2, expired: 0, expiring: 1, cold_chain: 1, low_stock: 0 })
    const store = useMedicineStore()

    await store.fetchMedicines()
    await store.fetchSummary()

    expect(apiClient.get).toHaveBeenNthCalledWith(1, '/api/v1/medicines', { page: 1, page_size: 25 })
    expect(store.medicines).toHaveLength(2)
    expect(store.totalCount).toBe(2)
    expect(store.coldChainCount).toBe(1)

    // Location and search are server-side filters, not in-memory filters over just this page.
    store.selectedLocation = 'frigo'
    vi.mocked(apiClient.get).mockResolvedValueOnce(page([mockDrops], 1))
    await store.fetchMedicines({ page: 1 })
    expect(apiClient.get).toHaveBeenLastCalledWith('/api/v1/medicines', {
      page: 1, page_size: 25, location: 'frigo'
    })

    store.selectedLocation = 'all'
    store.searchQuery = 'paracetamolo'
    vi.mocked(apiClient.get).mockResolvedValueOnce(page([mockMed], 1))
    await store.fetchMedicines({ page: 1 })
    expect(apiClient.get).toHaveBeenLastCalledWith('/api/v1/medicines', {
      page: 1, page_size: 25, q: 'paracetamolo'
    })
    expect(store.filteredMedicines).toHaveLength(1)
    expect(store.filteredMedicines[0].id).toBe('med_1')
  })

  it('creates medicine and prepends to state', async () => {
    vi.mocked(apiClient.post).mockResolvedValueOnce(mockMed)
    vi.mocked(apiClient.get)
      .mockResolvedValueOnce({ items: [mockMed], total: 1, page: 1, page_size: 25, total_pages: 1 })
      .mockResolvedValueOnce({ total: 1, expired: 0, expiring: 0, cold_chain: 0, low_stock: 0 })
    const store = useMedicineStore()

    const created = await store.createMedicine({ name: 'Tachipirina 1000 mg' })
    expect(apiClient.post).toHaveBeenCalledWith('/api/v1/medicines', { name: 'Tachipirina 1000 mg' })
    expect(created.id).toBe('med_1')
    expect(store.medicines).toContainEqual(mockMed)
  })

  it('opens medicine and updates effective expiration', async () => {
    const openedResult: Medicine = {
      ...mockDrops,
      opened_at: '2026-10-18',
      effective_expiration_date: '2026-11-15'
    }
    vi.mocked(apiClient.post).mockResolvedValueOnce(openedResult)
    vi.mocked(apiClient.get).mockResolvedValueOnce({ total: 1, expired: 0, expiring: 0, cold_chain: 0, low_stock: 0 })
    const store = useMedicineStore()
    store.medicines = [mockDrops]

    const updated = await store.openMedicine('med_2', '2026-10-18')
    expect(apiClient.post).toHaveBeenCalledWith('/api/v1/medicines/med_2/open', { opened_at: '2026-10-18' })
    expect(updated.effective_expiration_date).toBe('2026-11-15')
    expect(store.medicines[0].effective_expiration_date).toBe('2026-11-15')
  })

  it('consumes dose and reduces stock', async () => {
    const consumedResult: Medicine = {
      ...mockMed,
      quantity: 14
    }
    vi.mocked(apiClient.post).mockResolvedValueOnce(consumedResult)
    vi.mocked(apiClient.get).mockResolvedValueOnce({ total: 1, expired: 0, expiring: 0, cold_chain: 0, low_stock: 0 })
    const store = useMedicineStore()
    store.medicines = [mockMed]

    const updated = await store.consumeDose('med_1', 2)
    expect(apiClient.post).toHaveBeenCalledWith('/api/v1/medicines/med_1/consume', { amount: 2 })
    expect(updated.quantity).toBe(14)
    expect(store.medicines[0].quantity).toBe(14)
  })

  it('parses Datamatrix GS1 code and looks up AIFA catalog', async () => {
    const mockParseResult: DatamatrixParseResult = {
      aic: '034234035',
      expiration_date: '2027-06-30',
      lot_number: 'LOT123',
      raw_code: '(01)08003423403501(17)270630(10)LOT123'
    }
    const mockAIFARecord: AIFARecord = {
      aic: '034234035',
      name: 'Tachipirina 1000 mg compresse',
      active_ingredient: 'Paracetamolo',
      dosage: '1000 mg',
      form: 'compresse',
      unit: 'compresse',
      default_quantity: 16,
      requires_cold_chain: false,
      default_location: 'armadietto_bagno',
      default_pao_days: 0,
      prescription_required: false
    }

    vi.mocked(apiClient.post).mockResolvedValueOnce(mockParseResult)
    vi.mocked(apiClient.get).mockResolvedValueOnce([mockAIFARecord])

    const store = useMedicineStore()

    const parsed = await store.parseCode('(01)08003423403501(17)270630(10)LOT123')
    expect(parsed.aic).toBe('034234035')

    const aifa = await store.lookupAIFA('tachipirina', '034234035')
    expect(aifa).toHaveLength(1)
    expect(aifa[0].active_ingredient).toBe('Paracetamolo')
  })

  it('loads therapies filtered by medicine and merges them into state', async () => {
    const therapy = {
      id: 'therapy-1', medicine_id: 'med_1', assigned_user_id: 'user-1',
      dose: '1 compressa', times: ['08:00'], start_date: '2026-12-11',
      end_date: '2026-12-18', notify_family: true, active: true
    }
    vi.mocked(apiClient.get).mockResolvedValueOnce([therapy])
    const store = useMedicineStore()
    const result = await store.fetchTherapies('med_1')
    expect(apiClient.get).toHaveBeenCalledWith('/api/v1/medicines/therapies', { medicine_id: 'med_1' })
    expect(result).toEqual([therapy])
    expect(store.therapies).toEqual([therapy])
  })

  it('creates and updates a medication therapy', async () => {
    const therapy = {
      id: 'therapy-1', medicine_id: 'med_1', assigned_user_id: 'user-1',
      dose: '1 compressa', instructions: 'Dopo colazione', times: ['08:00', '20:00'],
      start_date: '2026-12-11', end_date: '2026-12-18', notify_family: true, active: true
    }
    vi.mocked(apiClient.post).mockResolvedValueOnce(therapy)
    const store = useMedicineStore()
    const created = await store.createTherapy({
      medicine_id: therapy.medicine_id,
      assigned_user_id: therapy.assigned_user_id,
      dose: therapy.dose,
      instructions: therapy.instructions,
      times: therapy.times,
      start_date: therapy.start_date,
      end_date: therapy.end_date,
      notify_family: therapy.notify_family,
      active: true
    })
    expect(apiClient.post).toHaveBeenCalledWith('/api/v1/medicines/therapies', expect.objectContaining({
      assigned_user_id: 'user-1',
      times: ['08:00', '20:00'],
      notify_family: true,
      end_date: '2026-12-18'
    }))
    expect(store.therapies).toContainEqual(therapy)

    const stopped = { ...therapy, active: false }
    vi.mocked(apiClient.put).mockResolvedValueOnce(stopped)
    await store.updateTherapy('therapy-1', stopped)
    expect(apiClient.put).toHaveBeenCalledWith('/api/v1/medicines/therapies/therapy-1', stopped)
    expect(store.therapies[0].active).toBe(false)
  })

  it('posts the selected action for a scheduled intake', async () => {
    const intake = {
      id: 'intake-1', therapy_id: 'therapy-1', scheduled_date: '2026-12-11',
      scheduled_time: '08:00', status: 'taken', handled_by_user_id: 'user-1',
      created_at: '2026-12-11T07:00:00Z'
    }
    vi.mocked(apiClient.post).mockResolvedValueOnce({
      intake,
      medicine: { id: mockMed.id, quantity: 15, unit: 'compresse' }
    })
    const store = useMedicineStore()
    store.medicines = [{ ...mockMed }]
    const result = await store.resolveTherapyIntake('therapy-1', 'intake-1', 'taken')
    expect(apiClient.post).toHaveBeenCalledWith(
      '/api/v1/medicines/therapies/therapy-1/intakes/intake-1/action',
      { action: 'taken' }
    )
    expect(result).toEqual(intake)
    expect(store.medicines[0].quantity).toBe(15)
    expect(apiClient.get).toHaveBeenCalledWith('/api/v1/medicines/summary')
  })

})
