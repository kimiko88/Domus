<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { safeExternalUrl } from '../utils/safeUrl'
import { useNotificationsStore } from '../stores/notifications'
import { useAuthStore } from '../stores/auth'
import { apiClient } from '../api/client'
import {
  AlertTriangle, BatteryLow, CalendarClock, CheckCircle2, Download, ExternalLink, Eye,
  FileText, Gauge, Pencil, Plus, RefreshCw, ShieldAlert, Trash2, UploadCloud, WifiOff, Wrench, X
} from '@lucide/vue'
import type {
  Device, Entity, HomeAsset, HomeAssetCategory, HomeCareDocument, HomeCareSummary,
  HomeMaintenanceRecord, UtilityMeter, UtilityMeterReading, MultiUtilitySummary
} from '../api/types'
import PdfDocumentPreview from './PdfDocumentPreview.vue'

type Tab = 'assets' | 'documents' | 'emergencies' | 'reliability'

const props = withDefaults(defineProps<{ initialTab?: Tab; manualsOnly?: boolean }>(), {
  initialTab: 'assets', manualsOnly: false
})

interface AnomalyAlert {
  id: string
  category: string
  severity: string
  entity_id: string
  title: string
  description: string
  acknowledged: boolean
  created_at: string
}
interface EmergencyIncident {
  id: string
  hazard: string
  source_sensor: string
  location: string
  severity: string
  success: boolean
  occurred_at: string
  cleared_at?: string
}
interface BackupRecord {
  id: string
  filename: string
  status: string
  created_at: string
  error_message?: string
}
interface UtilityMeterList { meters: UtilityMeter[]; total: number }

const notify = useNotificationsStore()
const auth = useAuthStore()
const { t } = useI18n()
const activeTab = ref<Tab>(props.initialTab)
const loading = ref(false)
const saving = ref(false)
const pageError = ref('')
const summary = ref<HomeCareSummary>({
  assets_total: 0, assets_active: 0, maintenance_open: 0, maintenance_overdue: 0,
  maintenance_due_30_days: 0, documents_total: 0, warranty_expired: 0, warranty_due_30_days: 0, generated_at: ''
})
const assets = ref<HomeAsset[]>([])
const maintenance = ref<HomeMaintenanceRecord[]>([])
const documents = ref<HomeCareDocument[]>([])
const meters = ref<UtilityMeter[]>([])
const utilitySummary = ref<MultiUtilitySummary | null>(null)
const selectedMeterId = ref('')
const meterReadings = ref<UtilityMeterReading[]>([])
const anomalies = ref<AnomalyAlert[]>([])
const incidents = ref<EmergencyIncident[]>([])
const safetyStatus = ref<Record<string, any> | null>(null)
const waterStatus = ref<Record<string, any> | null>(null)
const devices = ref<Device[]>([])
const entities = ref<Entity[]>([])
const systemHealth = ref<Record<string, any> | null>(null)
const backupRecords = ref<BackupRecord[]>([])
const backupConfig = ref<Record<string, any> | null>(null)

const showAssetForm = ref(false)
const editingAssetId = ref<string | null>(null)
const showMaintenanceForm = ref(false)
const showDocumentForm = ref(false)
const editingDocumentId = ref<string | null>(null)
const selectedFile = ref<File | null>(null)
const fileInput = ref<HTMLInputElement | null>(null)
const readingValue = ref('')
const assetForm = ref({
  name: '', category: 'boiler' as HomeAssetCategory, manufacturer: '', model: '',
  serial_number: '', location: '', area_id: '', device_id: '', installer: '',
  installed_at: '', purchased_at: '', warranty_until: '', expected_life_years: 0, notes: '', active: true
})
const maintenanceForm = ref({
  asset_id: '', title: '', description: '', kind: 'inspection',
  due_at: '', recurrence: 'none' as HomeMaintenanceRecord['recurrence'],
  provider: '', cost_eur: 0, appointment_at: '', purchase_item: '',
  auto_create_chore: false, auto_create_appointment: false, auto_add_shopping_item: false
})
const documentForm = ref({
  title: '', category: 'manual' as HomeCareDocument['category'], asset_id: '', maintenance_id: ''
})
const documentSourceMode = ref<'upload' | 'url'>('upload')
const documentSourceURL = ref('')
const documentSearch = ref('')
const assetSearch = ref('')
const assetLocationFilter = ref('')
const assetCategoryFilter = ref<'all' | HomeAssetCategory>('all')
const documentCategoryFilter = ref<'all' | HomeCareDocument['category']>(props.manualsOnly ? 'manual' : 'all')
const documentAssetFilter = ref('')
const previewDocumentItem = ref<HomeCareDocument | null>(null)
const previewDocumentURL = ref('')
const previewDocumentBlob = ref<Blob | null>(null)
const previewLoading = ref(false)
const previewError = ref('')
let previewObjectURL = ''

function revokePreviewURL() {
  if (previewObjectURL) URL.revokeObjectURL(previewObjectURL)
  previewObjectURL = ''
  previewDocumentURL.value = ''
  previewDocumentBlob.value = null
}
onUnmounted(revokePreviewURL)

const offlineDevices = computed(() => devices.value.filter(device => device.status === 'offline' || device.online === false))
const lowBatterySensors = computed(() => entities.value.map(entity => ({ entity, battery: batteryLevel(entity) }))
  .filter((entry): entry is { entity: Entity; battery: number } => entry.battery !== undefined && entry.battery <= 20)
  .sort((a, b) => a.battery - b.battery))
const staleSensors = computed(() => entities.value.filter(entity => {
  if (!['sensor', 'binary_sensor'].includes(entity.domain)) return false
  if (['unknown', 'unavailable'].includes(String(entity.state).toLowerCase())) return false
  const updated = Date.parse(entity.last_updated_at || entity.last_updated || entity.last_changed_at || entity.last_changed || '')
  return Number.isFinite(updated) && Date.now() - updated > 24 * 60 * 60 * 1000
}))
const lastBackup = computed(() => backupRecords.value[0] || null)
const selectedMeter = computed(() => meters.value.find(item => item.id === selectedMeterId.value) || null)
const assetLocations = computed(() => [...new Set(assets.value.map(asset => asset.location?.trim()).filter((value): value is string => !!value))].sort((a, b) => a.localeCompare(b, 'it')))
const visibleAssets = computed(() => {
  const query = assetSearch.value.trim().toLocaleLowerCase()
  return assets.value.filter(asset => {
    if (assetLocationFilter.value && asset.location !== assetLocationFilter.value) return false
    if (assetCategoryFilter.value !== 'all' && asset.category !== assetCategoryFilter.value) return false
    if (!query) return true
    return [asset.name, asset.manufacturer, asset.model, asset.serial_number, asset.category, asset.location]
      .filter(Boolean).join(' ').toLocaleLowerCase().includes(query)
  })
})
const visibleDocuments = computed(() => {
  const query = documentSearch.value.trim().toLocaleLowerCase()
  return documents.value.filter(item => {
    if (props.manualsOnly && item.category !== 'manual') return false
    if (documentCategoryFilter.value !== 'all' && item.category !== documentCategoryFilter.value) return false
    if (documentAssetFilter.value && documentAssetId(item) !== documentAssetFilter.value) return false
    if (!query) return true
    const assetId = documentAssetId(item)
    const asset = assets.value.find(candidate => candidate.id === assetId)
    const linkedMaintenance = item.maintenance_id
      ? maintenance.value.find(candidate => candidate.id === item.maintenance_id)
      : undefined
    return [item.title, item.filename, item.category, asset?.name, asset?.manufacturer, asset?.model, linkedMaintenance?.title]
      .filter(Boolean).join(' ').toLocaleLowerCase().includes(query)
  })
})
const documentsByAsset = computed(() => {
  const result = new Map<string, HomeCareDocument[]>()
  for (const item of documents.value) {
    const assetId = documentAssetId(item)
    if (!assetId) continue
    const linked = result.get(assetId) || []
    linked.push(item)
    result.set(assetId, linked)
  }
  return result
})

function entityAttributes(entity: Entity): Record<string, any> {
  const raw = entity.attributes as unknown
  if (typeof raw === 'string') {
    try {
      const parsed = JSON.parse(raw)
      return parsed && typeof parsed === 'object' && !Array.isArray(parsed) ? parsed : {}
    } catch {
      return {}
    }
  }
  return raw && typeof raw === 'object' && !Array.isArray(raw) ? raw as Record<string, any> : {}
}

function batteryLevel(entity: Entity): number | undefined {
  const attributes = entityAttributes(entity)
  const raw = attributes.battery ?? attributes.battery_level ?? attributes.battery_soc
  const value = Number(raw)
  return raw !== undefined && raw !== null && Number.isFinite(value) ? value : undefined
}

async function safeGet<T>(url: string, fallback: T, params?: Record<string, any>): Promise<T> {
  try {
    const value = await apiClient.get<T>(url, params)
    return (value ?? fallback) as T
  } catch {
    return fallback
  }
}

async function loadData() {
  loading.value = true
  pageError.value = ''
  const [
    homeSummary, assetList, maintenanceList, documentList, meterResponse, consumption,
    alertList, incidentList, safety, water, deviceList, entityList, health,
    backups, remoteConfig
  ] = await Promise.all([
    safeGet<HomeCareSummary>('/api/v1/home-care/summary', summary.value),
    safeGet<HomeAsset[]>('/api/v1/home-care/assets', []),
    safeGet<HomeMaintenanceRecord[]>('/api/v1/home-care/maintenance', []),
    safeGet<HomeCareDocument[]>('/api/v1/home-care/documents', []),
    safeGet<UtilityMeterList>('/api/v1/energy/utility-meters', { meters: [], total: 0 }),
    safeGet<MultiUtilitySummary>('/api/v1/energy/multi-utility-summary', null as any),
    safeGet<AnomalyAlert[]>('/api/v1/anomalies?limit=20', []),
    safeGet<EmergencyIncident[]>('/api/v1/safety/incidents?limit=10', []),
    safeGet<Record<string, any>>('/api/v1/safety/status', null as any),
    safeGet<Record<string, any>>('/api/v1/anomalies/water', null as any),
    safeGet<Device[]>('/api/v1/devices', []),
    safeGet<Entity[]>('/api/v1/entities', []),
    safeGet<Record<string, any>>('/health', null as any),
    safeGet<BackupRecord[]>('/api/v1/system/backup/remote/records?limit=5', []),
    safeGet<Record<string, any>>('/api/v1/system/backup/remote/config', null as any)
  ])
  summary.value = homeSummary
  assets.value = assetList
  maintenance.value = maintenanceList
  documents.value = documentList
  meters.value = meterResponse?.meters || []
  utilitySummary.value = consumption
  anomalies.value = alertList
  incidents.value = incidentList
  safetyStatus.value = safety
  waterStatus.value = water
  devices.value = deviceList
  entities.value = entityList
  systemHealth.value = health
  backupRecords.value = backups
  backupConfig.value = remoteConfig
  if (!selectedMeterId.value && meters.value.length) selectedMeterId.value = meters.value[0].id
  if (selectedMeterId.value) await loadMeterReadings()
  loading.value = false
}

async function loadMeterReadings() {
  if (!selectedMeterId.value) {
    meterReadings.value = []
    return
  }
  meterReadings.value = await safeGet<UtilityMeterReading[]>(
    `/api/v1/energy/utility-meters/${encodeURIComponent(selectedMeterId.value)}/readings?limit=30`, []
  )
}

function dateToISO(value: string): string | undefined {
  if (!value) return undefined
  const parsed = new Date(`${value}T12:00:00`)
  return Number.isNaN(parsed.getTime()) ? undefined : parsed.toISOString()
}
function dateTimeToISO(value: string): string | undefined {
  if (!value) return undefined
  const parsed = new Date(value)
  return Number.isNaN(parsed.getTime()) ? undefined : parsed.toISOString()
}
function toLocalDateTime(value?: string): string {
  if (!value) return ''
  const parsed = new Date(value)
  if (Number.isNaN(parsed.getTime())) return ''
  return new Date(parsed.getTime() - parsed.getTimezoneOffset() * 60000).toISOString().slice(0, 16)
}
function formatDate(value?: string): string {
  if (!value) return '—'
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString('it-IT', { dateStyle: 'medium', timeStyle: 'short' })
}
function euro(value?: number): string {
  return new Intl.NumberFormat('it-IT', { style: 'currency', currency: 'EUR' }).format(Number(value || 0))
}
function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(0)} KB`
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`
}
function assetName(id?: string): string {
  return assets.value.find(asset => asset.id === id)?.name || 'Prodotto non associato'
}
function documentAssetId(item: HomeCareDocument): string {
  if (item.asset_id) return item.asset_id
  if (!item.maintenance_id) return ''
  return maintenance.value.find(record => record.id === item.maintenance_id)?.asset_id || ''
}
function assetDocumentsCount(assetId: string): number {
  return documentsByAsset.value.get(assetId)?.length || 0
}
function assetPurchasedAt(id?: string): string {
  const purchasedAt = assets.value.find(asset => asset.id === id)?.purchased_at
  return purchasedAt ? formatDate(purchasedAt) : ''
}
function toLocalDateInput(value?: string): string {
  if (!value) return ''
  const parsed = new Date(value)
  if (Number.isNaN(parsed.getTime())) return ''
  const year = parsed.getFullYear()
  const month = String(parsed.getMonth() + 1).padStart(2, '0')
  const day = String(parsed.getDate()).padStart(2, '0')
  return `${year}-${month}-${day}`
}

function openAssetForm(asset?: Partial<HomeAsset>) {
  editingAssetId.value = asset?.id || null
  assetForm.value = {
    name: asset?.name || '',
    category: asset?.category || 'boiler',
    manufacturer: asset?.manufacturer || '',
    model: asset?.model || '',
    serial_number: asset?.serial_number || '',
    location: asset?.location || '',
    area_id: asset?.area_id || '',
    device_id: asset?.device_id || '',
    installer: asset?.installer || '',
    installed_at: toLocalDateInput(asset?.installed_at),
    purchased_at: toLocalDateInput(asset?.purchased_at),
    warranty_until: toLocalDateInput(asset?.warranty_until),
    expected_life_years: asset?.expected_life_years || 0,
    notes: asset?.notes || '',
    active: asset?.active ?? true
  }
  showAssetForm.value = true
}

function closeAssetForm() {
  showAssetForm.value = false
  editingAssetId.value = null
}

async function deleteAsset(asset: HomeAsset) {
  if (saving.value) return
  const confirmed = window.confirm(
    `Eliminare ${asset.category === 'product' ? 'il prodotto' : 'l’impianto'} “${asset.name}”? I documenti e lo storico collegati saranno mantenuti, ma non più associati all’elemento.`
  )
  if (!confirmed) return
  saving.value = true
  try {
    await apiClient.delete(`/api/v1/home-care/assets/${encodeURIComponent(asset.id)}`)
    notify.success('Impianto eliminato', asset.name)
    await loadData()
  } catch (error: any) {
    notify.error('Eliminazione non riuscita', error?.message || 'Impossibile eliminare l’impianto.')
  } finally {
    saving.value = false
  }
}

function openDocumentForm(assetId = '') {
  editingDocumentId.value = null
  documentForm.value = { title: '', category: 'manual', asset_id: assetId, maintenance_id: '' }
  documentSourceMode.value = 'upload'
  documentSourceURL.value = ''
  selectedFile.value = null
  showDocumentForm.value = true
}
function openEditDocumentForm(item: HomeCareDocument) {
  editingDocumentId.value = item.id
  documentForm.value = {
    title: item.title,
    category: item.category,
    asset_id: item.asset_id || '',
    maintenance_id: item.maintenance_id || ''
  }
  documentSourceMode.value = 'upload'
  documentSourceURL.value = ''
  selectedFile.value = null
  showDocumentForm.value = true
}
function openAssetDocuments(asset: HomeAsset) {
  documentAssetFilter.value = asset.id
  documentSearch.value = ''
  documentCategoryFilter.value = 'all'
  activeTab.value = 'documents'
}
function canPreviewDocument(item: HomeCareDocument): boolean {
  const contentType = item.content_type.split(';', 1)[0].trim().toLowerCase()
  return ['application/pdf', 'image/jpeg', 'image/png', 'image/webp', 'text/plain'].includes(contentType)
}
function isPdfDocument(item: HomeCareDocument): boolean {
  return item.content_type.split(';', 1)[0].trim().toLowerCase() === 'application/pdf' ||
    item.filename.toLowerCase().endsWith('.pdf')
}
function categoryName(category: string): string {
  const labels: Record<string, string> = {
    boiler: 'Caldaia', air_conditioner: 'Climatizzatore', filter: 'Filtro',
    appliance: 'Elettrodomestico', photovoltaic: 'Fotovoltaico', electrical: 'Impianto elettrico',
    plumbing: 'Idraulica', safety: 'Sicurezza', product: 'Prodotto', other: 'Altro'
  }
  return labels[category] || category
}
function isOverdue(item: HomeMaintenanceRecord): boolean {
  return item.status === 'planned' && !!item.due_at && Date.parse(item.due_at) < Date.now()
}

async function saveAsset() {
  if (!assetForm.value.name.trim() || saving.value) return
  saving.value = true
  const editingId = editingAssetId.value
  try {
    const payload = {
      ...assetForm.value,
      installed_at: dateToISO(assetForm.value.installed_at),
      purchased_at: dateToISO(assetForm.value.purchased_at),
      warranty_until: dateToISO(assetForm.value.warranty_until)
    }
    if (editingId) {
      await apiClient.put(`/api/v1/home-care/assets/${encodeURIComponent(editingId)}`, payload)
    } else {
      await apiClient.post('/api/v1/home-care/assets', payload)
    }
    closeAssetForm()
    assetForm.value = {
      name: '', category: 'boiler', manufacturer: '', model: '', serial_number: '',
      location: '', area_id: '', device_id: '', installer: '', installed_at: '',
      purchased_at: '', warranty_until: '', expected_life_years: 0, notes: '', active: true
    }
    notify.success(
      editingId ? 'Impianto aggiornato' : 'Impianto registrato',
      editingId ? 'Le modifiche sono state salvate.' : 'La scheda è stata salvata.'
    )
    await loadData()
  } catch (error: any) {
    notify.error('Salvataggio non riuscito', error?.message || 'Controlla i dati e i permessi.')
  } finally {
    saving.value = false
  }
}

async function saveMaintenance() {
  const form = maintenanceForm.value
  if (!form.title.trim() || saving.value) return
  if (form.auto_create_chore && !form.due_at) {
    notify.error(t('maintenanceAutomation.invalidChoreTitle'), t('maintenanceAutomation.invalidChoreDesc'))
    return
  }
  if (form.auto_create_appointment && !form.appointment_at) {
    notify.error(t('maintenanceAutomation.invalidAppointmentTitle'), t('maintenanceAutomation.invalidAppointmentDesc'))
    return
  }
  if (form.auto_add_shopping_item && !form.purchase_item.trim()) {
    notify.error(t('maintenanceAutomation.invalidShoppingTitle'), t('maintenanceAutomation.invalidShoppingDesc'))
    return
  }

  saving.value = true
  try {
    const created = await apiClient.post<HomeMaintenanceRecord>('/api/v1/home-care/maintenance', {
      asset_id: form.asset_id,
      title: form.title,
      description: form.description,
      kind: form.kind,
      due_at: dateTimeToISO(form.due_at),
      recurrence: form.recurrence,
      provider: form.provider,
      cost_eur: form.cost_eur,
      appointment_at: dateTimeToISO(form.appointment_at),
      purchase_item: form.purchase_item,
      status: 'planned'
    })
    if (!created?.id) throw new Error('The maintenance record was saved without an identifier.')

    const linkedOperations: Array<{ key: string; run: () => Promise<unknown> }> = []
    const base = `/api/v1/home-care/maintenance/${encodeURIComponent(created.id)}`
    if (form.auto_create_chore) {
      linkedOperations.push({
        key: t('maintenanceAutomation.chore'),
        run: () => apiClient.post(`${base}/task`, {})
      })
    }
    if (form.auto_create_appointment) {
      linkedOperations.push({
        key: t('maintenanceAutomation.appointment'),
        run: () => apiClient.post(`${base}/appointment`, {})
      })
    }
    if (form.auto_add_shopping_item) {
      linkedOperations.push({
        key: t('maintenanceAutomation.shopping'),
        run: () => apiClient.post(`${base}/shopping-item`, {})
      })
    }

    const results = await Promise.allSettled(linkedOperations.map(operation => operation.run()))
    const failed: string[] = []
    results.forEach((result, index) => {
      if (result.status === 'rejected' && linkedOperations[index]) {
        failed.push(linkedOperations[index].key)
      }
    })

    showMaintenanceForm.value = false
    maintenanceForm.value = {
      asset_id: '', title: '', description: '', kind: 'inspection',
      due_at: '', recurrence: 'none', provider: '', cost_eur: 0, appointment_at: '', purchase_item: '',
      auto_create_chore: false, auto_create_appointment: false, auto_add_shopping_item: false
    }
    if (failed.length) {
      notify.error(t('maintenanceAutomation.partialTitle'),
        t('maintenanceAutomation.partialDesc', { items: failed.join(', ') }))
    } else {
      notify.success(t('maintenanceAutomation.successTitle'), t('maintenanceAutomation.successDesc'))
    }
    await loadData()
  } catch (error: any) {
    notify.error('Salvataggio non riuscito', error?.message || 'Controlla i dati e i permessi.')
  } finally {
    saving.value = false
  }
}

async function createMaintenanceChore(item: HomeMaintenanceRecord) {
  try {
    const result = await apiClient.post<{ task_id: string; created: boolean }>(
      `/api/v1/home-care/maintenance/${encodeURIComponent(item.id)}/task`, {}
    )
    notify.success(result.created ? 'Faccenda creata' : 'Faccenda già collegata',
      `Apri Faccende per gestire l’attività (ID ${result.task_id}).`)
    await loadData()
  } catch (error: any) {
    notify.error('Conversione non riuscita', error?.message || 'Verifica che l’intervento abbia una scadenza.')
  }
}


async function createMaintenanceAppointment(item: HomeMaintenanceRecord) {
  try {
    const url = '/api/v1/home-care/maintenance/' + encodeURIComponent(item.id) + '/appointment'
    const result = await apiClient.post<{ id: string; created: boolean }>(url, {})
    notify.success(result.created ? 'Appuntamento inserito' : 'Appuntamento già collegato',
      'L’evento è stato registrato nel calendario Domus.')
    await loadData()
  } catch (error: any) {
    notify.error('Creazione appuntamento non riuscita', error?.message || 'Verifica la data appuntamento.')
  }
}

async function createMaintenanceShoppingItem(item: HomeMaintenanceRecord) {
  try {
    const url = '/api/v1/home-care/maintenance/' + encodeURIComponent(item.id) + '/shopping-item'
    const result = await apiClient.post<{ id: string; created: boolean }>(url, {})
    notify.success(result.created ? 'Aggiunto alla lista della spesa' : 'Articolo già collegato',
      'Apri la lista acquisti per gestire il materiale.')
    await loadData()
  } catch (error: any) {
    notify.error('Aggiunta non riuscita', error?.message || 'Verifica il materiale da acquistare.')
  }
}

async function completeMaintenance(item: HomeMaintenanceRecord) {
  try {
    await apiClient.put(`/api/v1/home-care/maintenance/${encodeURIComponent(item.id)}`, {
      ...item, status: 'completed', completed_at: new Date().toISOString()
    })
    notify.success('Intervento completato', item.title)
    await loadData()
  } catch (error: any) {
    notify.error('Aggiornamento non riuscito', error?.message || 'Impossibile completare l’intervento.')
  }
}

function onFileChange(event: Event) {
  const target = event.target as HTMLInputElement
  selectedFile.value = target.files?.[0] || null
  if (selectedFile.value && !documentForm.value.title) {
    documentForm.value.title = selectedFile.value.name.replace(/\\.[^.]+$/, '')
  }
}

async function uploadDocument() {
  if (saving.value) return
  saving.value = true
  try {
    if (editingDocumentId.value) {
      const file = selectedFile.value
      if (file && file.size > 12 * 1024 * 1024) {
        notify.error(t('manuals.tooLargeTitle'), t('manuals.tooLargeMessage'))
        return
      }
      const body = new FormData()
      body.append('title', documentForm.value.title.trim())
      body.append('category', documentForm.value.category)
      body.append('asset_id', documentForm.value.asset_id)
      body.append('maintenance_id', documentForm.value.maintenance_id)
      if (file) body.append('file', file)
      await apiClient.request<HomeCareDocument>(
        `/api/v1/home-care/documents/${encodeURIComponent(editingDocumentId.value)}`,
        { method: 'PUT', body }
      )
      notify.success('Documento aggiornato', file ? 'Il nuovo file è stato associato mantenendo lo stesso documento.' : 'I dati sono stati aggiornati senza sostituire il file.')
    } else if (documentSourceMode.value === 'url') {
      const source = documentSourceURL.value.trim()
      if (!source) return
      await apiClient.post<HomeCareDocument>('/api/v1/home-care/documents/import-url', {
        url: source,
        title: documentForm.value.title.trim(),
        category: documentForm.value.category,
        asset_id: documentForm.value.asset_id,
        maintenance_id: documentForm.value.maintenance_id
      })
      notify.success(t('manuals.importedTitle'), t('manuals.importedMessage'))
    } else {
      const file = selectedFile.value
      if (!file) return
      if (file.size > 12 * 1024 * 1024) {
        notify.error(t('manuals.tooLargeTitle'), t('manuals.tooLargeMessage'))
        return
      }
      const body = new FormData()
      body.append('file', file)
      body.append('title', documentForm.value.title.trim() || file.name)
      body.append('category', documentForm.value.category)
      if (documentForm.value.asset_id) body.append('asset_id', documentForm.value.asset_id)
      if (documentForm.value.maintenance_id) body.append('maintenance_id', documentForm.value.maintenance_id)
      await apiClient.request<HomeCareDocument>('/api/v1/home-care/documents', { method: 'POST', body })
      notify.success(t('manuals.uploadedTitle'), t('manuals.uploadedMessage'))
    }
    showDocumentForm.value = false
    editingDocumentId.value = null
    selectedFile.value = null
    documentSourceURL.value = ''
    documentForm.value = { title: '', category: 'manual', asset_id: '', maintenance_id: '' }
    documentSourceMode.value = 'upload'
    if (fileInput.value) fileInput.value.value = ''
    await loadData()
  } catch (error: any) {
    notify.error(t('manuals.failureTitle'), error?.message || t('manuals.failureMessage'))
  } finally {
    saving.value = false
  }
}

async function fetchDocumentBlob(item: HomeCareDocument, action: 'preview' | 'download'): Promise<Blob> {
  const response = await fetch(
    `/api/v1/home-care/documents/${encodeURIComponent(item.id)}/${action}`,
    { method: 'GET', credentials: 'include', cache: 'no-store', headers: { Accept: item.content_type || 'application/octet-stream' } }
  )
  if (!response.ok) {
    const detail = (await response.text()).slice(0, 240)
    throw new Error(`Il server ha risposto HTTP ${response.status}.${detail ? ` ${detail.replace(/<[^>]*>/g, ' ').trim()}` : ''}`)
  }
  const blob = await response.blob()
  const contentType = (response.headers.get('content-type') || blob.type || '').split(';', 1)[0].trim().toLowerCase()
  const signature = new Uint8Array(await blob.slice(0, 8).arrayBuffer())
  const isPDF = signature.length >= 5 &&
    signature[0] === 0x25 && signature[1] === 0x50 && signature[2] === 0x44 &&
    signature[3] === 0x46 && signature[4] === 0x2d
  const looksHTML = contentType.includes('text/html') ||
    (signature[0] === 0x3c && (signature[1] === 0x21 || signature[1] === 0x68))
  if (looksHTML) {
    throw new Error('Il server ha restituito una pagina HTML invece del documento. Verificare autenticazione, instradamento /api e versione del backend.')
  }
  if (item.content_type.toLowerCase().includes('pdf') && !isPDF) {
    throw new Error('La risposta non contiene un PDF valido (firma %PDF- assente). Il file non è stato scaricato.')
  }
  return new Blob([blob], { type: isPDF ? 'application/pdf' : (contentType || item.content_type || 'application/octet-stream') })
}

async function openDocumentPreview(item: HomeCareDocument) {
  if (!canPreviewDocument(item)) return
  revokePreviewURL()
  previewDocumentItem.value = item
  previewError.value = ''
  previewLoading.value = true
  try {
    const blob = await fetchDocumentBlob(item, 'preview')
    if (previewDocumentItem.value?.id !== item.id) return
    previewObjectURL = URL.createObjectURL(blob)
    previewDocumentURL.value = previewObjectURL
    previewDocumentBlob.value = blob
  } catch (error: any) {
    previewError.value = error?.message || 'Impossibile caricare il documento.'
  } finally {
    previewLoading.value = false
  }
}
function closeDocumentPreview() {
  previewDocumentItem.value = null
  previewLoading.value = false
  previewError.value = ''
  revokePreviewURL()
}
async function downloadPreviewDocument() {
  if (previewDocumentItem.value) await downloadDocument(previewDocumentItem.value)
}

async function downloadDocument(item: HomeCareDocument) {
  try {
    const blob = await fetchDocumentBlob(item, 'download')
    const objectURL = URL.createObjectURL(blob)
    const anchor = document.createElement('a')
    anchor.href = objectURL
    anchor.rel = 'noopener'
    anchor.download = item.filename
    document.body.appendChild(anchor)
    anchor.click()
    anchor.remove()
    // iOS may ignore the download attribute and open the PDF viewer instead;
    // in either case the object URL contains verified PDF bytes, never HTML.
    window.setTimeout(() => URL.revokeObjectURL(objectURL), 60_000)
  } catch (error: any) {
    notify.error('Download non riuscito', error?.message || 'Il server non ha restituito il documento.')
  }
}

async function deleteDocument(item: HomeCareDocument) {
  if (!window.confirm(`Eliminare il documento “${item.title}”?`)) return
  try {
    await apiClient.delete(`/api/v1/home-care/documents/${encodeURIComponent(item.id)}`)
    notify.success('Documento eliminato', item.title)
    await loadData()
  } catch (error: any) {
    notify.error('Eliminazione non riuscita', error?.message || 'Controlla i permessi.')
  }
}

async function recordMeterReading() {
  const value = Number(readingValue.value)
  if (!selectedMeterId.value || !readingValue.value.trim() || !Number.isFinite(value) || value < 0) return
  try {
    const result = await apiClient.post<UtilityMeterReading>(
      `/api/v1/energy/utility-meters/${encodeURIComponent(selectedMeterId.value)}/readings`,
      { reading: value }
    )
    readingValue.value = ''
    if (result.reset_detected) {
      notify.error('Reset contatore rilevato', 'Il valore è stato registrato senza conteggiare un delta negativo.')
    } else {
      notify.success('Lettura registrata', `Consumo dal precedente rilievo: ${result.consumption_delta} ${result.unit}.`)
    }
    await Promise.all([loadMeterReadings(), loadData()])
  } catch (error: any) {
    notify.error('Lettura non salvata', error?.message || 'Verifica il valore inserito.')
  }
}

async function createAnomalyTask(alert: AnomalyAlert) {
  try {
    const result = await apiClient.post<{ task_id: string; created: boolean }>(
      `/api/v1/home-care/anomalies/${encodeURIComponent(alert.id)}/task`, {}
    )
    notify.success('Anomalia trasformata in attività', `Faccenda collegata: ${result.task_id}`)
    await loadData()
  } catch (error: any) {
    notify.error('Conversione non riuscita', error?.message || 'Impossibile creare la faccenda.')
  }
}

function setTab(tab: Tab) {
  activeTab.value = tab
  if (tab === 'documents' && !props.manualsOnly) {
    documentCategoryFilter.value = 'all'
    documentAssetFilter.value = ''
  }
}
function handleQuickAddCreated(event: Event) {
  const type = (event as CustomEvent<{ type?: string }>).detail?.type
  if (type === 'maintenance') void loadData()
}
onMounted(() => {
  window.addEventListener('domus:resource-created', handleQuickAddCreated)
  void loadData()
})
onUnmounted(() => {
  window.removeEventListener('domus:resource-created', handleQuickAddCreated)
})
</script>

<template>
  <div class="home-care-view">
    <header class="page-header">
      <div>
        <div class="eyebrow">DOMUS · CASA</div>
        <h1>{{ props.manualsOnly ? t('manuals.title') : t('homeCare.title', 'Impianti e manutenzioni') }}</h1>
        <p>{{ props.manualsOnly ? t('manuals.description') : t('homeCare.subtitle', 'Un unico registro per impianti, scadenze, consumi, documenti ed emergenze.') }}</p>
      </div>
      <button class="action-btn secondary" type="button" :disabled="loading" @click="loadData">
        <RefreshCw :size="16" :class="{ spinning: loading }" />
        Aggiorna
      </button>
    </header>

    <div v-if="pageError" class="page-error" role="alert">{{ pageError }}</div>

    <section v-if="!props.manualsOnly" class="summary-grid" aria-label="Riepilogo casa">
      <article class="summary-card">
        <span class="summary-icon"><Wrench :size="19" /></span>
        <div><strong>{{ summary.assets_active }}</strong><span>Impianti attivi</span></div>
        <small>{{ summary.assets_total }} registrati</small>
      </article>
      <article class="summary-card" :class="{ danger: summary.maintenance_overdue > 0 }">
        <span class="summary-icon"><AlertTriangle :size="19" /></span>
        <div><strong>{{ summary.maintenance_overdue }}</strong><span>Interventi scaduti</span></div>
        <small>{{ summary.maintenance_open }} aperti</small>
      </article>
      <article class="summary-card">
        <span class="summary-icon"><CalendarClock :size="19" /></span>
        <div><strong>{{ summary.maintenance_due_30_days }}</strong><span>In scadenza</span></div>
        <small>Prossimi 30 giorni</small>
      </article>
      <article class="summary-card" :class="{ danger: summary.warranty_expired > 0 }">
        <span class="summary-icon"><ShieldAlert :size="19" /></span>
        <div><strong>{{ summary.warranty_due_30_days + summary.warranty_expired }}</strong><span>Garanzie da verificare</span></div>
        <small>{{ summary.warranty_expired }} scadute · {{ summary.warranty_due_30_days }} entro 30 giorni</small>
      </article>
      <article class="summary-card">
        <span class="summary-icon"><FileText :size="19" /></span>
        <div><strong>{{ summary.documents_total }}</strong><span>Documenti</span></div>
        <small>Manuali, fatture e garanzie</small>
      </article>
    </section>

    <nav v-if="!props.manualsOnly" class="tabs" aria-label="Sezioni gestione casa">
      <button :class="{ active: activeTab === 'assets' }" @click="setTab('assets')"><Wrench :size="16" /> Impianti e consumi</button>
      <button :class="{ active: activeTab === 'documents' }" @click="setTab('documents')"><FileText :size="16" /> Documenti</button>
      <button :class="{ active: activeTab === 'emergencies' }" @click="setTab('emergencies')"><ShieldAlert :size="16" /> Emergenze</button>
      <button :class="{ active: activeTab === 'reliability' }" @click="setTab('reliability')"><Gauge :size="16" /> Affidabilità</button>
    </nav>

    <section v-if="activeTab === 'assets'" class="tab-content">
      <div class="section-heading">
        <div><h2>Registro prodotti e impianti</h2><p>Registra impianti installati e prodotti domestici, con marca, modello, posizione, acquisto e garanzia.</p></div>
        <div v-if="auth.isAdmin" class="heading-actions">
          <button class="action-btn secondary" type="button" @click="showMaintenanceForm = true"><CalendarClock :size="16" /> Pianifica intervento</button>
          <button class="action-btn secondary" type="button" @click="openAssetForm({ category: 'product' })"><Plus :size="16" /> Nuovo prodotto</button>
          <button class="action-btn primary" type="button" @click="openAssetForm()"><Plus :size="16" /> Nuovo impianto</button>
        </div>
      </div>

      <div class="asset-filters">
        <input v-model="assetSearch" type="search" aria-label="Cerca prodotto o impianto" placeholder="Cerca per nome, marca o modello…" />
        <select v-model="assetLocationFilter" aria-label="Filtra per luogo"><option value="">Tutti i luoghi</option><option v-for="location in assetLocations" :key="location" :value="location">{{ location }}</option></select>
        <select v-model="assetCategoryFilter" aria-label="Filtra per tipo"><option value="all">Tutti i tipi</option><option value="boiler">Caldaia</option><option value="air_conditioner">Climatizzatore</option><option value="filter">Filtro</option><option value="appliance">Elettrodomestico</option><option value="photovoltaic">Fotovoltaico</option><option value="electrical">Impianto elettrico</option><option value="plumbing">Idraulica</option><option value="safety">Sicurezza</option><option value="product">Prodotto</option><option value="other">Altro</option></select>
      </div>
      <div v-if="visibleAssets.length" class="asset-grid">
        <article v-for="asset in visibleAssets" :key="asset.id" class="content-card asset-card">
          <div class="asset-card-top">
            <span class="category-pill">{{ categoryName(asset.category) }}</span>
            <span class="status-dot" :class="{ inactive: !asset.active }">{{ asset.active ? 'Attivo' : 'Disattivato' }}</span>
          </div>
          <h3>{{ asset.name }}</h3>
          <p class="muted">{{ [asset.manufacturer, asset.model].filter(Boolean).join(' · ') || 'Marca e modello non indicati' }}</p>
          <dl class="asset-details">
            <div v-if="asset.location"><dt>Posizione</dt><dd>{{ asset.location }}</dd></div>
            <div v-if="asset.serial_number"><dt>Matricola</dt><dd>{{ asset.serial_number }}</dd></div>
            <div v-if="asset.installed_at"><dt>Installazione</dt><dd>{{ formatDate(asset.installed_at) }}</dd></div>
            <div v-if="asset.purchased_at"><dt>Acquisto</dt><dd>{{ formatDate(asset.purchased_at) }}</dd></div>
            <div v-if="asset.expected_life_years"><dt>Vita utile stimata</dt><dd>{{ asset.expected_life_years }} anni</dd></div>
            <div v-if="asset.warranty_until"><dt>Garanzia fino al</dt><dd :class="{ overdue: Date.parse(asset.warranty_until) < Date.now() }">{{ formatDate(asset.warranty_until) }}</dd></div>
            <div v-if="asset.installer"><dt>Installatore</dt><dd>{{ asset.installer }}</dd></div>
          </dl>
          <p v-if="asset.notes" class="asset-notes">{{ asset.notes }}</p>
          <div class="card-footer">
            <span>{{ maintenance.filter(item => item.asset_id === asset.id).length }} interventi</span>
            <div class="asset-document-actions">
              <button v-if="assetDocumentsCount(asset.id)" type="button" class="text-action" :aria-label="`Apri documenti di ${asset.name}`" @click="openAssetDocuments(asset)">
                <FileText :size="14" /> Documenti ({{ assetDocumentsCount(asset.id) }})
              </button>
              <button v-if="auth.isAdmin" type="button" class="text-action" @click="openDocumentForm(asset.id)">Aggiungi documento <UploadCloud :size="14" /></button>
            </div>
          </div>
          <div v-if="auth.isAdmin" class="asset-management-actions">
            <button class="icon-action" type="button" :disabled="saving"  :aria-label="`Modifica ${asset.category === 'product' ? 'prodotto' : 'impianto'} ${asset.name}`" @click="openAssetForm(asset)"><Pencil :size="17" /></button>
            <button class="icon-action danger-action" type="button" :disabled="saving" :aria-label="`Elimina ${asset.category === 'product' ? 'prodotto' : 'impianto'} ${asset.name}`" @click="deleteAsset(asset)"><Trash2 :size="17" /></button>
          </div>
        </article>
      </div>
      <div v-else class="empty-state"><Wrench :size="30" /><strong>{{ assets.length ? 'Nessun risultato' : 'Nessun prodotto o impianto registrato' }}</strong><span>{{ assets.length ? 'Modifica la ricerca o i filtri per visualizzare altri elementi.' : 'Aggiungi un impianto o un prodotto per iniziare a gestire posizione, documenti e garanzie.' }}</span></div>

      <div class="section-heading maintenance-heading">
        <div><h2>Manutenzioni e scadenze</h2><p>Le attività possono essere trasferite alle Faccende di Domus per assegnazione e notifiche.</p></div>
        <RouterLink class="text-action" to="/chores">Apri Faccende <ExternalLink :size="14" /></RouterLink>
      </div>
      <div v-if="maintenance.length" class="content-card table-card">
        <div v-for="item in maintenance" :key="item.id" class="maintenance-row">
          <div class="maintenance-main">
            <span class="maintenance-state" :class="{ overdue: isOverdue(item), done: item.status === 'completed', cancelled: item.status === 'cancelled' }">
              <CheckCircle2 v-if="item.status === 'completed'" :size="16" />
              <AlertTriangle v-else-if="isOverdue(item)" :size="16" />
              <CalendarClock v-else :size="16" />
            </span>
            <div><strong>{{ item.title }}</strong><small>{{ assetName(item.asset_id) }} · {{ item.kind || 'Intervento' }}</small><small v-if="item.purchase_item">Da acquistare: {{ item.purchase_item }}</small></div>
          </div>
          <div class="maintenance-date">{{ item.due_at ? formatDate(item.due_at) : 'Senza scadenza' }}<small v-if="item.appointment_at">Appuntamento: {{ formatDate(item.appointment_at) }}</small></div>
          <div class="maintenance-cost">{{ euro(item.cost_eur) }}</div>
          <div class="maintenance-actions">
            <span v-if="item.chore_id" class="linked-pill"><CheckCircle2 :size="13" /> Faccenda collegata</span>
            <button v-else-if="auth.isAdmin && item.status === 'planned' && item.due_at" class="small-action" type="button" @click="createMaintenanceChore(item)">Crea faccenda</button>
            <span v-if="item.calendar_event_id" class="linked-pill"><CheckCircle2 :size="13" /> Calendario</span>
            <button v-else-if="auth.isAdmin && item.status === 'planned' && item.appointment_at" class="small-action" type="button" @click="createMaintenanceAppointment(item)">Crea appuntamento</button>
            <span v-if="item.shopping_item_id" class="linked-pill"><CheckCircle2 :size="13" /> Acquisto</span>
            <button v-else-if="auth.isAdmin && item.status === 'planned' && item.purchase_item" class="small-action" type="button" @click="createMaintenanceShoppingItem(item)">Aggiungi alla spesa</button>
            <button v-if="auth.isAdmin && item.status === 'planned'" class="icon-action" type="button" :aria-label="`Completa ${item.title}`" @click="completeMaintenance(item)"><CheckCircle2 :size="17" /></button>
          </div>
        </div>
      </div>
      <div v-else class="empty-inline">Nessun intervento pianificato. Aggiungi una revisione o una sostituzione filtro.</div>

      <div class="section-heading consumption-heading">
        <div><h2>Controllo consumi domestici</h2><p>Riepilogo delle letture registrate per elettricità, gas e acqua.</p></div>
        <RouterLink class="text-action" to="/energy">Dashboard energia <ExternalLink :size="14" /></RouterLink>
      </div>
      <div class="consumption-grid">
        <article class="content-card consumption-card">
          <span class="muted">Elettricità</span><strong>{{ (utilitySummary?.electricity?.total_consumption || 0).toLocaleString('it-IT') }} kWh</strong>
          <small>{{ euro(utilitySummary?.electricity?.cost_eur) }}</small>
        </article>
        <article class="content-card consumption-card">
          <span class="muted">Gas</span><strong>{{ (utilitySummary?.gas?.total_consumption || 0).toLocaleString('it-IT') }} m³</strong>
          <small>{{ euro(utilitySummary?.gas?.cost_eur) }}</small>
        </article>
        <article class="content-card consumption-card">
          <span class="muted">Acqua</span><strong>{{ (utilitySummary?.water?.total_consumption || 0).toLocaleString('it-IT') }} L</strong>
          <small>{{ euro(utilitySummary?.water?.cost_eur) }}</small>
        </article>
        <article class="content-card consumption-card total">
          <span class="muted">Totale stimato</span><strong>{{ euro(utilitySummary?.total_cost_eur) }}</strong>
          <small>Valore dalle letture attuali e dalle tariffe impostate</small>
        </article>
      </div>
      <div v-if="meters.length" class="content-card meter-panel">
        <div class="meter-panel-heading">
          <div><h3>Storico contatori</h3><p>Ogni rilievo calcola differenza e costo dal campione precedente.</p></div>
          <select v-model="selectedMeterId" aria-label="Seleziona contatore" @change="loadMeterReadings">
            <option v-for="meter in meters" :key="meter.id" :value="meter.id">{{ meter.name }} · {{ meter.unit }}</option>
          </select>
        </div>
        <form v-if="auth.isAdmin && selectedMeter" class="reading-form" @submit.prevent="recordMeterReading">
          <label>Nuova lettura ({{ selectedMeter.unit }})<input v-model="readingValue" inputmode="decimal" type="number" min="0" step="any" required /></label>
          <button class="action-btn primary" type="submit">Registra lettura</button>
        </form>
        <div v-if="meterReadings.length" class="reading-list">
          <div v-for="reading in meterReadings" :key="reading.id" class="reading-row">
            <span>{{ formatDate(reading.recorded_at) }}</span>
            <strong>{{ reading.reading.toLocaleString('it-IT') }} {{ reading.unit }}</strong>
            <span>+{{ reading.consumption_delta.toLocaleString('it-IT') }} {{ reading.unit }}</span>
            <span>{{ euro(reading.cost_eur) }}</span>
            <em v-if="reading.reset_detected">Reset</em>
          </div>
        </div>
        <div v-else class="empty-inline">Non ci sono ancora letture storiche per questo contatore.</div>
      </div>
    </section>

    <section v-else-if="props.manualsOnly || activeTab === 'documents'" class="tab-content">
      <div class="section-heading">
        <div><h2>{{ props.manualsOnly ? t('manuals.sectionTitle') : t('manuals.archiveTitle') }}</h2><p>{{ props.manualsOnly ? t('manuals.sectionDescription') : t('manuals.archiveDescription') }}</p></div>
        <button v-if="auth.isAdmin" class="action-btn primary" type="button" @click="openDocumentForm()"><UploadCloud :size="16" /> {{ t('manuals.add') }}</button>
      </div>
      <div class="document-note"><ShieldAlert :size="18" /><span>{{ t('manuals.fileNote') }}</span></div>
      <div class="document-note"><Eye :size="18" /><span>Anteprima nel browser per PDF, immagini e file di testo. I documenti Word ed Excel restano disponibili per il download.</span></div>
      <div class="document-filters">
        <input v-model="documentSearch" type="search" :placeholder="t('manuals.search')" :aria-label="t('manuals.searchAria')" />
        <select v-if="!props.manualsOnly" v-model="documentCategoryFilter" :aria-label="t('manuals.filterAria')">
          <option value="all">{{ t('manuals.allCategories') }}</option>
          <option value="manual">{{ t('manuals.categories.manual') }}</option>
          <option value="invoice">{{ t('manuals.categories.invoice') }}</option>
          <option value="warranty">{{ t('manuals.categories.warranty') }}</option>
          <option value="certificate">{{ t('manuals.categories.certificate') }}</option>
          <option value="installation">{{ t('manuals.categories.installation') }}</option>
          <option value="other">{{ t('manuals.categories.other') }}</option>
        </select>
      </div>
      <div v-if="documentAssetFilter" class="document-filter-context">
        <span>Documenti associati a <strong>{{ assetName(documentAssetFilter) }}</strong></span>
        <button type="button" @click="documentAssetFilter = ''">Mostra tutti</button>
      </div>
      <div v-if="visibleDocuments.length" class="document-grid">
        <article v-for="item in visibleDocuments" :key="item.id" class="content-card document-card">
          <div class="document-icon"><FileText :size="22" /></div>
          <div class="document-info"><span class="category-pill">{{ t('manuals.categories.' + item.category) }}</span><h3>{{ item.title }}</h3><p>{{ item.filename }}</p><small>{{ formatBytes(item.size_bytes) }} · {{ formatDate(item.created_at) }}</small>
            <small v-if="documentAssetId(item)">{{ assetName(documentAssetId(item)) }}<span v-if="assetPurchasedAt(documentAssetId(item))"> · {{ t('manuals.purchasedOn', { date: assetPurchasedAt(documentAssetId(item)) }) }}</span></small>
            <small v-if="item.stored_size_bytes">{{ t('manuals.storage', { size: formatBytes(item.stored_size_bytes) }) }}{{ item.content_encoding === 'gzip' ? ' · ' + t('manuals.compressed') : '' }}</small>
            <a v-if="safeExternalUrl(item.source_url)" class="source-link" :href="safeExternalUrl(item.source_url)" target="_blank" rel="noopener noreferrer">{{ t('manuals.originalPdf') }} <ExternalLink :size="13" /></a>
          </div>
          <div class="document-actions">
            <button v-if="canPreviewDocument(item)" class="icon-action" type="button" :aria-label="`Anteprima ${item.title}`" title="Visualizza anteprima" @click="openDocumentPreview(item)"><Eye :size="17" /></button>
            <span v-else class="preview-unavailable" title="Formato non visualizzabile nel browser">Solo download</span>
            <button v-if="auth.isAdmin" class="icon-action" type="button" :aria-label="`Modifica ${item.title}`" title="Modifica documento e file associato" @click="openEditDocumentForm(item)"><Pencil :size="17" /></button>
            <button class="icon-action" type="button" :aria-label="`Scarica ${item.title}`" title="Scarica file" @click="downloadDocument(item)"><Download :size="17" /></button>
            <button v-if="auth.isAdmin" class="icon-action danger-action" type="button" :aria-label="`Elimina ${item.title}`" @click="deleteDocument(item)"><Trash2 :size="17" /></button>
          </div>
        </article>
      </div>
      <div v-else class="empty-state"><FileText :size="30" /><strong>{{ documentSearch || documentCategoryFilter !== 'all' ? t('manuals.noResults') : props.manualsOnly ? t('manuals.emptyManualTitle') : t('manuals.emptyTitle') }}</strong><span>{{ props.manualsOnly ? t('manuals.emptyManualDescription') : t('manuals.emptyDescription') }}</span></div>
    </section>

    <section v-else-if="activeTab === 'emergencies'" class="tab-content">
      <div class="section-heading">
        <div><h2>Gestione emergenze</h2><p>Procedure rapide e collegamento agli eventi registrati dal motore di sicurezza.</p></div>
        <span class="status-pill" :class="{ danger: safetyStatus?.is_latched }">
          {{ safetyStatus?.is_latched ? 'Emergenza attiva' : 'Nessuna emergenza attiva' }}
        </span>
      </div>
      <div class="emergency-callout"><ShieldAlert :size="22" /><div><strong>In caso di pericolo immediato chiama i soccorsi</strong><p><a href="tel:112">112 · Numero unico di emergenza</a> <span> | </span><a href="tel:115">115 · Vigili del Fuoco</a>. Allontanati dalla zona pericolosa e non rientrare finché non è stata dichiarata sicura.</p></div></div>
      <div class="procedure-grid">
        <article class="content-card procedure-card">
          <span class="procedure-symbol fire">1</span><h3>Incendio o fumo</h3>
          <ol><li>Avvisa le persone presenti e raggiungi un luogo sicuro usando le vie di fuga.</li><li>Non usare ascensori e non rientrare per recuperare oggetti.</li><li>Chiama 112/115 da fuori dall'edificio e segnala eventuali persone in pericolo.</li><li>Non tentare di spegnere un incendio che non sia gestibile senza esporti al fumo o alle fiamme.</li></ol>
        </article>
        <article class="content-card procedure-card">
          <span class="procedure-symbol gas">2</span><h3>Sospetta fuga di gas</h3>
          <ol><li>Non accendere fiamme e non azionare interruttori, campanelli o apparecchi elettrici.</li><li>Se puoi farlo senza rischi, apri porte e finestre e chiudi la valvola generale del gas.</li><li>Evacua l'edificio e allontanati prima di usare il telefono.</li><li>Chiama 112/115 o il pronto intervento del distributore da una posizione sicura.</li></ol>
        </article>
        <article class="content-card procedure-card">
          <span class="procedure-symbol water">3</span><h3>Perdita d'acqua</h3>
          <ol><li>Se l'acqua è vicina a prese o apparecchi elettrici, non attraversare la zona e non toccare gli interruttori.</li><li>Se è sicuro, chiudi la valvola generale dell'acqua.</li><li>Proteggi le persone e limita i danni senza esporti a rischi elettrici o strutturali.</li><li>Contatta un idraulico; in caso di pericolo per persone o edificio chiama i soccorsi.</li></ol>
        </article>
        <article class="content-card procedure-card">
          <span class="procedure-symbol power">4</span><h3>Blackout</h3>
          <ol><li>Usa una torcia, non candele vicino a materiali infiammabili o a possibili fughe di gas.</li><li>Verifica il quadro elettrico solo se è asciutto, integro e puoi farlo senza rischio.</li><li>Scollega gli apparecchi sensibili e lascia libera la ventilazione del frigorifero.</li><li>Se il blackout interessa parti comuni o la rete, contatta il distributore; non intervenire su linee elettriche.</li></ol>
        </article>
      </div>
      <div class="section-heading secondary-heading"><div><h2>Allarmi e incidenti registrati</h2><p>Gli eventi restano nello storico anche dopo la presa in carico.</p></div><RouterLink class="text-action" to="/logbook">Registro eventi <ExternalLink :size="14" /></RouterLink></div>
      <div v-if="anomalies.length" class="content-card alert-list">
        <div v-for="alert in anomalies" :key="alert.id" class="alert-row">
          <AlertTriangle :size="18" :class="{ 'alert-critical': alert.severity === 'critical' }" />
          <div class="alert-copy"><strong>{{ alert.title }}</strong><small>{{ alert.description }} · {{ formatDate(alert.created_at) }}</small></div>
          <span class="severity-pill" :class="alert.severity">{{ alert.severity }}</span>
          <button v-if="auth.isAdmin" class="small-action" type="button" @click="createAnomalyTask(alert)">Crea faccenda</button>
        </div>
      </div>
      <div v-else class="empty-inline">Nessuna anomalia attiva registrata.</div>
      <div v-if="incidents.length" class="content-card incident-list">
        <h3>Incidenti safe-stop</h3>
        <div v-for="incident in incidents" :key="incident.id" class="incident-row">
          <span><strong>{{ incident.hazard }}</strong><small>{{ incident.location || incident.source_sensor }}</small></span>
          <span>{{ formatDate(incident.occurred_at) }}</span>
          <span :class="{ overdue: !incident.success }">{{ incident.success ? 'Intervento completato' : 'Intervento da verificare' }}</span>
        </div>
      </div>
      <div class="document-note"><Gauge :size="18" /><span>Monitor acqua: <strong>{{ waterStatus?.status || 'non disponibile' }}</strong><template v-if="waterStatus?.flow_l_min !== undefined"> · portata {{ waterStatus.flow_l_min }} L/min</template><template v-if="waterStatus?.last_seen_at"> · ultimo dato {{ formatDate(waterStatus.last_seen_at) }}</template>. La lettura è disponibile solo se il sensore di flusso è configurato.</span></div>
      <div class="document-note"><AlertTriangle :size="18" /><span>Le procedure sono una guida di primo intervento e non sostituiscono i soccorsi o un tecnico qualificato. Il safe-stop Domus può agire soltanto sugli attuatori realmente configurati; la presenza di una valvola registrata non certifica che sia fisicamente collegata.</span></div>
      <div class="document-note"><CalendarClock :size="18" /><span>Gli allarmi inviano una notifica a tutta la famiglia tramite il bus Domus; se il safe-stop resta attivo, sono previsti tre solleciti automatici a 1, 3 e 5 minuti. Il reset autorizzato interrompe i successivi solleciti. L’escalation non effettua chiamate telefoniche automatiche.</span></div>
    </section>

    <section v-else class="tab-content">
      <div class="section-heading">
        <div><h2>Affidabilità della casa</h2><p>Dispositivi offline, batterie, sensori non aggiornati e stato dei backup.</p></div>
        <RouterLink class="text-action" to="/settings">Impostazioni e backup <ExternalLink :size="14" /></RouterLink>
      </div>
      <div class="reliability-grid">
        <article class="content-card reliability-card" :class="{ warning: offlineDevices.length > 0 }">
          <WifiOff :size="22" /><strong>{{ offlineDevices.length }}</strong><span>Dispositivi offline</span>
          <RouterLink to="/devices">Apri dispositivi</RouterLink>
        </article>
        <article class="content-card reliability-card" :class="{ warning: lowBatterySensors.length > 0 }">
          <BatteryLow :size="22" /><strong>{{ lowBatterySensors.length }}</strong><span>Batterie al 20% o meno</span>
          <small>Valore letto dagli attributi delle entità</small>
        </article>
        <article class="content-card reliability-card" :class="{ warning: staleSensors.length > 0 }">
          <AlertTriangle :size="22" /><strong>{{ staleSensors.length }}</strong><span>Sensori fermi da oltre 24 ore</span>
          <small>Esclusi gli stati unknown/unavailable</small>
        </article>
        <article class="content-card reliability-card">
          <ShieldAlert :size="22" /><strong>{{ systemHealth?.status || '—' }}</strong><span>Stato hub</span>
          <small>{{ systemHealth?.database || 'Verifica dettagli nelle impostazioni' }}</small>
        </article>
      </div>
      <div class="reliability-columns">
        <article class="content-card">
          <h3>Dispositivi non raggiungibili</h3>
          <div v-if="offlineDevices.length" class="health-list">
            <div v-for="device in offlineDevices" :key="device.id"><WifiOff :size="16" /><span>{{ device.name }}</span><small>{{ device.manufacturer || device.integration_id }}</small></div>
          </div>
          <div v-else class="healthy-state"><CheckCircle2 :size="18" /> Tutti i dispositivi registrati risultano online.</div>
        </article>
        <article class="content-card">
          <h3>Batterie da sostituire</h3>
          <div v-if="lowBatterySensors.length" class="health-list">
            <div v-for="entry in lowBatterySensors" :key="entry.entity.id"><BatteryLow :size="16" /><span>{{ entry.entity.name }}</span><strong>{{ Math.round(entry.battery) }}%</strong></div>
          </div>
          <div v-else class="healthy-state"><CheckCircle2 :size="18" /> Nessuna batteria sotto il 20% è stata rilevata.</div>
        </article>
        <article class="content-card">
          <h3>Ultime misure sensori</h3>
          <div v-if="staleSensors.length" class="health-list">
            <div v-for="entity in staleSensors.slice(0, 8)" :key="entity.id"><AlertTriangle :size="16" /><span>{{ entity.name }}</span><small>{{ formatDate(entity.last_updated_at || entity.last_updated || entity.last_changed_at || entity.last_changed) }}</small></div>
          </div>
          <div v-else class="healthy-state"><CheckCircle2 :size="18" /> Nessun sensore supera la soglia di 24 ore.</div>
        </article>
        <article class="content-card">
          <h3>Backup remoto</h3>
          <div v-if="backupConfig">
            <p class="backup-state" :class="{ warning: !backupConfig.enabled }">{{ backupConfig.enabled ? 'Pianificazione attiva' : 'Pianificazione disattivata' }}</p>
            <p class="muted">{{ backupConfig.destination?.type || 'Destinazione non indicata' }} · conservazione {{ backupConfig.retention_days || '—' }} giorni</p>
          </div>
          <div v-else class="muted">Configurazione backup non disponibile o non autorizzata.</div>
          <div v-if="lastBackup" class="last-backup"><strong>Ultimo archivio: {{ lastBackup.status }}</strong><small>{{ formatDate(lastBackup.created_at) }} · {{ lastBackup.filename }}</small><small v-if="lastBackup.error_message" class="overdue">{{ lastBackup.error_message }}</small></div>
          <div v-else class="muted">Nessun record di backup remoto restituito.</div>
          <RouterLink class="text-action" to="/settings">Configura e verifica i backup <ExternalLink :size="14" /></RouterLink>
        </article>
      </div>
      <div class="document-note"><ShieldAlert :size="18" /><span>Domus contiene già la verifica in dry-run dell'archivio di backup (decrittazione, struttura TAR/GZIP e checksum) e le diagnostiche del supervisor. Questa schermata mostra i segnali disponibili: non esegue un ripristino reale né dichiara verificato un backup solo perché è stato creato.</span></div>
    </section>

    <div v-if="showAssetForm" class="modal-backdrop" @click.self="closeAssetForm">
      <form class="modal-card" data-testid="asset-form" @submit.prevent="saveAsset">
        <div class="modal-heading"><div><h2>{{ editingAssetId ? (assetForm.category === 'product' ? 'Modifica prodotto' : 'Modifica impianto') : (assetForm.category === 'product' ? 'Nuovo prodotto' : 'Nuovo impianto') }}</h2><p>Registra nome, categoria, posizione, marca e informazioni di acquisto.</p></div><button class="icon-action" type="button" aria-label="Chiudi" @click="closeAssetForm"><X :size="18" /></button></div>
        <label>Nome prodotto / impianto *<input v-model="assetForm.name" required maxlength="150" placeholder="Es. Caldaia piano terra o detergente superfici" /></label>
        <div class="form-grid">
          <label>Categoria<select v-model="assetForm.category"><option value="boiler">Caldaia</option><option value="air_conditioner">Climatizzatore</option><option value="filter">Filtro</option><option value="appliance">Elettrodomestico</option><option value="photovoltaic">Fotovoltaico</option><option value="electrical">Impianto elettrico</option><option value="plumbing">Idraulica</option><option value="safety">Sicurezza</option><option value="product">Prodotto</option><option value="other">Altro</option></select></label>
          <label>Posizione<input v-model="assetForm.location" placeholder="Locale tecnico, cucina…" /></label>
          <label>Marca<input v-model="assetForm.manufacturer" /></label>
          <label>Modello<input v-model="assetForm.model" /></label>
          <label>Matricola<input v-model="assetForm.serial_number" /></label>
          <label v-if="assetForm.category !== 'product'">Installatore<input v-model="assetForm.installer" /></label>
          <label v-if="assetForm.category !== 'product'">Data installazione<input v-model="assetForm.installed_at" type="date" /></label>
          <label>Data acquisto<input v-model="assetForm.purchased_at" type="date" /></label>
          <label>Fine garanzia<input v-model="assetForm.warranty_until" type="date" /></label>
          <label>Vita utile stimata (anni)<input v-model.number="assetForm.expected_life_years" type="number" min="0" max="100" /></label>
          <label>Area ID (opzionale)<input v-model="assetForm.area_id" placeholder="ID area Domus" /></label>
          <label>Device ID (opzionale)<input v-model="assetForm.device_id" placeholder="ID dispositivo Domus" /></label>
        </div>
        <label>Note<textarea v-model="assetForm.notes" rows="3" /></label>
        <label v-if="editingAssetId" class="asset-active-toggle"><input v-model="assetForm.active" type="checkbox" /> <span>Impianto attivo</span></label>
        <div class="modal-actions"><button class="action-btn secondary" type="button" @click="closeAssetForm">Annulla</button><button class="action-btn primary" :disabled="saving" type="submit">{{ saving ? 'Salvataggio…' : editingAssetId ? 'Aggiorna elemento' : 'Salva elemento' }}</button></div>
      </form>
    </div>

    <div v-if="showMaintenanceForm" class="modal-backdrop" @click.self="showMaintenanceForm = false">
      <form class="modal-card" data-testid="maintenance-form" @submit.prevent="saveMaintenance">
        <div class="modal-heading"><div><h2>Pianifica manutenzione</h2><p>Definisci scadenza, ricorrenza e costo previsto.</p></div><button class="icon-action" type="button" aria-label="Chiudi" @click="showMaintenanceForm = false"><X :size="18" /></button></div>
        <label>Impianto<select v-model="maintenanceForm.asset_id"><option value="">Generale / non associato</option><option v-for="asset in assets" :key="asset.id" :value="asset.id">{{ asset.name }}</option></select></label>
        <label>Intervento *<input v-model="maintenanceForm.title" required maxlength="150" placeholder="Es. Revisione annuale caldaia" /></label>
        <div class="form-grid">
          <label>Tipo<select v-model="maintenanceForm.kind"><option value="inspection">Revisione / controllo</option><option value="cleaning">Pulizia</option><option value="filter">Sostituzione filtro</option><option value="repair">Riparazione</option><option value="warranty">Garanzia</option><option value="other">Altro</option></select></label>
          <label>Scadenza<input v-model="maintenanceForm.due_at" type="datetime-local" /></label>
          <label>Appuntamento tecnico<input v-model="maintenanceForm.appointment_at" type="datetime-local" /></label>
          <label>Ricorrenza<select v-model="maintenanceForm.recurrence"><option value="none">Nessuna</option><option value="monthly">Mensile</option><option value="yearly">Annuale</option><option value="weekly">Settimanale</option><option value="daily">Giornaliera</option></select></label>
          <label>Fornitore / tecnico<input v-model="maintenanceForm.provider" /></label>
          <label>Costo previsto (€)<input v-model.number="maintenanceForm.cost_eur" type="number" min="0" step="0.01" /></label>
          <label>Materiale / ricambio da acquistare<input v-model="maintenanceForm.purchase_item" maxlength="180" placeholder="Es. filtro caldaia modello XYZ" /></label>
        </div>
        <section class="maintenance-auto-links" :aria-label="t('maintenanceAutomation.title')">
          <h3>{{ t('maintenanceAutomation.title') }}</h3>
          <label class="maintenance-auto-link-option">
            <input v-model="maintenanceForm.auto_create_chore" name="auto_create_chore" type="checkbox" />
            <span>{{ t('maintenanceAutomation.createChore') }}</span>
          </label>
          <label class="maintenance-auto-link-option">
            <input v-model="maintenanceForm.auto_create_appointment" name="auto_create_appointment" type="checkbox" />
            <span>{{ t('maintenanceAutomation.createAppointment') }}</span>
          </label>
          <label class="maintenance-auto-link-option">
            <input v-model="maintenanceForm.auto_add_shopping_item" name="auto_add_shopping_item" type="checkbox" />
            <span>{{ t('maintenanceAutomation.addShoppingItem') }}</span>
          </label>
        </section>
        <label>Descrizione<textarea v-model="maintenanceForm.description" rows="3" /></label>
        <div class="modal-actions"><button class="action-btn secondary" type="button" @click="showMaintenanceForm = false">Annulla</button><button class="action-btn primary" :disabled="saving" type="submit">{{ saving ? 'Salvataggio…' : 'Pianifica' }}</button></div>
      </form>
    </div>

    <div v-if="showDocumentForm" class="modal-backdrop" @click.self="showDocumentForm = false">
      <form class="modal-card document-modal-card" @submit.prevent="uploadDocument">
        <div class="modal-heading"><div><h2>{{ editingDocumentId ? 'Modifica manuale / documento' : documentSourceMode === 'url' ? t('manuals.importTitle') : t('manuals.uploadTitle') }}</h2><p>{{ t('manuals.modalDescription') }}</p></div><button class="icon-action" type="button" aria-label="Chiudi" @click="showDocumentForm = false"><X :size="18" /></button></div>
        <div v-if="!editingDocumentId" class="document-source-switch" role="group" aria-label="Origine del documento">
          <button type="button" :class="{ active: documentSourceMode === 'upload' }" @click="documentSourceMode = 'upload'">{{ t('manuals.uploadFromPhone') }}</button>
          <button type="button" :class="{ active: documentSourceMode === 'url' }" @click="documentSourceMode = 'url'">{{ t('manuals.importFromLink') }}</button>
        </div>
        <label>Titolo<input v-model="documentForm.title" placeholder="Es. Manuale lavatrice" /></label>
        <div class="form-grid">
          <label>{{ t('manuals.categoryLabel') }}<select v-model="documentForm.category"><option value="manual">{{ t('manuals.categories.manual') }}</option><option value="invoice">{{ t('manuals.categories.invoice') }}</option><option value="warranty">{{ t('manuals.categories.warranty') }}</option><option value="certificate">{{ t('manuals.categories.certificate') }}</option><option value="installation">{{ t('manuals.categories.installation') }}</option><option value="other">{{ t('manuals.categories.other') }}</option></select></label>
          <label>{{ t('manuals.productLabel') }}<select v-model="documentForm.asset_id"><option value="">{{ t('manuals.productNone') }}</option><option v-for="asset in assets" :key="asset.id" :value="asset.id">{{ asset.name }} · {{ [asset.manufacturer, asset.model].filter(Boolean).join(' ') }}</option></select></label>
        </div>
        <label v-if="documentSourceMode === 'url'">{{ t('manuals.sourceURLLabel') }}<input v-model="documentSourceURL" type="url" inputmode="url" autocomplete="url" required placeholder="https://produttore.it/manuale.pdf" /></label>
        <template v-else>
          <label>{{ editingDocumentId ? 'Sostituisci file (facoltativo)' : t('manuals.fileLabel') }}<input ref="fileInput" type="file" accept=".pdf,.jpg,.jpeg,.png,.webp,.txt,.docx,.xlsx" :required="!editingDocumentId" @change="onFileChange" /></label>
          <p v-if="editingDocumentId" class="document-import-hint">Se non selezioni un nuovo file, quello attualmente associato viene mantenuto.</p>
          <p v-if="selectedFile" class="muted">{{ selectedFile.name }} · {{ formatBytes(selectedFile.size) }}</p>
        </template>
        <p v-if="documentSourceMode === 'url'" class="document-import-hint">{{ t('manuals.sourceHint') }}</p>
        <div class="modal-actions"><button class="action-btn secondary" type="button" @click="showDocumentForm = false">{{ t('manuals.cancel') }}</button><button class="action-btn primary" :disabled="saving || (!editingDocumentId && (documentSourceMode === 'url' ? !documentSourceURL.trim() : !selectedFile))" type="submit">{{ saving ? t('manuals.archiving') : editingDocumentId ? 'Salva modifiche' : documentSourceMode === 'url' ? t('manuals.saveURL') : t('manuals.uploadDocument') }}</button></div>
      </form>
    </div>
    <div v-if="previewDocumentItem" class="modal-backdrop document-preview-backdrop" @click.self="closeDocumentPreview" @keydown.esc="closeDocumentPreview">
      <section class="modal-card document-preview-modal" role="dialog" aria-modal="true" aria-labelledby="document-preview-title">
        <div class="modal-heading">
          <div>
            <h2 id="document-preview-title">{{ previewDocumentItem.title }}</h2>
            <p>{{ previewDocumentItem.filename }} · {{ formatBytes(previewDocumentItem.size_bytes) }}</p>
          </div>
          <button class="icon-action" type="button" aria-label="Chiudi anteprima" @click="closeDocumentPreview"><X :size="18" /></button>
        </div>
        <div class="document-preview-frame">
          <p v-if="previewLoading" class="document-preview-message" role="status">Caricamento e verifica del documento…</p>
          <p v-else-if="previewError" class="document-preview-message document-preview-error" role="alert">{{ previewError }}</p>
          <PdfDocumentPreview
            v-else-if="previewDocumentBlob && isPdfDocument(previewDocumentItem)"
            :blob="previewDocumentBlob"
          />
          <iframe v-else-if="previewDocumentURL" :src="previewDocumentURL" :title="`Anteprima di ${previewDocumentItem.title}`" />
        </div>
        <div class="modal-actions">
          <a v-if="previewDocumentURL" class="action-btn secondary" :href="previewDocumentURL" target="_blank" rel="noopener noreferrer">Apri in nuova scheda <ExternalLink :size="14" /></a>
          <button class="action-btn primary" type="button" :disabled="previewLoading" @click="downloadPreviewDocument"><Download :size="16" /> Scarica</button>
        </div>
      </section>
    </div>
  </div>
</template>

<style scoped>
.home-care-view { max-width: 1440px; margin: 0 auto; padding: 1.5rem; color: var(--text-main); }
.page-header, .section-heading, .modal-heading, .meter-panel-heading { display:flex; align-items:center; justify-content:space-between; gap:1rem; }
.page-header { margin-bottom:1.35rem; }
.page-header h1 { margin:.25rem 0; font-size:clamp(1.55rem,3vw,2.1rem); }
.page-header p, .section-heading p, .meter-panel-heading p, .modal-heading p { margin:.25rem 0 0; color:var(--text-muted); }
.eyebrow { color:var(--text-muted); font-size:.72rem; font-weight:800; letter-spacing:.14em; }
.summary-grid { display:grid; grid-template-columns:repeat(5,minmax(0,1fr)); gap:.8rem; margin-bottom:1.2rem; }
.summary-card, .content-card { background:var(--bg-glass-card); border:1px solid var(--border-subtle,rgba(148,163,184,.18)); border-radius:15px; }
.summary-card { min-height:104px; padding:1rem; display:grid; grid-template-columns:auto 1fr; align-items:center; gap:.3rem .8rem; }
.summary-card > div { display:flex; flex-direction:column; gap:.2rem; }
.summary-card strong { font-size:1.6rem; line-height:1.1; font-variant-numeric:tabular-nums; }
.summary-card span:not(.summary-icon) { color:var(--text-muted); font-size:.85rem; }
.summary-card small { grid-column:2; color:var(--text-muted); font-size:.74rem; }
.summary-icon { width:38px; height:38px; display:grid; place-items:center; border-radius:11px; background:var(--bg-surface-hover); color:var(--text-main); }
.summary-card.danger { border-color:rgba(239,68,68,.4); }
.summary-card.danger .summary-icon { color:#ef4444; }
.tabs { display:flex; overflow-x:auto; gap:.35rem; padding:.35rem; margin-bottom:1.25rem; border:1px solid var(--border-subtle,rgba(148,163,184,.18)); border-radius:13px; background:var(--bg-glass); }
.tabs button { flex:0 0 auto; display:flex; align-items:center; gap:.48rem; padding:.72rem .95rem; border:0; border-radius:9px; color:var(--text-muted); background:transparent; cursor:pointer; font:inherit; font-size:.88rem; }
.tabs button.active { background:var(--bg-surface-hover); color:var(--text-main); font-weight:700; }
.document-filters { display:grid; grid-template-columns:minmax(0,1.5fr) minmax(170px,.7fr); gap:.65rem; }
.document-filters input, .document-filters select { min-width:0; width:100%; min-height:44px; padding:.7rem .8rem; border:1px solid var(--border-subtle,rgba(148,163,184,.25)); border-radius:10px; color:var(--text-main); background:var(--bg-surface); font:inherit; }
.document-source-switch { display:grid; grid-template-columns:1fr 1fr; gap:.4rem; padding:.3rem; background:var(--bg-surface-hover); border-radius:11px; }
.document-source-switch button { min-height:44px; border:0; border-radius:8px; background:transparent; color:var(--text-muted); font:inherit; font-size:.82rem; cursor:pointer; }
.document-source-switch button.active { background:var(--bg-surface); color:var(--text-main); font-weight:750; box-shadow:0 1px 5px rgba(0,0,0,.1); }
.source-link { display:inline-flex; align-items:center; gap:.3rem; margin-top:.3rem; color:var(--accent,#60a5fa); text-decoration:none; font-size:.77rem; font-weight:700; }
.document-import-hint { margin:0; color:var(--text-muted); font-size:.78rem; line-height:1.45; }
.tab-content { display:flex; flex-direction:column; gap:1rem; }
.section-heading { margin:.35rem 0 .2rem; }
.section-heading h2 { margin:0; font-size:1.15rem; }
.heading-actions { display:flex; gap:.5rem; }
.action-btn { display:inline-flex; align-items:center; justify-content:center; gap:.5rem; border:1px solid transparent; border-radius:10px; padding:.68rem .9rem; font:inherit; font-size:.86rem; font-weight:650; cursor:pointer; }
.action-btn:disabled { opacity:.55; cursor:not-allowed; }
.action-btn.primary { background:var(--accent,#2563eb); color:white; }
.action-btn.secondary { border-color:var(--border-subtle,rgba(148,163,184,.25)); color:var(--text-main); background:var(--bg-surface); }
.asset-filters { display:grid; grid-template-columns:minmax(0,1.5fr) minmax(150px,.8fr) minmax(150px,.8fr); gap:.65rem; }
.asset-filters input, .asset-filters select { min-width:0; width:100%; min-height:44px; padding:.7rem .8rem; border:1px solid var(--border-subtle,rgba(148,163,184,.25)); border-radius:10px; color:var(--text-main); background:var(--bg-surface); font:inherit; }
.asset-grid { display:grid; grid-template-columns:repeat(3,minmax(0,1fr)); gap:.8rem; }
.content-card { padding:1rem; min-width:0; }
.asset-card { display:flex; flex-direction:column; }
.asset-management-actions { display:flex; justify-content:flex-end; gap:.4rem; margin-top:.65rem; padding-top:.65rem; border-top:1px solid var(--border-subtle,rgba(148,163,184,.14)); }
.asset-active-toggle { display:flex!important; flex-direction:row!important; align-items:center; gap:.55rem!important; }
.asset-active-toggle input { width:auto!important; min-height:0!important; padding:0!important; accent-color:var(--accent,#2563eb); }
.asset-card-top { display:flex; align-items:center; justify-content:space-between; gap:.5rem; }
.category-pill, .status-pill, .severity-pill, .linked-pill { display:inline-flex; align-items:center; gap:.3rem; padding:.25rem .55rem; border-radius:999px; background:var(--bg-surface-hover); color:var(--text-muted); font-size:.7rem; font-weight:700; text-transform:capitalize; }
.status-dot { color:#16a34a; font-size:.72rem; }
.status-dot.inactive { color:var(--text-muted); }
.asset-card h3 { margin:.85rem 0 .1rem; font-size:1.02rem; }
.muted, .asset-card .muted { color:var(--text-muted); font-size:.82rem; }
.asset-details { display:grid; grid-template-columns:1fr 1fr; gap:.65rem; margin:1rem 0; }
.asset-details div { min-width:0; }
.asset-details dt { color:var(--text-muted); font-size:.68rem; }
.asset-details dd { margin:.15rem 0 0; overflow-wrap:anywhere; font-size:.8rem; }
.asset-notes { color:var(--text-muted); font-size:.8rem; }
.card-footer { display:flex; justify-content:space-between; align-items:center; gap:.5rem; border-top:1px solid var(--border-subtle,rgba(148,163,184,.14)); padding-top:.7rem; margin-top:auto; color:var(--text-muted); font-size:.73rem; }
.asset-document-actions { display:flex; align-items:center; justify-content:flex-end; flex-wrap:wrap; gap:.35rem .7rem; }
.text-action { display:inline-flex; align-items:center; gap:.35rem; color:var(--accent,#60a5fa); text-decoration:none; font-weight:650; font-size:.83rem; cursor:pointer; background:none; border:0; }
.text-action:hover { text-decoration:underline; }
.maintenance-heading, .consumption-heading { margin-top:1.25rem; }
.table-card { padding:.2rem 1rem; }
.maintenance-auto-links {
  display: grid;
  gap: 0.6rem;
  padding: 0.85rem 1rem;
  border: 1px solid var(--border-subtle, rgba(148, 163, 184, 0.2));
  border-radius: 12px;
  background: var(--bg-surface-hover);
}
.maintenance-auto-links h3 { margin: 0; font-size: 0.9rem; }
.maintenance-auto-link-option {
  display: flex;
  flex-direction: row !important;
  align-items: center;
  gap: 0.75rem;
  min-height: 48px;
  padding: 0.35rem 0.5rem;
  border-radius: 9px;
  color: var(--text-main);
  font-size: 0.85rem;
  cursor: pointer;
  touch-action: manipulation;
  -webkit-tap-highlight-color: transparent;
}
.maintenance-auto-link-option input {
  appearance: auto;
  -webkit-appearance: checkbox;
  width: 22px !important;
  min-width: 22px;
  height: 22px;
  flex: 0 0 22px;
  margin: 0;
  padding: 0 !important;
  border: 0 !important;
  accent-color: var(--accent, #38bdf8);
  touch-action: manipulation;
}
.maintenance-auto-link-option span { flex: 1; pointer-events: none; }
.maintenance-row { display:grid; grid-template-columns:minmax(0,1.5fr) minmax(130px,1fr) 100px minmax(145px,auto); align-items:center; gap:.8rem; padding:.8rem 0; border-bottom:1px solid var(--border-subtle,rgba(148,163,184,.14)); }
.maintenance-row:last-child { border-bottom:0; }
.maintenance-main { display:flex; align-items:center; gap:.7rem; min-width:0; }
.maintenance-main > div { min-width:0; display:flex; flex-direction:column; gap:.18rem; }
.maintenance-main strong { overflow-wrap:anywhere; font-size:.88rem; }
.maintenance-main small { color:var(--text-muted); font-size:.72rem; }
.maintenance-state { color:var(--accent,#60a5fa); }
.maintenance-state.overdue, .overdue { color:#ef4444 !important; }
.maintenance-state.done { color:#16a34a; }
.maintenance-state.cancelled { color:var(--text-muted); }
.maintenance-date, .maintenance-cost { font-size:.78rem; color:var(--text-muted); }
.maintenance-actions { display:flex; align-items:center; justify-content:flex-end; gap:.35rem; }
.small-action { border:1px solid var(--border-subtle,rgba(148,163,184,.25)); background:var(--bg-surface); color:var(--text-main); border-radius:8px; padding:.42rem .6rem; font-size:.72rem; font-weight:650; cursor:pointer; }
.linked-pill { color:#16a34a; }
.icon-action { display:inline-grid; place-items:center; width:34px; height:34px; border:1px solid var(--border-subtle,rgba(148,163,184,.2)); border-radius:9px; color:var(--text-muted); background:var(--bg-surface); cursor:pointer; }
.icon-action:hover { color:var(--text-main); }
.danger-action:hover { color:#ef4444; }
.empty-state, .empty-inline { display:flex; flex-direction:column; align-items:center; justify-content:center; text-align:center; gap:.5rem; padding:2.1rem 1rem; color:var(--text-muted); }
.empty-state strong { color:var(--text-main); }
.empty-state span { max-width:480px; font-size:.84rem; }
.empty-inline { padding:1rem; font-size:.84rem; }
.consumption-grid { display:grid; grid-template-columns:repeat(4,minmax(0,1fr)); gap:.7rem; }
.consumption-card { display:flex; flex-direction:column; gap:.3rem; }
.consumption-card strong { font-size:1.22rem; font-variant-numeric:tabular-nums; }
.consumption-card small { color:var(--text-muted); }
.consumption-card.total { border-color:rgba(59,130,246,.3); }
.meter-panel { padding:1rem; }
.meter-panel-heading h3 { margin:0; }
.meter-panel-heading p { font-size:.78rem; }
.meter-panel-heading select, .reading-form input { padding:.6rem; border-radius:8px; border:1px solid var(--border-subtle,rgba(148,163,184,.3)); color:var(--text-main); background:var(--bg-surface); }
.reading-form { display:flex; align-items:end; gap:.7rem; margin:1rem 0; }
.reading-form label { display:flex; flex-direction:column; gap:.35rem; color:var(--text-muted); font-size:.75rem; }
.reading-list { display:flex; flex-direction:column; }
.reading-row { display:grid; grid-template-columns:1.3fr 1fr 1fr .8fr auto; gap:.7rem; padding:.65rem 0; border-top:1px solid var(--border-subtle,rgba(148,163,184,.14)); font-size:.78rem; align-items:center; }
.reading-row span { color:var(--text-muted); }
.reading-row em { font-size:.68rem; color:#d97706; font-style:normal; font-weight:700; }
.document-note { display:flex; align-items:flex-start; gap:.7rem; padding:.85rem 1rem; border:1px solid var(--border-subtle,rgba(148,163,184,.18)); border-radius:12px; color:var(--text-muted); background:var(--bg-glass); font-size:.8rem; line-height:1.5; }
.document-note svg { flex:0 0 auto; color:var(--accent,#60a5fa); }
.document-grid { display:grid; grid-template-columns:repeat(2,minmax(0,1fr)); gap:.7rem; }
.document-card { display:grid; grid-template-columns:42px minmax(0,1fr) auto; align-items:flex-start; gap:.8rem; min-width:0; }
.document-icon { width:42px; height:42px; flex:0 0 auto; display:grid; place-items:center; border-radius:11px; background:var(--bg-surface-hover); }
.document-info { flex:1; min-width:0; display:flex; flex-direction:column; align-items:flex-start; gap:.2rem; }
.document-info h3 { margin:.15rem 0; font-size:.9rem; overflow-wrap:anywhere; }
.document-info p, .document-info small { margin:0; color:var(--text-muted); font-size:.74rem; overflow-wrap:anywhere; }
.document-actions { display:flex; align-items:flex-start; gap:.3rem; }
.document-filter-context { display:flex; align-items:center; justify-content:space-between; gap:.7rem; padding:.65rem .85rem; border:1px solid var(--border-subtle,rgba(148,163,184,.18)); border-radius:10px; background:var(--bg-surface-hover); color:var(--text-muted); font-size:.8rem; }
.document-filter-context strong { color:var(--text-main); }
.document-filter-context button { border:0; padding:.35rem .45rem; color:var(--accent,#60a5fa); background:transparent; font:inherit; font-weight:700; cursor:pointer; }
.preview-unavailable { align-self:center; color:var(--text-muted); font-size:.68rem; white-space:nowrap; }
.document-preview-modal { width:min(1100px,100%); height:min(88vh,900px); height:min(88dvh,900px); }
.document-preview-frame { display:flex; flex:1 1 0; min-height:220px; min-width:0; overflow:hidden; border:1px solid var(--border-subtle,rgba(148,163,184,.2)); border-radius:11px; background:#fff; }
.document-preview-frame iframe { display:block; width:100%; height:100%; min-height:220px; border:0; background:#fff; }
.emergency-callout { display:flex; align-items:flex-start; gap:.8rem; padding:1rem; border:1px solid rgba(239,68,68,.35); border-radius:14px; background:rgba(239,68,68,.07); }
.emergency-callout > svg { flex:0 0 auto; color:#ef4444; }
.emergency-callout p { margin:.3rem 0 0; color:var(--text-muted); font-size:.83rem; }
.emergency-callout a { color:var(--text-main); font-weight:750; }
.procedure-grid { display:grid; grid-template-columns:repeat(2,minmax(0,1fr)); gap:.75rem; }
.procedure-card h3 { margin:.65rem 0; }
.procedure-symbol { display:grid; place-items:center; width:30px; height:30px; border-radius:9px; background:var(--bg-surface-hover); font-weight:800; }
.procedure-symbol.fire, .procedure-symbol.gas { color:#ef4444; }
.procedure-symbol.water { color:#0ea5e9; }
.procedure-symbol.power { color:#d97706; }
.procedure-card ol { margin:0; padding-left:1.15rem; color:var(--text-muted); font-size:.82rem; line-height:1.55; }
.procedure-card li { padding:.18rem 0; }
.secondary-heading { margin-top:1rem; }
.status-pill { color:#16a34a; }
.status-pill.danger { color:#ef4444; background:rgba(239,68,68,.1); }
.alert-list, .incident-list { padding:.2rem 1rem; }
.alert-row, .incident-row { display:flex; align-items:center; gap:.7rem; padding:.75rem 0; border-bottom:1px solid var(--border-subtle,rgba(148,163,184,.14)); }
.alert-row:last-child, .incident-row:last-child { border-bottom:0; }
.alert-copy { flex:1; min-width:0; display:flex; flex-direction:column; gap:.18rem; }
.alert-copy strong { font-size:.84rem; }
.alert-copy small, .incident-row small { color:var(--text-muted); font-size:.72rem; }
.alert-critical { color:#ef4444; }
.severity-pill.critical { color:#ef4444; }
.severity-pill.warning { color:#d97706; }
.incident-list h3 { margin:.8rem 0; }
.incident-row { justify-content:space-between; flex-wrap:wrap; font-size:.78rem; }
.incident-row span:first-child { display:flex; flex-direction:column; gap:.2rem; }
.reliability-grid { display:grid; grid-template-columns:repeat(4,minmax(0,1fr)); gap:.7rem; }
.reliability-card { display:flex; flex-direction:column; gap:.35rem; }
.reliability-card > svg { color:var(--accent,#60a5fa); }
.reliability-card strong { font-size:1.55rem; }
.reliability-card span, .reliability-card small { color:var(--text-muted); font-size:.78rem; }
.reliability-card a { margin-top:.3rem; color:var(--accent,#60a5fa); font-size:.8rem; text-decoration:none; }
.reliability-card.warning { border-color:rgba(217,119,6,.45); }
.reliability-card.warning > svg { color:#d97706; }
.reliability-columns { display:grid; grid-template-columns:repeat(2,minmax(0,1fr)); gap:.75rem; }
.reliability-columns h3 { margin:0 0 .7rem; font-size:.95rem; }
.health-list { display:flex; flex-direction:column; gap:.5rem; }
.health-list > div { display:flex; align-items:center; gap:.55rem; font-size:.79rem; }
.health-list > div svg { color:#d97706; flex:0 0 auto; }
.health-list > div span { flex:1; }
.health-list small { color:var(--text-muted); }
.healthy-state { display:flex; align-items:center; gap:.5rem; color:#16a34a; font-size:.82rem; }
.backup-state { font-weight:750; }
.backup-state.warning { color:#d97706; }
.last-backup { display:flex; flex-direction:column; gap:.25rem; margin:.8rem 0; font-size:.8rem; }
.last-backup small { color:var(--text-muted); overflow-wrap:anywhere; }
.page-error { padding:.8rem; border-radius:10px; color:#ef4444; background:rgba(239,68,68,.08); }
.modal-backdrop { position:fixed; inset:0; z-index:1200; display:grid; place-items:center; padding:1rem; background:var(--bg-overlay,rgba(0,0,0,.68)); overflow:auto; }
.modal-card { width:min(680px,100%); max-height:calc(100vh - 2rem); max-height:calc(100dvh - 2rem - env(safe-area-inset-top, 0px) - env(safe-area-inset-bottom, 0px)); overflow:auto; display:flex; flex-direction:column; gap:.8rem; padding:1.2rem; border:1px solid var(--border-subtle,rgba(148,163,184,.25)); border-radius:16px; background:var(--bg-primary); color:var(--text-main); box-shadow:0 24px 70px rgba(0,0,0,.25); }
.modal-heading { margin-bottom:.3rem; }
.modal-heading h2 { margin:0; font-size:1.15rem; }
.modal-card label { display:flex; flex-direction:column; gap:.35rem; font-size:.78rem; color:var(--text-muted); }
.modal-card input, .modal-card textarea, .modal-card select { width:100%; min-width:0; box-sizing:border-box; padding:.65rem .7rem; border:1px solid var(--border-subtle,rgba(148,163,184,.3)); border-radius:9px; color:var(--text-main); background:var(--bg-surface); font:inherit; font-size:.86rem; }
.form-grid { display:grid; grid-template-columns:repeat(2,minmax(0,1fr)); gap:.7rem; }
.modal-actions { display:flex; justify-content:flex-end; gap:.5rem; margin-top:.35rem; }
.spinning { animation:spin 1s linear infinite; }
@keyframes spin { to { transform:rotate(360deg); } }
@media (max-width: 1050px) {
  .asset-filters { grid-template-columns:repeat(2,minmax(0,1fr)); }
  .asset-filters input { grid-column:1 / -1; }
  .asset-grid { grid-template-columns:repeat(2,minmax(0,1fr)); }
  .summary-grid, .consumption-grid, .reliability-grid { grid-template-columns:repeat(2,minmax(0,1fr)); }

  /* At tablet widths the action toolbar must not consume the document title
     column. Put actions on their own row and give metadata the full width. */
  .document-grid { grid-template-columns:minmax(0,1fr); }
  .document-card { grid-template-columns:42px minmax(0,1fr); }
  .document-actions {
    grid-column:2;
    display:flex;
    flex-wrap:wrap;
    align-items:center;
    max-width:100%;
    gap:.4rem;
  }
}
@media (max-width: 700px) {
  .home-care-view { padding:1rem; }
  .asset-filters { grid-template-columns:1fr; }
  .asset-filters input { grid-column:auto; }
  .page-header, .section-heading { align-items:flex-start; flex-direction:column; }
  .heading-actions { width:100%; flex-wrap:wrap; }
  .heading-actions .action-btn { flex:1; }
  .asset-grid, .document-grid, .procedure-grid, .reliability-columns { grid-template-columns:1fr; }
  .summary-grid { grid-template-columns:repeat(2,minmax(0,1fr)); gap:.55rem; }
  .summary-card { padding:.75rem; min-height:92px; }
  .maintenance-row { grid-template-columns:1fr auto; gap:.45rem; }
  .maintenance-date { grid-column:1; grid-row:2; }
  .maintenance-cost { grid-column:2; grid-row:1; text-align:right; }
  .maintenance-actions { grid-column:2; grid-row:2; }
  .meter-panel-heading { align-items:flex-start; flex-direction:column; }
  .reading-row { grid-template-columns:1fr 1fr; }
  .reading-row span:nth-child(3), .reading-row span:nth-child(4) { font-size:.72rem; }
  .reading-form { flex-wrap:wrap; align-items:flex-end; }
  .reading-form label { flex:1; min-width:130px; }
  .form-grid { grid-template-columns:1fr; }
  .document-filters { grid-template-columns:1fr; }
  .modal-backdrop { align-items:end; padding:8px 8px calc(8px + env(safe-area-inset-bottom, 0px)); }
  .modal-card { width:100%; max-height:calc(100dvh - 16px - env(safe-area-inset-top, 0px) - env(safe-area-inset-bottom, 0px)); border-radius:18px 18px 12px 12px; padding:1rem; }
  .document-preview-modal { height:min(84dvh,900px); }
  .document-preview-frame { min-height:180px; }
  .modal-card input, .modal-card textarea, .modal-card select { min-height:44px; font-size:16px; }
  .modal-actions { position:sticky; bottom:-1rem; padding:.75rem 0 calc(.25rem + env(safe-area-inset-bottom, 0px)); background:var(--bg-primary); }
  .modal-actions .action-btn { flex:1; min-height:46px; }
  .tabs button { min-height:44px; padding:.65rem .72rem; font-size:.8rem; }
  .alert-row { flex-wrap:wrap; }
}

@media (max-width: 640px) {
  .action-btn, .icon-action { min-height: 44px; }
  .icon-action { min-width: 44px; }
  /* A single column avoids squeezing the document title between the
     leading icon and four action buttons on narrow iPhone screens. */
  .document-grid { grid-template-columns: minmax(0,1fr); }
  .document-card {
    grid-template-columns: 38px minmax(0,1fr);
    gap: .65rem;
    min-width: 0;
  }
  .document-icon { grid-column: 1; grid-row: 1; }
  .document-info {
    grid-column: 2;
    grid-row: 1;
    min-width: 0;
    width: 100%;
    overflow-wrap: anywhere;
    word-break: normal;
  }
  .document-info h3, .document-info p, .document-info small {
    max-width: 100%;
    overflow-wrap: anywhere;
  }
  .document-actions {
    grid-column: 1 / -1;
    grid-row: 2;
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-start;
    gap: .45rem;
    min-width: 0;
  }
  .document-actions .icon-action { flex: 0 0 44px; }
  .card-footer { align-items:flex-start; flex-direction:column; }
  .asset-document-actions { width:100%; justify-content:flex-start; }
  .document-filter-context { align-items:flex-start; flex-direction:column; }
  .section-heading { align-items: stretch; flex-direction: column; }
  .section-heading .action-btn { width: 100%; }
}
</style>
