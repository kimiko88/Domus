<template>
  <main class="zones-view" id="main-content" tabindex="-1">
    <header class="view-header">
      <div class="header-content">
        <h1>{{ t('zones.title') }}</h1>
        <p class="subtitle">{{ t('zones.subtitle') }}</p>
      </div>
      <div class="header-actions">
        <input ref="zonesJsonInput" type="file" accept="application/json,.json" class="sr-only" aria-label="Importa zone JSON" @change="importZonesJson" />
        <button class="btn btn-secondary" type="button" :disabled="zonesJsonBusy" @click="exportZonesJson">Esporta JSON</button>
        <button class="btn btn-secondary" type="button" :disabled="zonesJsonBusy" @click="zonesJsonInput?.click()">Importa JSON</button>
        <button
          class="btn btn-primary"
          @click="openCreateModal"
          :aria-label="t('zones.createZoneAria')"
        >
          {{ t('zones.newZone') }}
        </button>
      </div>
    </header>

    <!-- Visual Map Canvas / Radar -->
    <section class="map-section" :aria-label="t('zones.mapAria')">
      <div class="map-card">
        <div class="map-header">
          <h2>{{ t('zones.mapTitle') }}</h2>
          <span class="active-count">{{ store.zones.length }} {{ t('zones.zonesConfigured') }}</span>
        </div>
        <div class="svg-map-wrapper">
          <svg class="radar-svg" viewBox="0 0 600 400" preserveAspectRatio="xMidYMid meet" role="img" :aria-label="t('zones.mapAria')">
            <!-- Grid lines -->
            <defs>
              <pattern id="grid" width="40" height="40" patternUnits="userSpaceOnUse">
                <path d="M 40 0 L 0 0 0 40" fill="none" stroke="rgba(255,255,255,0.05)" stroke-width="1" />
              </pattern>
            </defs>
            <rect width="100%" height="100%" fill="url(#grid)" />

            <!-- Concentric range markers -->
            <circle cx="300" cy="200" r="160" fill="none" stroke="rgba(56, 189, 248, 0.15)" stroke-dasharray="4 4" />
            <circle cx="300" cy="200" r="100" fill="none" stroke="rgba(56, 189, 248, 0.2)" stroke-dasharray="4 4" />
            <circle cx="300" cy="200" r="50" fill="none" stroke="rgba(56, 189, 248, 0.25)" />

            <!-- Render Zones -->
            <g v-for="(zone, index) in store.zones" :key="zone.id">
              <circle
                :cx="getZoneX(index)"
                :cy="getZoneY(index)"
                :r="Math.max(20, Math.min(60, zone.radius / 10))"
                :class="['zone-circle', { active: selectedZone?.id === zone.id, passive: zone.passive }]"
                @click="selectZone(zone)"
                role="button"
                :aria-label="t('zones.zoneAria', { name: zone.name, radius: zone.radius })"
                tabindex="0"
                @keydown.enter="selectZone(zone)"
              />
              <text
                :x="getZoneX(index)"
                :y="getZoneY(index) + 5"
                text-anchor="middle"
                class="zone-label"
              >
                {{ zone.name }}
              </text>
            </g>
          </svg>
        </div>
      </div>
    </section>

    <!-- Zones Grid & Person Trackers -->
    <div class="content-grid">
      <!-- Zones List -->
      <section class="zones-list-section" :aria-label="t('zones.zonesListAria')">
        <h2>{{ t('zones.activeZones') }}</h2>
        <div v-if="store.loading && store.zones.length === 0" class="loading-state">
          <p>{{ t('zones.loading') }}</p>
        </div>
        <div v-else-if="store.zones.length === 0" class="empty-state">
          <p>{{ t('zones.empty') }}</p>
        </div>
        <div v-else class="zones-cards">
          <article
            v-for="zone in store.zones"
            :key="zone.id"
            class="zone-card"
            :class="{ selected: selectedZone?.id === zone.id }"
            @click="selectZone(zone)"
          >
            <div class="zone-card-top">
              <span class="zone-icon" aria-hidden="true">{{ zone.icon || '📍' }}</span>
              <div class="zone-info">
                <h3>{{ zone.name }}</h3>
                <span class="zone-coords">{{ zone.latitude.toFixed(4) }}, {{ zone.longitude.toFixed(4) }}</span>
              </div>
              <span v-if="zone.passive" class="tag-passive">{{ t('zones.passive') }}</span>
            </div>
            <div class="zone-card-details">
              <span>{{ t('zones.radius', { radius: zone.radius }) }}</span>
              <button class="btn-icon-edit" type="button" @click.stop="openEditModal(zone)" :aria-label="`Modifica ${zone.name}`">✏️</button>
              <button
                class="btn-icon-danger"
                @click.stop="handleDelete(zone.id)"
                :aria-label="t('zones.deleteZoneAria', { name: zone.name })"
              >
                🗑️
              </button>
            </div>
          </article>
        </div>
      </section>

      <!-- Tracked Persons (Family) -->
      <section class="persons-section" :aria-label="t('zones.trackedPeopleAria')">
        <div class="section-header">
          <h2>{{ t('zones.trackedPeople') }}</h2>
          <button type="button" class="btn btn-secondary" @click="addTrackedPerson">Aggiungi persona</button>
        </div>
        <div v-if="store.persons.length === 0" class="empty-state">
          <p>{{ t('zones.noTrackedPeople') }}</p>
        </div>
        <div v-else class="persons-list">
          <article v-for="person in store.persons" :key="person.id" class="person-card">
            <div class="person-avatar" aria-hidden="true">👤</div>
            <div class="person-meta">
              <h3>{{ person.name }}</h3>
              <span class="person-state" :class="person.state">{{ person.state }}</span>
            </div>
            <div class="person-actions">
              <button type="button" class="btn btn-secondary" @click="editTrackedPerson(person)">Modifica</button>
              <button type="button" class="btn-icon-danger" @click="deleteTrackedPerson(person)" :aria-label="`Elimina ${person.name}`">🗑️</button>
            </div>
            <div class="person-trackers">
              <span
                v-for="tracker in person.device_trackers"
                :key="tracker"
                class="tracker-badge"
              >
                📱 {{ tracker }}
              </span>
            </div>
          </article>
        </div>
      </section>
    </div>

    <!-- Vacation Presence Simulator -->
    <section class="vacation-section" :aria-label="t('zones.vacationAria')">
      <div class="vacation-header">
        <div class="vacation-title-box">
          <span class="vacation-icon-badge" aria-hidden="true">🏖️</span>
          <div>
            <h2 class="vacation-title">{{ t('zones.vacationTitle') }}</h2>
            <p class="vacation-desc">
              {{ t('zones.vacationDesc', { minutes: vacationStatus.jitter_minutes }) }}
            </p>
          </div>
        </div>

        <!-- Enable/Disable Toggle -->
        <div class="vacation-toggle-area">
          <span class="toggle-label">{{ vacationStatus.enabled ? t('zones.active') : t('zones.inactive') }}</span>
          <button
            type="button"
            class="vacation-toggle"
            :class="{ enabled: vacationStatus.enabled }"
            role="switch"
            :aria-checked="vacationStatus.enabled"
            :aria-label="t('zones.toggleVacationAria')"
            :disabled="isTogglingVacation"
            @click="toggleVacationMode"
          >
            <span class="vacation-toggle-thumb" />
          </button>
        </div>
      </div>

      <!-- Status Banner -->
      <div class="vacation-status-banner" :class="vacationStatus.enabled ? 'banner-active' : 'banner-inactive'">
        <span class="status-dot" />
        <span v-if="vacationStatus.enabled">
          🛡️ {{ t('zones.activeBanner') }}
        </span>
        <span v-else>
          {{ t('zones.inactiveBanner') }}
        </span>
      </div>
      <p v-if="vacationError" class="vacation-error" role="alert">{{ vacationError }}</p>

      <!-- Simulated Actions List -->
      <div class="vacation-actions-wrap">
        <div class="va-header-row">
          <h3 class="va-title">{{ t('zones.simulatedActionsTitle') }}</h3>
          <button
            type="button"
            class="va-add-btn"
            @click="openAddActionModal"
            :aria-label="t('zones.addActionAria')"
          >
            {{ t('zones.addAction') }}
          </button>
        </div>

        <div v-if="simulatedActions.length === 0" class="va-empty">
          <span>{{ t('zones.emptyActions') }}</span>
        </div>
        <div v-else class="va-actions-grid">
          <div
            v-for="action in simulatedActions"
            :key="action.id || (action.entity_id + action.typical_time)"
            class="va-action-card"
          >
            <div class="va-action-icon">⏰</div>
            <div class="va-action-body">
              <span class="va-entity">{{ action.entity_id }}</span>
              <span class="va-cmd">{{ action.command }}</span>
            </div>
            <span class="va-time">{{ action.typical_time }}</span>
            <small class="va-days">{{ actionDaysSummary(action) }}</small>
            <button
              v-if="action.id"
              type="button"
              class="va-remove-btn"
              :aria-label="t('zones.deleteActionAria', { entity: action.entity_id })"
              :disabled="deletingActionId === action.id"
              @click.stop="removeSimulatedAction(action)"
            >
              {{ t('zones.removeAction') }}
            </button>
          </div>
        </div>
      </div>
    </section>

    <!-- Add Simulated Action Modal -->
    <div v-if="showActionModal" class="modal-backdrop" role="dialog" aria-modal="true" aria-labelledby="action-modal-title" @click.self="showActionModal = false">
      <div class="modal-card">
        <h2 id="action-modal-title">{{ t('zones.actionModalTitle') }}</h2>
        <form @submit.prevent="saveSimulatedAction" class="modal-form">
          <div class="form-group">
            <label for="va-entity">{{ t('zones.entityId') }}</label>
            <input id="va-entity" v-model="actionForm.entity_id" required :placeholder="t('zones.entityId')" class="input" />
          </div>
          <div class="form-group">
            <label for="va-command">{{ t('zones.command') }}</label>
            <select id="va-command" v-model="actionForm.command" required class="input">
              <option value="turn_on">{{ t('zones.commandTurnOn') }}</option>
              <option value="turn_off">{{ t('zones.commandTurnOff') }}</option>
              <option value="toggle">{{ t('zones.commandToggle') }}</option>
              <option value="open">{{ t('zones.commandOpen') }}</option>
              <option value="close">{{ t('zones.commandClose') }}</option>
            </select>
            <small class="muted">{{ t('zones.safeTargetsHint') }}</small>
          </div>
          <div class="form-group">
            <label for="va-time">{{ t('zones.typicalTime') }}</label>
            <input id="va-time" v-model="actionForm.typical_time" type="time" required class="input" />
          </div>
          <div class="form-group">
            <label for="va-days">{{ t('zones.daysOfWeek') }}</label>
            <select id="va-days" v-model="actionForm.days_of_week" class="input" multiple>
              <option :value="1">{{ t('zones.weekdays.mon') }}</option>
              <option :value="2">{{ t('zones.weekdays.tue') }}</option>
              <option :value="3">{{ t('zones.weekdays.wed') }}</option>
              <option :value="4">{{ t('zones.weekdays.thu') }}</option>
              <option :value="5">{{ t('zones.weekdays.fri') }}</option>
              <option :value="6">{{ t('zones.weekdays.sat') }}</option>
              <option :value="0">{{ t('zones.weekdays.sun') }}</option>
            </select>
            <small class="muted">{{ t('zones.allDaysHelp') }}</small>
          </div>
          <div class="modal-actions">
            <button type="button" class="btn btn-secondary" @click="showActionModal = false">{{ t('zones.cancel') }}</button>
            <button type="submit" class="btn btn-primary" :disabled="savingAction">{{ t('zones.saveAction') }}</button>
          </div>
        </form>
      </div>
    </div>

    <!-- Create/Edit Zone Modal -->
    <div v-if="showModal" class="modal-backdrop" role="dialog" aria-modal="true" aria-labelledby="modal-title">
      <div class="modal-card">
        <h2 id="modal-title">{{ editingZoneId ? 'Modifica zona' : t('zones.createModalTitle') }}</h2>
        <form @submit.prevent="saveZone" class="modal-form">
          <div class="form-group">
            <label for="zone-name">{{ t('zones.zoneName') }}</label>
            <input id="zone-name" v-model="form.name" required :placeholder="t('zones.zoneNamePlaceholder')" class="input" />
          </div>

          <div class="form-row">
            <div class="form-group">
              <label for="zone-lat">{{ t('zones.latitude') }}</label>
              <input id="zone-lat" v-model.number="form.latitude" type="number" min="-90" max="90" step="any" required :placeholder="t('zones.latitudePlaceholder')" class="input" />
            </div>
            <div class="form-group">
              <label for="zone-lon">{{ t('zones.longitude') }}</label>
              <input id="zone-lon" v-model.number="form.longitude" type="number" min="-180" max="180" step="any" required :placeholder="t('zones.longitudePlaceholder')" class="input" />
            </div>
          </div>

          <div class="form-group">
            <label for="zone-radius">{{ t('zones.radiusLabel', { radius: form.radius }) }}</label>
            <input id="zone-radius" v-model.number="form.radius" type="range" min="50" max="2000" step="25" class="range" />
          </div>

          <div class="form-group checkbox-group">
            <label>
              <input type="checkbox" v-model="form.passive" />
              {{ t('zones.passiveZone') }}
            </label>
          </div>

          <div class="modal-actions">
            <button type="button" class="btn btn-secondary" @click="closeModal">{{ t('zones.cancel') }}</button>
            <button type="submit" class="btn btn-primary" :disabled="saving">{{ t('zones.saveZone') }}</button>
          </div>
        </form>
      </div>
    </div>
  </main>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { useZonesStore } from '../stores/zones'
import { apiClient } from '../api/client'
import type { VacationModeStatus, VacationSimulatedAction } from '../api/types'
import type { SpatialZone, TrackedPerson } from '../api/types'
import { downloadJsonFile } from '../utils/jsonExport'
import { importJsonRecords } from '../utils/jsonBulkImport'

const { t } = useI18n()
const store = useZonesStore()
const selectedZone = ref<SpatialZone | null>(null)
const showModal = ref(false)
const editingZoneId = ref<string | null>(null)
const saving = ref(false)
const zonesJsonInput = ref<HTMLInputElement | null>(null)
const zonesJsonBusy = ref(false)
type PersonBackupRecord = Pick<TrackedPerson, 'id' | 'name' | 'user_id' | 'device_trackers'>

const form = ref<Partial<SpatialZone>>({
  name: '',
  latitude: undefined,
  longitude: undefined,
  radius: 150,
  icon: '📍',
  passive: false,
})

// ─── Vacation Presence Simulator ───────────────────────────────────────────
const vacationStatus = ref<VacationModeStatus>({ enabled: false, jitter_minutes: 15 })
const simulatedActions = ref<VacationSimulatedAction[]>([])
const isTogglingVacation = ref(false)
const showActionModal = ref(false)
const savingAction = ref(false)
const deletingActionId = ref('')
const vacationError = ref('')
const actionForm = ref<VacationSimulatedAction>({ entity_id: '', command: 'turn_on', typical_time: '20:00', days_of_week: [] })

async function addTrackedPerson() {
  const name = window.prompt('Nome della persona da aggiungere')
  if (!name?.trim()) return
  try {
    await apiClient.post<TrackedPerson>('/api/v1/persons', {
      name: name.trim(), state: 'not_home', device_trackers: []
    })
    await store.fetchPersons()
  } catch {
    window.alert('Impossibile aggiungere la persona.')
  }
}

async function editTrackedPerson(person: TrackedPerson) {
  const name = window.prompt('Nome', person.name)
  if (name === null || !name.trim()) return
  const trackers = window.prompt('ID tracker separati da virgola', (person.device_trackers ?? []).join(', '))
  if (trackers === null) return
  try {
    await apiClient.put<TrackedPerson>(`/api/v1/persons/${encodeURIComponent(person.id)}`, {
      name: name.trim(), user_id: person.user_id,
      device_trackers: trackers.split(',').map(value => value.trim()).filter(Boolean)
    })
    await store.fetchPersons()
  } catch {
    window.alert('Impossibile aggiornare la persona.')
  }
}

async function deleteTrackedPerson(person: TrackedPerson) {
  if (!window.confirm(`Eliminare il profilo di ${person.name}?`)) return
  try {
    await apiClient.delete(`/api/v1/persons/${encodeURIComponent(person.id)}`)
    await store.fetchPersons()
  } catch {
    window.alert('Impossibile eliminare la persona.')
  }
}

function exportZonesJson() {
  downloadJsonFile('domus-zones-export.json', {
    schema: 'domus.zones.v1',
    exported_at: new Date().toISOString(),
    zones: store.zones,
    vacation_actions: simulatedActions.value,
    persons: store.persons.map(person => ({
      id: person.id, name: person.name, user_id: person.user_id,
      device_trackers: person.device_trackers ?? []
    }))
  })
}

async function importZonesJson(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  zonesJsonBusy.value = true
  try {
    const parsed = JSON.parse(await file.text()) as { zones?: unknown[]; persons?: PersonBackupRecord[]; vacation_actions?: VacationSimulatedAction[] } | unknown[]
    const records = Array.isArray(parsed) ? parsed : parsed.zones
    const result = await importJsonRecords<SpatialZone>(records, {
      existing: store.zones,
      identity: record => String(record.name ?? '').trim().toLowerCase(),
      create: record => store.createZone(record),
      update: (id, record) => store.updateZone(id, record)
    })
    let peopleResult = { created: 0, updated: 0, skipped: 0, failed: [] as Array<{index:number;error:string}> }
    if (!Array.isArray(parsed) && Array.isArray(parsed.persons)) {
      peopleResult = await importJsonRecords<PersonBackupRecord>(parsed.persons, {
        existing: store.persons.map(person => ({
          id: person.id, name: person.name, user_id: person.user_id,
          device_trackers: person.device_trackers ?? []
        })),
        identity: record => [record.name ?? '', record.user_id ?? ''].map(value => String(value).trim().toLowerCase()).join('|'),
        create: record => apiClient.post('/api/v1/persons', { ...record, state: 'not_home' }),
        update: (id, record) => apiClient.put(`/api/v1/persons/${encodeURIComponent(id)}`, record)
      })
    }
    let actionsCreated = 0
    let actionsSkipped = 0
    let actionsFailed = 0
    if (!Array.isArray(parsed) && Array.isArray(parsed.vacation_actions)) {
      const knownActions = new Set(simulatedActions.value.map(action =>
        [action.entity_id, action.command, action.typical_time, action.jitter_min ?? -1, [...(action.days_of_week ?? [])].sort().join(',')].join('|')
      ))
      for (const action of parsed.vacation_actions) {
        const key = [action.entity_id, action.command, action.typical_time, action.jitter_min ?? -1, [...(action.days_of_week ?? [])].sort().join(',')].join('|')
        if (knownActions.has(key)) { actionsSkipped += 1; continue }
        try {
          await apiClient.post('/api/v1/presence/vacation/actions', {
            entity_id: action.entity_id,
            command: action.command,
            typical_time: action.typical_time,
            time_of_day_s: action.time_of_day_s,
            jitter_min: action.jitter_min,
            days_of_week: action.days_of_week ?? []
          })
          knownActions.add(key)
          actionsCreated += 1
        } catch { actionsFailed += 1 }
      }
      await fetchVacationActions()
    }
    await Promise.all([store.fetchZones(), store.fetchPersons()])
    window.alert(`Zone: ${result.created} create, ${result.updated} aggiornate, ${result.skipped} duplicate, ${result.failed.length} errori. Persone: ${peopleResult.created} create, ${peopleResult.updated} aggiornate, ${peopleResult.skipped} duplicate, ${peopleResult.failed.length} errori. Azioni vacanza: ${actionsCreated} create, ${actionsSkipped} duplicate, ${actionsFailed} errori.`)
  } catch (error) {
    window.alert(error instanceof Error ? error.message : 'File JSON non valido.')
  } finally {
    zonesJsonBusy.value = false
    input.value = ''
  }
}

async function fetchVacationStatus() {
  try {
    const res = await apiClient.get<VacationModeStatus>('/api/v1/presence/vacation')
    if (res) vacationStatus.value = res
  } catch {
    vacationError.value = t('zones.vacationLoadFailed')
  }
}

async function fetchVacationActions() {
  try {
    const actions = await apiClient.get<VacationSimulatedAction[]>('/api/v1/presence/vacation/actions')
    simulatedActions.value = Array.isArray(actions) ? actions : []
  } catch {
    vacationError.value = t('zones.actionsLoadFailed')
  }
}

async function toggleVacationMode() {
  isTogglingVacation.value = true
  vacationError.value = ''
  try {
    const newState = !vacationStatus.value.enabled
    const res = await apiClient.post<VacationModeStatus>('/api/v1/presence/vacation', { enabled: newState })
    if (!res) throw new Error('Empty response')
    vacationStatus.value = { ...vacationStatus.value, enabled: res.enabled ?? newState }
    vacationStatus.value.jitter_minutes = res.jitter_minutes ?? vacationStatus.value.jitter_minutes
  } catch {
    vacationError.value = t('zones.vacationSaveFailed')
  } finally {
    isTogglingVacation.value = false
  }
}

function openAddActionModal() {
  actionForm.value = { entity_id: '', command: 'turn_on', typical_time: '20:00', days_of_week: [] }
  showActionModal.value = true
}

async function saveSimulatedAction() {
  if (!actionForm.value.entity_id.trim() || !actionForm.value.command.trim()) return
  savingAction.value = true
  vacationError.value = ''
  try {
    const saved = await apiClient.post<VacationSimulatedAction>('/api/v1/presence/vacation/actions', actionForm.value)
    if (!saved?.id) throw new Error('The server did not return the saved routine')
    simulatedActions.value = [...simulatedActions.value.filter(item => item.id !== saved.id), saved]
      .sort((a, b) => a.typical_time.localeCompare(b.typical_time) || (a.id || '').localeCompare(b.id || ''))
    showActionModal.value = false
  } catch {
    vacationError.value = t('zones.actionSaveFailed')
  } finally {
    savingAction.value = false
  }
}

function actionDaysSummary(action: VacationSimulatedAction): string {
  const days = action.days_of_week || []
  if (days.length === 0) return t('zones.everyDay')
  const keys = ['sun', 'mon', 'tue', 'wed', 'thu', 'fri', 'sat'] as const
  return [...days]
    .sort((a, b) => a - b)
    .map(day => keys[day] ? t(`zones.weekdays.${keys[day]}`) : '')
    .filter(Boolean)
    .join(' · ')
}

async function removeSimulatedAction(action: VacationSimulatedAction) {
  if (!action.id || deletingActionId.value) return
  if (!window.confirm(t('zones.confirmDeleteAction'))) return
  deletingActionId.value = action.id
  vacationError.value = ''
  try {
    await apiClient.delete<void>(`/api/v1/presence/vacation/actions/${encodeURIComponent(action.id)}`)
    simulatedActions.value = simulatedActions.value.filter(item => item.id !== action.id)
  } catch {
    vacationError.value = t('zones.actionDeleteFailed')
  } finally {
    deletingActionId.value = ''
  }
}
// ────────────────────────────────────────────────────────────────────────────

onMounted(async () => {
  await store.fetchZones()
  await store.fetchPersons()
  await Promise.all([fetchVacationStatus(), fetchVacationActions()])
  if (store.zones.length > 0) {
    selectedZone.value = store.zones[0]
  }
})

function selectZone(zone: SpatialZone) {
  selectedZone.value = zone
}

function openCreateModal() {
  editingZoneId.value = null
  form.value = {
    name: '',
    latitude: undefined,
    longitude: undefined,
    radius: 150,
    icon: '📍',
    passive: false,
  }
  showModal.value = true
}

function openEditModal(zone: SpatialZone) {
  editingZoneId.value = zone.id
  form.value = { ...zone }
  showModal.value = true
}

function closeModal() {
  showModal.value = false
}

async function saveZone() {
  const latitude = form.value.latitude
  const longitude = form.value.longitude
  if (typeof latitude !== 'number' || !Number.isFinite(latitude) || latitude < -90 || latitude > 90 ||
      typeof longitude !== 'number' || !Number.isFinite(longitude) || longitude < -180 || longitude > 180) {
    window.alert(t('zones.invalidCoordinates'))
    return
  }
  saving.value = true
  try {
    if (editingZoneId.value) await store.updateZone(editingZoneId.value, form.value)
    else await store.createZone(form.value)
    closeModal()
    editingZoneId.value = null
  } finally {
    saving.value = false
  }
}

async function handleDelete(id: string) {
  if (confirm(t('zones.confirmDelete'))) {
    await store.deleteZone(id)
  }
}

function getZoneX(index: number): number {
  const positions = [300, 160, 440, 200, 400]
  return positions[index % positions.length]
}

function getZoneY(index: number): number {
  const positions = [200, 120, 280, 280, 120]
  return positions[index % positions.length]
}
</script>

<style scoped>
.zones-view {
  display: flex;
  flex-direction: column;
  gap: var(--space-6, 1.5rem);
  padding: var(--space-6, 1.5rem);
  max-width: 1200px;
  margin: 0 auto;
}

.view-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
}

h1 {
  font-size: 1.75rem;
  font-weight: 700;
  color: var(--text-primary, #ffffff);
  margin: 0;
}

.subtitle {
  color: var(--text-secondary, #94a3b8);
  margin-top: 0.25rem;
  font-size: 0.95rem;
}

.map-card {
  background: var(--surface-card, rgba(30, 41, 59, 0.7));
  border: 1px solid var(--border-subtle, rgba(255, 255, 255, 0.08));
  border-radius: var(--radius-lg, 12px);
  padding: 1.25rem;
  backdrop-filter: blur(12px);
}

.map-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 1rem;
}

.map-header h2 {
  font-size: 1.15rem;
  color: var(--text-primary, #ffffff);
  margin: 0;
}

.active-count {
  font-size: 0.85rem;
  color: var(--primary, #38bdf8);
  background: rgba(56, 189, 248, 0.1);
  padding: 0.2rem 0.6rem;
  border-radius: var(--radius-full, 9999px);
}

.svg-map-wrapper {
  width: 100%;
  height: 280px;
  background: #090d16;
  border-radius: var(--radius-md, 8px);
  overflow: hidden;
  display: flex;
  justify-content: center;
  align-items: center;
  border: 1px solid rgba(255, 255, 255, 0.05);
}

.radar-svg {
  width: 100%;
  height: 100%;
}

.zone-circle {
  fill: rgba(56, 189, 248, 0.25);
  stroke: #38bdf8;
  stroke-width: 2;
  cursor: pointer;
  transition: all 0.2s ease;
}

.zone-circle:hover,
.zone-circle.active {
  fill: rgba(56, 189, 248, 0.5);
  stroke-width: 3;
  filter: drop-shadow(0 0 8px rgba(56, 189, 248, 0.8));
}

.zone-circle.passive {
  fill: rgba(148, 163, 184, 0.2);
  stroke: #94a3b8;
}

.zone-label {
  fill: #ffffff;
  font-size: 12px;
  font-weight: 600;
  pointer-events: none;
}

.content-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 1.5rem;
}

@media (max-width: 768px) {
  .content-grid {
    grid-template-columns: 1fr;
  }
}

.zones-cards,
.persons-list {
  display: flex;
  flex-direction: column;
  gap: 0.75rem;
}

.zone-card,
.person-card {
  background: var(--surface-card, rgba(30, 41, 59, 0.6));
  border: 1px solid var(--border-subtle, rgba(255, 255, 255, 0.08));
  border-radius: var(--radius-md, 10px);
  padding: 1rem;
  backdrop-filter: blur(8px);
  cursor: pointer;
  transition: all 0.15s ease;
}

.zone-card:hover,
.zone-card.selected {
  border-color: var(--primary, #38bdf8);
}

.zone-card-top {
  display: flex;
  align-items: center;
  gap: 0.75rem;
}

.zone-icon {
  font-size: 1.5rem;
}

.zone-info h3 {
  margin: 0;
  font-size: 1rem;
  color: var(--text-primary, #ffffff);
}

.zone-coords {
  font-size: 0.8rem;
  color: var(--text-secondary, #94a3b8);
}

.tag-passive {
  margin-left: auto;
  font-size: 0.75rem;
  padding: 0.15rem 0.4rem;
  border-radius: 4px;
  background: rgba(148, 163, 184, 0.15);
  color: #94a3b8;
}

.zone-card-details {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-top: 0.75rem;
  padding-top: 0.5rem;
  border-top: 1px solid rgba(255, 255, 255, 0.05);
  font-size: 0.85rem;
  color: var(--text-secondary, #cbd5e1);
}

.btn-icon-danger {
  background: transparent;
  border: none;
  cursor: pointer;
  padding: 0.25rem 0.5rem;
  border-radius: 4px;
}

.btn-icon-danger:hover {
  background: rgba(239, 68, 68, 0.15);
}

.person-card {
  display: flex;
  align-items: center;
  gap: 1rem;
}

.person-avatar {
  font-size: 1.75rem;
}

.person-meta h3 {
  margin: 0;
  font-size: 1rem;
  color: var(--text-primary, #ffffff);
}

.person-state {
  display: inline-block;
  font-size: 0.75rem;
  font-weight: 600;
  padding: 0.1rem 0.4rem;
  border-radius: 4px;
  background: rgba(34, 197, 94, 0.15);
  color: #4ade80;
}

.person-trackers {
  margin-left: auto;
  display: flex;
  flex-direction: column;
  gap: 0.25rem;
}

.tracker-badge {
  font-size: 0.75rem;
  background: rgba(255, 255, 255, 0.06);
  padding: 0.15rem 0.5rem;
  border-radius: 4px;
  color: var(--text-secondary, #cbd5e1);
}

.modal-backdrop {
  position: fixed;
  inset: 0;
  background: rgba(0, 0, 0, 0.7);
  display: flex;
  justify-content: center;
  align-items: center;
  z-index: 1000;
}

.modal-card {
  background: #1e293b;
  border: 1px solid rgba(255, 255, 255, 0.1);
  border-radius: 12px;
  padding: 1.5rem;
  width: 90%;
  max-width: 480px;
}

.modal-form {
  display: flex;
  flex-direction: column;
  gap: 1rem;
  margin-top: 1rem;
}

.form-group {
  display: flex;
  flex-direction: column;
  gap: 0.35rem;
}

.form-row {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 0.75rem;
}

.input,
.range {
  padding: 0.5rem;
  border-radius: 6px;
  border: 1px solid var(--border-color);
  background: var(--bg-surface);
  color: var(--text-main);
}

.checkbox-group {
  flex-direction: row;
  align-items: center;
}

.modal-actions {
  display: flex;
  justify-content: flex-end;
  gap: 0.75rem;
  margin-top: 1rem;
}

.btn {
  padding: 0.5rem 1rem;
  border-radius: 6px;
  cursor: pointer;
  font-weight: 600;
  min-height: 44px;
}

.btn-primary {
  background: var(--primary, #38bdf8);
  color: #0f172a;
  border: none;
}

.btn-secondary {
  background: var(--bg-surface-hover);
  color: var(--text-main);
  border: 1px solid var(--border-color);
}

/* ─── Vacation Presence Simulator ─── */
.vacation-section {
  background: var(--surface-card, rgba(30, 41, 59, 0.7));
  border: 1px solid var(--border-color);
  border-radius: 1rem;
  padding: 1.5rem;
  display: flex;
  flex-direction: column;
  gap: 1.25rem;
  backdrop-filter: blur(12px);
}

.vacation-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 1rem;
  flex-wrap: wrap;
}

.vacation-title-box {
  display: flex;
  align-items: flex-start;
  gap: 1rem;
  flex: 1;
}

.vacation-icon-badge {
  font-size: 2rem;
  flex-shrink: 0;
  margin-top: 0.1rem;
}

.vacation-title {
  font-size: 1.05rem;
  font-weight: 700;
  color: var(--text-main);
  margin: 0 0 0.25rem;
}

.vacation-desc {
  font-size: 0.8rem;
  color: var(--text-muted);
  margin: 0;
  line-height: 1.45;
}

.vacation-toggle-area {
  display: flex;
  align-items: center;
  gap: 0.75rem;
  flex-shrink: 0;
}

.toggle-label {
  font-size: 0.85rem;
  font-weight: 600;
  color: var(--text-muted);
  min-width: 56px;
  text-align: right;
}

.vacation-toggle {
  width: 52px;
  height: 28px;
  border-radius: 14px;
  background: rgba(148, 163, 184, 0.25);
  border: 1px solid rgba(148, 163, 184, 0.3);
  position: relative;
  cursor: pointer;
  transition: background 0.25s ease, border-color 0.25s ease;
  padding: 0;
}

.vacation-toggle.enabled {
  background: rgba(16, 185, 129, 0.4);
  border-color: #10b981;
}

.vacation-toggle:disabled {
  opacity: 0.55;
  cursor: not-allowed;
}

.vacation-toggle-thumb {
  position: absolute;
  top: 3px;
  left: 3px;
  width: 20px;
  height: 20px;
  border-radius: 50%;
  background: #ffffff;
  transition: transform 0.25s ease;
  display: block;
}

.vacation-toggle.enabled .vacation-toggle-thumb {
  transform: translateX(24px);
}

/* Status Banner */
.vacation-error {
  margin: 0.75rem 0 0;
  padding: 0.75rem 1rem;
  border: 1px solid var(--color-danger-border, rgba(239, 68, 68, 0.35));
  border-radius: var(--radius-md, 8px);
  color: var(--color-danger, #ef4444);
  background: var(--surface-danger, rgba(239, 68, 68, 0.08));
  font-size: 0.875rem;
}

.va-days {
  grid-column: 2 / -1;
  color: var(--text-muted);
  font-size: 0.72rem;
}
.va-remove-btn {
  border: 1px solid var(--border-subtle, rgba(148, 163, 184, 0.25));
  border-radius: var(--radius-sm, 6px);
  padding: 0.35rem 0.6rem;
  color: var(--text-secondary, #94a3b8);
  background: transparent;
  cursor: pointer;
  font: inherit;
  font-size: 0.75rem;
}

.va-remove-btn:hover:not(:disabled) {
  color: var(--color-danger, #ef4444);
  border-color: var(--color-danger, #ef4444);
}

.va-remove-btn:disabled {
  opacity: 0.55;
  cursor: not-allowed;
}

.vacation-status-banner {
  display: flex;
  align-items: center;
  gap: 0.75rem;
  padding: 0.75rem 1rem;
  border-radius: 0.6rem;
  font-size: 0.85rem;
}

.banner-active {
  background: rgba(16, 185, 129, 0.1);
  border: 1px solid rgba(16, 185, 129, 0.25);
  color: #a7f3d0;
}

.banner-inactive {
  background: rgba(148, 163, 184, 0.08);
  border: 1px solid rgba(148, 163, 184, 0.15);
  color: var(--text-muted);
}

.status-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: currentColor;
  flex-shrink: 0;
  opacity: 0.8;
}

.banner-active .status-dot {
  box-shadow: 0 0 6px #10b981;
  animation: pulseDot 2s infinite;
}

@keyframes pulseDot {
  0%, 100% { opacity: 0.5; }
  50% { opacity: 1; }
}

/* Actions */
.vacation-actions-wrap {
  display: flex;
  flex-direction: column;
  gap: 0.75rem;
}

.va-header-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
}

.va-title {
  font-size: 0.9rem;
  font-weight: 700;
  color: var(--text-main);
  margin: 0;
}

.va-add-btn {
  font-size: 0.8rem;
  font-weight: 700;
  padding: 0.35rem 0.75rem;
  border-radius: 0.5rem;
  background: rgba(56, 189, 248, 0.12);
  color: #38bdf8;
  border: 1px solid rgba(56, 189, 248, 0.25);
  cursor: pointer;
  transition: background 0.2s;
  min-height: 32px;
}

.va-add-btn:hover {
  background: rgba(56, 189, 248, 0.22);
}

.va-empty {
  font-size: 0.8rem;
  color: var(--text-muted);
  padding: 1rem;
  background: rgba(148, 163, 184, 0.05);
  border-radius: 0.5rem;
  border: 1px dashed rgba(148, 163, 184, 0.15);
  text-align: center;
}

.va-actions-grid {
  display: flex;
  flex-direction: column;
  gap: 0.5rem;
}

.va-action-card {
  display: flex;
  align-items: center;
  gap: 0.75rem;
  padding: 0.7rem 1rem;
  border-radius: 0.6rem;
  background: rgba(15, 23, 42, 0.5);
  border: 1px solid var(--border-color);
}

.va-action-icon {
  font-size: 1.1rem;
  flex-shrink: 0;
}

.va-action-body {
  display: flex;
  flex-direction: column;
  flex: 1;
}

.va-entity {
  font-size: 0.82rem;
  font-weight: 700;
  color: var(--text-main);
  font-family: var(--font-mono, monospace);
}

.va-cmd {
  font-size: 0.75rem;
  color: var(--text-muted);
}

.va-time {
  font-size: 0.8rem;
  font-weight: 700;
  color: #38bdf8;
  font-family: var(--font-mono, monospace);
  background: rgba(56, 189, 248, 0.1);
  padding: 0.15rem 0.45rem;
  border-radius: 0.35rem;
}
</style>
