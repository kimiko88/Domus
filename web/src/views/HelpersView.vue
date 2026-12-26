<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  Sliders,
  ToggleLeft,
  Hash,
  Timer,
  Play,
  Pause,
  RotateCcw,
  Plus,
  Trash2,
  Edit2,
  CheckCircle,
  Sparkles,
  Thermometer
} from '@lucide/vue'
import { apiClient } from '../api/client'
import { downloadJsonFile } from '../utils/jsonExport'

const { t } = useI18n()

interface Helper {
  id: string
  entity_key: string
  name: string
  domain: 'input_boolean' | 'input_number' | 'timer' | 'climate_room_compensator'
  state: string
  config_json: string
}

const helpers = ref<Helper[]>([])
const helpersJsonInput = ref<HTMLInputElement | null>(null)
const helpersJsonBusy = ref(false)

const showCreateModal = ref(false)
const editingHelperId = ref<string | null>(null)
const newName = ref('')
const newDomain = ref<'input_boolean' | 'input_number' | 'timer' | 'climate_room_compensator'>('input_boolean')
const newMin = ref(10)
const newMax = ref(30)
const newStep = ref(0.5)
const newUnit = ref('°C')
const newDurationSec = ref(300)
const newTrvKey = ref('')
const newRoomTempKey = ref('')
const newWindowKey = ref('')
const newTargetTemp = ref(20.0)
const newDeltaFactor = ref(1.5)

async function loadHelpers() {
  try {
    const list = await apiClient.get<Helper[]>('/api/v1/helpers')
    helpers.value = list || []
  } catch {
    helpers.value = []
  }
}

async function toggleBoolean(h: Helper) {
  const next = h.state === 'on' ? 'turn_off' : 'turn_on'
  h.state = h.state === 'on' ? 'off' : 'on'
  try {
    await apiClient.post(`/api/v1/helpers/${h.id}/action`, { action: next })
  } catch {}
}

async function setNumber(h: Helper, val: number) {
  h.state = val.toFixed(2)
  try {
    await apiClient.post(`/api/v1/helpers/${h.id}/action`, {
      action: 'set_value',
      params: { value: val }
    })
  } catch {}
}

async function timerAction(h: Helper, action: 'start' | 'pause' | 'cancel') {
  if (action === 'start') h.state = 'active'
  if (action === 'pause') h.state = 'paused'
  if (action === 'cancel') h.state = 'idle'

  try {
    await apiClient.post(`/api/v1/helpers/${h.id}/action`, { action })
  } catch {}
}

async function deleteHelper(id: string) {
  try {
    await apiClient.delete(`/api/v1/helpers/${encodeURIComponent(id)}`)
    helpers.value = helpers.value.filter(helper => helper.id !== id)
  } catch (error) {
    console.error('Eliminazione helper non riuscita:', error)
    window.alert('Impossibile eliminare l’helper. Riprova.')
  }
}

function openCreateHelper() {
  editingHelperId.value = null
  newName.value = ''
  newDomain.value = 'input_boolean'
  newMin.value = 10
  newMax.value = 30
  newStep.value = 0.5
  newUnit.value = '°C'
  newDurationSec.value = 300
  newTrvKey.value = ''
  newRoomTempKey.value = ''
  newWindowKey.value = ''
  newTargetTemp.value = 20
  newDeltaFactor.value = 1.5
  showCreateModal.value = true
}

function openEditHelper(helper: Helper) {
  editingHelperId.value = helper.id
  newName.value = helper.name
  newDomain.value = helper.domain
  const config = parseConfig(helper)
  if (helper.domain === 'input_number') {
    newMin.value = Number(config.min ?? 0)
    newMax.value = Number(config.max ?? 100)
    newStep.value = Number(config.step ?? 1)
    newUnit.value = String(config.unit ?? '')
  } else if (helper.domain === 'timer') {
    newDurationSec.value = Number(config.duration_seconds ?? 60)
  } else if (helper.domain === 'climate_room_compensator') {
    newTrvKey.value = String(config.target_trv_key ?? '')
    newRoomTempKey.value = String(config.room_sensor_key ?? config.room_temp_sensor_key ?? '')
    newWindowKey.value = String(config.window_sensor_key ?? '')
    newTargetTemp.value = Number(config.target_temperature ?? 20)
    newDeltaFactor.value = Number(config.calibration_factor ?? 1.5)
  }
  showCreateModal.value = true
}

async function createHelper() {
  if (!newName.value.trim()) return
  const payload: Record<string, unknown> = { name: newName.value.trim(), domain: newDomain.value }
  if (newDomain.value === 'input_number') {
    payload.min = Number(newMin.value)
    payload.max = Number(newMax.value)
    payload.step = Number(newStep.value)
    payload.unit = newUnit.value
    payload.initial_val = Number(newMin.value)
  } else if (newDomain.value === 'timer') {
    payload.duration_sec = Number(newDurationSec.value)
  } else if (newDomain.value === 'climate_room_compensator') {
    payload.trv_entity_key = newTrvKey.value
    payload.room_temp_sensor_key = newRoomTempKey.value
    payload.window_sensor_key = newWindowKey.value
    payload.target_temperature = Number(newTargetTemp.value)
    payload.delta_factor = Number(newDeltaFactor.value)
  }
  try {
    if (editingHelperId.value) {
      const updated = await apiClient.put<Helper>('/api/v1/helpers/' + encodeURIComponent(editingHelperId.value), payload)
      const index = helpers.value.findIndex(helper => helper.id === updated.id)
      if (index >= 0) helpers.value[index] = updated
    } else {
      const created = await apiClient.post<Helper>('/api/v1/helpers', payload)
      if (created) helpers.value.push(created)
    }
    showCreateModal.value = false
    editingHelperId.value = null
    newName.value = ''
  } catch (error) {
    console.error('Salvataggio helper non riuscito:', error)
    window.alert('Impossibile salvare l’helper. Controlla i dati e riprova.')
  }
}

function helperToImportRecord(helper: Helper): Record<string, unknown> {
  const config = parseConfig(helper)
  const record: Record<string, unknown> = {
    name: helper.name,
    domain: helper.domain,
    entity_key: helper.entity_key
  }
  if (helper.domain === 'input_boolean') record.icon = String(config.icon ?? '')
  if (helper.domain === 'input_number') {
    record.min = Number(config.min ?? 0)
    record.max = Number(config.max ?? 100)
    record.step = Number(config.step ?? 1)
    record.unit = String(config.unit ?? '')
    record.initial_val = Number(helper.state)
  }
  if (helper.domain === 'timer') record.duration_sec = Number(config.duration_seconds ?? 60)
  if (helper.domain === 'climate_room_compensator') {
    record.trv_entity_key = String(config.target_trv_key ?? '')
    record.room_temp_sensor_key = String(config.room_sensor_key ?? '')
    record.window_sensor_key = String(config.window_sensor_key ?? '')
    record.target_temperature = Number(config.target_temperature ?? 20)
    record.delta_factor = Number(config.calibration_factor ?? 1.5)
  }
  return record
}

function exportHelpersJson() {
  downloadJsonFile('domus-helpers-export.json', {
    schema: 'domus.helpers.v1',
    exported_at: new Date().toISOString(),
    helpers: helpers.value.map(helperToImportRecord)
  })
}

async function importHelpersJson(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  helpersJsonBusy.value = true
  try {
    const parsed = JSON.parse(await file.text()) as { helpers?: unknown[] } | unknown[]
    const records = Array.isArray(parsed) ? parsed : parsed.helpers
    if (!Array.isArray(records) || records.length === 0) throw new Error('Il JSON non contiene helpers.')
    let created = 0
    let skipped = 0
    let failed = 0
    for (let offset = 0; offset < records.length; offset += 100) {
      const result = await apiClient.post<{ created_count: number; skipped_count: number; failed_count: number }>(
        '/api/v1/helpers/import',
        { helpers: records.slice(offset, offset + 100) }
      )
      created += result.created_count
      skipped += result.skipped_count
      failed += result.failed_count
    }
    await loadHelpers()
    window.alert(`Importazione completata: ${created} creati, ${skipped} duplicati ignorati, ${failed} non validi.`)
  } catch (error) {
    console.error('Importazione JSON helper non riuscita:', error)
    window.alert('Importazione non riuscita. Verifica il formato JSON e riprova.')
  } finally {
    helpersJsonBusy.value = false
    input.value = ''
  }
}

function parseConfig(h: Helper) {
  try {
    return JSON.parse(h.config_json || '{}')
  } catch {
    return {}
  }
}

onMounted(() => {
  loadHelpers()
})
</script>

<template>
  <div class="helpers-view-container">
    <header class="helpers-header glass-panel">
      <div class="header-title-box">
        <div class="icon-circle">
          <Sliders :size="24" class="text-primary" />
        </div>
        <div>
          <h1 class="page-title">{{ t('helpers.title') }}</h1>
          <p class="page-subtitle">{{ t('helpers.subtitle') }}</p>
        </div>
      </div>

      <div class="helper-header-actions">
        <input ref="helpersJsonInput" type="file" accept="application/json,.json" class="sr-only" aria-label="Importa helper JSON" @change="importHelpersJson" />
        <button class="create-btn" type="button" :disabled="helpersJsonBusy" @click="exportHelpersJson">Esporta JSON</button>
        <button class="create-btn" type="button" :disabled="helpersJsonBusy" @click="helpersJsonInput?.click()">Importa JSON</button>
        <button class="create-btn" @click="openCreateHelper">
        <Plus :size="18" />
        <span>{{ t('helpers.newHelper') }}</span>
        </button>
      </div>
    </header>

    <!-- Helpers Grid -->
    <div v-if="helpers.length === 0" class="empty-helpers glass-panel" style="padding: 40px; text-align: center; color: var(--text-muted); border-radius: 16px; border: 1px solid var(--border-color);">
      <p class="empty-state">{{ t('helpers.view.empty') }}</p>
    </div>
    <div v-else class="helpers-grid">
      <div v-for="h in helpers" :key="h.id" class="helper-card glass-panel">
        <div class="card-top">
          <div class="helper-info">
            <component
              :is="h.domain === 'input_boolean' ? ToggleLeft : h.domain === 'input_number' ? Hash : h.domain === 'timer' ? Timer : Thermometer"
              :size="20"
              :class="h.domain === 'input_boolean' ? 'text-primary' : h.domain === 'input_number' ? 'text-warning' : h.domain === 'timer' ? 'text-info' : 'text-danger'"
            />
            <div>
              <h3 class="helper-name">{{ h.name }}</h3>
              <span class="helper-key">{{ h.entity_key }}</span>
            </div>
          </div>

          <div class="helper-card-actions">
          <button class="edit-btn" type="button" @click="openEditHelper(h)" title="Modifica helper" aria-label="Modifica helper">
            <Edit2 :size="16" />
          </button>
          <button class="delete-btn" @click="deleteHelper(h.id)" :title="t('helpers.view.delete')">
            <Trash2 :size="16" />
          </button>
          </div>
        </div>

        <!-- Body per Domain -->
        <!-- 1. Input Boolean -->
        <div v-if="h.domain === 'input_boolean'" class="card-action boolean-action">
          <span class="status-text">{{ h.state === 'on' ? t('helpers.view.active') : t('helpers.view.off') }}</span>
          <button :class="['toggle-pill', { active: h.state === 'on' }]" @click="toggleBoolean(h)" :aria-label="t('helpers.view.toggle', { name: h.name })">
            <span class="pill-thumb" />
          </button>
        </div>

        <!-- 2. Input Number -->
        <div v-else-if="h.domain === 'input_number'" class="card-action number-action">
          <div class="slider-val-row">
            <span>{{ t('helpers.view.value') }}</span>
            <span class="slider-display">{{ h.state }} {{ parseConfig(h).unit || '' }}</span>
          </div>
          <input
            type="range"
            class="slider-input"
            :min="parseConfig(h).min ?? 0"
            :max="parseConfig(h).max ?? 100"
            :step="parseConfig(h).step ?? 1"
            :value="parseFloat(h.state)"
            @change="(e: any) => setNumber(h, parseFloat(e.target.value))"
          />
        </div>

        <!-- 3. Timer -->
        <div v-else-if="h.domain === 'timer'" class="card-action timer-action">
          <div class="timer-status-row">
            <span class="timer-state-badge" :class="h.state">{{ t(`helpers.view.timerStates.${h.state}`) }}</span>
            <span class="timer-time">{{ parseConfig(h).remaining_seconds ?? parseConfig(h).duration_seconds ?? 60 }}s</span>
          </div>
          <div class="timer-controls">
            <button class="t-btn play" @click="timerAction(h, 'start')" :title="t('helpers.view.start')">
              <Play :size="16" />
            </button>
            <button class="t-btn pause" @click="timerAction(h, 'pause')" :title="t('helpers.view.pause')">
              <Pause :size="16" />
            </button>
            <button class="t-btn reset" @click="timerAction(h, 'cancel')" :title="t('helpers.view.reset')">
              <RotateCcw :size="16" />
            </button>
          </div>
        </div>

        <!-- 4. Climate Room Compensator (Better Thermostat) -->
        <div v-else-if="h.domain === 'climate_room_compensator'" class="card-action climate-action">
          <div class="climate-metric-row">
            <div>
              <span class="metric-label">{{ t('helpers.view.roomTarget') }}</span>
              <div class="metric-val">{{ parseConfig(h).target_temperature || 20 }}°C</div>
            </div>
            <div>
              <span class="metric-label">{{ t('helpers.view.dynamicTrv') }}</span>
              <div class="metric-val text-warning">{{ h.state }}°C</div>
            </div>
          </div>
          <div class="climate-targets-info">
            <span>{{ t('helpers.view.sensor') }} <code>{{ (parseConfig(h).room_sensor_key || parseConfig(h).room_temp_sensor_key) }}</code></span>
            <span>{{ t('helpers.view.valve') }} <code>{{ (parseConfig(h).target_trv_key || parseConfig(h).trv_entity_key) }}</code></span>
          </div>
        </div>
      </div>
    </div>

    <!-- Modal Crea Helper -->
    <div v-if="showCreateModal" class="modal-backdrop">
      <div class="modal-dialog glass-panel">
        <h2 class="modal-title">{{ editingHelperId ? 'Modifica helper' : t('helpers.view.createTitle') }}</h2>

        <div class="form-group">
          <label>{{ t('helpers.view.name') }}</label>
          <input v-model="newName" type="text" :placeholder="t('helpers.view.namePlaceholder')" class="form-input" />
        </div>

        <div class="form-group">
          <label>{{ t('helpers.view.entityType') }}</label>
          <select v-model="newDomain" class="form-input">
            <option value="input_boolean">{{ t('helpers.view.boolean') }}</option>
            <option value="input_number">{{ t('helpers.view.number') }}</option>
            <option value="timer">{{ t('helpers.view.timer') }}</option>
            <option value="climate_room_compensator">{{ t('helpers.view.compensator') }}</option>
          </select>
        </div>

        <div v-if="newDomain === 'climate_room_compensator'" class="compensator-opts">
          <div class="form-group">
            <label>{{ t('helpers.view.trv') }}</label>
            <input v-model="newTrvKey" type="text" placeholder="climate.valvola_salotto" class="form-input" />
          </div>
          <div class="form-group">
            <label>{{ t('helpers.view.roomSensor') }}</label>
            <input v-model="newRoomTempKey" type="text" placeholder="sensor.temperatura_salotto" class="form-input" />
          </div>
          <div class="form-group">
            <label>{{ t('helpers.view.windowSensor') }}</label>
            <input v-model="newWindowKey" type="text" placeholder="binary_sensor.finestra_salotto" class="form-input" />
          </div>
          <div class="number-opts-grid">
            <div class="form-group">
              <label>{{ t('helpers.view.targetTemperature') }}</label>
              <input v-model.number="newTargetTemp" type="number" step="0.5" class="form-input" />
            </div>
            <div class="form-group">
              <label>{{ t('helpers.view.offset') }}</label>
              <input v-model.number="newDeltaFactor" type="number" step="0.1" class="form-input" />
            </div>
          </div>
        </div>

        <div v-if="newDomain === 'input_number'" class="number-opts-grid">
          <div class="form-group">
            <label>{{ t('helpers.view.min') }}</label>
            <input v-model.number="newMin" type="number" class="form-input" />
          </div>
          <div class="form-group">
            <label>{{ t('helpers.view.max') }}</label>
            <input v-model.number="newMax" type="number" class="form-input" />
          </div>
          <div class="form-group">
            <label>{{ t('helpers.view.step') }}</label>
            <input v-model.number="newStep" type="number" step="0.1" class="form-input" />
          </div>
          <div class="form-group">
            <label>{{ t('helpers.view.unit') }}</label>
            <input v-model="newUnit" type="text" :placeholder="t('helpers.view.unitPlaceholder')" class="form-input" />
          </div>
        </div>

        <div v-if="newDomain === 'timer'" class="form-group">
          <label>{{ t('helpers.view.duration') }}</label>
          <input v-model.number="newDurationSec" type="number" class="form-input" />
        </div>

        <div class="modal-actions">
          <button class="cancel-btn" @click="showCreateModal = false; editingHelperId = null">{{ t('helpers.view.cancel') }}</button>
          <button class="submit-btn" @click="createHelper">{{ editingHelperId ? 'Salva modifiche' : t('helpers.view.create') }}</button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.helpers-view-container {
  padding: 1.5rem;
  max-width: 1400px;
  margin: 0 auto;
}

.helpers-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 1.25rem 1.75rem;
  border-radius: 1rem;
  margin-bottom: 2rem;
  background: var(--surface-card);
  backdrop-filter: blur(16px);
  border: 1px solid var(--border-color);
}

.header-title-box {
  display: flex;
  align-items: center;
  gap: 1rem;
}

.icon-circle {
  width: 48px;
  height: 48px;
  border-radius: 50%;
  background: rgba(59, 130, 246, 0.15);
  display: flex;
  align-items: center;
  justify-content: center;
}

.page-title {
  font-size: 1.5rem;
  font-weight: 700;
  color: var(--text-main);
  margin: 0;
}

.page-subtitle {
  font-size: 0.875rem;
  color: var(--text-muted);
  margin: 0.25rem 0 0;
}

.create-btn {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  background: linear-gradient(135deg, #3b82f6, #2563eb);
  color: white;
  border: none;
  padding: 0.6rem 1.25rem;
  border-radius: 0.5rem;
  font-weight: 600;
  cursor: pointer;
  transition: transform 0.15s ease;
}

.create-btn:hover {
  transform: translateY(-1px);
}

/* Helpers Grid */
.helpers-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(320px, 1fr));
  gap: 1.5rem;
}

.helper-card {
  padding: 1.5rem;
  border-radius: 1.25rem;
  background: var(--surface-card);
  border: 1px solid var(--border-color);
  display: flex;
  flex-direction: column;
  justify-content: space-between;
}

.card-top {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  margin-bottom: 1.25rem;
}

.helper-info {
  display: flex;
  align-items: center;
  gap: 0.75rem;
}

.helper-name {
  font-size: 1.05rem;
  font-weight: 600;
  color: var(--text-main);
  margin: 0;
}

.helper-key {
  font-size: 0.75rem;
  color: var(--text-muted);
  font-family: monospace;
}

.helper-card-actions { display: flex; align-items: center; gap: .35rem; }
.edit-btn { display: inline-flex; align-items: center; justify-content: center; border: 0; border-radius: 8px; padding: 8px; color: var(--text-main); background: var(--bg-surface-hover); cursor: pointer; }
.delete-btn {
  background: transparent;
  border: none;
  color: var(--text-muted);
  cursor: pointer;
  transition: color 0.15s;
}

.delete-btn:hover {
  color: #ef4444;
}

/* Card Actions */
.card-action {
  background: var(--bg-surface-hover);
  padding: 1rem;
  border-radius: 0.75rem;
  border: 1px solid var(--border-color);
}

.boolean-action {
  display: flex;
  justify-content: space-between;
  align-items: center;
}

.status-text {
  font-size: 0.85rem;
  font-weight: 700;
  color: var(--text-muted);
}

.toggle-pill {
  width: 50px;
  height: 26px;
  background: #374151;
  border-radius: 9999px;
  position: relative;
  border: none;
  cursor: pointer;
  transition: background 0.2s ease;
}

.toggle-pill.active {
  background: #3b82f6;
}

.pill-thumb {
  position: absolute;
  top: 3px;
  left: 3px;
  width: 20px;
  height: 20px;
  background: white;
  border-radius: 50%;
  transition: transform 0.2s ease;
}

.toggle-pill.active .pill-thumb {
  transform: translateX(24px);
}

/* Number Action */
.slider-val-row {
  display: flex;
  justify-content: space-between;
  font-size: 0.85rem;
  color: #9ca3af;
  margin-bottom: 0.5rem;
}

.slider-display {
  font-size: 1.1rem;
  font-weight: 700;
  color: #f59e0b;
}

.slider-input {
  width: 100%;
  accent-color: #f59e0b;
}

/* Timer Action */
.timer-status-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 0.75rem;
}

.timer-state-badge {
  font-size: 0.75rem;
  padding: 0.2rem 0.5rem;
  border-radius: 0.35rem;
  font-weight: 700;
}

.timer-state-badge.active {
  background: rgba(16, 185, 129, 0.15);
  color: #10b981;
}

.timer-state-badge.paused {
  background: rgba(245, 158, 11, 0.15);
  color: #f59e0b;
}

.timer-state-badge.idle {
  background: rgba(107, 114, 128, 0.15);
  color: #9ca3af;
}

.timer-time {
  font-size: 1.25rem;
  font-weight: 700;
  color: #06b6d4;
}

.timer-controls {
  display: flex;
  gap: 0.5rem;
}

.t-btn {
  flex: 1;
  padding: 0.4rem;
  border-radius: 0.5rem;
  border: 1px solid var(--border-color);
  background: var(--bg-surface-hover);
  color: var(--text-main);
  display: flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  transition: background 0.15s;
}

.t-btn:hover {
  background: var(--bg-surface);
}

/* Modal */
.modal-backdrop {
  position: fixed;
  inset: 0;
  background: var(--bg-overlay, rgba(0, 0, 0, 0.6));
  backdrop-filter: blur(4px);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: 100;
}

.modal-dialog {
  background: var(--modal-bg);
  border: var(--modal-border);
  box-shadow: var(--modal-shadow);
  border-radius: 1.25rem;
  padding: 2rem;
  width: 100%;
  max-width: 480px;
}

.modal-title {
  font-size: 1.25rem;
  font-weight: 700;
  color: var(--text-main);
  margin-top: 0;
  margin-bottom: 1.5rem;
}

.form-group {
  margin-bottom: 1rem;
}

.form-group label {
  display: block;
  font-size: 0.85rem;
  color: var(--text-muted);
  margin-bottom: 0.35rem;
}

.form-input {
  width: 100%;
  padding: 0.6rem 0.8rem;
  border-radius: 0.5rem;
  background: var(--bg-surface);
  border: 1px solid var(--border-color);
  color: var(--text-main);
  font-size: 0.9rem;
  box-sizing: border-box;
}

.number-opts-grid {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: 0.75rem;
}

.modal-actions {
  display: flex;
  justify-content: flex-end;
  gap: 0.75rem;
  margin-top: 1.5rem;
}

.cancel-btn {
  padding: 0.6rem 1rem;
  border-radius: 0.5rem;
  background: var(--bg-surface-hover);
  border: 1px solid var(--border-color);
  color: var(--text-muted);
  cursor: pointer;
}

.submit-btn {
  padding: 0.6rem 1.25rem;
  border-radius: 0.5rem;
  background: var(--primary, #3b82f6);
  border: none;
  color: white;
  font-weight: 600;
  cursor: pointer;
}
</style>
