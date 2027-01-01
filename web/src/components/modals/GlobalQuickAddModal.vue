<script setup lang="ts">
import { computed, ref, toRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ShoppingCart, CheckSquare, Pill, Wrench, X, Plus, LoaderCircle } from '@lucide/vue'
import { apiClient } from '../../api/client'
import { useAuthStore } from '../../stores/auth'
import { useNotificationsStore } from '../../stores/notifications'
import { useModalA11y } from '../../composables/useModalA11y'
import type { MedicineUnit } from '../../api/types'

type QuickAddType = 'shopping' | 'chore' | 'medicine' | 'maintenance'

const props = defineProps<{ isOpen: boolean }>()
const emit = defineEmits<{ (event: 'close'): void; (event: 'created', type: QuickAddType): void }>()
const { t } = useI18n()
const authStore = useAuthStore()
const notifications = useNotificationsStore()
const dialogRef = ref<HTMLElement | null>(null)
useModalA11y({ isOpen: toRef(props, 'isOpen'), modalRef: dialogRef, onClose: () => emit('close') })

const activeType = ref<QuickAddType>('shopping')
const saving = ref(false)
const errorMessage = ref('')
const shoppingName = ref('')
const shoppingQuantity = ref('')
const choreTitle = ref('')
const choreDescription = ref('')
const choreDue = ref('')
const medicineName = ref('')
const medicineExpiry = ref('')
const medicineQuantity = ref('1')
const medicineUnit = ref<MedicineUnit>('compresse')
const maintenanceTitle = ref('')
const maintenanceDue = ref('')
const maintenanceDescription = ref('')

const availableTypes = computed(() => ([
  { id: 'shopping' as const, label: t('quickAdd.types.shopping'), icon: ShoppingCart },
  { id: 'chore' as const, label: t('quickAdd.types.chore'), icon: CheckSquare },
  { id: 'medicine' as const, label: t('quickAdd.types.medicine'), icon: Pill },
  { id: 'maintenance' as const, label: t('quickAdd.types.maintenance'), icon: Wrench }
]))

watch(() => props.isOpen, (isOpen) => {
  if (!isOpen) return
  errorMessage.value = ''
  activeType.value = 'shopping'
})

function localDateString(date = new Date()): string {
  const year = date.getFullYear()
  const month = String(date.getMonth() + 1).padStart(2, '0')
  const day = String(date.getDate()).padStart(2, '0')
  return `${year}-${month}-${day}`
}

function validate(): boolean {
  const requiredByType: Record<QuickAddType, string> = {
    shopping: shoppingName.value,
    chore: choreTitle.value,
    medicine: medicineName.value,
    maintenance: maintenanceTitle.value
  }
  if (!requiredByType[activeType.value].trim()) {
    errorMessage.value = t('quickAdd.validationRequired')
    return false
  }
  if (activeType.value === 'medicine') {
    const quantity = Number(medicineQuantity.value)
    if (!medicineExpiry.value || !Number.isFinite(quantity) || quantity <= 0) {
      errorMessage.value = t('quickAdd.medicineValidation')
      return false
    }
  }
  return true
}

async function submit() {
  if (saving.value || !validate()) return
  saving.value = true
  errorMessage.value = ''
  try {
    switch (activeType.value) {
      case 'shopping':
        await apiClient.post('/api/v1/shopping', {
          name: shoppingName.value.trim(),
          quantity: shoppingQuantity.value.trim() || undefined,
          category: 'alimentari',
          added_by: authStore.user?.username || 'Domus'
        })
        break
      case 'chore':
        await apiClient.post('/api/v1/chores', {
          title: choreTitle.value.trim(),
          description: choreDescription.value.trim() || undefined,
          due_date: choreDue.value ? new Date(choreDue.value).toISOString() : undefined,
          priority: 'medium',
          recurrence_type: 'none'
        })
        break
      case 'medicine':
        await apiClient.post('/api/v1/medicines', {
          name: medicineName.value.trim(),
          expiration_date: medicineExpiry.value,
          pao_days: 0,
          location: 'armadietto_bagno',
          requires_cold_chain: false,
          quantity: Number(medicineQuantity.value),
          unit: medicineUnit.value,
          min_threshold: 0,
          prescription_required: false
        })
        break
      case 'maintenance':
        await apiClient.post('/api/v1/home-care/maintenance', {
          title: maintenanceTitle.value.trim(),
          description: maintenanceDescription.value.trim() || undefined,
          kind: 'maintenance',
          due_at: maintenanceDue.value ? new Date(maintenanceDue.value).toISOString() : undefined,
          status: 'planned',
          recurrence: 'none',
          cost_eur: 0
        })
        break
    }
    const label = availableTypes.value.find(item => item.id === activeType.value)?.label || ''
    notifications.success(t('quickAdd.createdTitle'), t('quickAdd.createdMessage', { type: label }))
    if (typeof window !== 'undefined') {
      window.dispatchEvent(new CustomEvent('domus:resource-created', {
        detail: { type: activeType.value }
      }))
    }
    emit('created', activeType.value)
    emit('close')
  } catch {
    errorMessage.value = t('quickAdd.saveFailed')
  } finally {
    saving.value = false
  }
}

function close() {
  if (!saving.value) emit('close')
}
</script>

<template>
  <Teleport to="body">
    <div v-if="isOpen" class="quick-add-backdrop" @click.self="close">
      <section ref="dialogRef" class="quick-add-dialog glass-panel" role="dialog" aria-modal="true" aria-labelledby="quick-add-title">
        <header class="quick-add-header">
          <div class="quick-add-title-wrap">
            <span class="quick-add-icon"><Plus :size="18" /></span>
            <div>
              <h2 id="quick-add-title">{{ t('quickAdd.title') }}</h2>
              <p>{{ t('quickAdd.subtitle') }}</p>
            </div>
          </div>
          <button type="button" class="quick-add-close" :aria-label="t('common.close')" @click="close"><X :size="18" /></button>
        </header>

        <div class="quick-add-type-grid" role="group" :aria-label="t('quickAdd.chooseType')">
          <button
            v-for="item in availableTypes"
            :key="item.id"
            type="button"
            class="quick-add-type"
            :class="{ active: activeType === item.id }"
            :aria-pressed="activeType === item.id"
            :data-testid="`quick-add-type-${item.id}`"
            @click="activeType = item.id; errorMessage = ''"
          >
            <component :is="item.icon" :size="17" />
            <span>{{ item.label }}</span>
          </button>
        </div>

        <form class="quick-add-form" @submit.prevent="submit">
          <template v-if="activeType === 'shopping'">
            <label>{{ t('quickAdd.shoppingName') }}<input v-model="shoppingName" autofocus required maxlength="150" :placeholder="t('quickAdd.shoppingPlaceholder')" /></label>
            <label>{{ t('quickAdd.quantity') }}<input v-model="shoppingQuantity" :placeholder="t('quickAdd.quantityPlaceholder')" /></label>
          </template>
          <template v-else-if="activeType === 'chore'">
            <label>{{ t('quickAdd.choreTitle') }}<input v-model="choreTitle" autofocus required maxlength="150" /></label>
            <label>{{ t('quickAdd.description') }}<textarea v-model="choreDescription" rows="2" maxlength="1000"></textarea></label>
            <label>{{ t('quickAdd.dueDate') }}<input v-model="choreDue" type="datetime-local" /></label>
          </template>
          <template v-else-if="activeType === 'medicine'">
            <p class="quick-add-note">{{ t('quickAdd.medicineHint') }}</p>
            <label>{{ t('quickAdd.medicineName') }}<input v-model="medicineName" autofocus required maxlength="150" /></label>
            <div class="quick-add-fields">
              <label>{{ t('quickAdd.expiration') }}<input v-model="medicineExpiry" type="date" required /></label>
              <label>{{ t('quickAdd.quantity') }}<input v-model="medicineQuantity" type="number" min="0.001" step="any" inputmode="decimal" required /></label>
              <label>{{ t('quickAdd.unit') }}
                <select v-model="medicineUnit">
                  <option value="compresse">{{ t('medicines.units.tablets') }}</option>
                  <option value="bustine">{{ t('medicines.units.sachets') }}</option>
                  <option value="gocce">{{ t('medicines.units.drops') }}</option>
                  <option value="ml">{{ t('medicines.units.ml') }}</option>
                  <option value="pz">{{ t('medicines.units.pieces') }}</option>
                  <option value="confezione">{{ t('medicines.units.package') }}</option>
                </select>
              </label>
            </div>
          </template>
          <template v-else>
            <label>{{ t('quickAdd.maintenanceTitle') }}<input v-model="maintenanceTitle" data-testid="quick-add-maintenance-title" autofocus required maxlength="150" /></label>
            <label>{{ t('quickAdd.description') }}<textarea v-model="maintenanceDescription" rows="2" maxlength="1000"></textarea></label>
            <label>{{ t('quickAdd.dueDate') }}<input v-model="maintenanceDue" type="datetime-local" /></label>
            <p class="quick-add-note">{{ t('quickAdd.maintenanceHint') }}</p>
          </template>

          <p v-if="errorMessage" class="quick-add-error" role="alert">{{ errorMessage }}</p>
          <footer class="quick-add-footer">
            <button type="button" class="quick-add-cancel" :disabled="saving" @click="close">{{ t('common.cancel') }}</button>
            <button type="submit" class="quick-add-submit" :disabled="saving">
              <LoaderCircle v-if="saving" :size="16" class="animate-spin" />
              <Plus v-else :size="16" />
              {{ saving ? t('quickAdd.saving') : t('quickAdd.create') }}
            </button>
          </footer>
        </form>
      </section>
    </div>
  </Teleport>
</template>

<style scoped>
.quick-add-backdrop{position:fixed;inset:0;z-index:12000;display:flex;align-items:center;justify-content:center;padding:16px;background:var(--bg-overlay,rgba(0,0,0,.68));backdrop-filter:blur(8px)}
.quick-add-dialog{width:min(560px,100%);max-height:min(90dvh,820px);overflow:auto;border:1px solid var(--border-card);border-radius:18px;background:var(--bg-surface);color:var(--text-main);box-shadow:var(--shadow-lg);padding:18px}
.quick-add-header{display:flex;justify-content:space-between;align-items:flex-start;gap:12px;margin-bottom:16px}
.quick-add-title-wrap{display:flex;align-items:center;gap:11px;min-width:0}
.quick-add-icon{display:inline-flex;align-items:center;justify-content:center;width:38px;height:38px;border-radius:11px;background:var(--primary-light);color:var(--primary)}
.quick-add-header h2{margin:0;font-size:1.12rem}.quick-add-header p{margin:3px 0 0;color:var(--text-muted);font-size:.82rem}
.quick-add-close{display:inline-flex;align-items:center;justify-content:center;min-width:40px;min-height:40px;border:1px solid var(--border-card);border-radius:10px;background:transparent;color:var(--text-main)}
.quick-add-type-grid{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:7px;margin-bottom:16px}
.quick-add-type{display:flex;flex-direction:column;align-items:center;justify-content:center;gap:6px;min-height:66px;padding:8px 4px;border:1px solid var(--border-card);border-radius:11px;background:var(--bg-secondary);color:var(--text-muted);font-size:.75rem;cursor:pointer}
.quick-add-type.active{border-color:var(--primary);background:var(--primary-light);color:var(--text-main)}
.quick-add-form{display:grid;gap:12px}.quick-add-form label{display:grid;gap:5px;color:var(--text-main);font-size:.82rem;font-weight:650}
.quick-add-form input,.quick-add-form textarea,.quick-add-form select{width:100%;min-width:0;min-height:42px;padding:9px 10px;border:1px solid var(--border-card);border-radius:9px;background:var(--bg-secondary);color:var(--text-main);font:inherit;font-weight:400}
.quick-add-form textarea{resize:vertical}.quick-add-fields{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:10px}.quick-add-fields label:last-child{grid-column:1/-1}
.quick-add-note{margin:0;color:var(--text-muted);font-size:.8rem;line-height:1.45}
.quick-add-error{margin:0;color:var(--color-danger);font-size:.82rem}
.quick-add-footer{display:flex;justify-content:flex-end;gap:9px;padding-top:8px;border-top:1px solid var(--border-card)}
.quick-add-cancel,.quick-add-submit{display:inline-flex;align-items:center;justify-content:center;gap:7px;min-width:104px;min-height:44px;padding:8px 14px;border:1px solid var(--border-card);border-radius:10px;background:var(--bg-secondary);color:var(--text-main);font:inherit;font-weight:650}
.quick-add-submit{border-color:var(--primary);background:var(--primary);color:#fff;-webkit-text-fill-color:#fff}
.quick-add-submit:disabled,.quick-add-cancel:disabled{opacity:.55;cursor:not-allowed}
@media(max-width:520px){.quick-add-backdrop{align-items:flex-end;padding:0 0 env(safe-area-inset-bottom)}.quick-add-dialog{width:100%;max-height:calc(94dvh - env(safe-area-inset-bottom));border-radius:18px 18px 0 0;padding:16px 14px max(16px,env(safe-area-inset-bottom))}.quick-add-type-grid{grid-template-columns:repeat(4,minmax(0,1fr));gap:5px}.quick-add-type{font-size:.68rem;min-height:62px}.quick-add-fields{grid-template-columns:1fr}}
</style>
