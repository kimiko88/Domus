<script setup lang="ts">
import { computed, ref, watch, toRef } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Automation, Entity } from '../../api/types'
import { apiClient } from '../../api/client'
import BaseButton from '../ui/BaseButton.vue'
import { useModalA11y } from '../../composables/useModalA11y'
import { X, Zap, AlertCircle, CheckCircle, Code2, Sparkles, Plus, Trash2 } from '@lucide/vue'

interface Props {
  isOpen: boolean
  automation?: Automation | null
  openClimateBuilder?: boolean
  initialClimateTarget?: string
}

const props = withDefaults(defineProps<Props>(), {
  isOpen: false,
  automation: null,
  openClimateBuilder: false,
  initialClimateTarget: ''
})

const emit = defineEmits<{
  (e: 'save', data: Partial<Automation>): void
  (e: 'close'): void
}>()

const modalContainerRef = ref<HTMLElement | null>(null)
useModalA11y({
  isOpen: toRef(props, 'isOpen'),
  modalRef: modalContainerRef,
  onClose: () => emit('close')
})

const { t } = useI18n()
const name = ref('')
const description = ref('')
const executionMode = ref<'single' | 'restart' | 'queued' | 'parallel'>('single')
const cooldownSeconds = ref(0)
const dslJson = ref('')
const validationError = ref<string | null>(null)
const jsonValid = ref(true)


type SimpleTriggerPlatform = 'state' | 'numeric_state' | 'time' | 'event' | 'sun' | 'geofence'
type SimpleConditionType = 'state' | 'numeric_state' | 'time'

const supportedSimpleTriggers = new Set<SimpleTriggerPlatform>([
  'state', 'numeric_state', 'time', 'event', 'sun', 'geofence'
])
const supportedSimpleConditions = new Set<SimpleConditionType>([
  'state', 'numeric_state', 'time'
])

function parseEditableRule(): Record<string, any> | null {
  try {
    const parsed = JSON.parse(dslJson.value)
    return parsed && typeof parsed === 'object' && !Array.isArray(parsed) ? parsed : null
  } catch {
    return null
  }
}

function parseEditableTriggers(): Record<string, any> | null {
  const parsed = parseEditableRule()
  if (!parsed || !Array.isArray(parsed.triggers) ||
    !parsed.triggers.every((trigger: any) => trigger && typeof trigger === 'object' &&
      !Array.isArray(trigger) && supportedSimpleTriggers.has(trigger.platform))) {
    return null
  }
  return parsed
}

type ConditionGroupType = 'and' | 'or' | 'not'

interface EditableConditionSet {
  rule: Record<string, any>
  groupType: ConditionGroupType
  conditions: any[]
}

function parseEditableConditions(): EditableConditionSet | null {
  const rule = parseEditableRule()
  const rawConditions = rule?.conditions ?? []
  if (!rule || !Array.isArray(rawConditions)) return null

  if (rawConditions.length === 1) {
    const group = rawConditions[0]
    if (group && typeof group === 'object' && !Array.isArray(group) &&
      ['and', 'or', 'not'].includes(group.condition) &&
      Array.isArray(group.conditions) &&
      group.conditions.every((condition: any) => condition && typeof condition === 'object' &&
        !Array.isArray(condition) && supportedSimpleConditions.has(condition.condition))) {
      return {
        rule,
        groupType: group.condition as ConditionGroupType,
        conditions: group.conditions
      }
    }
  }

  if (!rawConditions.every((condition: any) => condition && typeof condition === 'object' &&
    !Array.isArray(condition) && supportedSimpleConditions.has(condition.condition))) {
    return null
  }

  // A flat top-level condition list is evaluated as AND by the automation engine.
  return { rule, groupType: 'and', conditions: rawConditions }
}

function writeEditedConditions(editable: EditableConditionSet, groupType = editable.groupType) {
  editable.rule.conditions = groupType === 'and'
    ? editable.conditions
    : [{ condition: groupType, conditions: editable.conditions }]
  writeEditedRule(editable.rule)
}

const simpleTriggers = computed<any[] | null>(() =>
  parseEditableTriggers()?.triggers ?? null
)
const simpleConditions = computed<any[] | null>(() =>
  parseEditableConditions()?.conditions ?? null
)
const conditionGroupType = computed<ConditionGroupType>(() =>
  parseEditableConditions()?.groupType ?? 'and'
)

const triggerPlatforms = computed<{ value: SimpleTriggerPlatform; label: string }[]>(() => [
  { value: 'state', label: t('automations.editor.triggerPlatforms.state') },
  { value: 'numeric_state', label: t('automations.editor.triggerPlatforms.numericState') },
  { value: 'time', label: t('automations.editor.triggerPlatforms.time') },
  { value: 'event', label: t('automations.editor.triggerPlatforms.event') },
  { value: 'sun', label: t('automations.editor.triggerPlatforms.sun') },
  { value: 'geofence', label: t('automations.editor.triggerPlatforms.geofence') }
])

const conditionTypes = computed<{ value: SimpleConditionType; label: string }[]>(() => [
  { value: 'state', label: t('automations.editor.conditionTypes.state') },
  { value: 'numeric_state', label: t('automations.editor.conditionTypes.numericState') },
  { value: 'time', label: t('automations.editor.conditionTypes.time') }
])

function writeEditedRule(parsed: Record<string, any>) {
  dslJson.value = JSON.stringify(parsed, null, 2)
  jsonValid.value = true
  validationError.value = null
}

function defaultTrigger(platform: SimpleTriggerPlatform, id?: string): Record<string, any> {
  const identity = id ? { id } : {}
  switch (platform) {
    case 'state':
      return { ...identity, platform, entity_key: '', to: 'on' }
    case 'numeric_state':
      return { ...identity, platform, entity_key: '', above: 20 }
    case 'time':
      return { ...identity, platform, at: '07:00:00', days: [] }
    case 'event':
      return { ...identity, platform, event_type: '' }
    case 'sun':
      return { ...identity, platform, event_type: 'sunrise' }
    case 'geofence':
      return { ...identity, platform, event_type: 'enter_home' }
  }
}

function defaultCondition(condition: SimpleConditionType): Record<string, any> {
  switch (condition) {
    case 'state':
      return { condition, entity_key: '', state: 'on' }
    case 'numeric_state':
      return { condition, entity_key: '', above: 20 }
    case 'time':
      return { condition, after: '22:00:00', before: '06:00:00' }
  }
}

function replaceTriggerPlatform(index: number, platform: SimpleTriggerPlatform) {
  const parsed = parseEditableTriggers()
  const current = parsed?.triggers[index]
  if (!parsed || !current) return
  const known = new Set(['id', 'platform', 'entity_key', 'attribute', 'from', 'to', 'above', 'below', 'at', 'days', 'event_type', 'for_seconds'])
  const extra = Object.fromEntries(Object.entries(current).filter(([key]) => !known.has(key)))
  parsed.triggers[index] = { ...extra, ...defaultTrigger(platform, current.id) }
  writeEditedRule(parsed)
}

function replaceConditionType(index: number, condition: SimpleConditionType) {
  const editable = parseEditableConditions()
  const current = editable?.conditions[index]
  if (!editable || !current) return
  const known = new Set(['condition', 'entity_key', 'attribute', 'state', 'above', 'below', 'after', 'before'])
  const extra = Object.fromEntries(Object.entries(current).filter(([key]) => !known.has(key)))
  editable.conditions[index] = { ...extra, ...defaultCondition(condition) }
  writeEditedConditions(editable)
}

function replaceTriggerPlatformFromEvent(index: number, event: Event) {
  const platform = (event.target as HTMLSelectElement).value as SimpleTriggerPlatform
  if (supportedSimpleTriggers.has(platform)) replaceTriggerPlatform(index, platform)
}

function replaceConditionTypeFromEvent(index: number, event: Event) {
  const condition = (event.target as HTMLSelectElement).value as SimpleConditionType
  if (supportedSimpleConditions.has(condition)) replaceConditionType(index, condition)
}

function toggleTriggerDayFromEvent(index: number, day: number, event: Event) {
  const input = event.target as HTMLInputElement
  if (!toggleTriggerDay(index, day, input.checked)) input.checked = true
}

function updateSimpleTrigger(index: number, field: string, event: Event) {
  const parsed = parseEditableTriggers()
  const current = parsed?.triggers[index]
  if (!parsed || !current) return
  const raw = (event.target as HTMLInputElement | HTMLSelectElement).value
  const numericFields = new Set(['above', 'below', 'for_seconds'])
  if (numericFields.has(field)) {
    if (raw.trim() === '') delete current[field]
    else current[field] = Number(raw)
  } else {
    current[field] = raw
  }
  writeEditedRule(parsed)
}

function updateSimpleCondition(index: number, field: string, event: Event) {
  const editable = parseEditableConditions()
  const current = editable?.conditions[index]
  if (!editable || !current) return
  const raw = (event.target as HTMLInputElement | HTMLSelectElement).value
  if (field === 'above' || field === 'below') {
    if (raw.trim() === '') delete current[field]
    else current[field] = Number(raw)
  } else {
    current[field] = raw
  }
  writeEditedConditions(editable)
}

function updateConditionGroupFromEvent(event: Event) {
  const editable = parseEditableConditions()
  const groupType = (event.target as HTMLSelectElement).value as ConditionGroupType
  if (!editable || !['and', 'or', 'not'].includes(groupType)) return
  if (groupType === 'not' && editable.conditions.length > 1) return
  writeEditedConditions(editable, groupType)
}

function addSimpleTrigger() {
  const parsed = parseEditableTriggers()
  if (!parsed || parsed.triggers.length >= 64) return
  const used = new Set(parsed.triggers.map((trigger: any) => String(trigger.id || '')))
  let suffix = parsed.triggers.length + 1
  let id = `trigger_${suffix}`
  while (used.has(id)) id = `trigger_${++suffix}`
  parsed.triggers.push(defaultTrigger('state', id))
  writeEditedRule(parsed)
}

function triggerIsReferenced(id?: string): boolean {
  if (!id) return false
  const parsed = parseEditableRule()
  if (!parsed) return false
  const containsReference = (value: any): boolean => {
    if (!value || typeof value !== 'object') return false
    if (!Array.isArray(value) && value.condition === 'trigger' && value.trigger_id === id) return true
    return Object.values(value).some(item => containsReference(item))
  }
  return containsReference(parsed.conditions) || containsReference(parsed.actions)
}

function removeSimpleTrigger(index: number) {
  const parsed = parseEditableTriggers()
  const trigger = parsed?.triggers[index]
  if (!parsed || !trigger || triggerIsReferenced(trigger.id)) return
  parsed.triggers.splice(index, 1)
  writeEditedRule(parsed)
}

function toggleTriggerDay(index: number, day: number, checked: boolean): boolean {
  const parsed = parseEditableTriggers()
  const trigger = parsed?.triggers[index]
  if (!parsed || !trigger || trigger.platform !== 'time') return false
  const days = new Set<number>(Array.isArray(trigger.days) && trigger.days.length
    ? trigger.days
    : [1, 2, 3, 4, 5, 6, 7])
  if (checked) days.add(day)
  else {
    if (days.size <= 1) return false
    days.delete(day)
  }
  trigger.days = days.size === 7 ? [] : [...days].sort((a, b) => a - b)
  writeEditedRule(parsed)
  return true
}

function addSimpleCondition() {
  const editable = parseEditableConditions()
  if (!editable || editable.conditions.length >= 256 ||
    (editable.groupType === 'not' && editable.conditions.length >= 1)) return
  editable.conditions.push(defaultCondition('state'))
  writeEditedConditions(editable)
}

function removeSimpleCondition(index: number) {
  const editable = parseEditableConditions()
  if (!editable || index < 0 || index >= editable.conditions.length) return
  editable.conditions.splice(index, 1)
  writeEditedConditions(editable)
}

function validClockValue(value: unknown): boolean {
  return typeof value === 'string' &&
    /^(?:[01]\d|2[0-3]):[0-5]\d(?::[0-5]\d)?$/.test(value)
}

function validateGuidedTriggers(parsed: Record<string, any>): boolean {
  if (!Array.isArray(parsed.triggers)) return false
  if (!parsed.triggers.every((trigger: any) => supportedSimpleTriggers.has(trigger?.platform))) return true
  const ids = new Set<string>()
  for (const trigger of parsed.triggers) {
    if (trigger.id) {
      if (ids.has(trigger.id)) {
        validationError.value = t('automations.editor.errors.duplicateTriggerId')
        return false
      }
      ids.add(trigger.id)
    }
    if (trigger.platform === 'state' && !String(trigger.entity_key || '').trim()) {
      validationError.value = t('automations.editor.errors.triggerIncomplete')
      return false
    }
    if (trigger.platform === 'numeric_state') {
      const hasAbove = trigger.above !== undefined && Number.isFinite(trigger.above)
      const hasBelow = trigger.below !== undefined && Number.isFinite(trigger.below)
      if (!String(trigger.entity_key || '').trim() || (!hasAbove && !hasBelow) ||
        (hasAbove && hasBelow && trigger.above >= trigger.below)) {
        validationError.value = t('automations.editor.errors.triggerIncomplete')
        return false
      }
    }
    if (trigger.platform === 'time') {
      const days = trigger.days ?? []
      if (!validClockValue(trigger.at) || !Array.isArray(days) ||
        days.some((day: any) => !Number.isInteger(day) || day < 1 || day > 7) ||
        new Set(days).size !== days.length) {
        validationError.value = t('automations.editor.errors.triggerIncomplete')
        return false
      }
    }
    if (trigger.platform === 'event' && !String(trigger.event_type || '').trim()) {
      validationError.value = t('automations.editor.errors.triggerIncomplete')
      return false
    }
    if (trigger.platform === 'sun' && !['sunrise', 'sunset'].includes(trigger.event_type)) {
      validationError.value = t('automations.editor.errors.triggerIncomplete')
      return false
    }
    if (trigger.platform === 'geofence' && !['enter_home', 'leave_home'].includes(trigger.event_type)) {
      validationError.value = t('automations.editor.errors.triggerIncomplete')
      return false
    }
    if (trigger.for_seconds !== undefined &&
      (!Number.isInteger(trigger.for_seconds) || trigger.for_seconds < 0 || trigger.for_seconds > 86400 ||
        (trigger.for_seconds > 0 && !['state', 'numeric_state'].includes(trigger.platform)))) {
      validationError.value = t('automations.editor.errors.triggerIncomplete')
      return false
    }
  }
  return true
}

function validateGuidedConditions(parsed: Record<string, any>): boolean {
  let conditions = parsed.conditions ?? []
  if (!Array.isArray(conditions)) return true

  if (conditions.length === 1 && conditions[0] && typeof conditions[0] === 'object' &&
    ['and', 'or', 'not'].includes(conditions[0].condition)) {
    const group = conditions[0]
    if (!Array.isArray(group.conditions)) return true
    if (group.conditions.length === 0 || (group.condition === 'not' && group.conditions.length !== 1)) {
      validationError.value = t('automations.editor.errors.conditionGroupIncomplete')
      return false
    }
    conditions = group.conditions
  }

  if (!conditions.every((condition: any) => supportedSimpleConditions.has(condition?.condition))) return true
  for (const condition of conditions) {
    if (condition.condition === 'state' &&
      (!String(condition.entity_key || '').trim() || !String(condition.state || '').trim())) {
      validationError.value = t('automations.editor.errors.conditionIncomplete')
      return false
    }
    if (condition.condition === 'numeric_state') {
      const hasAbove = condition.above !== undefined && Number.isFinite(condition.above)
      const hasBelow = condition.below !== undefined && Number.isFinite(condition.below)
      if (!String(condition.entity_key || '').trim() || (!hasAbove && !hasBelow) ||
        (hasAbove && hasBelow && condition.above >= condition.below)) {
        validationError.value = t('automations.editor.errors.conditionIncomplete')
        return false
      }
    }
    if (condition.condition === 'time') {
      const hasAfter = typeof condition.after === 'string' && condition.after.trim() !== ''
      const hasBefore = typeof condition.before === 'string' && condition.before.trim() !== ''
      if ((!hasAfter && !hasBefore) ||
        (hasAfter && !validClockValue(condition.after)) ||
        (hasBefore && !validClockValue(condition.before))) {
        validationError.value = t('automations.editor.errors.conditionIncomplete')
        return false
      }
    }
  }
  return true
}

interface EditableServiceAction {
  type: 'service'
  service?: string
  target_entity_key?: string
  [key: string]: any
}

function parseEditableServiceActions(): Record<string, any> | null {
  try {
    const parsed = JSON.parse(dslJson.value)
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed) ||
      !Array.isArray(parsed.actions) ||
      !parsed.actions.every((action: any) => action && typeof action === 'object' &&
        !Array.isArray(action) && action.type === 'service')) {
      return null
    }
    return parsed
  } catch {
    return null
  }
}

const simpleServiceActions = computed<EditableServiceAction[] | null>(() =>
  parseEditableServiceActions()?.actions ?? null
)

function updateServiceAction(index: number, field: 'service' | 'target_entity_key', event: Event) {
  const parsed = parseEditableServiceActions()
  const current = parsed?.actions[index]
  if (!parsed || !current) return
  parsed.actions[index] = {
    ...current,
    [field]: (event.target as HTMLInputElement | HTMLSelectElement).value
  }
  dslJson.value = JSON.stringify(parsed, null, 2)
  jsonValid.value = true
  validationError.value = null
}

function addServiceAction() {
  const parsed = parseEditableServiceActions()
  if (!parsed || parsed.actions.length >= 100) return
  parsed.actions.push({ type: 'service', service: 'turn_on', target_entity_key: '' })
  dslJson.value = JSON.stringify(parsed, null, 2)
  jsonValid.value = true
  validationError.value = null
}

function removeServiceAction(index: number) {
  const parsed = parseEditableServiceActions()
  if (!parsed || index < 0 || index >= parsed.actions.length) return
  parsed.actions.splice(index, 1)
  dslJson.value = JSON.stringify(parsed, null, 2)
  jsonValid.value = true
  validationError.value = null
}

// Guided weekly thermostat program: at each configured time, read the latest
// temperature reported by a sensor and choose a setpoint for the thermostat.
interface ClimateScheduleSlot {
  id: string
  time: string
  days: number[]
  threshold: number
  coldSetpoint: number
  warmSetpoint: number
}

const climateWeekdays = computed(() => [
  { value: 1, label: t('schedules.view.monday') },
  { value: 2, label: t('schedules.view.tuesday') },
  { value: 3, label: t('schedules.view.wednesday') },
  { value: 4, label: t('schedules.view.thursday') },
  { value: 5, label: t('schedules.view.friday') },
  { value: 6, label: t('schedules.view.saturday') },
  { value: 7, label: t('schedules.view.sunday') }
])

const climateBuilderOpen = ref(false)
const climateEntities = ref<Entity[]>([])
const climateEntitiesLoading = ref(false)
const climateEntitiesError = ref('')
const climateSensorKey = ref('')
const climateSensorAttribute = ref('')
const climateTargetKey = ref('')
const profileOverrideDuration = ref(0)
const climateTimeSlots = ref<ClimateScheduleSlot[]>([
  { id: 'slot-1', time: '07:00', days: [1, 2, 3, 4, 5, 6, 7], threshold: 19, coldSetpoint: 21, warmSetpoint: 18 }
])
let nextClimateSlotNumber = 2

function entityKey(entity: Entity): string {
  if (entity.entity_key) return entity.entity_key
  return entity.id.startsWith(entity.domain + '.') ? entity.id : ''
}

const temperatureSources = computed(() => climateEntities.value.filter(entity => {
  const attributes = entity.attributes || {}
  const deviceClass = String(attributes.device_class || '').toLowerCase()
  const unit = String(attributes.unit_of_measurement || '').toLowerCase()
  const hasTemperatureUnit = ['°c', 'c', 'celsius'].includes(unit)
  const isFahrenheit = ['°f', 'f', 'fahrenheit'].includes(unit)
  const hasTemperatureAttribute =
    typeof attributes.current_temperature === 'number' ||
    typeof attributes.temperature === 'number'

  if (entity.domain === 'climate') return typeof attributes.current_temperature === 'number'
  return entity.domain === 'sensor' && !isFahrenheit &&
    (deviceClass === 'temperature' || hasTemperatureUnit || hasTemperatureAttribute)
}))
const climateTargets = computed(() => climateEntities.value.filter(entity => entity.domain === 'climate'))

async function loadClimateEntities() {
  if (climateEntities.value.length || climateEntitiesLoading.value) return
  climateEntitiesLoading.value = true
  climateEntitiesError.value = ''
  try {
    climateEntities.value = await apiClient.get<Entity[]>('/api/v1/entities')
    if (!climateSensorKey.value) {
      const firstSource = temperatureSources.value[0]
      if (firstSource) climateSensorKey.value = entityKey(firstSource)
    }
    const requestedTarget = climateTargets.value.find(entity => entityKey(entity) === props.initialClimateTarget)
    const initialTarget = requestedTarget ?? climateTargets.value[0]
    if (!climateTargetKey.value && initialTarget) {
      climateTargetKey.value = entityKey(initialTarget)
    }
  } catch (err: any) {
    climateEntitiesError.value = t('automations.editor.errors.entitiesLoad')
  } finally {
    climateEntitiesLoading.value = false
  }
}

async function toggleClimateBuilder() {
  climateBuilderOpen.value = !climateBuilderOpen.value
  if (climateBuilderOpen.value) await loadClimateEntities()
}

watch(() => [props.isOpen, props.openClimateBuilder] as const, ([isOpen, openBuilder]) => {
  if (isOpen && openBuilder) {
    climateBuilderOpen.value = true
    void loadClimateEntities()
  }
}, { immediate: true })

watch(climateSensorKey, key => {
  const source = temperatureSources.value.find(entity => entityKey(entity) === key)
  climateSensorAttribute.value = source?.domain === 'climate' ? 'current_temperature' : ''
})

function addClimateTimeSlot() {
  const usedTimes = new Set(climateTimeSlots.value.map(slot => slot.time))
  const suggestedTime = ['12:00', '18:00', '22:00', '06:00', '09:00', '15:00']
    .find(time => !usedTimes.has(time)) || ''
  const lastSlot = climateTimeSlots.value[climateTimeSlots.value.length - 1]
  climateTimeSlots.value.push({
    id: `slot-${nextClimateSlotNumber++}`,
    time: suggestedTime,
    days: [...(lastSlot?.days ?? [1, 2, 3, 4, 5, 6, 7])],
    threshold: lastSlot?.threshold ?? 19,
    coldSetpoint: lastSlot?.coldSetpoint ?? 21,
    warmSetpoint: lastSlot?.warmSetpoint ?? 18
  })
}

function removeClimateTimeSlot(id: string) {
  if (climateTimeSlots.value.length <= 1) return
  climateTimeSlots.value = climateTimeSlots.value.filter(slot => slot.id !== id)
}

const orderedClimateTimeSlots = computed(() =>
  [...climateTimeSlots.value].sort((a, b) => a.time.localeCompare(b.time))
)

function buildClimateProfileProgram() {
  validationError.value = ''
  const target = climateTargets.value.find(entity => entityKey(entity) === climateTargetKey.value)
  if (!target || !entityKey(target)) {
    validationError.value = t('automations.editor.errors.thermostatRequired')
    return
  }
  const duration = Number(profileOverrideDuration.value)
  if (!Number.isInteger(duration) || duration < 0 || duration > 1440) {
    validationError.value = t('automations.editor.errors.durationRange')
    return
  }
  const profiles = [
    { id: 'profile_morning_comfort', at: '07:00:00', profile: 'comfort' },
    { id: 'profile_day_eco', at: '09:00:00', profile: 'eco' },
    { id: 'profile_evening_comfort', at: '18:00:00', profile: 'comfort' },
    { id: 'profile_night', at: '22:30:00', profile: 'night' }
  ]
  const dsl = {
    triggers: profiles.map(item => ({
      id: item.id,
      platform: 'time',
      at: item.at,
      days: [1, 2, 3, 4, 5, 6, 7]
    })),
    conditions: [],
    actions: [{
      type: 'choose',
      choose: profiles.map(item => ({
        conditions: [{ condition: 'trigger', trigger_id: item.id }],
        sequence: [{
          type: 'climate_profile',
          target_entity_key: entityKey(target),
          profile: item.profile,
          duration_minutes: duration
        }]
      }))
    }]
  }
  dslJson.value = JSON.stringify(dsl, null, 2)
  if (!name.value.trim()) name.value = t('automations.editor.profileName', { name: target.name })
  if (!description.value.trim()) {
    const durationLabel = duration === 0
      ? t('automations.editor.untilNextChange')
      : t('automations.editor.restoreAfterMinutes', { minutes: duration })
    description.value = t('automations.editor.profileDescription', { duration: durationLabel })
  }
  jsonValid.value = true
  climateBuilderOpen.value = false
}

function buildClimateProgram() {
  validationError.value = ''
  const source = temperatureSources.value.find(entity => entityKey(entity) === climateSensorKey.value)
  const target = climateTargets.value.find(entity => entityKey(entity) === climateTargetKey.value)
  if (!source || !target || !entityKey(source) || !entityKey(target)) {
    validationError.value = t('automations.editor.errors.sensorAndThermostatRequired')
    return
  }
  if (climateTimeSlots.value.length === 0) {
    validationError.value = t('automations.editor.errors.slotRequired')
    return
  }

  const seenTimes = new Set<string>()
  for (const slot of climateTimeSlots.value) {
    if (!/^([01]\d|2[0-3]):[0-5]\d$/.test(slot.time)) {
      validationError.value = t('automations.editor.errors.invalidTime')
      return
    }
    if (!slot.days.length || slot.days.some(day => !Number.isInteger(day) || day < 1 || day > 7)) {
      validationError.value = t('automations.editor.errors.dayRequired')
      return
    }
    for (const day of slot.days) {
      const dayTime = `${day}:${slot.time}`
      if (seenTimes.has(dayTime)) {
        validationError.value = t('automations.editor.errors.duplicateTime', { time: slot.time })
        return
      }
      seenTimes.add(dayTime)
    }
    const values = [slot.threshold, slot.coldSetpoint, slot.warmSetpoint]
    if (values.some(value => !Number.isFinite(value) || value < 5 || value > 35)) {
      validationError.value = t('automations.editor.errors.thresholdRange')
      return
    }
  }

  const numericCondition: Record<string, any> = {
    condition: 'numeric_state',
    entity_key: entityKey(source)
  }
  if (climateSensorAttribute.value) numericCondition.attribute = climateSensorAttribute.value

  const serviceAction = (temperature: number) => ({
    type: 'service',
    service: 'set_temperature',
    target_entity_key: entityKey(target),
    params: { temperature: Math.round(temperature * 10) / 10 }
  })

  // The time-trigger ID selects the matching schedule row; its nested choose
  // then evaluates the latest measured temperature for that time of day.
  const slots = orderedClimateTimeSlots.value
  const dsl = {
    triggers: slots.map((slot, index) => ({
      id: `climate_slot_${index + 1}`,
      platform: 'time',
      at: slot.time + ':00',
      days: [...slot.days].sort((a, b) => a - b)
    })),
    // Missing or non-numeric sensor data skips the automation instead of
    // silently applying a fallback setpoint.
    conditions: [numericCondition],
    actions: [{
      type: 'choose',
      choose: slots.map((slot, index) => ({
        conditions: [{ condition: 'trigger', trigger_id: `climate_slot_${index + 1}` }],
        sequence: [{
          type: 'choose',
          choose: [{
            conditions: [{ ...numericCondition, below: slot.threshold }],
            sequence: [serviceAction(slot.coldSetpoint)]
          }],
          default: [serviceAction(slot.warmSetpoint)]
        }]
      }))
    }]
  }

  dslJson.value = JSON.stringify(dsl, null, 2)
  if (!name.value.trim()) name.value = t('automations.editor.climateName', { name: target.name })
  if (!description.value.trim()) {
    const scheduleSummary = slots.map(slot => {
      const days = slot.days
        .map(day => climateWeekdays.value.find(item => item.value === day)?.label)
        .filter(Boolean)
        .join(', ')
      return t('automations.editor.scheduleSummary', { days, time: slot.time, threshold: slot.threshold, cold: slot.coldSetpoint, warm: slot.warmSetpoint })
    }).join('; ')
    description.value = t('automations.editor.weeklyDescription', { sensor: source.name, thermostat: target.name, summary: scheduleSummary })
  }
  jsonValid.value = true
  climateBuilderOpen.value = false
}

const defaultDsl = {
  triggers: [
    { platform: 'state', entity_key: 'binary_sensor.motion', to: 'on' }
  ],
  conditions: [],
  actions: [
    { type: 'service', service: 'turn_on', target_entity_key: 'light.living_room' }
  ]
}

watch(
  () => props.automation,
  (val) => {
    if (val) {
      name.value = val.name
      description.value = val.description || ''
      executionMode.value = val.execution_mode || 'single'
      cooldownSeconds.value = val.cooldown_seconds || 0
      dslJson.value = JSON.stringify(
        {
          triggers: val.triggers || [],
          conditions: val.conditions || [],
          actions: val.actions || []
        },
        null,
        2
      )
    } else {
      name.value = ''
      description.value = ''
      executionMode.value = 'single'
      cooldownSeconds.value = 0
      dslJson.value = JSON.stringify(defaultDsl, null, 2)
    }
    validationError.value = null
    jsonValid.value = true
  },
  { immediate: true }
)

function formatJson() {
  try {
    const parsed = JSON.parse(dslJson.value)
    dslJson.value = JSON.stringify(parsed, null, 2)
    jsonValid.value = true
    validationError.value = null
  } catch (err: any) {
    validationError.value = t('automations.editor.errors.invalidJson')
    jsonValid.value = false
  }
}

function applyTemplate(type: string) {
  if (type === 'motion') {
    dslJson.value = JSON.stringify({
      triggers: [{ platform: 'state', entity_key: 'binary_sensor.hallway_motion', to: 'on' }],
      conditions: [{ condition: 'state', entity_key: 'light.hallway', state: 'off' }],
      actions: [{ type: 'service', service: 'turn_on', target_entity_key: 'light.hallway' }]
    }, null, 2)
  } else if (type === 'schedule') {
    dslJson.value = JSON.stringify({
      triggers: [{ platform: 'time', at: '23:30:00' }],
      conditions: [],
      actions: [{ type: 'service', service: 'turn_off', target_entity_key: 'light.all' }]
    }, null, 2)
  }
  validationError.value = null
  jsonValid.value = true
}

function handleSubmit() {
  validationError.value = null

  if (!name.value.trim()) {
    validationError.value = t('automations.editor.errors.nameRequired')
    return
  }

  let parsed: any
  try {
    parsed = JSON.parse(dslJson.value)
    jsonValid.value = true
  } catch (err: any) {
    validationError.value = t('automations.editor.errors.invalidJson')
    jsonValid.value = false
    return
  }

  if (!parsed.triggers || !Array.isArray(parsed.triggers) || parsed.triggers.length === 0) {
    validationError.value = t('automations.editor.errors.triggerRequired')
    return
  }

  if (!parsed.actions || !Array.isArray(parsed.actions) || parsed.actions.length === 0) {
    validationError.value = t('automations.editor.errors.actionRequired')
    return
  }

  if (!validateGuidedTriggers(parsed) || !validateGuidedConditions(parsed)) return

  if (!Number.isInteger(cooldownSeconds.value) || cooldownSeconds.value < 0 || cooldownSeconds.value > 86400) {
    validationError.value = t('automations.editor.errors.cooldownRange')
    return
  }

  if (parsed.actions.every((action: any) => action?.type === 'service') &&
    parsed.actions.some((action: any) => !String(action.service || '').trim() ||
      !String(action.target_entity_key || '').trim())) {
    validationError.value = t('automations.editor.errors.serviceActionIncomplete')
    return
  }

  emit('save', {
    name: name.value.trim(),
    description: description.value.trim() || undefined,
    execution_mode: executionMode.value,
    cooldown_seconds: cooldownSeconds.value,
    triggers: parsed.triggers,
    conditions: parsed.conditions || [],
    actions: parsed.actions,
    enabled: props.automation ? props.automation.enabled : true
  })
}
</script>

<template>
  <div v-if="isOpen" class="modal-backdrop" @click="emit('close')">
    <div
      ref="modalContainerRef"
      class="modal-card glass-panel animate-enter"
      role="dialog"
      aria-modal="true"
      aria-labelledby="automation-modal-title"
      @click.stop
    >
      <div class="modal-header">
        <div class="header-title">
          <Zap :size="20" class="title-icon" />
          <h3 id="automation-modal-title">{{ automation ? t('automations.editor.titleEdit') : t('automations.editor.titleNew') }}</h3>
        </div>
        <button class="btn-close" :aria-label="t('automations.editor.close')" @click="emit('close')">
          <X :size="18" />
        </button>
      </div>

      <div v-if="validationError" class="error-alert" role="alert" aria-live="assertive">
        <AlertCircle :size="16" class="error-icon" />
        <span>{{ validationError }}</span>
      </div>

      <form class="modal-form" @submit.prevent="handleSubmit">
        <div class="form-row">
          <div class="form-group flex-2">
            <label for="auto-name">{{ t('automations.editor.name') }}</label>
            <input
              id="auto-name"
              v-model="name"
              name="auto-name"
              type="text"
              :placeholder="t('automations.editor.namePlaceholder')"
              required
            />
          </div>

          <div class="form-group flex-1">
            <label for="exec-mode">{{ t('automations.editor.executionMode') }}</label>
            <select id="exec-mode" v-model="executionMode">
              <option value="single">{{ t('automations.editor.executionModes.single') }}</option>
              <option value="restart">{{ t('automations.editor.executionModes.restart') }}</option>
              <option value="queued">{{ t('automations.editor.executionModes.queued') }}</option>
              <option value="parallel">{{ t('automations.editor.executionModes.parallel') }}</option>
            </select>
          </div>
        </div>

        <div class="form-row">
          <div class="form-group flex-2">
            <label for="auto-desc">{{ t('automations.editor.description') }}</label>
            <input
              id="auto-desc"
              v-model="description"
              type="text"
              :placeholder="t('automations.editor.descriptionPlaceholder')"
            />
          </div>

          <div class="form-group flex-1">
            <label for="cooldown">{{ t('automations.editor.cooldown') }}</label>
            <input
              id="cooldown"
              v-model.number="cooldownSeconds"
              type="number"
              min="0"
              placeholder="0"
            />
          </div>
        </div>

        <!-- DSL Editor Section -->
        <div class="dsl-section">
          <div class="dsl-header">
            <div class="dsl-label">
              <Code2 :size="16" />
              <span>{{ t('automations.editor.dslRule') }}</span>
            </div>

            <div class="dsl-actions">
              <button
                type="button"
                class="btn-template climate-template"
                data-testid="climate-program-toggle"
                :aria-expanded="climateBuilderOpen"
                @click="toggleClimateBuilder"
              >
                <Sparkles :size="12" />
                <span>{{ t('automations.editor.climateProgram') }}</span>
              </button>
              <button type="button" class="btn-template" @click="applyTemplate('motion')">
                <Sparkles :size="12" />
                <span>{{ t('automations.editor.motionPreset') }}</span>
              </button>
              <button type="button" class="btn-template" @click="applyTemplate('schedule')">
                <Sparkles :size="12" />
                <span>{{ t('automations.editor.schedulePreset') }}</span>
              </button>
              <button type="button" class="btn-format" @click="formatJson">
                {{ t('automations.editor.format') }}
              </button>
            </div>
          </div>

          <section v-if="climateBuilderOpen" class="climate-builder" :aria-label="t('automations.editor.climateBuilderAria')">
            <div class="climate-builder-heading">
              <div>
                <strong>{{ t('automations.editor.climateProgramTitle') }}</strong>
                <p>{{ t('automations.editor.climateProgramDescription') }}</p>
              </div>
            </div>

            <p v-if="climateEntitiesLoading" class="builder-hint">{{ t('automations.editor.loadingDevices') }}</p>
            <p v-else-if="climateEntitiesError" class="builder-error">{{ climateEntitiesError }}</p>
            <p v-else-if="temperatureSources.length === 0 || climateTargets.length === 0" class="builder-hint">
              {{ t('automations.editor.missingEntities') }}
            </p>

            <template v-else>
              <div class="form-row">
                <div class="form-group flex-1">
                  <label for="climate-source">{{ t('automations.editor.sensorToRead') }}</label>
                  <select id="climate-source" name="climate-sensor" v-model="climateSensorKey">
                    <option v-for="entity in temperatureSources" :key="entity.id" :value="entityKey(entity)">
                      {{ entity.name }} · {{ entity.entity_key || entity.id }}
                    </option>
                  </select>
                  <small v-if="climateSensorAttribute" class="builder-hint">{{ t('automations.editor.currentTemperatureHint') }}</small>
                </div>
                <div class="form-group flex-1">
                  <label for="climate-target">{{ t('automations.editor.thermostatToControl') }}</label>
                  <select id="climate-target" name="climate-thermostat" v-model="climateTargetKey">
                    <option v-for="entity in climateTargets" :key="entity.id" :value="entityKey(entity)">
                      {{ entity.name }} · {{ entity.entity_key || entity.id }}
                    </option>
                  </select>
                </div>
              </div>

              <div class="climate-builder">
                <div class="form-row">
                  <div class="form-group flex-1">
                    <label for="profile-override-duration">{{ t('automations.editor.profileDuration') }}</label>
                    <input
                      id="profile-override-duration"
                      v-model.number="profileOverrideDuration"
                      type="number"
                      min="0"
                      max="1440"
                      step="5"
                    />
                    <small>{{ t('automations.editor.profileDurationHint') }}</small>
                  </div>
                  <div class="form-group flex-1">
                    <label>{{ t('automations.editor.automaticProfiles') }}</label>
                    <p class="builder-hint">{{ t('automations.editor.automaticProfileSummary') }}</p>
                    <button type="button" class="btn-template climate-template" data-testid="generate-climate-profiles" @click="buildClimateProfileProgram">
                      <Sparkles :size="13" />
                      <span>{{ t('automations.editor.generateProfiles') }}</span>
                    </button>
                  </div>
                </div>
              </div>

              <div class="climate-slots-heading">
                <div>
                  <strong>{{ t('automations.editor.weeklySchedule') }}</strong>
                  <p class="builder-hint">{{ t('automations.editor.weeklyScheduleHint') }}</p>
                </div>
                <button type="button" class="btn-template" data-testid="add-climate-slot" @click="addClimateTimeSlot">
                  <Plus :size="13" />
                  <span>{{ t('automations.editor.addSlot') }}</span>
                </button>
              </div>

              <div v-for="(slot, index) in climateTimeSlots" :key="slot.id" class="climate-slot">
                <div class="climate-slot-heading">
                  <strong>{{ t('automations.editor.slot', { index: index + 1 }) }}</strong>
                  <button
                    v-if="climateTimeSlots.length > 1"
                    type="button"
                    class="climate-slot-remove"
                    :aria-label="t('automations.editor.removeSlot', { index: index + 1 })"
                    :data-testid="`remove-climate-slot-${slot.id}`"
                    @click="removeClimateTimeSlot(slot.id)"
                  >
                    <Trash2 :size="14" />
                    <span>{{ t('common.delete') }}</span>
                  </button>
                </div>

                <div class="form-row">
                  <div class="form-group flex-1">
                    <label :for="index === 0 ? 'climate-time' : `climate-time-${slot.id}`">{{ t('automations.editor.time') }}</label>
                    <input
                      :id="index === 0 ? 'climate-time' : `climate-time-${slot.id}`"
                      name="climate-time"
                      v-model="slot.time"
                      type="time"
                    />
                  </div>
                  <div class="form-group flex-1">
                    <label :for="index === 0 ? 'climate-threshold' : `climate-threshold-${slot.id}`">{{ t('automations.editor.sensorThreshold') }}</label>
                    <input
                      :id="index === 0 ? 'climate-threshold' : `climate-threshold-${slot.id}`"
                      v-model.number="slot.threshold"
                      type="number"
                      min="5"
                      max="35"
                      step="0.1"
                    />
                  </div>
                </div>

                <div class="climate-weekdays" role="group" :aria-label="t('automations.editor.activeDays', { index: index + 1 })">
                  <label v-for="day in climateWeekdays" :key="day.value" class="climate-weekday">
                    <input v-model="slot.days" type="checkbox" :value="day.value" />
                    <span>{{ day.label }}</span>
                  </label>
                </div>

                <div class="form-row">
                  <div class="form-group flex-1">
                    <label :for="index === 0 ? 'climate-cold-setpoint' : `climate-cold-setpoint-${slot.id}`">{{ t('automations.editor.belowThreshold') }}</label>
                    <input
                      :id="index === 0 ? 'climate-cold-setpoint' : `climate-cold-setpoint-${slot.id}`"
                      v-model.number="slot.coldSetpoint"
                      type="number"
                      min="5"
                      max="35"
                      step="0.1"
                    />
                  </div>
                  <div class="form-group flex-1">
                    <label :for="index === 0 ? 'climate-warm-setpoint' : `climate-warm-setpoint-${slot.id}`">{{ t('automations.editor.otherwiseSet') }}</label>
                    <input
                      :id="index === 0 ? 'climate-warm-setpoint' : `climate-warm-setpoint-${slot.id}`"
                      v-model.number="slot.warmSetpoint"
                      type="number"
                      min="5"
                      max="35"
                      step="0.1"
                    />
                  </div>
                </div>
              </div>

              <div class="climate-rule-preview">
                <p v-for="slot in orderedClimateTimeSlots" :key="slot.id">
                  {{ t('automations.editor.scheduleSummary', { days: slot.days.map(day => climateWeekdays.find(item => item.value === day)?.label).join(', '), time: slot.time, threshold: slot.threshold, cold: slot.coldSetpoint, warm: slot.warmSetpoint }) }}
                </p>
              </div>
              <div class="builder-actions">
                <button type="button" class="btn-template" data-testid="generate-climate-program" @click="buildClimateProgram">
                  {{ t('automations.editor.generateRule') }}
                </button>
              </div>
            </template>
          </section>

          <section class="rule-editor-section" :aria-label="t('automations.editor.triggersTitle')">
            <div class="rule-editor-heading">
              <div>
                <strong>{{ t('automations.editor.triggersTitle') }}</strong>
                <p class="builder-hint">{{ t('automations.editor.triggersHint') }}</p>
              </div>
              <button
                v-if="simpleTriggers !== null"
                type="button"
                class="btn-template"
                data-testid="add-trigger"
                :disabled="simpleTriggers.length >= 64"
                @click="addSimpleTrigger"
              >
                <Plus :size="13" />
                <span>{{ t('automations.editor.addTrigger') }}</span>
              </button>
            </div>

            <template v-if="simpleTriggers !== null">
              <p v-if="simpleTriggers.length === 0" class="builder-hint">
                {{ t('automations.editor.emptyTriggers') }}
              </p>
              <article
                v-for="(trigger, index) in simpleTriggers"
                :key="trigger.id || index"
                class="rule-item-card"
                :data-testid="`trigger-row-${index}`"
              >
                <div class="rule-item-heading">
                  <div>
                    <strong>{{ t('automations.editor.triggerIndex', { index: index + 1 }) }}</strong>
                    <small v-if="trigger.id" class="rule-item-id">{{ t('automations.editor.triggerId') }}: {{ trigger.id }}</small>
                  </div>
                  <button
                    type="button"
                    class="rule-item-remove"
                    :data-testid="`remove-trigger-${index}`"
                    :aria-label="t('automations.editor.removeTrigger', { index: index + 1 })"
                    :title="triggerIsReferenced(trigger.id) ? t('automations.editor.triggerReferenced') : t('automations.editor.removeTrigger', { index: index + 1 })"
                    :disabled="simpleTriggers.length <= 1 || triggerIsReferenced(trigger.id)"
                    @click="removeSimpleTrigger(index)"
                  >
                    <Trash2 :size="15" />
                  </button>
                </div>

                <div class="rule-item-fields">
                  <label>
                    <span>{{ t('automations.editor.triggerType') }}</span>
                    <select :data-testid="`trigger-platform-${index}`" :value="trigger.platform" @change="replaceTriggerPlatformFromEvent(index, $event)">
                      <option v-for="platform in triggerPlatforms" :key="platform.value" :value="platform.value">{{ platform.label }}</option>
                    </select>
                  </label>

                  <template v-if="trigger.platform === 'state'">
                    <label class="field-wide">
                      <span>{{ t('automations.editor.entityKey') }}</span>
                      <input :data-testid="`trigger-entity-${index}`" :value="trigger.entity_key || ''" :placeholder="t('automations.editor.entityPlaceholder')" @change="updateSimpleTrigger(index, 'entity_key', $event)" />
                    </label>
                    <label>
                      <span>{{ t('automations.editor.fromState') }}</span>
                      <input :value="trigger.from || ''" :placeholder="t('automations.editor.optional')" @change="updateSimpleTrigger(index, 'from', $event)" />
                    </label>
                    <label>
                      <span>{{ t('automations.editor.toState') }}</span>
                      <input :value="trigger.to || ''" :placeholder="t('automations.editor.optional')" @change="updateSimpleTrigger(index, 'to', $event)" />
                    </label>
                    <label>
                      <span>{{ t('automations.editor.forSeconds') }}</span>
                      <input type="number" min="0" max="86400" step="1" :value="trigger.for_seconds ?? ''" @change="updateSimpleTrigger(index, 'for_seconds', $event)" />
                    </label>
                  </template>

                  <template v-else-if="trigger.platform === 'numeric_state'">
                    <label class="field-wide">
                      <span>{{ t('automations.editor.entityKey') }}</span>
                      <input :data-testid="`trigger-entity-${index}`" :value="trigger.entity_key || ''" :placeholder="t('automations.editor.entityPlaceholder')" @change="updateSimpleTrigger(index, 'entity_key', $event)" />
                    </label>
                    <label>
                      <span>{{ t('automations.editor.attribute') }}</span>
                      <input :value="trigger.attribute || ''" :placeholder="t('automations.editor.optional')" @change="updateSimpleTrigger(index, 'attribute', $event)" />
                    </label>
                    <label>
                      <span>{{ t('automations.editor.above') }}</span>
                      <input type="number" step="any" :value="trigger.above ?? ''" @change="updateSimpleTrigger(index, 'above', $event)" />
                    </label>
                    <label>
                      <span>{{ t('automations.editor.below') }}</span>
                      <input type="number" step="any" :value="trigger.below ?? ''" @change="updateSimpleTrigger(index, 'below', $event)" />
                    </label>
                    <label>
                      <span>{{ t('automations.editor.forSeconds') }}</span>
                      <input type="number" min="0" max="86400" step="1" :value="trigger.for_seconds ?? ''" @change="updateSimpleTrigger(index, 'for_seconds', $event)" />
                    </label>
                  </template>

                  <template v-else-if="trigger.platform === 'time'">
                    <label>
                      <span>{{ t('automations.editor.time') }}</span>
                      <input type="time" :data-testid="`trigger-time-${index}`" :value="String(trigger.at || '').slice(0, 5)" @change="updateSimpleTrigger(index, 'at', $event)" />
                    </label>
                    <div class="field-wide rule-weekdays">
                      <span>{{ t('automations.editor.triggerDays') }}</span>
                      <div class="climate-weekdays" role="group" :aria-label="t('automations.editor.triggerDays')">
                        <label v-for="day in climateWeekdays" :key="day.value" class="climate-weekday">
                          <input type="checkbox" :checked="!trigger.days?.length || trigger.days.includes(day.value)" @change="toggleTriggerDayFromEvent(index, day.value, $event)" />
                          <span>{{ day.label }}</span>
                        </label>
                      </div>
                      <small class="builder-hint">{{ t('automations.editor.allDaysWhenUnselected') }}</small>
                    </div>
                  </template>

                  <template v-else-if="trigger.platform === 'event'">
                    <label class="field-wide">
                      <span>{{ t('automations.editor.eventType') }}</span>
                      <input :value="trigger.event_type || ''" :placeholder="t('automations.editor.eventTypePlaceholder')" @change="updateSimpleTrigger(index, 'event_type', $event)" />
                    </label>
                  </template>

                  <template v-else-if="trigger.platform === 'sun'">
                    <label class="field-wide">
                      <span>{{ t('automations.editor.sunEvent') }}</span>
                      <select :value="trigger.event_type" @change="updateSimpleTrigger(index, 'event_type', $event)">
                        <option value="sunrise">{{ t('automations.editor.sunrise') }}</option>
                        <option value="sunset">{{ t('automations.editor.sunset') }}</option>
                      </select>
                    </label>
                  </template>

                  <template v-else-if="trigger.platform === 'geofence'">
                    <label class="field-wide">
                      <span>{{ t('automations.editor.geofenceEvent') }}</span>
                      <select :value="trigger.event_type" @change="updateSimpleTrigger(index, 'event_type', $event)">
                        <option value="enter_home">{{ t('automations.editor.enterHome') }}</option>
                        <option value="leave_home">{{ t('automations.editor.leaveHome') }}</option>
                      </select>
                    </label>
                  </template>
                </div>

                <p v-if="triggerIsReferenced(trigger.id)" class="builder-hint rule-reference-hint">
                  {{ t('automations.editor.triggerReferenced') }}
                </p>
              </article>
            </template>
            <p v-else class="builder-hint" data-testid="advanced-triggers-hint">
              {{ t('automations.editor.advancedTriggersHint') }}
            </p>
          </section>

          <section class="rule-editor-section" :aria-label="t('automations.editor.conditionsTitle')">
            <div class="rule-editor-heading">
              <div>
                <strong>{{ t('automations.editor.conditionsTitle') }}</strong>
                <p class="builder-hint">{{ t('automations.editor.conditionsHint') }}</p>
              </div>
              <button
                v-if="simpleConditions !== null"
                type="button"
                class="btn-template"
                data-testid="add-condition"
                :disabled="simpleConditions.length >= 256 || (conditionGroupType === 'not' && simpleConditions.length >= 1)"
                @click="addSimpleCondition"
              >
                <Plus :size="13" />
                <span>{{ t('automations.editor.addCondition') }}</span>
              </button>
            </div>

            <div v-if="simpleConditions !== null" class="condition-group-picker">
              <label>
                <span>{{ t('automations.editor.conditionGroupLabel') }}</span>
                <select
                  data-testid="condition-group-mode"
                  :value="conditionGroupType"
                  @change="updateConditionGroupFromEvent"
                >
                  <option value="and">{{ t('automations.editor.conditionGroupAnd') }}</option>
                  <option value="or">{{ t('automations.editor.conditionGroupOr') }}</option>
                  <option value="not" :disabled="simpleConditions.length > 1 && conditionGroupType !== 'not'">
                    {{ t('automations.editor.conditionGroupNot') }}
                  </option>
                </select>
              </label>
              <small v-if="conditionGroupType === 'not'" class="builder-hint">
                {{ t('automations.editor.conditionGroupNotHint') }}
              </small>
            </div>

            <template v-if="simpleConditions !== null">
              <p v-if="simpleConditions.length === 0" class="builder-hint">
                {{ t('automations.editor.emptyConditions') }}
              </p>
              <article
                v-for="(condition, index) in simpleConditions"
                :key="index"
                class="rule-item-card"
                :data-testid="`condition-row-${index}`"
              >
                <div class="rule-item-heading">
                  <strong>{{ t('automations.editor.conditionIndex', { index: index + 1 }) }}</strong>
                  <button type="button" class="rule-item-remove" :data-testid="`remove-condition-${index}`" :aria-label="t('automations.editor.removeCondition', { index: index + 1 })" @click="removeSimpleCondition(index)">
                    <Trash2 :size="15" />
                  </button>
                </div>

                <div class="rule-item-fields">
                  <label>
                    <span>{{ t('automations.editor.conditionType') }}</span>
                    <select :data-testid="`condition-type-${index}`" :value="condition.condition" @change="replaceConditionTypeFromEvent(index, $event)">
                      <option v-for="item in conditionTypes" :key="item.value" :value="item.value">{{ item.label }}</option>
                    </select>
                  </label>

                  <template v-if="condition.condition === 'state'">
                    <label class="field-wide">
                      <span>{{ t('automations.editor.entityKey') }}</span>
                      <input :data-testid="`condition-entity-${index}`" :value="condition.entity_key || ''" :placeholder="t('automations.editor.entityPlaceholder')" @change="updateSimpleCondition(index, 'entity_key', $event)" />
                    </label>
                    <label>
                      <span>{{ t('automations.editor.stateEquals') }}</span>
                      <input :value="condition.state || ''" @change="updateSimpleCondition(index, 'state', $event)" />
                    </label>
                  </template>

                  <template v-else-if="condition.condition === 'numeric_state'">
                    <label class="field-wide">
                      <span>{{ t('automations.editor.entityKey') }}</span>
                      <input :data-testid="`condition-entity-${index}`" :value="condition.entity_key || ''" :placeholder="t('automations.editor.entityPlaceholder')" @change="updateSimpleCondition(index, 'entity_key', $event)" />
                    </label>
                    <label>
                      <span>{{ t('automations.editor.attribute') }}</span>
                      <input :value="condition.attribute || ''" :placeholder="t('automations.editor.optional')" @change="updateSimpleCondition(index, 'attribute', $event)" />
                    </label>
                    <label>
                      <span>{{ t('automations.editor.above') }}</span>
                      <input type="number" step="any" :value="condition.above ?? ''" @change="updateSimpleCondition(index, 'above', $event)" />
                    </label>
                    <label>
                      <span>{{ t('automations.editor.below') }}</span>
                      <input type="number" step="any" :value="condition.below ?? ''" @change="updateSimpleCondition(index, 'below', $event)" />
                    </label>
                  </template>

                  <template v-else-if="condition.condition === 'time'">
                    <label>
                      <span>{{ t('automations.editor.after') }}</span>
                      <input type="time" :value="String(condition.after || '').slice(0, 5)" @change="updateSimpleCondition(index, 'after', $event)" />
                    </label>
                    <label>
                      <span>{{ t('automations.editor.before') }}</span>
                      <input type="time" :value="String(condition.before || '').slice(0, 5)" @change="updateSimpleCondition(index, 'before', $event)" />
                    </label>
                  </template>
                </div>
              </article>
            </template>
            <p v-else class="builder-hint" data-testid="advanced-conditions-hint">
              {{ t('automations.editor.advancedConditionsHint') }}
            </p>
          </section>

          <section class="service-actions-editor" :aria-label="t('automations.editor.actionsTitle')">
            <div class="service-actions-heading">
              <div>
                <strong>{{ t('automations.editor.actionsTitle') }}</strong>
                <p class="builder-hint">{{ t('automations.editor.actionsHint') }}</p>
              </div>
              <button
                v-if="simpleServiceActions !== null"
                type="button"
                class="btn-template"
                data-testid="add-service-action"
                :disabled="simpleServiceActions.length >= 100"
                @click="addServiceAction"
              >
                <Plus :size="13" />
                <span>{{ t('automations.editor.addAction') }}</span>
              </button>
            </div>

            <template v-if="simpleServiceActions !== null">
              <p v-if="simpleServiceActions.length === 0" class="builder-hint">
                {{ t('automations.editor.emptyActions') }}
              </p>
              <div
                v-for="(action, index) in simpleServiceActions"
                :key="index"
                class="service-action-row"
                :data-testid="`service-action-row-${index}`"
              >
                <div class="service-action-fields">
                  <label>
                    <span>{{ t('automations.editor.serviceLabel') }}</span>
                    <select
                      :data-testid="`service-action-service-${index}`"
                      :aria-label="t('automations.editor.actionIndex', { index: index + 1 }) + ' · ' + t('automations.editor.serviceLabel')"
                      :value="action.service || 'turn_on'"
                      @change="updateServiceAction(index, 'service', $event)"
                    >
                      <option value="turn_on">{{ t('automations.editor.serviceTurnOn') }}</option>
                      <option value="turn_off">{{ t('automations.editor.serviceTurnOff') }}</option>
                      <option value="toggle">{{ t('automations.editor.serviceToggle') }}</option>
                      <option v-if="action.service && !['turn_on', 'turn_off', 'toggle'].includes(action.service)" :value="action.service">
                        {{ action.service }}
                      </option>
                    </select>
                  </label>
                  <label>
                    <span>{{ t('automations.editor.targetLabel') }}</span>
                    <input
                      :data-testid="`service-action-target-${index}`"
                      :aria-label="t('automations.editor.actionIndex', { index: index + 1 }) + ' · ' + t('automations.editor.targetLabel')"
                      :value="action.target_entity_key || ''"
                      type="text"
                      :placeholder="t('automations.editor.targetPlaceholder')"
                      @change="updateServiceAction(index, 'target_entity_key', $event)"
                    />
                  </label>
                </div>
                <button
                  type="button"
                  class="service-action-remove"
                  :data-testid="`remove-service-action-${index}`"
                  :aria-label="t('automations.editor.removeAction', { index: index + 1 })"
                  @click="removeServiceAction(index)"
                >
                  <Trash2 :size="16" />
                </button>
              </div>
            </template>
            <p v-else class="builder-hint" data-testid="advanced-actions-hint">
              {{ t('automations.editor.advancedActionsHint') }}
            </p>
          </section>

          <textarea
            v-model="dslJson"
            name="dsl-json"
            rows="11"
            class="dsl-textarea font-mono"
            :placeholder="t('automations.editor.jsonPlaceholder')"
            required
          />
        </div>

        <div class="modal-footer">
          <BaseButton type="button" variant="ghost" @click="emit('close')">
            {{ t('automations.editor.cancel') }}
          </BaseButton>
          <BaseButton type="submit" variant="primary">
            {{ t('automations.editor.save') }}
          </BaseButton>
        </div>
      </form>
    </div>
  </div>
</template>

<style scoped>
.modal-backdrop {
  position: fixed;
  inset: 0;
  background: var(--bg-overlay);
  backdrop-filter: blur(8px);
  z-index: 9999;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 20px;
}

.modal-card {
  width: 100%;
  max-width: 680px;
  max-height: min(90dvh, 880px);
  overflow-y: auto;
  overscroll-behavior: contain;
  box-sizing: border-box;
  border-radius: var(--radius-xl);
  padding: 28px;
  border: 1px solid var(--border-card);
  box-shadow: var(--shadow-lg);
}

.modal-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 20px;
}

.header-title {
  display: flex;
  align-items: center;
  gap: 10px;
}

.title-icon {
  color: #f59e0b;
}

h3 {
  font-size: 18px;
  font-weight: 700;
  color: var(--text-main);
}

 .btn-close {
  width: 44px;
  min-width: 44px;
  height: 44px;
  background: transparent;
  color: var(--text-dim);
  padding: 4px;
  border-radius: var(--radius-sm);
  cursor: pointer;
  display: flex;
  align-items: center;
  justify-content: center;
  transition: color var(--transition-fast);
}

.btn-close:hover {
  color: var(--text-main);
}

.error-alert {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 14px;
  border-radius: var(--radius-md);
  background: var(--color-danger-bg);
  color: var(--color-danger);
  font-size: 13px;
  margin-bottom: 16px;
}

.error-icon {
  flex-shrink: 0;
}

.modal-form {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.form-row {
  display: flex;
  gap: 14px;
}

@media (max-width: 600px) {
  .form-row {
    flex-direction: column;
  }
}

.flex-1 {
  flex: 1;
}

.flex-2 {
  flex: 2;
}

.form-group {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

label {
  font-size: 13px;
  font-weight: 500;
  color: var(--text-muted);
}

input, select {
  box-sizing: border-box;
  min-height: 44px;
  width: 100%;
  padding: 10px 14px;
  background: var(--bg-surface);
  border: 1px solid var(--border-card);
  border-radius: var(--radius-md);
  color: var(--text-main);
  font-size: 14px;
}

input:focus, select:focus {
  border-color: var(--primary);
  outline: none;
}

.dsl-section {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.dsl-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px;
}

.dsl-label {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 13px;
  font-weight: 500;
  color: var(--text-muted);
}

.dsl-actions {
  display: flex;
  align-items: center;
  gap: 6px;
}

 .btn-template, .btn-format {
  display: inline-flex;
  min-height: 44px;
  padding-inline: 10px;
  align-items: center;
  gap: 4px;
  padding: 3px 8px;
  font-size: 11px;
  border-radius: var(--radius-sm);
  background: rgba(255, 255, 255, 0.05);
  border: 1px solid var(--border-card);
  color: var(--text-dim);
  cursor: pointer;
  transition: all var(--transition-fast);
}

.btn-template:hover, .btn-format:hover {
  background: rgba(255, 255, 255, 0.1);
  color: var(--text-main);
}


.rule-editor-section {
  display: flex;
  flex-direction: column;
  gap: 12px;
  min-width: 0;
  padding: 14px;
  border: 1px solid var(--border-card);
  border-radius: var(--radius-lg);
  background: var(--bg-surface);
}

.rule-editor-heading {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px;
}

.rule-editor-heading strong {
  color: var(--text-main);
  font-size: 14px;
}

.condition-group-picker {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-width: 0;
  padding: 10px 12px;
  border: 1px solid var(--border-card);
  border-radius: var(--radius-md);
  background: rgba(255, 255, 255, 0.025);
}

.condition-group-picker label {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px;
  min-width: 0;
}

.condition-group-picker select {
  width: min(100%, 260px);
  min-width: 0;
  min-height: 44px;
}

.condition-group-picker small {
  color: var(--text-muted);
  font-size: 11px;
  line-height: 1.4;
}

.rule-item-card {
  display: flex;
  flex-direction: column;
  gap: 12px;
  min-width: 0;
  padding: 12px;
  border: 1px solid var(--border-card);
  border-radius: var(--radius-md);
  background: rgba(255, 255, 255, 0.025);
}

.rule-item-heading {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}

.rule-item-heading strong {
  color: var(--text-main);
  font-size: 13px;
}

.rule-item-id {
  display: block;
  margin-top: 3px;
  color: var(--text-dim);
  font-size: 11px;
  overflow-wrap: anywhere;
}

.rule-item-fields {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px;
  min-width: 0;
}

.rule-item-fields label,
.rule-weekdays {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-width: 0;
  color: var(--text-muted);
  font-size: 12px;
  font-weight: 600;
}

.rule-item-fields input,
.rule-item-fields select {
  min-width: 0;
  min-height: 44px;
}

.rule-item-fields .field-wide {
  grid-column: 1 / -1;
}

.rule-item-remove {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 44px;
  min-width: 44px;
  height: 44px;
  border: 1px solid var(--border-card);
  border-radius: var(--radius-sm);
  background: transparent;
  color: var(--text-muted);
  cursor: pointer;
}

.rule-item-remove:hover:not(:disabled) {
  color: var(--color-danger);
  border-color: var(--color-danger);
  background: var(--color-danger-bg);
}

.rule-item-remove:disabled {
  opacity: .45;
  cursor: not-allowed;
}

.rule-reference-hint {
  padding: 8px 10px;
  border-radius: var(--radius-sm);
  background: rgba(14, 165, 233, .08);
}

.service-actions-editor {
  display: flex;
  flex-direction: column;
  gap: 12px;
  min-width: 0;
  padding: 14px;
  border: 1px solid var(--border-card);
  border-radius: var(--radius-lg);
  background: var(--bg-surface);
}

.service-actions-heading {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px;
}

.service-actions-heading strong {
  color: var(--text-main);
  font-size: 14px;
}

.service-action-row {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 44px;
  align-items: end;
  gap: 10px;
  padding: 10px;
  border: 1px solid var(--border-card);
  border-radius: var(--radius-md);
  background: rgba(255, 255, 255, 0.025);
}

.service-action-fields {
  display: grid;
  grid-template-columns: minmax(0, 0.8fr) minmax(0, 1.2fr);
  gap: 10px;
  min-width: 0;
}

.service-action-fields label {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-width: 0;
  color: var(--text-muted);
  font-size: 12px;
  font-weight: 600;
}

.service-action-fields input,
.service-action-fields select {
  min-width: 0;
  min-height: 44px;
}

.service-action-remove {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 44px;
  height: 44px;
  border: 1px solid var(--border-card);
  border-radius: var(--radius-sm);
  background: transparent;
  color: var(--text-muted);
  cursor: pointer;
}

.service-action-remove:hover {
  color: var(--color-danger);
  border-color: var(--color-danger);
  background: var(--color-danger-bg);
}

.climate-builder {
  display: flex;
  flex-direction: column;
  gap: 14px;
  padding: 16px;
  border: 1px solid var(--border-card);
  border-radius: var(--radius-lg);
  background: var(--bg-surface);
}

.climate-builder-heading strong {
  color: var(--text-main);
  font-size: 14px;
}

.climate-builder-heading p,
.builder-hint {
  margin: 5px 0 0;
  color: var(--text-muted);
  font-size: 12px;
  line-height: 1.45;
}

.builder-error {
  color: var(--color-danger);
  font-size: 12px;
}

.climate-slots-heading,
.climate-weekdays {
  display: flex;
  flex-wrap: wrap;
  gap: 0.4rem;
  margin: 0.25rem 0 0.9rem;
}

.climate-weekday {
  display: inline-flex;
  align-items: center;
  gap: 0.35rem;
  min-height: 44px;
  padding: 0.4rem 0.65rem;
  border: 1px solid var(--border-color, #d1d5db);
  border-radius: 0.5rem;
  font-size: 0.8rem;
  cursor: pointer;
}

.climate-weekday input {
  accent-color: var(--color-primary, #2563eb);
}

.climate-slot-heading {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}

.climate-slots-heading > div {
  min-width: 0;
}

.climate-slot {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 12px;
  border: 1px solid var(--border-card);
  border-radius: var(--radius-md);
  background: rgba(255, 255, 255, 0.025);
}

.climate-slot-heading strong,
.climate-slots-heading strong {
  color: var(--text-main);
  font-size: 13px;
}

.climate-slot-remove {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  min-height: 44px;
  padding: 8px 10px;
  border: 1px solid var(--border-card);
  border-radius: var(--radius-sm);
  background: transparent;
  color: var(--text-muted);
  cursor: pointer;
}

.climate-slot-remove:hover {
  color: var(--color-danger);
  border-color: var(--color-danger);
}

.climate-rule-preview {
  margin: 0;
  padding: 10px 12px;
  border-radius: var(--radius-md);
  background: rgba(14, 165, 233, 0.08);
  color: var(--text-muted);
  font-size: 12px;
  line-height: 1.5;
}

.climate-rule-preview strong {
  color: var(--text-main);
}

.builder-actions {
  display: flex;
  justify-content: flex-end;
}

.climate-template {
  border-color: rgba(14, 165, 233, 0.35);
  color: var(--primary);
}

.form-group small {
  font-size: 11px;
}

.dsl-textarea {
  width: 100%;
  padding: 12px 14px;
  background: #060913;
  border: 1px solid var(--border-card);
  border-radius: var(--radius-md);
  color: #38bdf8;
  font-family: var(--font-mono);
  font-size: 12px;
  line-height: 1.5;
  resize: vertical;
}

.dsl-textarea:focus {
  border-color: var(--primary);
  outline: none;
}

 .modal-footer {
  display: flex;
  flex-shrink: 0;
  align-items: center;
  justify-content: flex-end;
  gap: 10px;
  margin-top: 8px;
  padding-top: 16px;
  border-top: 1px solid var(--border-subtle);
}

/* Mobile-first modal sizing and safe-area handling. */
.modal-card, .modal-form, .climate-builder, .climate-slot { min-width: 0; }
.dsl-textarea { max-width: 100%; min-width: 0; }
.climate-slot-heading { flex-wrap: wrap; }
@media (max-width: 600px) {
  .modal-backdrop { align-items: flex-end; padding: 0; overflow-y: auto; }
  .modal-card { width: 100%; max-width: none; max-height: calc(100dvh - max(8px, env(safe-area-inset-top))); overflow-y: auto; overscroll-behavior: contain; border-radius: 18px 18px 0 0; padding: 18px 14px max(18px, env(safe-area-inset-bottom)); }
  .modal-header { gap: 10px; margin-bottom: 14px; position: sticky; top: -18px; z-index: 20; padding-block: 8px; background: var(--bg-surface); }
  .header-title { min-width: 0; }
  .modal-form { gap: 14px; }
  .form-row { flex-direction: column; gap: 12px; }
  .climate-builder { padding: 12px; }
  .climate-slots-heading { align-items: flex-start; }
  .climate-weekdays { gap: 6px; }
  .climate-weekday { min-height: 44px; padding: 8px 9px; }
  .climate-slot-remove { min-height: 44px; }
  .service-action-fields { grid-template-columns: minmax(0, 1fr); }
  .rule-item-fields { grid-template-columns: minmax(0, 1fr); }
  .condition-group-picker label { align-items: stretch; flex-direction: column; }
  .condition-group-picker select { width: 100%; }
  .rule-item-fields .field-wide { grid-column: auto; }
  .rule-editor-section { padding: 12px; }
  .rule-item-card { padding: 10px; }
  .rule-editor-heading { align-items: stretch; }
  .rule-editor-heading > button { width: 100%; justify-content: center; }
  .service-action-row { align-items: start; }
  .service-action-remove { align-self: end; }
  .dsl-header { align-items: flex-start; }
  .dsl-actions { flex-wrap: wrap; }
  .dsl-textarea { font-size: 11px; }
  .modal-footer { position: sticky; bottom: calc(-1 * max(18px, env(safe-area-inset-bottom))); margin-inline: -14px; padding: 12px 14px max(12px, env(safe-area-inset-bottom)); background: var(--bg-surface); flex-wrap: wrap; }
  .modal-footer > * { flex: 1 1 120px; }
}
@media (max-width: 360px) {
  .modal-card { padding-inline: 10px; }
  .climate-builder { padding: 10px; }
  .modal-footer { margin-inline: -10px; padding-inline: 10px; }
}

</style>
