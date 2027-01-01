<script setup lang="ts">
import { ref, computed, onMounted, onBeforeUnmount, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  Pill,
  Plus,
  Search,
  Sparkles,
  AlertTriangle,
  AlertCircle,
  ThermometerSnowflake,
  Clock,
  Calendar,
  Trash2,
  Edit2,
  Check,
  X,
  Package,
  Layers,
  ShieldCheck,
  CheckCircle2,
  MinusCircle
} from '@lucide/vue'
import { useMedicineStore } from '../stores/medicine'
import PaginationControls from '../components/ui/PaginationControls.vue'
import { useFamilyStore } from '../stores/family'
import { useAuthStore } from '../stores/auth'
import type { Medicine, MedicineLocation, MedicineUnit, MedicineTherapy } from '../api/types'

const { t } = useI18n()
const medicineStore = useMedicineStore()
const familyStore = useFamilyStore()
const authStore = useAuthStore()
const canManageTherapies = computed(() => authStore.user?.role === "admin" || authStore.user?.role === "operator")

// --- MODAL STATE ---
const showAddModal = ref(false)
const showEditModal = ref(false)
const isQuickScanMode = ref(true)

// Datamatrix code input
const rawDatamatrixCode = ref('')
const parseError = ref<string | null>(null)

// Form fields
const editingId = ref<string | null>(null)
const formName = ref('')
const formActiveIngredient = ref('')
const formDosage = ref('')
const formForm = ref('')
const formAIC = ref('')
const formBarcode = ref('')
const formLotNumber = ref('')
const formExpirationDate = ref('')
const formPaoDays = ref('')
const formOpenedAt = ref('')
const formPackageCount = ref(1)
const rememberedPaoFound = ref(false)
const paoWasAutoFilled = ref(false)
const paoDefaultLoading = ref(false)
const paoLookupSequence = ref(0)
const isSubmitting = ref(false)
const formLocation = ref<MedicineLocation>('armadietto_bagno')
const formRequiresColdChain = ref(false)
const formQuantity = ref(1)
const formUnit = ref<MedicineUnit>('compresse')
const formMinThreshold = ref(0)
const formPrescriptionRequired = ref(false)
const formNotes = ref('')

// Medication therapy planning is independent from package inventory.
const showTherapyModal = ref(false)
const therapyMedicine = ref<Medicine | null>(null)
const therapyMedicineId = ref('')
const eligibleTherapyMembers = computed(() => familyStore.members.filter(item => item.enabled && !item.is_guest))
const therapyAssigneeId = ref('')
const therapyDose = ref('1 dose')
const therapyDoseQuantity = ref('1')
const editingTherapyId = ref<string | null>(null)
const therapyInstructions = ref('')
const therapyTimes = ref<string[]>(['08:00'])
const therapyStartDate = ref(localDateString())
const therapyEndDate = ref('')
const therapyNotifyFamily = ref(true)
const therapySaving = ref(false)
const therapyMembersLoading = ref(false)
const therapyMembersError = ref('')
const therapyError = ref('')
const intakeActionFeedback = ref('')

function medicineUnitLabel(unit?: MedicineUnit): string {
  const keys: Record<MedicineUnit, string> = {
    compresse: 'tablets',
    bustine: 'sachets',
    gocce: 'drops',
    ml: 'ml',
    pz: 'pieces',
    confezione: 'package'
  }
  return unit ? t(`medicines.units.${keys[unit]}`) : ''
}

function localDateString(date = new Date()): string {
  const year = date.getFullYear()
  const month = String(date.getMonth() + 1).padStart(2, '0')
  const day = String(date.getDate()).padStart(2, '0')
  return `${year}-${month}-${day}`
}

function therapiesForMedicine(medicineId: string): MedicineTherapy[] {
  return medicineStore.therapies
    .filter(item => item.medicine_id === medicineId)
    .sort((a, b) => Number(b.active) - Number(a.active) || a.start_date.localeCompare(b.start_date))
}

function selectTherapyMedicine(medicineId: string) {
  therapyMedicine.value = medicineStore.medicines.find(item => item.id === medicineId) || null
  therapyDose.value = therapyMedicine.value?.dosage
    ? `1 dose (${therapyMedicine.value.dosage})`
    : '1 dose'
  therapyDoseQuantity.value = '1'
}

watch(therapyMedicineId, (medicineId) => {
  if (showTherapyModal.value && !therapyMedicine.value && medicineId) {
    selectTherapyMedicine(medicineId)
  }
})

async function openTherapyModal(medicine?: Medicine) {
  editingTherapyId.value = null
  therapyMedicine.value = medicine || null
  therapyMedicineId.value = medicine?.id || ''
  therapyDoseQuantity.value = '1'
  therapyAssigneeId.value = ''
  therapyDose.value = medicine?.dosage ? `1 dose (${medicine.dosage})` : '1 dose'
  therapyInstructions.value = ''
  therapyTimes.value = ['08:00']
  therapyStartDate.value = localDateString()
  // The operator must explicitly choose the end of the course.
  therapyEndDate.value = ''
  therapyNotifyFamily.value = true
  therapyMembersError.value = ''
  therapyError.value = ''
  showTherapyModal.value = true

  if (eligibleTherapyMembers.value.length === 0) {
    therapyMembersLoading.value = true
    try {
      await familyStore.fetchMembers()
    } catch {
      therapyMembersError.value = t('medicines.therapyMembersLoadFailed')
    } finally {
      therapyMembersLoading.value = false
    }
  }
  if (!therapyMembersError.value && eligibleTherapyMembers.value.length === 0) {
    therapyMembersError.value = t('medicines.therapyNoMembers')
  }
}

function pendingIntakesForTherapy(therapyId: string) {
  return (medicineStore.therapyIntakes[therapyId] || [])
    .filter(item => item.status === 'pending' && item.scheduled_date === localDateString())
    .sort((a, b) => a.scheduled_time.localeCompare(b.scheduled_time))
}

function intakeActionErrorMessage(error: unknown): string {
  const apiError = error as { status?: number; data?: { code?: string }; message?: string }
  if (apiError?.data?.code === 'INSUFFICIENT_MEDICINE_STOCK' || apiError?.message?.includes('insufficient')) {
    return t('medicines.intakeInsufficientStock')
  }
  if (apiError?.data?.code === 'DOSE_UNIT_MISMATCH') {
    return t('medicines.intakeDoseUnitMismatch')
  }
  return t('medicines.intakeActionFailed')
}

async function markIntake(therapy: MedicineTherapy, intakeId: string, action: 'taken' | 'not_taken') {
  try {
    await medicineStore.resolveTherapyIntake(therapy.id, intakeId, action)
    intakeActionFeedback.value = action === 'taken'
      ? t('medicines.intakeMarkedTaken')
      : t('medicines.intakeMarkedNotTaken')
  } catch (error) {
    intakeActionFeedback.value = intakeActionErrorMessage(error)
  }
}

async function loadAssignedTherapyIntakes(therapies: MedicineTherapy[]) {
  const assignedToCurrentUser = therapies.filter(item => item.assigned_user_id === authStore.user?.id)
  await Promise.all(assignedToCurrentUser.map(item =>
    medicineStore.fetchTherapyIntakes(item.id).catch(() => [])
  ))
}

function addTherapyTime() {
  if (therapyTimes.value.length < 8) therapyTimes.value.push('')
}

function removeTherapyTime(index: number) {
  if (therapyTimes.value.length > 1) therapyTimes.value.splice(index, 1)
}

async function saveTherapy() {
  if (therapySaving.value) return
  therapyError.value = ''
  if (!therapyMedicine.value) {
    therapyError.value = t('medicines.therapyChooseMedicineError')
    return
  }
  if (!eligibleTherapyMembers.value.some(item => item.id === therapyAssigneeId.value)) {
    therapyError.value = therapyMembersError.value || t('medicines.therapyValidation')
    return
  }
  const times = therapyTimes.value.map(value => value.trim()).filter(Boolean)
  const doseQuantity = Number(therapyDoseQuantity.value)
  if (!therapyAssigneeId.value || !therapyDose.value.trim() || !Number.isFinite(doseQuantity) || doseQuantity <= 0 ||
      times.length === 0 || !therapyStartDate.value || !therapyEndDate.value || therapyEndDate.value < therapyStartDate.value) {
    therapyError.value = t('medicines.therapyValidation')
    return
  }
  if (new Set(times).size !== times.length) {
    therapyError.value = t('medicines.therapyDuplicateTime')
    return
  }
  therapySaving.value = true
  try {
    const payload = {
      medicine_id: therapyMedicine.value.id,
      assigned_user_id: therapyAssigneeId.value,
      dose: therapyDose.value.trim(),
      dose_quantity: doseQuantity,
      dose_unit: therapyMedicine.value.unit,
      instructions: therapyInstructions.value.trim(),
      times,
      start_date: therapyStartDate.value,
      end_date: therapyEndDate.value,
      notify_family: therapyNotifyFamily.value,
      active: true
    }
    if (editingTherapyId.value) {
      const current = medicineStore.therapies.find(item => item.id === editingTherapyId.value)
      await medicineStore.updateTherapy(editingTherapyId.value, {
        id: editingTherapyId.value,
        ...payload,
        active: current?.active ?? true
      })
    } else {
      await medicineStore.createTherapy(payload)
    }
    showTherapyModal.value = false
  } catch {
    therapyError.value = t('medicines.therapySaveFailed')
  } finally {
    therapySaving.value = false
  }
}

async function openEditTherapy(therapy: MedicineTherapy) {
  let medicine = medicineStore.medicines.find(item => item.id === therapy.medicine_id)
  if (!medicine) {
    try {
      medicine = await medicineStore.fetchMedicine(therapy.medicine_id)
    } catch {
      therapyError.value = t('medicines.therapyMedicineUnavailable')
      return
    }
  }
  await openTherapyModal(medicine)
  editingTherapyId.value = therapy.id
  therapyAssigneeId.value = therapy.assigned_user_id
  therapyDose.value = therapy.dose
  therapyDoseQuantity.value = therapy.dose_quantity && therapy.dose_quantity > 0 ? String(therapy.dose_quantity) : ''
  therapyInstructions.value = therapy.instructions || ''
  therapyTimes.value = [...therapy.times]
  therapyStartDate.value = therapy.start_date
  therapyEndDate.value = therapy.end_date
  therapyNotifyFamily.value = therapy.notify_family
}

async function stopTherapy(therapy: MedicineTherapy) {
  if (!confirm(t('medicines.therapyStopConfirm', { name: therapy.medicine_name || therapyMedicine.value?.name || '' }))) return
  try {
    await medicineStore.updateTherapy(therapy.id, {
      id: therapy.id,
      medicine_id: therapy.medicine_id,
      assigned_user_id: therapy.assigned_user_id,
      dose: therapy.dose,
      dose_quantity: therapy.dose_quantity,
      dose_unit: therapy.dose_unit,
      instructions: therapy.instructions || '',
      times: therapy.times,
      start_date: therapy.start_date,
      end_date: therapy.end_date,
      notify_family: therapy.notify_family,
      active: false
    })
  } catch {
    therapyError.value = t('medicines.therapyUpdateFailed')
  }
}

async function handleNotificationIntakeAction() {
  if (typeof window === 'undefined') return
  const url = new URL(window.location.href)
  const action = url.searchParams.get('intake_action')
  const therapyId = url.searchParams.get('therapy_id')
  const intakeId = url.searchParams.get('intake_id')
  if (!action && !therapyId && !intakeId) return
  try {
    if ((action === 'taken' || action === 'not_taken') && therapyId && intakeId) {
      await medicineStore.resolveTherapyIntake(therapyId, intakeId, action)
      intakeActionFeedback.value = action === 'taken'
        ? t('medicines.intakeMarkedTaken')
        : t('medicines.intakeMarkedNotTaken')
    } else {
      intakeActionFeedback.value = t('medicines.intakeActionInvalid')
    }
  } catch (error) {
    intakeActionFeedback.value = intakeActionErrorMessage(error)
  } finally {
    url.searchParams.delete('intake_action')
    url.searchParams.delete('therapy_id')
    url.searchParams.delete('intake_id')
    window.history.replaceState({}, '', url.pathname + url.search + url.hash)
  }
}

// AIFA Autocomplete state
const aifaSearchInput = ref('')
const showAifaSuggestions = ref(false)

const locations: { key: MedicineLocation; labelKey: string }[] = [
  { key: 'armadietto_bagno', labelKey: 'medicines.locations.cabinet' },
  { key: 'cassetto_notte', labelKey: 'medicines.locations.nightstand' },
  { key: 'borsa_viaggio', labelKey: 'medicines.locations.travel' },
  { key: 'frigo', labelKey: 'medicines.locations.fridge' },
  { key: 'altro', labelKey: 'medicines.locations.other' }
]

const units: { key: MedicineUnit; labelKey: string }[] = [
  { key: 'compresse', labelKey: 'medicines.units.tablets' },
  { key: 'bustine', labelKey: 'medicines.units.sachets' },
  { key: 'gocce', labelKey: 'medicines.units.drops' },
  { key: 'ml', labelKey: 'medicines.units.ml' },
  { key: 'pz', labelKey: 'medicines.units.pieces' },
  { key: 'confezione', labelKey: 'medicines.units.package' }
]

// Sample Datamatrix codes for quick demo/testing
const sampleCodes = [
  {
    label: 'Tachipirina 1000 mg (GS1)',
    code: '(01)08003423403501(17)280430(10)LOT789'
  },
  {
    label: 'Tobral Collirio Frigo (GS1)',
    code: '(01)08002564701201(17)271231(10)LOT332'
  },
  {
    label: 'Augmentin 1g (AIC diretto)',
    code: '026089073'
  }
]

function openAddModal() {
  resetForm()
  showAddModal.value = true
}

function resetForm() {
  editingId.value = null
  isQuickScanMode.value = true
  formName.value = ''
  formActiveIngredient.value = ''
  formDosage.value = ''
  formForm.value = ''
  formAIC.value = ''
  formBarcode.value = ''
  formLotNumber.value = ''
  formExpirationDate.value = ''
  formPaoDays.value = ''
  formOpenedAt.value = ''
  formPackageCount.value = 1
  rememberedPaoFound.value = false
  paoWasAutoFilled.value = false
  paoDefaultLoading.value = false
  paoLookupSequence.value++
  formLocation.value = 'armadietto_bagno'
  formRequiresColdChain.value = false
  formQuantity.value = 1
  formUnit.value = 'compresse'
  formMinThreshold.value = 0
  formPrescriptionRequired.value = false
  formNotes.value = ''
  rawDatamatrixCode.value = ''
  parseError.value = null
  aifaSearchInput.value = ''
  showAifaSuggestions.value = false
}

async function handleParseDatamatrix() {
  if (!rawDatamatrixCode.value.trim()) return
  parseError.value = null
  try {
    const res = await medicineStore.parseCode(rawDatamatrixCode.value.trim())
    if (res.expiration_date) formExpirationDate.value = res.expiration_date
    if (res.lot_number) formLotNumber.value = res.lot_number
    if (res.aic) {
      formAIC.value = res.aic
      // Lookup in AIFA catalog
      const aifaMatches = await medicineStore.lookupAIFA('', res.aic)
      if (aifaMatches && aifaMatches.length > 0) {
        applyAifaRecord(aifaMatches[0])
      }
    }
  } catch (err: any) {
    parseError.value = t('medicines.parseError')
  }
}

function loadSampleCode(code: string) {
  rawDatamatrixCode.value = code
  handleParseDatamatrix()
}

async function onAifaInput() {
  if (aifaSearchInput.value.trim().length >= 2) {
    await medicineStore.lookupAIFA(aifaSearchInput.value.trim())
    showAifaSuggestions.value = true
  } else {
    showAifaSuggestions.value = false
  }
}

async function applyAifaRecord(rec: any) {
  formName.value = rec.name
  formActiveIngredient.value = rec.active_ingredient
  formDosage.value = rec.dosage
  formForm.value = rec.form
  formAIC.value = rec.aic
  formUnit.value = rec.unit || 'compresse'
  if (rec.default_quantity) formQuantity.value = rec.default_quantity
  if (rec.requires_cold_chain) {
    formRequiresColdChain.value = true
    formLocation.value = 'frigo'
  }

  // A remembered household rule takes precedence over the AIFA catalogue.
  try {
    const remembered = await medicineStore.fetchPAODefault(rec.name)
    if (formPaoDays.value.trim() === '' && remembered.found) {
      formPaoDays.value = String(remembered.pao_days)
      rememberedPaoFound.value = true
      paoWasAutoFilled.value = true
    } else if (formPaoDays.value.trim() === '' && rec.default_pao_days > 0) {
      formPaoDays.value = String(rec.default_pao_days)
      paoWasAutoFilled.value = true
    }
  } catch {
    if (formPaoDays.value.trim() === '' && rec.default_pao_days > 0) {
      formPaoDays.value = String(rec.default_pao_days)
      paoWasAutoFilled.value = true
    }
  }
  formPrescriptionRequired.value = rec.prescription_required || false
  showAifaSuggestions.value = false
  aifaSearchInput.value = rec.name
}

async function submitMedicineForm() {
  if (isSubmitting.value) return
  isSubmitting.value = true
  const payload: Partial<Medicine> & { pao_days_explicit: boolean } = {
    name: formName.value.trim(),
    active_ingredient: formActiveIngredient.value.trim(),
    dosage: formDosage.value.trim(),
    form: formForm.value.trim(),
    aic: formAIC.value.trim(),
    barcode: formBarcode.value.trim() || rawDatamatrixCode.value.trim(),
    lot_number: formLotNumber.value.trim(),
    expiration_date: formExpirationDate.value,
    pao_days: formPaoDays.value.trim() === '' ? 0 : Number(formPaoDays.value),
    pao_days_explicit: formPaoDays.value.trim() !== '',
    // A package remains unopened unless the user enters an opening date.
    opened_at: formOpenedAt.value || undefined,
    location: formLocation.value,
    requires_cold_chain: formRequiresColdChain.value,
    quantity: formQuantity.value,
    unit: formUnit.value,
    min_threshold: formMinThreshold.value || 0,
    prescription_required: formPrescriptionRequired.value,
    notes: formNotes.value.trim()
  }

  try {
    if (editingId.value) {
      await medicineStore.updateMedicine(editingId.value, payload)
      showEditModal.value = false
    } else {
      await medicineStore.createMedicineBatch(payload, formPackageCount.value)
      showAddModal.value = false
    }
    resetForm()
  } finally {
    isSubmitting.value = false
  }
}

function openEditModal(med: Medicine) {
  resetForm()
  isQuickScanMode.value = false
  editingId.value = med.id
  formName.value = med.name
  formActiveIngredient.value = med.active_ingredient || ''
  formDosage.value = med.dosage || ''
  formForm.value = med.form || ''
  formAIC.value = med.aic || ''
  formBarcode.value = med.barcode || ''
  formLotNumber.value = med.lot_number || ''
  formExpirationDate.value = med.expiration_date
  formPaoDays.value = med.pao_days > 0 ? String(med.pao_days) : ''
  paoWasAutoFilled.value = false
  formOpenedAt.value = med.opened_at || ''
  formPackageCount.value = 1
  formLocation.value = med.location
  formRequiresColdChain.value = med.requires_cold_chain
  formQuantity.value = med.quantity
  formUnit.value = med.unit
  formMinThreshold.value = med.min_threshold
  formPrescriptionRequired.value = med.prescription_required
  formNotes.value = med.notes || ''
  showEditModal.value = true
}

async function handleDelete(med: Medicine) {
  if (confirm(t('medicines.confirmDelete', { name: med.name }))) {
    await medicineStore.deleteMedicine(med.id)
  }
}

async function handleOpenBottle(med: Medicine) {
  const today = new Date().toISOString().slice(0, 10)
  await medicineStore.openMedicine(med.id, today)
}

async function handleConsume(med: Medicine) {
  await medicineStore.consumeDose(med.id, 1)
}


watch(formName, async (name) => {
  if (editingId.value) return
  if (paoWasAutoFilled.value) {
    formPaoDays.value = ''
    paoWasAutoFilled.value = false
    rememberedPaoFound.value = false
  }
  if (!name.trim() || formPaoDays.value.trim() !== '') return
  const sequence = ++paoLookupSequence.value
  paoDefaultLoading.value = true
  try {
    const remembered = await medicineStore.fetchPAODefault(name)
    if (sequence !== paoLookupSequence.value || editingId.value) return
    if (formPaoDays.value.trim() === '' && remembered.found) {
      formPaoDays.value = String(remembered.pao_days)
      rememberedPaoFound.value = true
      paoWasAutoFilled.value = true
    }
  } catch {
    // PAO lookup is a convenience; the medicine can still be entered manually.
  } finally {
    if (sequence === paoLookupSequence.value) paoDefaultLoading.value = false
  }
})

function getExpirationStatus(med: Medicine): { label: string; class: string; isUrgent: boolean } {
  const today = new Date().toISOString().slice(0, 10)
  const in7d = new Date()
  in7d.setDate(new Date().getDate() + 7)
  const in7dStr = in7d.toISOString().slice(0, 10)

  const in30d = new Date()
  in30d.setDate(new Date().getDate() + 30)
  const in30dStr = in30d.toISOString().slice(0, 10)

  const eff = med.effective_expiration_date
  if (eff < today) {
    return { label: t('medicines.expiredStatus', { date: eff }), class: 'badge-expired', isUrgent: true }
  } else if (eff <= in7dStr) {
    return { label: t('medicines.expiringSoon', { date: eff }), class: 'badge-expiring-7d', isUrgent: true }
  } else if (eff <= in30dStr) {
    return { label: t('medicines.expiring', { date: eff }), class: 'badge-expiring-30d', isUrgent: false }
  }
  return { label: t('medicines.expiryShort', { date: eff }), class: 'badge-valid', isUrgent: false }
}

let medicineFilterTimer: ReturnType<typeof setTimeout> | undefined

watch(
  [() => medicineStore.searchQuery, () => medicineStore.selectedLocation, () => medicineStore.selectedStatus],
  () => {
    if (medicineFilterTimer) clearTimeout(medicineFilterTimer)
    medicineFilterTimer = setTimeout(() => {
      void medicineStore.fetchMedicines({ page: 1 })
    }, 250)
  }
)

function handleQuickAddCreated(event: Event) {
  const type = (event as CustomEvent<{ type?: string }>).detail?.type
  if (type !== 'medicine') return
  void Promise.allSettled([
    medicineStore.fetchMedicines({ page: 1 }),
    medicineStore.fetchSummary(),
    medicineStore.fetchAlerts()
  ])
}

onBeforeUnmount(() => {
  if (medicineFilterTimer) clearTimeout(medicineFilterTimer)
  window.removeEventListener('domus:resource-created', handleQuickAddCreated)
})

function changeMedicinePage(page: number) {
  void medicineStore.fetchMedicines({ page })
}

function changeMedicinePageSize(pageSize: number) {
  void medicineStore.fetchMedicines({ page: 1, pageSize })
}

onMounted(async () => {
  window.addEventListener('domus:resource-created', handleQuickAddCreated)
  await handleNotificationIntakeAction()
  const [, , therapies] = await Promise.all([
    medicineStore.fetchMedicines({ page: 1 }),
    medicineStore.fetchAlerts(),
    medicineStore.fetchTherapies().catch(() => []),
    familyStore.fetchMembers().catch(() => undefined),
    medicineStore.fetchSummary()
  ])
  await loadAssignedTherapyIntakes(therapies)
})
</script>

<template>
  <div class="medicines-view">
    <!-- Header -->
    <header class="medicines-header glass-panel">
      <div class="header-left">
        <div class="header-icon-box">
          <Pill :size="24" class="text-primary" />
        </div>
        <div>
          <h1 class="page-title">{{ t('medicines.title') }}</h1>
          <p class="page-subtitle">
            {{ t('medicines.subtitle') }}
          </p>
        </div>
      </div>

      <div class="header-actions">
        <button
          v-if="canManageTherapies"
          class="btn-therapy-plan-header"
          type="button"
          :disabled="medicineStore.totalCount === 0"
          :title="medicineStore.totalCount === 0 ? t('medicines.therapyNoMedicines') : t('medicines.planTherapy')"
          @click="openTherapyModal()"
        >
          <Clock :size="16" />
          <span>{{ t('medicines.planTherapy') }}</span>
        </button>
        <button class="btn-primary-add" @click="openAddModal">
          <Plus :size="16" />
          <span>{{ t('medicines.quickEntry') }}</span>
        </button>
      </div>
    </header>
    <p v-if="!canManageTherapies" class="therapy-role-hint">
      {{ t('medicines.therapyManagementPermissionHint') }}
    </p>

    <!-- KPI Summary Cards -->
    <div class="kpi-grid">
      <div class="kpi-card glass-panel" @click="medicineStore.selectedStatus = 'all'">
        <div class="kpi-top">
          <span class="kpi-label">{{ t('medicines.total') }}</span>
          <Package :size="18" class="text-muted" />
        </div>
        <div class="kpi-val">{{ medicineStore.totalCount }}</div>
      </div>

      <div
        class="kpi-card glass-panel"
        :class="{ 'border-warning': medicineStore.expiringCount > 0 }"
        @click="medicineStore.selectedStatus = 'expiring_30d'"
      >
        <div class="kpi-top">
          <span class="kpi-label">{{ t('medicines.expiring30') }}</span>
          <Clock :size="18" class="text-warning" />
        </div>
        <div class="kpi-val text-warning">{{ medicineStore.expiringCount }}</div>
      </div>

      <div
        class="kpi-card glass-panel"
        :class="{ 'border-danger': medicineStore.expiredCount > 0 }"
        @click="medicineStore.selectedStatus = 'expired'"
      >
        <div class="kpi-top">
          <span class="kpi-label">{{ t('medicines.expired') }}</span>
          <AlertCircle :size="18" class="text-danger" />
        </div>
        <div class="kpi-val text-danger">{{ medicineStore.expiredCount }}</div>
      </div>

      <div class="kpi-card glass-panel" @click="medicineStore.selectedStatus = 'cold_chain'">
        <div class="kpi-top">
          <span class="kpi-label">{{ t('medicines.coldStorage') }}</span>
          <ThermometerSnowflake :size="18" class="text-cold" />
        </div>
        <div class="kpi-val text-cold">{{ medicineStore.coldChainCount }}</div>
      </div>

      <div class="kpi-card glass-panel" @click="medicineStore.selectedStatus = 'low_stock'">
        <div class="kpi-top">
          <span class="kpi-label">{{ t('medicines.lowStock') }}</span>
          <MinusCircle :size="18" class="text-amber" />
        </div>
        <div class="kpi-val text-amber">{{ medicineStore.lowStockCount }}</div>
      </div>
    </div>

    <!-- Active Alerts Banner if any -->
    <div v-if="medicineStore.alerts.length > 0" class="alerts-banner glass-panel">
      <div class="alerts-banner-icon">
        <AlertTriangle :size="20" class="text-danger" />
      </div>
      <div class="alerts-banner-content">
        <h4 class="alerts-banner-title">{{ t('medicines.alertsTitle', { count: medicineStore.alerts.length }) }}</h4>
        <ul class="alerts-list">
          <li v-for="(al, i) in medicineStore.alerts.slice(0, 3)" :key="i" class="alert-item">
            {{ al.message }}
          </li>
        </ul>
      </div>
    </div>

    <!-- Filters & Search Toolbar -->
    <div class="toolbar-panel glass-panel">
      <div class="search-input-wrap">
        <Search :size="16" class="search-icon" />
        <input
          v-model="medicineStore.searchQuery"
          type="text"
           :placeholder="t('medicines.searchPlaceholder')"
          class="search-input"
           :aria-label="t('medicines.searchAria')"
        />
        <button
          v-if="medicineStore.searchQuery"
          class="btn-clear-search"
          @click="medicineStore.searchQuery = ''"
           :aria-label="t('medicines.clearSearchAria')"
        >
          &times;
        </button>
      </div>

      <div class="filters-row">
        <div class="filter-group">
          <span class="filter-label">{{ t('medicines.location') }}</span>
          <select v-model="medicineStore.selectedLocation" class="select-filter"  :aria-label="t('medicines.locationFilter')">
            <option value="all">{{ t('medicines.locations.all') }}</option>
            <option v-for="loc in locations" :key="loc.key" :value="loc.key">{{ t(loc.labelKey) }}</option>
          </select>
        </div>

        <div class="filter-group">
          <span class="filter-label">{{ t('medicines.status') }}</span>
          <select v-model="medicineStore.selectedStatus" class="select-filter"  :aria-label="t('medicines.statusFilter')">
            <option value="all">{{ t('medicines.statuses.all') }}</option>
            <option value="expiring_30d">{{ t('medicines.statuses.expiring30') }}</option>
            <option value="expiring_7d">{{ t('medicines.statuses.expiring7') }}</option>
            <option value="expired">{{ t('medicines.statuses.expired') }}</option>
            <option value="cold_chain">{{ t('medicines.statuses.fridge') }}</option>
            <option value="low_stock">{{ t('medicines.statuses.lowStock') }}</option>
          </select>
        </div>
      </div>
    </div>

    <!-- Empty State -->
    <div v-if="medicineStore.filteredMedicines.length === 0" class="empty-medicines glass-panel">
      <Pill :size="48" class="text-muted" />
      <h3>{{ t('medicines.emptyTitle') }}</h3>
      <p>{{ t('medicines.emptyDesc') }}</p>
      <button class="btn-primary-add" @click="openAddModal">
        <Plus :size="16" />
        <span>{{ t('medicines.firstMedicine') }}</span>
      </button>
    </div>

    <div v-if="intakeActionFeedback" class="intake-action-feedback" role="status">
      {{ intakeActionFeedback }}
    </div>

    <!-- Medicines Grid -->
    <div v-else class="medicines-grid">
      <article
        v-for="med in medicineStore.filteredMedicines"
        :key="med.id"
        class="med-card glass-panel"
      >
        <header class="med-card-header">
          <div class="med-card-title-box">
            <h3 class="med-name">{{ med.name }}</h3>
            <span v-if="med.package_total > 1" class="package-number-badge">
              {{ t('medicines.packageLabel', { number: med.package_number, total: med.package_total }) }}
            </span>
            <span v-if="med.active_ingredient" class="med-active-ingredient">
              {{ med.active_ingredient }}
            </span>
          </div>

          <div class="med-badges">
            <span :class="['badge-status', getExpirationStatus(med).class]">
              {{ getExpirationStatus(med).label }}
            </span>
            <span v-if="med.requires_cold_chain" class="badge-cold"  :title="t('medicines.fridgeTitle')">
              <ThermometerSnowflake :size="12" /> {{ t('medicines.fridgeShort') }}
            </span>
          </div>
        </header>

        <div class="med-card-body">
          <div class="info-row">
            <span class="info-label">{{ t('medicines.position') }}</span>
            <span class="info-val font-medium">
              {{ (locations.find(l => l.key === med.location) ? t(locations.find(l => l.key === med.location)!.labelKey) : med.location) }}
            </span>
          </div>

          <div class="info-row">
            <span class="info-label">{{ t('medicines.quantity') }}</span>
            <span class="info-val">
              <strong>{{ med.quantity }}</strong> {{ med.unit }}
              <span v-if="med.min_threshold > 0 && med.quantity <= med.min_threshold" class="text-amber text-xs font-semibold">
                ({{ t('medicines.minimumStock', { count: med.min_threshold }) }})
              </span>
            </span>
          </div>

          <!-- PAO Section -->
          <div v-if="med.pao_days > 0 || med.opened_at" class="pao-card-section">
            <div v-if="med.opened_at" class="pao-opened">
              <span class="text-xs text-muted">{{ t('medicines.openedOn', { date: med.opened_at, days: med.pao_days }) }}</span>
              <span v-if="med.pao_days > 0" class="pao-effective">{{ t('medicines.effectiveExpiry') }} <strong>{{ med.effective_expiration_date }}</strong></span>
            </div>
            <div v-else class="pao-unopened">
              <span class="text-xs text-muted">{{ med.pao_days > 0 ? t('medicines.sealed', { days: med.pao_days }) : t('medicines.openingDateNotSet') }}</span>
              <button v-if="med.pao_days > 0" type="button" class="btn-open-bottle" @click="handleOpenBottle(med)" :title="t('medicines.openToday')">
                <CheckCircle2 :size="14" />
                <span>{{ t('medicines.openToday') }}</span>
              </button>
              <button v-else type="button" class="btn-open-bottle" @click="openEditModal(med)">
                <Calendar :size="14" />
                <span>{{ t('medicines.setOpeningDate') }}</span>
              </button>
            </div>
          </div>

          <!-- AIC & Lot Info -->
          <div v-if="med.aic || med.lot_number" class="code-details">
            <span v-if="med.aic">{{ t('medicines.aic') }}: {{ med.aic }}</span>
            <span v-if="med.lot_number">{{ t('medicines.lotNumber') }}: {{ med.lot_number }}</span>
          </div>
        </div>

        <div v-if="therapiesForMedicine(med.id).length > 0" class="medicine-therapy-list">
          <h4>{{ t('medicines.therapySection') }}</h4>
          <div v-for="therapy in therapiesForMedicine(med.id)" :key="therapy.id" class="medicine-therapy-row">
            <div class="medicine-therapy-summary">
              <strong>{{ therapy.assigned_name }}</strong>
              <span>{{ therapy.dose }} · {{ therapy.times.join(' / ') }}</span>
              <small>{{ therapy.start_date }} – {{ therapy.end_date }}</small>
              <small>{{ therapy.notify_family ? t('medicines.familyReceivesInfo') : t('medicines.onlyAssignedReceives') }}</small>
              <small v-if="!therapy.active" class="therapy-inactive">{{ t('medicines.therapyStopped') }}</small>
              <div v-if="therapy.assigned_user_id === authStore.user?.id && pendingIntakesForTherapy(therapy.id).length > 0" class="therapy-intake-actions">
                <small v-if="!therapy.dose_quantity || therapy.dose_quantity <= 0" class="therapy-dose-warning">{{ t('medicines.therapyLegacyDoseWarning') }}</small>
                <div v-for="intake in pendingIntakesForTherapy(therapy.id)" :key="intake.id" class="therapy-intake-row">
                  <strong>{{ intake.scheduled_time }}</strong>
                  <button
                    type="button"
                    class="btn-intake-taken"
                    :disabled="!therapy.dose_quantity || therapy.dose_quantity <= 0"
                    :title="!therapy.dose_quantity || therapy.dose_quantity <= 0 ? t('medicines.therapyLegacyDoseWarning') : t('medicines.actionTaken')"
                    @click="markIntake(therapy, intake.id, 'taken')"
                  >{{ t('medicines.actionTaken') }}</button>
                  <button type="button" class="btn-intake-not-taken" @click="markIntake(therapy, intake.id, 'not_taken')">{{ t('medicines.actionNotTaken') }}</button>
                </div>
              </div>
            </div>
            <div v-if="canManageTherapies" class="therapy-management-actions">
              <button class="btn-therapy-edit" type="button" @click="openEditTherapy(therapy)">
                {{ t('medicines.editTherapy') }}
              </button>
              <button v-if="therapy.active" class="btn-therapy-stop" type="button" @click="stopTherapy(therapy)">
                {{ t('medicines.stopTherapy') }}
              </button>
            </div>
          </div>
        </div>

        <footer class="med-card-footer">
          <div class="footer-quick-actions">
            <button v-if="canManageTherapies" class="btn-therapy-plan" type="button" @click="openTherapyModal(med)">
              <Clock :size="14" />
              <span>{{ t('medicines.planTherapy') }}</span>
            </button>
            <button
              class="btn-consume-dose"
              @click="handleConsume(med)"
              :disabled="med.quantity <= 0"
               :title="t('medicines.consumeDose')"
            >
              <MinusCircle :size="14" />
              <span>{{ t('medicines.consumeDose') }}</span>
            </button>
          </div>

          <div class="footer-manage-actions">
            <button class="btn-icon" @click="openEditModal(med)"  :aria-label="t('medicines.editMedicine')">
              <Edit2 :size="15" />
            </button>
            <button class="btn-icon text-danger" @click="handleDelete(med)"  :aria-label="t('medicines.removeMedicine')">
              <Trash2 :size="15" />
            </button>
          </div>
        </footer>
      </article>
    </div>

    <PaginationControls
      v-if="medicineStore.totalCount > 0"
      :page="medicineStore.medicinesPage"
      :page-size="medicineStore.medicinesPageSize"
      :total="medicineStore.medicinesTotal"
      :loading="medicineStore.loading"
      @page-change="changeMedicinePage"
      @page-size-change="changeMedicinePageSize"
    />

    <!-- MODAL: Inserimento Rapido / Modifica -->
    <div
      v-if="showAddModal || showEditModal"
      class="modal-backdrop"
      role="dialog"
      aria-modal="true"
      @click.self="showAddModal = false; showEditModal = false"
    >
      <div class="modal-card glass-panel">
        <header class="modal-header">
          <div class="modal-title-box">
            <Pill :size="20" class="text-primary" />
            <h2 class="modal-title">{{ editingId ? t('medicines.editTitle') : t('medicines.addTitle') }}</h2>
          </div>
          <button class="btn-close-modal" @click="showAddModal = false; showEditModal = false">
            <X :size="20" />
          </button>
        </header>

        <div class="modal-body">
          <!-- Quick Scan section only for new additions -->
          <div v-if="!editingId" class="quick-scan-box glass-panel">
            <div class="quick-scan-title">
              <Sparkles :size="16" class="text-primary" />
              <span>{{ t('medicines.scanTitle') }}</span>
            </div>

            <div class="quick-scan-input-row">
              <input
                v-model="rawDatamatrixCode"
                type="text"
                class="input-code"
                 :placeholder="t('medicines.datamatrixPlaceholder')"
                @keyup.enter="handleParseDatamatrix"
              />
              <button class="btn-parse-code" type="button" @click="handleParseDatamatrix">
                {{ t('medicines.decode') }}
              </button>
            </div>

            <!-- Sample buttons -->
            <div class="sample-codes-row">
              <span class="sample-label">{{ t('medicines.examples') }}</span>
              <button
                v-for="s in sampleCodes"
                :key="s.label"
                type="button"
                class="chip-sample"
                @click="loadSampleCode(s.code)"
              >
                {{ s.label }}
              </button>
            </div>
            <p v-if="parseError" class="parse-error-text">{{ parseError }}</p>
          </div>

          <!-- AIFA Search Autocomplete -->
          <div v-if="!editingId" class="aifa-search-box">
            <label class="form-label">{{ t('medicines.aifaSearch') }}</label>
            <div class="aifa-input-wrap">
              <input
                v-model="aifaSearchInput"
                type="text"
                class="form-input"
                 :placeholder="t('medicines.aifaPlaceholder')"
                @input="onAifaInput"
              />
              <div v-if="showAifaSuggestions && medicineStore.aifaSearchResults.length > 0" class="aifa-suggestions-dropdown">
                <div
                  v-for="res in medicineStore.aifaSearchResults"
                  :key="res.aic"
                  class="aifa-suggestion-item"
                  @click="applyAifaRecord(res)"
                >
                  <div class="sugg-name">{{ res.name }}</div>
                  <div class="sugg-sub">
                    <span>{{ res.active_ingredient }}</span> &bull;
                    <span>{{ t('medicines.aic') }}: {{ res.aic }}</span>
                    <span v-if="res.requires_cold_chain" class="text-cold"> &bull; {{ t('medicines.fridgeShort') }}</span>
                  </div>
                </div>
              </div>
            </div>
          </div>

          <!-- Main form fields -->
          <form class="med-form" @submit.prevent="submitMedicineForm">
            <div class="form-grid">
              <div class="form-group span-2">
                <label class="form-label" for="medicine-name">{{ t('medicines.medicineName') }}</label>
                <input id="medicine-name" v-model="formName" type="text" class="form-input" required  :placeholder="t('medicines.medicineNamePlaceholder')" />
              </div>

              <div v-if="!isQuickScanMode" class="form-group">
                <label class="form-label">{{ t('medicines.activeIngredient') }}</label>
                <input v-model="formActiveIngredient" type="text" class="form-input"  :placeholder="t('medicines.activeIngredientPlaceholder')" />
              </div>

              <div v-if="!isQuickScanMode" class="form-group">
                <label class="form-label">{{ t('medicines.aicCode') }}</label>
                <input v-model="formAIC" type="text" class="form-input"  :placeholder="t('medicines.aicPlaceholder')" />
              </div>

              <div class="form-group">
                <label class="form-label" for="medicine-expiration-date">{{ t('medicines.packageExpiry') }}</label>
                <input id="medicine-expiration-date" v-model="formExpirationDate" type="date" class="form-input date-form-input" required />
              </div>

              <div v-if="!isQuickScanMode" class="form-group">
                <label class="form-label">{{ t('medicines.lotNumber') }}</label>
                <input v-model="formLotNumber" type="text" class="form-input"  :placeholder="t('medicines.lotPlaceholder')" />
              </div>

              <div class="form-group">
                <label class="form-label" for="medicine-quantity">{{ t('medicines.remainingQuantity') }}</label>
                <input id="medicine-quantity" v-model.number="formQuantity" type="number" min="0" step="any" inputmode="decimal" class="form-input" required />
              </div>

              <div class="form-group">
                <label class="form-label">{{ t('medicines.unit') }}</label>
                <select v-model="formUnit" class="form-input">
                  <option v-for="u in units" :key="u.key" :value="u.key">{{ t(u.labelKey) }}</option>
                </select>
              </div>

              <div class="form-group">
                <label class="form-label">{{ t('medicines.storageLocation') }}</label>
                <select v-model="formLocation" class="form-input">
                  <option v-for="loc in locations" :key="loc.key" :value="loc.key">{{ t(loc.labelKey) }}</option>
                </select>
              </div>

              <div v-if="!isQuickScanMode" class="form-group">
                <label class="form-label">{{ t('medicines.minimumAlert') }}</label>
                <input v-model.number="formMinThreshold" type="number" step="1" class="form-input"  :placeholder="t('medicines.minimumPlaceholder')" />
              </div>
            </div>
            <button v-if="!editingId" type="button" class="quick-mode-toggle" :aria-expanded="!isQuickScanMode" @click="isQuickScanMode = !isQuickScanMode">
              {{ isQuickScanMode ? t('medicines.showAdvancedFields') : t('medicines.hideAdvancedFields') }}
            </button>
            <p v-if="isQuickScanMode && !editingId" class="quick-mode-hint">{{ t('medicines.quickModeHint') }}</p>

            <div v-if="!isQuickScanMode" class="medicine-advanced-fields">
            <!-- PAO and opening date are tracked independently for each bottle/package. -->
            <div class="pao-config-box">
              <h4 class="pao-title">{{ t('medicines.paoTitle') }}</h4>
              <p class="pao-desc">{{ t('medicines.paoDesc') }}</p>
              <div class="form-grid">
                <div class="form-group">
                  <label class="form-label" for="medicine-pao-days">{{ t('medicines.paoDays') }}</label>
                  <input
                    id="medicine-pao-days"
                    v-model="formPaoDays"
                    @input="paoWasAutoFilled = false; rememberedPaoFound = false"
                    type="number"
                    min="0"
                    max="3650"
                    class="form-input"
                    :placeholder="t('medicines.paoPlaceholder')"
                  />
                  <span v-if="paoDefaultLoading" class="pao-hint">{{ t('medicines.loadingPaoDefault') }}</span>
                  <span v-else-if="rememberedPaoFound" class="pao-remembered-hint">{{ t('medicines.paoRemembered') }}</span>
                  <span v-else class="pao-hint">{{ t('medicines.paoRememberHint') }}</span>
                </div>
                <div class="form-group">
                  <label class="form-label" for="medicine-opening-date">{{ t('medicines.openedDateOptional') }}</label>
                  <input
                    id="medicine-opening-date"
                    v-model="formOpenedAt"
                    type="date"
                    class="form-input date-form-input"
                    :aria-label="t('medicines.openedDateOptional')"
                  />
                  <span class="pao-hint">{{ t('medicines.openedDateHint') }}</span>
                </div>
                <div v-if="!editingId" class="form-group">
                  <label class="form-label" for="medicine-package-count">{{ t('medicines.packageCount') }}</label>
                  <input
                    id="medicine-package-count"
                    v-model.number="formPackageCount"
                    type="number"
                    min="1"
                    max="30"
                    step="1"
                    class="form-input"
                    required
                  />
                  <span class="pao-hint">{{ t('medicines.packageCountHint') }}</span>
                </div>
              </div>
            </div>

            <!-- Flags -->
            <div class="flags-row">
              <label class="checkbox-label">
                <input type="checkbox" v-model="formRequiresColdChain" />
                <span class="flex items-center gap-1">
                  <ThermometerSnowflake :size="14" class="text-cold" />
                  {{ t('medicines.coldChain') }}
                </span>
              </label>

              <label class="checkbox-label">
                <input type="checkbox" v-model="formPrescriptionRequired" />
                <span>{{ t('medicines.prescription') }}</span>
              </label>
            </div>
            </div>

            <div class="modal-footer">
              <button type="button" class="btn-cancel" :disabled="isSubmitting" @click="showAddModal = false; showEditModal = false">
                {{ t('medicines.cancel') }}
              </button>
              <button type="submit" class="btn-save" :disabled="isSubmitting">
                <Check :size="16" />
                <span>{{ isSubmitting ? t('medicines.saving') : editingId ? t('medicines.saveChanges') : t('medicines.register') }}</span>
              </button>
            </div>
          </form>
        </div>
      </div>
    </div>
    <!-- MODAL: Medication therapy plan -->
    <div v-if="showTherapyModal" class="modal-backdrop" role="dialog" aria-modal="true" @click.self="showTherapyModal = false">
      <div class="modal-card glass-panel therapy-modal-card">
        <header class="modal-header">
          <div class="modal-title-box">
            <Clock :size="20" class="text-primary" />
            <h2 class="modal-title">{{ editingTherapyId ? t('medicines.editTherapyTitle') : t('medicines.therapyTitle') }}</h2>
          </div>
          <button class="btn-close-modal" type="button" @click="showTherapyModal = false"><X :size="20" /></button>
        </header>
        <div class="modal-body">
          <p class="therapy-planner-hint">{{ t('medicines.therapyPlannerHint') }}</p>
          <div v-if="!therapyMedicine" class="form-group">
            <label class="form-label" for="therapy-medicine">{{ t('medicines.therapyMedicine') }}</label>
            <select
              id="therapy-medicine"
              v-model="therapyMedicineId"
              class="form-input"
              required
            >
              <option disabled value="">{{ t('medicines.therapyChooseMedicine') }}</option>
              <option v-for="medicine in medicineStore.medicines" :key="medicine.id" :value="medicine.id">
                {{ medicine.name }}
              </option>
            </select>
          </div>
          <p v-if="therapyMedicine" class="therapy-medicine-name">{{ therapyMedicine.name }}</p>
          <form class="med-form" @submit.prevent="saveTherapy">
            <div class="form-group">
              <label class="form-label" for="therapy-assignee">{{ t('medicines.therapyAssignee') }}</label>
              <select id="therapy-assignee" v-model="therapyAssigneeId" class="form-input" required :disabled="therapyMembersLoading || eligibleTherapyMembers.length === 0">
                <option disabled value="">{{ t('medicines.therapyChooseMember') }}</option>
                <option v-for="member in eligibleTherapyMembers" :key="member.id" :value="member.id">
                  {{ member.username }}
                </option>
              </select>
              <small v-if="therapyMembersLoading" class="therapy-members-status" role="status">{{ t('medicines.therapyMembersLoading') }}</small>
              <small v-else-if="therapyMembersError" class="therapy-members-status" role="alert">{{ therapyMembersError }}</small>
            </div>
            <div class="form-group">
              <label class="form-label" for="therapy-dose">{{ t('medicines.therapyDose') }}</label>
              <input id="therapy-dose" v-model="therapyDose" class="form-input" type="text" maxlength="120" required :placeholder="t('medicines.therapyDosePlaceholder')" />
            </div>
            <div class="form-group">
              <label class="form-label" for="therapy-dose-quantity">{{ t('medicines.therapyDoseQuantity') }}</label>
              <div class="therapy-dose-quantity-field">
                <input id="therapy-dose-quantity" v-model="therapyDoseQuantity" class="form-input" type="number" min="0.001" step="any" inputmode="decimal" required />
                <span class="therapy-dose-unit">{{ therapyMedicine ? medicineUnitLabel(therapyMedicine.unit) : '' }}</span>
              </div>
              <small class="therapy-dose-hint">{{ t('medicines.therapyDoseStockHint') }}</small>
            </div>
            <div class="form-group">
              <label class="form-label">{{ t('medicines.therapyTimes') }}</label>
              <div v-for="(time, index) in therapyTimes" :key="index" class="therapy-time-row">
                <input v-model="therapyTimes[index]" type="time" class="form-input" required />
                <button v-if="therapyTimes.length > 1" type="button" class="btn-icon text-danger" :aria-label="t('medicines.therapyRemoveTime')" @click="removeTherapyTime(index)"><Trash2 :size="14" /></button>
              </div>
              <button v-if="therapyTimes.length < 8" type="button" class="btn-add-therapy-time" @click="addTherapyTime">{{ t('medicines.therapyAddTime') }}</button>
            </div>
            <div class="form-grid">
              <div class="form-group">
                <label class="form-label" for="therapy-start-date">{{ t('medicines.therapyStartDate') }}</label>
                <input id="therapy-start-date" v-model="therapyStartDate" class="form-input date-form-input" type="date" required />
              </div>
              <div class="form-group">
                <label class="form-label" for="therapy-end-date">{{ t('medicines.therapyEndDate') }}</label>
                <input id="therapy-end-date" v-model="therapyEndDate" class="form-input date-form-input" type="date" :min="therapyStartDate" required />
              </div>
            </div>
            <div class="form-group">
              <label class="form-label" for="therapy-instructions">{{ t('medicines.therapyInstructions') }}</label>
              <textarea id="therapy-instructions" v-model="therapyInstructions" class="form-input" rows="2" maxlength="500"></textarea>
            </div>
            <label class="therapy-family-toggle">
              <input v-model="therapyNotifyFamily" type="checkbox" />
              <span>
                <strong>{{ t('medicines.therapyNotifyFamily') }}</strong>
                <small>{{ t('medicines.therapyNotifyFamilyHint') }}</small>
              </span>
            </label>
            <p class="therapy-notification-rule">
              {{ therapyNotifyFamily ? t('medicines.familyReceivesInfo') : t('medicines.onlyAssignedReceives') }}
              {{ t('medicines.therapyActionOnlyAssignee') }}
            </p>
            <p v-if="therapyError" class="parse-error-text" role="alert">{{ therapyError }}</p>
            <div class="modal-footer">
              <button type="button" class="btn-cancel" :disabled="therapySaving" @click="showTherapyModal = false">{{ t('medicines.cancel') }}</button>
              <button type="submit" class="btn-save" :disabled="therapySaving || therapyMembersLoading || eligibleTherapyMembers.length === 0">
                <Check :size="16" /><span>{{ therapySaving ? t('medicines.saving') : editingTherapyId ? t('medicines.saveChanges') : t('medicines.therapySave') }}</span>
              </button>
            </div>
          </form>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.medicines-view {
  display: flex;
  flex-direction: column;
  gap: 20px;
  max-width: 1200px;
  margin: 0 auto;
}

.medicines-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 20px 24px;
  border-radius: 16px;
  background: var(--surface-card, rgba(15, 23, 42, 0.7));
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.12));
}

.header-left {
  display: flex;
  align-items: center;
  gap: 16px;
}

.header-icon-box {
  width: 48px;
  height: 48px;
  border-radius: 12px;
  background: rgba(16, 185, 129, 0.15);
  display: flex;
  align-items: center;
  justify-content: center;
}

.page-title {
  font-size: 1.4rem;
  font-weight: 700;
  margin: 0;
  color: var(--text-main, #f8fafc);
}

.page-subtitle {
  font-size: 0.88rem;
  color: var(--text-muted, #94a3b8);
  margin: 4px 0 0;
}

.btn-primary-add {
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
  transition: transform 0.2s, background 0.2s;
}

.btn-primary-add:hover {
  transform: translateY(-1px);
  filter: brightness(1.1);
}

/* KPI Grid */
.kpi-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(180px, 1fr));
  gap: 14px;
}

.kpi-card {
  padding: 16px;
  border-radius: 12px;
  cursor: pointer;
  transition: transform 0.2s, border-color 0.2s;
  background: var(--surface-card, rgba(15, 23, 42, 0.6));
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.08));
}

.kpi-card:hover {
  transform: translateY(-2px);
  border-color: rgba(255, 255, 255, 0.2);
}

.kpi-top {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 8px;
}

.kpi-label {
  font-size: 0.82rem;
  color: var(--text-muted, #94a3b8);
  font-weight: 500;
}

.kpi-val {
  font-size: 1.6rem;
  font-weight: 700;
  color: var(--text-main, #f8fafc);
}

.text-warning { color: #f59e0b; }
.text-danger { color: #ef4444; }
.text-cold { color: #38bdf8; }
.text-amber { color: #f97316; }
.border-warning { border-color: rgba(245, 158, 11, 0.4) !important; }
.border-danger { border-color: rgba(239, 68, 68, 0.4) !important; }

/* Alerts banner */
.alerts-banner {
  display: flex;
  align-items: flex-start;
  gap: 14px;
  padding: 16px 20px;
  border-radius: 12px;
  background: rgba(239, 68, 68, 0.1);
  border: 1px solid rgba(239, 68, 68, 0.3);
}

.alerts-banner-title {
  font-size: 0.95rem;
  font-weight: 700;
  color: #f87171;
  margin: 0 0 6px;
}

.alerts-list {
  margin: 0;
  padding-left: 18px;
  color: #fca5a5;
  font-size: 0.85rem;
}

/* Toolbar */
.toolbar-panel {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  align-items: center;
  gap: 16px;
  padding: 14px 20px;
  border-radius: 12px;
  background: var(--surface-card, rgba(15, 23, 42, 0.6));
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.08));
}

.search-input-wrap {
  position: relative;
  flex: 1;
  min-width: 260px;
}

.search-icon {
  position: absolute;
  left: 12px;
  top: 50%;
  transform: translateY(-50%);
  color: var(--text-dim, #64748b);
}

.search-input {
  width: 100%;
  padding: 10px 36px 10px 38px;
  border-radius: 8px;
  background: var(--bg-surface, rgba(0, 0, 0, 0.25));
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.12));
  color: var(--text-main, #f8fafc);
  font-size: 0.88rem;
}

.btn-clear-search {
  position: absolute;
  right: 10px;
  top: 50%;
  transform: translateY(-50%);
  background: transparent;
  border: none;
  color: var(--text-muted, #94a3b8);
  font-size: 1.1rem;
  cursor: pointer;
}

.filters-row {
  display: flex;
  align-items: center;
  gap: 14px;
}

.filter-group {
  display: flex;
  align-items: center;
  gap: 8px;
}

.filter-label {
  font-size: 0.82rem;
  color: var(--text-muted, #94a3b8);
}

.select-filter {
  padding: 8px 12px;
  border-radius: 8px;
  background: var(--bg-surface, rgba(0, 0, 0, 0.25));
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.12));
  color: var(--text-main, #f8fafc);
  font-size: 0.85rem;
}

/* Empty State */
.empty-medicines {
  display: flex;
  flex-direction: column;
  align-items: center;
  text-align: center;
  padding: 48px 24px;
  border-radius: 16px;
  gap: 12px;
  background: var(--surface-card, rgba(15, 23, 42, 0.6));
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.08));
}

.empty-medicines h3 {
  font-size: 1.25rem;
  font-weight: 700;
  color: var(--text-main, #f8fafc);
  margin: 0;
}

.empty-medicines p {
  color: var(--text-muted, #94a3b8);
  margin: 0;
  max-width: 480px;
  line-height: 1.5;
}

/* Medicines Grid */
.medicines-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 320px), 1fr));
  gap: 16px;
}

.med-card {
  padding: 18px;
  border-radius: 14px;
  display: flex;
  flex-direction: column;
  gap: 14px;
  background: var(--surface-card, rgba(15, 23, 42, 0.6));
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.08));
  transition: transform 0.2s, border-color 0.2s;
}

.med-card:hover {
  border-color: rgba(255, 255, 255, 0.2);
}

.med-card-header {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.med-name {
  font-size: 1.05rem;
  font-weight: 700;
  color: var(--text-main, #f8fafc);
  margin: 0;
}

.med-active-ingredient {
  font-size: 0.82rem;
  color: var(--text-muted, #94a3b8);
}

.med-badges {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.badge-status {
  padding: 3px 8px;
  border-radius: 6px;
  font-size: 0.75rem;
  font-weight: 600;
}

.badge-valid { background: rgba(16, 185, 129, 0.15); color: #10b981; }
.badge-expiring-30d { background: rgba(245, 158, 11, 0.15); color: #f59e0b; }
.badge-expiring-7d { background: rgba(239, 68, 68, 0.2); color: #f87171; border: 1px solid rgba(239, 68, 68, 0.4); }
.badge-expired { background: rgba(239, 68, 68, 0.3); color: #ef4444; font-weight: 700; }

.badge-cold {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 3px 8px;
  border-radius: 6px;
  background: rgba(56, 189, 248, 0.15);
  color: #38bdf8;
  font-size: 0.75rem;
  font-weight: 600;
}

.med-card-body {
  display: flex;
  flex-direction: column;
  gap: 8px;
  font-size: 0.85rem;
}

.info-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
}

.info-label { color: var(--text-muted, #94a3b8); }
.info-val { color: var(--text-main, #f1f5f9); }

/* PAO Card section */
.pao-card-section {
  background: var(--bg-card, rgba(0, 0, 0, 0.2));
  border-radius: 8px;
  padding: 10px;
  margin-top: 4px;
}

.pao-opened {
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.pao-effective {
  font-size: 0.82rem;
  color: var(--text-main, #f1f5f9);
}

.pao-unopened {
  display: flex;
  justify-content: space-between;
  align-items: center;
}

.btn-open-bottle {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  background: rgba(16, 185, 129, 0.15);
  border: 1px solid rgba(16, 185, 129, 0.3);
  color: #10b981;
  padding: 4px 8px;
  border-radius: 6px;
  font-size: 0.75rem;
  font-weight: 600;
  cursor: pointer;
}

.code-details {
  display: flex;
  justify-content: space-between;
  font-size: 0.75rem;
  color: var(--text-dim, #64748b);
  margin-top: 4px;
}

/* Card footer */
.med-card-footer {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding-top: 10px;
  border-top: 1px solid var(--border-subtle, rgba(255, 255, 255, 0.08));
}

.btn-consume-dose {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  background: var(--bg-surface, rgba(255, 255, 255, 0.06));
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.12));
  color: var(--text-main, #f8fafc);
  padding: 5px 10px;
  border-radius: 6px;
  font-size: 0.8rem;
  cursor: pointer;
  transition: background 0.2s;
}

.btn-consume-dose:hover:not(:disabled) {
  background: rgba(255, 255, 255, 0.12);
}

.btn-consume-dose:disabled {
  opacity: 0.4;
  cursor: not-allowed;
}

.footer-manage-actions {
  display: flex;
  align-items: center;
  gap: 6px;
}

.btn-icon {
  background: transparent;
  border: none;
  color: var(--text-muted, #94a3b8);
  padding: 6px;
  border-radius: 6px;
  cursor: pointer;
}

.btn-icon:hover { color: var(--text-main, #fff); }

/* MODALS */
.modal-backdrop {
  position: fixed;
  inset: 0;
  background: rgba(0, 0, 0, 0.75);
  backdrop-filter: blur(8px);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: 1000;
  padding: 20px;
}

.modal-card {
  width: 100%;
  max-width: 650px;
  max-height: 85vh;
  overflow-y: auto;
  border-radius: 16px;
  background: var(--surface-card, #0f172a);
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.15));
  padding: 24px;
}

.modal-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 20px;
}

.modal-title-box {
  display: flex;
  align-items: center;
  gap: 10px;
}

.modal-title {
  font-size: 1.25rem;
  font-weight: 700;
  color: var(--text-main, #f8fafc);
  margin: 0;
}

.quick-scan-box {
  padding: 16px;
  border-radius: 12px;
  background: rgba(16, 185, 129, 0.05);
  border: 1px solid rgba(16, 185, 129, 0.2);
  margin-bottom: 18px;
}

.quick-scan-title {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 0.9rem;
  font-weight: 600;
  color: #10b981;
  margin-bottom: 10px;
}

.quick-scan-input-row {
  display: flex;
  gap: 10px;
}

.input-code {
  flex: 1;
  padding: 8px 12px;
  border-radius: 8px;
  background: var(--bg-surface, rgba(0, 0, 0, 0.3));
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.15));
  color: var(--text-main, #f8fafc);
  font-size: 0.85rem;
  font-family: monospace;
}

.btn-parse-code {
  background: rgba(16, 185, 129, 0.2);
  border: 1px solid rgba(16, 185, 129, 0.4);
  color: #10b981;
  font-weight: 600;
  padding: 8px 16px;
  border-radius: 8px;
  cursor: pointer;
}

.sample-codes-row {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  margin-top: 10px;
}

.sample-label {
  font-size: 0.78rem;
  color: var(--text-muted, #94a3b8);
}

.parse-error-text {
  color: #f87171;
  font-size: 0.8rem;
  margin: 8px 0 0;
}

/* AIFA Search box */
.aifa-search-box {
  margin-bottom: 18px;
}

.aifa-input-wrap {
  position: relative;
}

.aifa-suggestions-dropdown {
  position: absolute;
  top: 100%;
  left: 0;
  right: 0;
  background: var(--bg-surface-elevated, #1e293b);
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.15));
  border-radius: 8px;
  max-height: 200px;
  overflow-y: auto;
  z-index: 50;
  box-shadow: 0 10px 25px rgba(0, 0, 0, 0.5);
}

.aifa-suggestion-item {
  padding: 10px 14px;
  cursor: pointer;
  border-bottom: 1px solid var(--border-subtle, rgba(255, 255, 255, 0.05));
}

.aifa-suggestion-item:hover {
  background: rgba(16, 185, 129, 0.15);
}

.sugg-name {
  font-weight: 600;
  color: var(--text-main, #f8fafc);
  font-size: 0.88rem;
}

.sugg-sub {
  font-size: 0.78rem;
  color: var(--text-muted, #94a3b8);
  margin-top: 2px;
}

/* Form */
.form-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 14px;
}

.span-2 {
  grid-column: span 2;
}

.form-group {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.form-label {
  font-size: 0.82rem;
  color: var(--text-muted, #cbd5e1);
  font-weight: 500;
}

.form-input {
  width: 100%;
  padding: 9px 12px;
  border-radius: 8px;
  background: var(--bg-surface, rgba(0, 0, 0, 0.25));
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.12));
  color: var(--text-main, #f8fafc);
  font-size: 0.88rem;
}

.pao-config-box {
  background: var(--bg-card, rgba(255, 255, 255, 0.03));
  border: 1px solid var(--border-subtle, rgba(255, 255, 255, 0.08));
  border-radius: 10px;
  padding: 14px;
  margin: 16px 0;
}

.pao-title {
  font-size: 0.9rem;
  font-weight: 600;
  color: var(--text-main, #e2e8f0);
  margin: 0 0 4px;
}

.pao-desc {
  font-size: 0.78rem;
  color: var(--text-muted, #94a3b8);
  margin: 0 0 10px;
}

.flags-row {
  display: flex;
  flex-direction: column;
  gap: 10px;
  margin: 14px 0 20px;
}

.checkbox-label {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  font-size: 0.85rem;
  color: var(--text-main, #e2e8f0);
  cursor: pointer;
}

.modal-footer {
  display: flex;
  justify-content: flex-end;
  gap: 12px;
  margin-top: 16px;
}

.btn-cancel {
  background: transparent;
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.2));
  color: var(--text-muted, #cbd5e1);
  padding: 10px 18px;
  border-radius: 8px;
  font-weight: 500;
  cursor: pointer;
}

.btn-save {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  background: var(--primary, #10b981);
  color: #000;
  font-weight: 600;
  border: none;
  padding: 10px 20px;
  border-radius: 8px;
  cursor: pointer;
}


/* Keep nested modal content and native date controls within the available width. */
.modal-body,
.med-form,
.pao-config-box,
.form-grid,
.form-group {
  box-sizing: border-box;
  min-width: 0;
  max-width: 100%;
}

.pao-config-box,
.med-form {
  width: 100%;
}

.form-grid > .form-group {
  min-width: 0;
}

.date-form-input {
  display: block;
  align-self: stretch;
  box-sizing: border-box;
  inline-size: 100%;
  width: 100%;
  min-inline-size: 0;
  min-width: 0;
  max-inline-size: 100%;
  max-width: 100%;
  padding-inline: 4px;
  font-size: 16px;
  overflow: hidden;
}

.date-form-input::-webkit-date-and-time-value {
  display: block;
  inline-size: 100%;
  width: 100%;
  min-inline-size: 0;
  min-width: 0;
  max-inline-size: 100%;
  max-width: 100%;
  text-align: left;
}

.date-form-input::-webkit-datetime-edit {
  min-width: 0;
  padding: 0;
}

.date-form-input::-webkit-calendar-picker-indicator {
  flex: 0 0 auto;
  margin: 0;
  padding-inline: 2px;
}

/* Responsive modal and form sizing */
.modal-card {
  box-sizing: border-box;
  width: 100%;
  min-width: 0;
  overflow-x: hidden;
  overscroll-behavior: contain;
}

.modal-header,
.modal-title-box {
  min-width: 0;
}

.modal-title-box {
  flex: 1 1 auto;
}

.modal-title {
  min-width: 0;
  line-height: 1.25;
  overflow-wrap: anywhere;
}

.btn-close-modal {
  flex: 0 0 auto;
}

.quick-scan-box,
.quick-scan-input-row,
.aifa-search-box,
.aifa-input-wrap,
.med-form,
.form-grid,
.form-group {
  box-sizing: border-box;
  min-width: 0;
  max-width: 100%;
}

.quick-scan-input-row {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  align-items: stretch;
}

.input-code,
.form-input {
  box-sizing: border-box;
  width: 100%;
  min-width: 0;
  max-width: 100%;
}

.btn-parse-code {
  box-sizing: border-box;
  max-width: 100%;
  white-space: nowrap;
}

.form-grid {
  grid-template-columns: repeat(2, minmax(0, 1fr));
}

.form-group {
  width: 100%;
}

.modal-footer {
  flex-wrap: wrap;
}

@media (max-width: 640px) {
  .toolbar-panel {
    align-items: stretch;
    width: 100%;
    min-width: 0;
  }

  .search-input-wrap {
    flex: 1 1 100%;
    width: 100%;
    min-width: 0;
    max-width: 100%;
  }

  .search-input {
    box-sizing: border-box;
    width: 100%;
    min-width: 0;
    max-width: 100%;
  }

  .filters-row {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 10px;
    width: 100%;
    min-width: 0;
    max-width: 100%;
  }

  .filter-group {
    display: grid;
    grid-template-columns: minmax(0, 5.5rem) minmax(0, 1fr);
    align-items: center;
    gap: 8px;
    width: 100%;
    min-width: 0;
    max-width: 100%;
  }

  .filter-label {
    min-width: 0;
    overflow-wrap: anywhere;
  }

  .select-filter {
    box-sizing: border-box;
    width: 100%;
    min-width: 0;
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .date-form-input {
    width: calc(100% - 4px);
    max-width: calc(100% - 4px);
  }

  .modal-backdrop {
    padding: 12px;
  }

  .modal-card {
    max-height: calc(100vh - 24px);
    max-height: calc(100dvh - 24px);
    padding: 16px;
  }

  .modal-title {
    font-size: 1.1rem;
  }

  .form-grid {
    grid-template-columns: minmax(0, 1fr);
    gap: 12px;
  }

  .span-2 {
    grid-column: 1 / -1;
  }
}

@media (max-width: 440px) {
  .modal-backdrop {
    padding: 8px;
  }

  .modal-card {
    max-height: calc(100vh - 16px);
    max-height: calc(100dvh - 16px);
    padding: 14px;
  }

  .quick-scan-input-row {
    grid-template-columns: minmax(0, 1fr);
  }

  .btn-parse-code {
    width: 100%;
    min-height: 44px;
  }
}

/* ═══════════════════════════════════════════════════════════════════════════════
   LIGHT MODE OVERRIDES - High Contrast & WCAG 2.2 AA Compliance
   ═══════════════════════════════════════════════════════════════════════════════ */
:root[data-theme="light"] .medicines-header,
[data-theme="light"] .medicines-header {
  background: #ffffff;
  border: 1px solid #cbd5e1;
  box-shadow: 0 2px 8px rgba(15, 23, 42, 0.05);
}

:root[data-theme="light"] .page-title,
[data-theme="light"] .page-title {
  color: #0f172a;
}

:root[data-theme="light"] .page-subtitle,
[data-theme="light"] .page-subtitle {
  color: #334155;
}

:root[data-theme="light"] .header-icon-box,
[data-theme="light"] .header-icon-box {
  background: rgba(16, 185, 129, 0.12);
  color: #047857;
}

:root[data-theme="light"] .btn-primary-add,
[data-theme="light"] .btn-primary-add {
  background: #0284c7;
  color: #ffffff;
  font-weight: 600;
  box-shadow: 0 2px 6px rgba(2, 132, 199, 0.3);
}

:root[data-theme="light"] .btn-primary-add:hover,
[data-theme="light"] .btn-primary-add:hover {
  background: #0369a1;
}

/* KPI Cards in Light Mode */
:root[data-theme="light"] .kpi-card,
[data-theme="light"] .kpi-card {
  background: #ffffff;
  border: 1px solid #cbd5e1;
  box-shadow: 0 2px 6px rgba(15, 23, 42, 0.04);
}

:root[data-theme="light"] .kpi-card:hover,
[data-theme="light"] .kpi-card:hover {
  border-color: #94a3b8;
  box-shadow: 0 4px 12px rgba(15, 23, 42, 0.08);
}

:root[data-theme="light"] .kpi-label,
[data-theme="light"] .kpi-label {
  color: #475569;
  font-weight: 600;
}

:root[data-theme="light"] .kpi-val,
[data-theme="light"] .kpi-val {
  color: #0f172a;
}

:root[data-theme="light"] .text-warning,
[data-theme="light"] .text-warning {
  color: #b45309;
}

:root[data-theme="light"] .text-danger,
[data-theme="light"] .text-danger {
  color: #b91c1c;
}

:root[data-theme="light"] .text-cold,
[data-theme="light"] .text-cold {
  color: #0284c7;
}

:root[data-theme="light"] .text-amber,
[data-theme="light"] .text-amber {
  color: #c2410c;
}

:root[data-theme="light"] .border-warning,
[data-theme="light"] .border-warning {
  border-color: rgba(180, 83, 9, 0.5) !important;
}

:root[data-theme="light"] .border-danger,
[data-theme="light"] .border-danger {
  border-color: rgba(185, 28, 28, 0.5) !important;
}

/* Toolbar & Filters in Light Mode */
:root[data-theme="light"] .toolbar-panel,
[data-theme="light"] .toolbar-panel {
  background: #ffffff;
  border: 1px solid #cbd5e1;
  box-shadow: 0 2px 6px rgba(15, 23, 42, 0.04);
}

:root[data-theme="light"] .search-input,
[data-theme="light"] .search-input {
  background: #f8fafc;
  border: 1px solid #cbd5e1;
  color: #0f172a;
}

:root[data-theme="light"] .search-input:focus,
[data-theme="light"] .search-input:focus {
  background: #ffffff;
  border-color: #0284c7;
  box-shadow: 0 0 0 3px rgba(14, 165, 233, 0.15);
}

:root[data-theme="light"] .search-input::placeholder,
[data-theme="light"] .search-input::placeholder {
  color: #64748b;
  opacity: 0.9;
}

:root[data-theme="light"] .search-icon,
[data-theme="light"] .search-icon {
  color: #64748b;
}

:root[data-theme="light"] .btn-clear-search,
[data-theme="light"] .btn-clear-search {
  color: #64748b;
}

:root[data-theme="light"] .filter-label,
[data-theme="light"] .filter-label {
  color: #334155;
  font-weight: 600;
}

:root[data-theme="light"] .select-filter,
[data-theme="light"] .select-filter {
  background: #f8fafc;
  border: 1px solid #cbd5e1;
  color: #0f172a;
  font-weight: 500;
}

:root[data-theme="light"] .select-filter:focus,
[data-theme="light"] .select-filter:focus {
  background: #ffffff;
  border-color: #0284c7;
}

:root[data-theme="light"] .select-filter option,
[data-theme="light"] .select-filter option {
  background: #ffffff;
  color: #0f172a;
}

/* Empty State in Light Mode */
:root[data-theme="light"] .empty-medicines,
[data-theme="light"] .empty-medicines {
  background: #ffffff;
  border: 1px solid #cbd5e1;
  box-shadow: 0 2px 6px rgba(15, 23, 42, 0.04);
}

:root[data-theme="light"] .empty-medicines h3,
[data-theme="light"] .empty-medicines h3 {
  color: #0f172a;
}

:root[data-theme="light"] .empty-medicines p,
[data-theme="light"] .empty-medicines p {
  color: #334155;
}

/* Medicines Cards in Light Mode */
:root[data-theme="light"] .med-card,
[data-theme="light"] .med-card {
  background: #ffffff;
  border: 1px solid #cbd5e1;
  box-shadow: 0 2px 8px rgba(15, 23, 42, 0.05);
}

:root[data-theme="light"] .med-card:hover,
[data-theme="light"] .med-card:hover {
  border-color: #94a3b8;
  box-shadow: 0 6px 16px rgba(15, 23, 42, 0.08);
}

:root[data-theme="light"] .med-name,
[data-theme="light"] .med-name {
  color: #0f172a;
}

:root[data-theme="light"] .med-active-ingredient,
[data-theme="light"] .med-active-ingredient {
  color: #475569;
  font-weight: 500;
}

:root[data-theme="light"] .badge-valid,
[data-theme="light"] .badge-valid {
  background: #dcfce7;
  color: #15803d;
}

:root[data-theme="light"] .badge-expiring-30d,
[data-theme="light"] .badge-expiring-30d {
  background: #fef3c7;
  color: #b45309;
}

:root[data-theme="light"] .badge-expiring-7d,
[data-theme="light"] .badge-expiring-7d {
  background: #fee2e2;
  color: #b91c1c;
  border-color: #fca5a5;
}

:root[data-theme="light"] .badge-expired,
[data-theme="light"] .badge-expired {
  background: #fee2e2;
  color: #991b1b;
}

:root[data-theme="light"] .badge-cold,
[data-theme="light"] .badge-cold {
  background: #e0f2fe;
  color: #0369a1;
}

:root[data-theme="light"] .info-label,
[data-theme="light"] .info-label {
  color: #475569;
}

:root[data-theme="light"] .info-val,
[data-theme="light"] .info-val {
  color: #0f172a;
  font-weight: 600;
}

:root[data-theme="light"] .pao-card-section,
[data-theme="light"] .pao-card-section {
  background: #f8fafc;
  border: 1px solid #e2e8f0;
}

:root[data-theme="light"] .pao-effective,
[data-theme="light"] .pao-effective {
  color: #0f172a;
}

:root[data-theme="light"] .btn-open-bottle,
[data-theme="light"] .btn-open-bottle {
  background: #dcfce7;
  border-color: #86efac;
  color: #15803d;
}

:root[data-theme="light"] .code-details,
[data-theme="light"] .code-details {
  color: #475569;
}

:root[data-theme="light"] .med-card-footer,
[data-theme="light"] .med-card-footer {
  border-top: 1px solid #e2e8f0;
}

:root[data-theme="light"] .btn-consume-dose,
[data-theme="light"] .btn-consume-dose {
  background: #f1f5f9;
  border: 1px solid #cbd5e1;
  color: #0f172a;
  font-weight: 600;
}

:root[data-theme="light"] .btn-consume-dose:hover:not(:disabled),
[data-theme="light"] .btn-consume-dose:hover:not(:disabled) {
  background: #e2e8f0;
  color: #0f172a;
}

:root[data-theme="light"] .btn-icon,
[data-theme="light"] .btn-icon {
  color: #475569;
}

:root[data-theme="light"] .btn-icon:hover,
[data-theme="light"] .btn-icon:hover {
  color: #0f172a;
  background: #f1f5f9;
}

/* Alerts Banner in Light Mode */
:root[data-theme="light"] .alerts-banner,
[data-theme="light"] .alerts-banner {
  background: #fef2f2;
  border: 1px solid #fecaca;
}

:root[data-theme="light"] .alerts-banner-title,
[data-theme="light"] .alerts-banner-title {
  color: #991b1b;
}

:root[data-theme="light"] .alerts-list,
[data-theme="light"] .alerts-list {
  color: #b91c1c;
}

/* Modal in Light Mode */
:root[data-theme="light"] .modal-card,
[data-theme="light"] .modal-card {
  background: #ffffff;
  border: 1px solid #cbd5e1;
  box-shadow: 0 20px 45px rgba(15, 23, 42, 0.16);
}

:root[data-theme="light"] .modal-title,
[data-theme="light"] .modal-title {
  color: #0f172a;
}

:root[data-theme="light"] .quick-scan-box,
[data-theme="light"] .quick-scan-box {
  background: #f0fdf4;
  border: 1px solid #bbf7d0;
}

:root[data-theme="light"] .quick-scan-title,
[data-theme="light"] .quick-scan-title {
  color: #15803d;
}

:root[data-theme="light"] .input-code,
[data-theme="light"] .input-code {
  background: #ffffff;
  border: 1px solid #cbd5e1;
  color: #0f172a;
}

:root[data-theme="light"] .input-code:focus,
[data-theme="light"] .input-code:focus {
  border-color: #059669;
}

:root[data-theme="light"] .sample-label,
[data-theme="light"] .sample-label {
  color: #475569;
}

:root[data-theme="light"] .aifa-suggestions-dropdown,
[data-theme="light"] .aifa-suggestions-dropdown {
  background: #ffffff;
  border: 1px solid #cbd5e1;
  box-shadow: 0 10px 25px rgba(15, 23, 42, 0.15);
}

:root[data-theme="light"] .aifa-suggestion-item,
[data-theme="light"] .aifa-suggestion-item {
  border-bottom: 1px solid #f1f5f9;
}

:root[data-theme="light"] .aifa-suggestion-item:hover,
[data-theme="light"] .aifa-suggestion-item:hover {
  background: #f0fdf4;
}

:root[data-theme="light"] .sugg-name,
[data-theme="light"] .sugg-name {
  color: #0f172a;
}

:root[data-theme="light"] .sugg-sub,
[data-theme="light"] .sugg-sub {
  color: #475569;
}

:root[data-theme="light"] .form-label,
[data-theme="light"] .form-label {
  color: #1e293b;
  font-weight: 600;
}

:root[data-theme="light"] .form-input,
[data-theme="light"] .form-input {
  background: #f8fafc;
  border: 1px solid #cbd5e1;
  color: #0f172a;
}

:root[data-theme="light"] .form-input:focus,
[data-theme="light"] .form-input:focus {
  background: #ffffff;
  border-color: #0284c7;
  box-shadow: 0 0 0 3px rgba(14, 165, 233, 0.15);
}

:root[data-theme="light"] .pao-config-box,
[data-theme="light"] .pao-config-box {
  background: #f8fafc;
  border: 1px solid #e2e8f0;
}

:root[data-theme="light"] .pao-title,
[data-theme="light"] .pao-title {
  color: #0f172a;
}

:root[data-theme="light"] .pao-desc,
[data-theme="light"] .pao-desc {
  color: #475569;
}

:root[data-theme="light"] .checkbox-label,
[data-theme="light"] .checkbox-label {
  color: #1e293b;
}

:root[data-theme="light"] .btn-cancel,
[data-theme="light"] .btn-cancel {
  border: 1px solid #cbd5e1;
  color: #334155;
}

:root[data-theme="light"] .btn-cancel:hover,
[data-theme="light"] .btn-cancel:hover {
  background: #f1f5f9;
  color: #0f172a;
}

:root[data-theme="light"] .btn-save,
[data-theme="light"] .btn-save {
  background: #0284c7;
  color: #ffffff;
}

:root[data-theme="light"] .btn-save:hover,
[data-theme="light"] .btn-save:hover {
  background: #0369a1;
}

.medicine-therapy-list {
  margin-top: 12px;
  padding: 12px;
  border: 1px solid var(--border-color);
  border-radius: 10px;
  background: var(--surface-card, rgba(15, 23, 42, 0.25));
}
.medicine-therapy-list h4 { margin: 0 0 8px; font-size: .82rem; font-weight: 700; }
.medicine-therapy-row { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: 8px 0; border-top: 1px solid var(--border-color); }
.medicine-therapy-summary { display: flex; flex-direction: column; gap: 3px; min-width: 0; font-size: .8rem; }
.medicine-therapy-summary small { color: var(--text-muted); }
.therapy-inactive { color: var(--color-danger) !important; }
.btn-therapy-plan, .btn-therapy-stop, .btn-add-therapy-time { display: inline-flex; align-items: center; justify-content: center; gap: 6px; border: 1px solid var(--border-color); border-radius: 8px; padding: 7px 10px; cursor: pointer; color: var(--text-main); background: var(--surface-card); font-size: .8rem; }
.btn-therapy-plan-header { display: inline-flex; align-items: center; justify-content: center; gap: 8px; min-height: 40px; padding: 9px 14px; border: 1px solid var(--border-color); border-radius: 9px; color: var(--text-main); background: var(--surface-card); font-size: .85rem; font-weight: 650; cursor: pointer; }
.btn-therapy-plan-header:disabled { opacity: .5; cursor: not-allowed; }
.therapy-role-hint, .therapy-planner-hint, .therapy-members-status { color: var(--text-muted); font-size: .82rem; line-height: 1.45; }
.therapy-role-hint { margin: -8px 0 0; }
.therapy-planner-hint { margin: 0 0 14px; }
.therapy-management-actions { display: flex; flex-wrap: wrap; align-items: center; gap: 7px; }
.btn-therapy-edit { min-height: 40px; padding: 7px 10px; border: 1px solid var(--border-color); border-radius: 8px; background: var(--surface-card); color: var(--text-main); font: inherit; font-size: .8rem; cursor: pointer; }
.therapy-dose-quantity-field { display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: center; gap: 9px; }
.therapy-dose-quantity-field .form-input { min-width: 0; }
.therapy-dose-unit { display: inline-flex; min-height: 42px; align-items: center; padding: 0 12px; border: 1px solid var(--border-color); border-radius: 8px; background: var(--bg-surface-hover); color: var(--text-main); font-size: .85rem; font-weight: 650; }
.therapy-dose-hint, .therapy-dose-warning { color: var(--text-muted); font-size: .78rem; line-height: 1.4; }
.therapy-dose-warning { display: block; color: var(--color-warning); }
.therapy-members-status { display: block; margin-top: 6px; }
.btn-therapy-stop { color: var(--color-danger); white-space: nowrap; }
.therapy-time-row { display: flex; align-items: center; gap: 8px; margin-bottom: 8px; }
.therapy-time-row .form-input { max-width: 180px; }
.btn-add-therapy-time { margin-top: 3px; }
.therapy-family-toggle { display: flex; gap: 10px; align-items: flex-start; padding: 12px; border: 1px solid var(--border-color); border-radius: 10px; }
.therapy-family-toggle span { display: flex; flex-direction: column; gap: 4px; }
.therapy-family-toggle small, .therapy-notification-rule { color: var(--text-muted); font-size: .8rem; line-height: 1.4; }
.therapy-notification-rule { margin: 8px 0; }
.therapy-medicine-name { font-weight: 700; margin: 0 0 14px; }
.therapy-modal-card { max-width: 620px; }
.intake-action-feedback { border: 1px solid var(--border-color); border-radius: 10px; padding: 12px 16px; font-weight: 600; }
@media (max-width: 640px) {
  .medicine-therapy-row { align-items: flex-start; flex-direction: column; }
  .btn-therapy-stop { align-self: flex-start; }
  .therapy-management-actions { align-self: stretch; }
  .therapy-management-actions > button { flex: 1 1 auto; min-height: 44px; }
  .therapy-modal-card { max-height: 92dvh; overflow-y: auto; }
}

.therapy-intake-actions { display: flex; flex-direction: column; gap: 6px; margin-top: 6px; }
.therapy-intake-row { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; }
.therapy-intake-row strong { margin-right: 4px; }
.btn-intake-taken, .btn-intake-not-taken {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 44px;
  min-height: 44px;
  padding: 8px 12px;
  border: 1px solid var(--border-color);
  border-radius: 9px;
  background: var(--surface-card);
  color: var(--text-main);
  font-size: .85rem;
  font-weight: 650;
  cursor: pointer;
}
.btn-intake-taken { border-color: var(--color-success, #228b5a); }
.btn-intake-not-taken { border-color: var(--color-danger, #c44); }

.quick-mode-toggle {
  width: 100%; min-height: 46px; display: flex; align-items: center; justify-content: center;
  border: 1px solid var(--border-color, rgba(148,163,184,.3)); border-radius: 11px;
  background: var(--surface-card, rgba(15,23,42,.35)); color: var(--text-main);
  font: inherit; font-weight: 700; cursor: pointer;
}
.quick-mode-hint { margin: -8px 0 0; color: var(--text-muted); font-size: .8rem; line-height: 1.45; }
.medicine-advanced-fields { display: flex; flex-direction: column; gap: 14px; }

@media (max-width: 640px) {
  .modal-backdrop {
    align-items: end;
    padding: 8px 8px calc(8px + env(safe-area-inset-bottom, 0px));
  }
  .modal-card {
    width: 100%;
    max-height: calc(100dvh - 24px - env(safe-area-inset-top, 0px) - env(safe-area-inset-bottom, 0px));
    border-radius: 18px 18px 12px 12px;
  }
  .modal-card .form-input, .modal-card input, .modal-card select { min-height: 44px; font-size: 16px; }
  .modal-footer {
    position: sticky; bottom: 0; padding: 12px 0 calc(6px + env(safe-area-inset-bottom, 0px));
    background: var(--surface-card, #0f172a);
  }
}
@media (max-width: 440px) {
  .modal-card {
    max-height: calc(100dvh - 16px - env(safe-area-inset-top, 0px) - env(safe-area-inset-bottom, 0px));
  }
}

/* Mobile spacing: separate primary cabinet actions and medicine-card actions
   into full-width, touch-friendly controls instead of letting them sit together. */
.header-actions {
  display: flex;
  align-items: stretch;
  justify-content: flex-end;
  flex-wrap: wrap;
  gap: 12px;
}

.header-actions > button {
  min-width: 0;
  min-height: 44px;
}

.footer-quick-actions {
  display: flex;
  align-items: stretch;
  flex-wrap: wrap;
  gap: 10px;
  min-width: 0;
}

.footer-quick-actions > button {
  min-height: 42px;
  justify-content: center;
}

@media (max-width: 640px) {
  .medicines-view {
    gap: 16px;
    padding-inline: 2px;
  }

  .medicines-header {
    flex-direction: column;
    align-items: stretch;
    gap: 16px;
    padding: 18px;
  }

  .header-left {
    align-items: flex-start;
    gap: 12px;
    min-width: 0;
  }

  .header-left > div:last-child {
    min-width: 0;
  }

  .header-actions {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 12px;
    width: 100%;
  }

  .header-actions > button {
    display: flex;
    width: 100%;
    min-height: 52px;
    padding: 12px 16px;
    white-space: normal;
    line-height: 1.25;
    text-align: center;
  }

  .kpi-grid {
    gap: 12px;
  }

  .medicines-grid {
    grid-template-columns: minmax(0, 1fr);
    gap: 14px;
  }

  .med-card {
    min-width: 0;
    padding: 16px;
    gap: 12px;
  }

  .med-card-footer {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    align-items: stretch;
    justify-content: stretch;
    gap: 12px;
    padding-top: 12px;
  }

  .footer-quick-actions {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 10px;
    width: 100%;
  }

  .footer-quick-actions > button {
    display: flex;
    width: 100%;
    min-width: 0;
    min-height: 46px;
    padding: 10px 14px;
    gap: 8px;
    white-space: normal;
    line-height: 1.25;
    text-align: center;
  }

  .footer-manage-actions {
    justify-content: flex-end;
    gap: 12px;
    padding-top: 8px;
    border-top: 1px solid var(--border-subtle, rgba(255,255,255,.08));
  }

  .footer-manage-actions .btn-icon {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 42px;
    height: 42px;
  }

  .medicine-therapy-list {
    margin-top: 4px;
    padding: 12px;
  }

  .therapy-intake-row {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 9px;
    align-items: stretch;
  }

  .therapy-intake-row strong {
    margin: 0;
  }

  .btn-intake-taken,
  .btn-intake-not-taken {
    width: 100%;
    min-height: 42px;
    padding: 9px 12px;
    white-space: normal;
  }
}


@media (max-width: 640px) {
  .therapy-intake-row { align-items: stretch; gap: 8px; }
  .therapy-intake-row strong { flex: 0 0 100%; margin: 0 0 2px; }
  .btn-intake-taken, .btn-intake-not-taken { flex: 1 1 calc(50% - 4px); min-height: 46px; }
}
@media (max-width: 360px) {
  .btn-intake-taken, .btn-intake-not-taken { flex-basis: 100%; }
}
</style>
