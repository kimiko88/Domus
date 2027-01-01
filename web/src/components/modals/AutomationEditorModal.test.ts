import { describe, it, expect, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import AutomationEditorModal from './AutomationEditorModal.vue'
import { apiClient } from '../../api/client'
import { i18n } from '../../locales'

describe('AutomationEditorModal.vue', () => {
  it('renders modal with initial values for editing', () => {
    const existing = {
      id: 'auto_1',
      name: 'Night Mode',
      description: 'Turn off all',
      enabled: true,
      execution_mode: 'single' as const,
      cooldown_seconds: 5,
      triggers: [{ platform: 'time', at: '23:00:00' }],
      conditions: [],
      actions: [{ type: 'service', service: 'turn_off', target_entity_key: 'light.all' }],
      created_at: '',
      updated_at: ''
    }

    const wrapper = mount(AutomationEditorModal, {
      props: {
        isOpen: true,
        automation: existing
      }
    })

    expect((wrapper.find('input[name="auto-name"]').element as HTMLInputElement).value).toBe('Night Mode')
    expect((wrapper.find('textarea[name="dsl-json"]').element as HTMLTextAreaElement).value).toContain('23:00:00')
  })

  it('detects and displays JSON syntax errors', async () => {
    const wrapper = mount(AutomationEditorModal, {
      props: {
        isOpen: true
      }
    })

    await wrapper.find('input[name="auto-name"]').setValue('Test')
    await wrapper.find('textarea[name="dsl-json"]').setValue('{ invalid json here')
    await wrapper.find('form').trigger('submit.prevent')

    expect(wrapper.text()).toContain(i18n.global.t('automations.editor.errors.invalidJson'))
    expect(wrapper.emitted('save')).toBeUndefined()
  })

  it('validates triggers and actions invariants', async () => {
    const wrapper = mount(AutomationEditorModal, {
      props: {
        isOpen: true
      }
    })

    await wrapper.find('input[name="auto-name"]').setValue('Test')
    // Valid JSON but missing triggers or actions
    await wrapper.find('textarea[name="dsl-json"]').setValue(JSON.stringify({
      triggers: [],
      conditions: [],
      actions: []
    }))
    await wrapper.find('form').trigger('submit.prevent')

    expect(wrapper.text()).toContain(i18n.global.t('automations.editor.errors.triggerRequired'))
    expect(wrapper.emitted('save')).toBeUndefined()
  })

  it('emits save with parsed valid data', async () => {
    const wrapper = mount(AutomationEditorModal, {
      props: {
        isOpen: true
      }
    })

    await wrapper.find('input[name="auto-name"]').setValue('Morning Sunlight')
    await wrapper.find('textarea[name="dsl-json"]').setValue(JSON.stringify({
      triggers: [{ platform: 'time', at: '07:00:00' }],
      conditions: [],
      actions: [{ type: 'service', service: 'turn_on', target_entity_key: 'light.bedroom' }]
    }))

    await wrapper.find('form').trigger('submit.prevent')

    expect(wrapper.emitted('save')).toHaveLength(1)
    const saved = wrapper.emitted('save')?.[0]?.[0] as any
    expect(saved.name).toBe('Morning Sunlight')
    expect(saved.triggers).toHaveLength(1)
    expect(saved.actions).toHaveLength(1)
  })
})

it('generates a daily thermostat rule from a temperature sensor', async () => {
  const entities = [
    {
      id: 'sensor-uuid',
      entity_key: 'sensor.room_temperature',
      domain: 'sensor',
      name: 'Temperatura soggiorno',
      state: '18.5',
      attributes: { device_class: 'temperature', unit_of_measurement: '°C' },
      last_changed: '',
      last_updated: ''
    },
    {
      id: 'climate-uuid',
      entity_key: 'climate.living_room',
      domain: 'climate',
      name: 'Termostato soggiorno',
      state: 'auto',
      attributes: { current_temperature: 18.5 },
      last_changed: '',
      last_updated: ''
    }
  ]
  const getSpy = vi.spyOn(apiClient, 'get').mockResolvedValue(entities as any)
  const wrapper = mount(AutomationEditorModal, { props: { isOpen: true } })

  await wrapper.find('[data-testid="climate-program-toggle"]').trigger('click')
  await flushPromises()
  expect(wrapper.find('select[name="climate-sensor"]').exists()).toBe(true)

  await wrapper.find('input[name="climate-time"]').setValue('06:45')
  await wrapper.find('#climate-threshold').setValue('18')
  await wrapper.find('#climate-cold-setpoint').setValue('21.5')
  await wrapper.find('#climate-warm-setpoint').setValue('17.5')
  await wrapper.find('[data-testid="generate-climate-program"]').trigger('click')

  const dsl = JSON.parse((wrapper.find('textarea[name="dsl-json"]').element as HTMLTextAreaElement).value)
  expect(dsl.triggers).toEqual([{
    id: 'climate_slot_1', platform: 'time', at: '06:45:00',
    days: [1, 2, 3, 4, 5, 6, 7]
  }])
  expect(dsl.conditions[0]).toMatchObject({ condition: 'numeric_state', entity_key: 'sensor.room_temperature' })
  expect(dsl.actions[0].choose[0].conditions).toEqual([
    { condition: 'trigger', trigger_id: 'climate_slot_1' }
  ])
  const temperatureChoice = dsl.actions[0].choose[0].sequence[0]
  expect(temperatureChoice.choose[0].conditions[0]).toMatchObject({ below: 18 })
  expect(temperatureChoice.choose[0].sequence[0]).toMatchObject({
    type: 'service',
    service: 'set_temperature',
    target_entity_key: 'climate.living_room',
    params: { temperature: 21.5 }
  })
  expect(temperatureChoice.default[0].params.temperature).toBe(17.5)

  getSpy.mockRestore()
  wrapper.unmount()
})

it('opens the guided sensor program for the thermostat passed from schedules', async () => {
  const entities = [
    {
      id: 'sensor-uuid', entity_key: 'sensor.bedroom_temperature', domain: 'sensor', name: 'Sensore camera', state: '18.5',
      attributes: { device_class: 'temperature', unit_of_measurement: '°C' }, last_changed: '', last_updated: ''
    },
    {
      id: 'climate-tuya', entity_key: 'climate.tuya_hallway', domain: 'climate', name: 'Termostato Tuya ingresso', state: 'on',
      attributes: { target_temperature: 20, current_temperature: 19 }, last_changed: '', last_updated: ''
    }
  ]
  const getSpy = vi.spyOn(apiClient, 'get').mockResolvedValue(entities as any)
  const wrapper = mount(AutomationEditorModal, {
    props: { isOpen: true, openClimateBuilder: true, initialClimateTarget: 'climate.tuya_hallway' }
  })
  await flushPromises()

  expect(wrapper.find('[data-testid="climate-program-toggle"]').exists()).toBe(true)
  expect((wrapper.find('select[name="climate-sensor"]').element as HTMLSelectElement).value).toBe('sensor.bedroom_temperature')
  expect((wrapper.find('select[name="climate-thermostat"]').element as HTMLSelectElement).value).toBe('climate.tuya_hallway')

  getSpy.mockRestore()
  wrapper.unmount()
})


it('supports multiple daily thermostat schedule slots using the same live temperature sensor', async () => {
  const entities = [
    {
      id: 'sensor-uuid',
      entity_key: 'sensor.room_temperature',
      domain: 'sensor',
      name: 'Temperatura soggiorno',
      state: '18.5',
      attributes: { device_class: 'temperature', unit_of_measurement: '°C' },
      last_changed: '',
      last_updated: ''
    },
    {
      id: 'climate-uuid',
      entity_key: 'climate.living_room',
      domain: 'climate',
      name: 'Termostato soggiorno',
      state: 'auto',
      attributes: { current_temperature: 18.5 },
      last_changed: '',
      last_updated: ''
    }
  ]
  const getSpy = vi.spyOn(apiClient, 'get').mockResolvedValue(entities as any)
  const wrapper = mount(AutomationEditorModal, { props: { isOpen: true } })

  await wrapper.find('[data-testid="climate-program-toggle"]').trigger('click')
  await flushPromises()
  await wrapper.find('[data-testid="add-climate-slot"]').trigger('click')

  const timeInputs = wrapper.findAll('input[name="climate-time"]')
  expect(timeInputs).toHaveLength(2)
  await timeInputs[1].setValue('18:30')
  await wrapper.find('#climate-threshold-slot-2').setValue('17')
  await wrapper.find('#climate-cold-setpoint-slot-2').setValue('20')
  await wrapper.find('#climate-warm-setpoint-slot-2').setValue('16')

  const weekdayCheckboxes = wrapper.findAll('.climate-weekday input')
  for (const checkbox of weekdayCheckboxes.slice(12)) {
    await checkbox.setValue(false)
  }
  await wrapper.find('[data-testid="generate-climate-program"]').trigger('click')

  const dsl = JSON.parse((wrapper.find('textarea[name="dsl-json"]').element as HTMLTextAreaElement).value)
  expect(dsl.triggers).toEqual([
    { id: 'climate_slot_1', platform: 'time', at: '07:00:00', days: [1, 2, 3, 4, 5, 6, 7] },
    { id: 'climate_slot_2', platform: 'time', at: '18:30:00', days: [1, 2, 3, 4, 5] }
  ])
  expect(dsl.actions[0].choose).toHaveLength(2)
  expect(dsl.actions[0].choose[1].conditions).toEqual([
    { condition: 'trigger', trigger_id: 'climate_slot_2' }
  ])
  const eveningChoice = dsl.actions[0].choose[1].sequence[0]
  expect(eveningChoice.choose[0].conditions[0]).toMatchObject({ below: 17 })
  expect(eveningChoice.choose[0].sequence[0].params.temperature).toBe(20)
  expect(eveningChoice.default[0].params.temperature).toBe(16)

  getSpy.mockRestore()
  wrapper.unmount()
})

it('rejects duplicate times in a thermostat schedule', async () => {
  const entities = [
    {
      id: 'sensor-uuid',
      entity_key: 'sensor.room_temperature',
      domain: 'sensor',
      name: 'Temperatura soggiorno',
      state: '18.5',
      attributes: { device_class: 'temperature', unit_of_measurement: '°C' },
      last_changed: '',
      last_updated: ''
    },
    {
      id: 'climate-uuid',
      entity_key: 'climate.living_room',
      domain: 'climate',
      name: 'Termostato soggiorno',
      state: 'auto',
      attributes: { current_temperature: 18.5 },
      last_changed: '',
      last_updated: ''
    }
  ]
  const getSpy = vi.spyOn(apiClient, 'get').mockResolvedValue(entities as any)
  const wrapper = mount(AutomationEditorModal, { props: { isOpen: true } })

  await wrapper.find('[data-testid="climate-program-toggle"]').trigger('click')
  await flushPromises()
  await wrapper.find('[data-testid="add-climate-slot"]').trigger('click')
  await wrapper.findAll('input[name="climate-time"]')[1].setValue('07:00')
  await wrapper.find('[data-testid="generate-climate-program"]').trigger('click')

  expect(wrapper.text()).toContain(i18n.global.t('automations.editor.errors.duplicateTime', { time: '07:00' }))
  getSpy.mockRestore()
  wrapper.unmount()
})

it('requires at least one weekday for every thermostat schedule slot', async () => {
  const entities = [
    {
      id: 'sensor-uuid',
      entity_key: 'sensor.room_temperature',
      domain: 'sensor',
      name: 'Temperatura soggiorno',
      state: '18.5',
      attributes: { device_class: 'temperature', unit_of_measurement: '°C' },
      last_changed: '',
      last_updated: ''
    },
    {
      id: 'climate-uuid',
      entity_key: 'climate.living_room',
      domain: 'climate',
      name: 'Termostato soggiorno',
      state: 'auto',
      attributes: { current_temperature: 18.5 },
      last_changed: '',
      last_updated: ''
    }
  ]
  const getSpy = vi.spyOn(apiClient, 'get').mockResolvedValue(entities as any)
  const wrapper = mount(AutomationEditorModal, { props: { isOpen: true } })

  await wrapper.find('[data-testid="climate-program-toggle"]').trigger('click')
  await flushPromises()
  for (const checkbox of wrapper.findAll('.climate-weekday input')) {
    await checkbox.setValue(false)
  }
  await wrapper.find('[data-testid="generate-climate-program"]').trigger('click')

  expect(wrapper.text()).toContain(i18n.global.t('automations.editor.errors.dayRequired'))
  getSpy.mockRestore()
  wrapper.unmount()
})

it('allows the same time on disjoint weekdays in a thermostat schedule', async () => {
  const entities = [
    {
      id: 'sensor-uuid',
      entity_key: 'sensor.room_temperature',
      domain: 'sensor',
      name: 'Temperatura soggiorno',
      state: '18.5',
      attributes: { device_class: 'temperature', unit_of_measurement: '°C' },
      last_changed: '',
      last_updated: ''
    },
    {
      id: 'climate-uuid',
      entity_key: 'climate.living_room',
      domain: 'climate',
      name: 'Termostato soggiorno',
      state: 'auto',
      attributes: { current_temperature: 18.5 },
      last_changed: '',
      last_updated: ''
    }
  ]
  const getSpy = vi.spyOn(apiClient, 'get').mockResolvedValue(entities as any)
  const wrapper = mount(AutomationEditorModal, { props: { isOpen: true } })

  await wrapper.find('[data-testid="climate-program-toggle"]').trigger('click')
  await flushPromises()
  await wrapper.find('[data-testid="add-climate-slot"]').trigger('click')
  await wrapper.findAll('input[name="climate-time"]')[1].setValue('07:00')

  const weekdayCheckboxes = wrapper.findAll('.climate-weekday input')
  for (const checkbox of [...weekdayCheckboxes.slice(5, 7), ...weekdayCheckboxes.slice(7, 12)]) {
    await checkbox.setValue(false)
  }
  await wrapper.find('[data-testid="generate-climate-program"]').trigger('click')

  expect(wrapper.text()).not.toContain(i18n.global.t('automations.editor.errors.duplicateTime', { time: '07:00' }))
  const dsl = JSON.parse((wrapper.find('textarea[name="dsl-json"]').element as HTMLTextAreaElement).value)
  expect(dsl.triggers[0].at).toBe('07:00:00')
  expect(dsl.triggers[0].days).toEqual([1, 2, 3, 4, 5])
  expect(dsl.triggers[1].at).toBe('07:00:00')
  expect(dsl.triggers[1].days).toEqual([6, 7])

  getSpy.mockRestore()
  wrapper.unmount()
})


it('generates weekly Comfort Eco Night thermostat profile automations', async () => {
  const entities = [{
    id: 'climate-uuid',
    entity_key: 'climate.living_room',
    domain: 'climate',
    name: 'Termostato soggiorno',
    state: 'heat',
    attributes: { current_temperature: 19, target_temperature: 20 },
    last_changed: '',
    last_updated: ''
  }]
  const getSpy = vi.spyOn(apiClient, 'get').mockResolvedValue(entities as any)
  const wrapper = mount(AutomationEditorModal, { props: { isOpen: true } })

  await wrapper.find('[data-testid="climate-program-toggle"]').trigger('click')
  await flushPromises()
  await wrapper.find('#profile-override-duration').setValue('90')
  await wrapper.find('[data-testid="generate-climate-profiles"]').trigger('click')

  const dsl = JSON.parse((wrapper.find('textarea[name="dsl-json"]').element as HTMLTextAreaElement).value)
  expect(dsl.triggers.map((trigger: any) => trigger.at)).toEqual(['07:00:00', '09:00:00', '18:00:00', '22:30:00'])
  expect(dsl.triggers.every((trigger: any) => trigger.days.length === 7)).toBe(true)
  expect(dsl.actions[0].choose.map((branch: any) => branch.sequence[0].profile)).toEqual(['comfort', 'eco', 'comfort', 'night'])
  expect(dsl.actions[0].choose[0].sequence[0].duration_minutes).toBe(90)

  getSpy.mockRestore()
  wrapper.unmount()
})


it('lets users add, edit and remove simple service actions without changing the trigger', async () => {
  const wrapper = mount(AutomationEditorModal, { props: { isOpen: true } })

  await wrapper.find('[data-testid="service-action-target-0"]').setValue('switch.hallway')
  await wrapper.find('[data-testid="service-action-service-0"]').setValue('turn_off')
  await wrapper.find('[data-testid="add-service-action"]').trigger('click')

  let dsl = JSON.parse((wrapper.find('textarea[name="dsl-json"]').element as HTMLTextAreaElement).value)
  expect(dsl.triggers).toEqual([{ platform: 'state', entity_key: 'binary_sensor.motion', to: 'on' }])
  expect(dsl.actions).toHaveLength(2)
  expect(dsl.actions[0]).toMatchObject({
    type: 'service', service: 'turn_off', target_entity_key: 'switch.hallway'
  })
  expect(dsl.actions[1]).toMatchObject({
    type: 'service', service: 'turn_on', target_entity_key: ''
  })

  await wrapper.find('[data-testid="remove-service-action-1"]').trigger('click')
  dsl = JSON.parse((wrapper.find('textarea[name="dsl-json"]').element as HTMLTextAreaElement).value)
  expect(dsl.actions).toHaveLength(1)
  expect(dsl.actions[0].target_entity_key).toBe('switch.hallway')
})

it('keeps nested advanced actions in the JSON editor instead of flattening them', async () => {
  const automation = {
    id: 'advanced-rule', name: 'Advanced rule', enabled: true,
    execution_mode: 'single' as const, cooldown_seconds: 0,
    triggers: [{ platform: 'time', at: '08:00:00' }],
    conditions: [],
    actions: [{
      type: 'choose',
      choose: [{
        conditions: [{ condition: 'trigger', trigger_id: 'morning' }],
        sequence: [{ type: 'service', service: 'turn_on', target_entity_key: 'light.kitchen' }]
      }]
    }],
    created_at: '', updated_at: ''
  }
  const wrapper = mount(AutomationEditorModal, { props: { isOpen: true, automation } })

  expect(wrapper.find('[data-testid="advanced-actions-hint"]').exists()).toBe(true)
  expect(wrapper.find('[data-testid="add-service-action"]').exists()).toBe(false)
  const dsl = JSON.parse((wrapper.find('textarea[name="dsl-json"]').element as HTMLTextAreaElement).value)
  expect(dsl.actions[0].type).toBe('choose')
  expect(dsl.actions[0].choose[0].sequence[0].target_entity_key).toBe('light.kitchen')
})

it('rejects cooldown values outside the supported 0–86400 second range', async () => {
  const wrapper = mount(AutomationEditorModal, { props: { isOpen: true } })
  await wrapper.find('input[name="auto-name"]').setValue('Cooldown validation')
  await wrapper.find('#cooldown').setValue('-1')
  await wrapper.find('form').trigger('submit.prevent')

  expect(wrapper.text()).toContain(i18n.global.t('automations.editor.errors.cooldownRange'))
  expect(wrapper.emitted('save')).toBeUndefined()
})


it('adds and edits simple triggers and conditions without changing existing actions', async () => {
  const wrapper = mount(AutomationEditorModal, { props: { isOpen: true } })

  await wrapper.find('[data-testid="trigger-entity-0"]').setValue('binary_sensor.front_door')
  await wrapper.find('[data-testid="trigger-platform-0"]').setValue('numeric_state')
  await wrapper.find('[data-testid="trigger-entity-0"]').setValue('sensor.hall_temperature')
  await wrapper.find('[data-testid="add-trigger"]').trigger('click')
  await wrapper.find('[data-testid="trigger-platform-1"]').setValue('time')
  await wrapper.find('[data-testid="trigger-time-1"]').setValue('06:30')

  const dayCheckboxes = wrapper.findAll('.rule-weekdays input')
  expect(dayCheckboxes).toHaveLength(7)
  await dayCheckboxes[0].setValue(false)

  await wrapper.find('[data-testid="add-condition"]').trigger('click')
  await wrapper.find('[data-testid="condition-entity-0"]').setValue('binary_sensor.window')
  await wrapper.find('[data-testid="condition-type-0"]').setValue('numeric_state')
  await wrapper.find('[data-testid="condition-entity-0"]').setValue('sensor.humidity')
  await wrapper.find('[data-testid="condition-row-0"] input[type="number"]').setValue('40')

  const dsl = JSON.parse((wrapper.find('textarea[name="dsl-json"]').element as HTMLTextAreaElement).value)
  expect(dsl.triggers[0]).toMatchObject({
    platform: 'numeric_state', entity_key: 'sensor.hall_temperature', above: 20
  })
  expect(dsl.triggers[1]).toMatchObject({
    id: 'trigger_2', platform: 'time', at: '06:30'
  })
  expect(dsl.triggers[1].days).toEqual([2, 3, 4, 5, 6, 7])
  expect(dsl.conditions[0]).toMatchObject({
    condition: 'numeric_state', entity_key: 'sensor.humidity', above: 40
  })
  expect(dsl.actions).toEqual([
    { type: 'service', service: 'turn_on', target_entity_key: 'light.living_room' }
  ])
})

it('preserves advanced logical conditions instead of flattening them into simple rows', async () => {
  const automation = {
    id: 'logical-rule', name: 'Logical rule', enabled: true,
    execution_mode: 'single' as const, cooldown_seconds: 0,
    triggers: [{ platform: 'state', entity_key: 'binary_sensor.motion', to: 'on' }],
    conditions: [{
      condition: 'and',
      conditions: [
        { condition: 'state', entity_key: 'light.hall', state: 'off' },
        { condition: 'not', conditions: [{ condition: 'state', entity_key: 'binary_sensor.window', state: 'on' }] }
      ]
    }],
    actions: [{ type: 'service', service: 'turn_on', target_entity_key: 'light.hall' }],
    created_at: '', updated_at: ''
  }
  const wrapper = mount(AutomationEditorModal, { props: { isOpen: true, automation } })

  expect(wrapper.find('[data-testid="advanced-conditions-hint"]').exists()).toBe(true)
  expect(wrapper.find('[data-testid="add-condition"]').exists()).toBe(false)
  const dsl = JSON.parse((wrapper.find('textarea[name="dsl-json"]').element as HTMLTextAreaElement).value)
  expect(dsl.conditions[0].condition).toBe('and')
  expect(dsl.conditions[0].conditions[1].condition).toBe('not')
})

it('prevents removing a trigger referenced by a choose action', async () => {
  const automation = {
    id: 'referenced-trigger', name: 'Referenced trigger', enabled: true,
    execution_mode: 'single' as const, cooldown_seconds: 0,
    triggers: [{ id: 'door_opened', platform: 'state', entity_key: 'binary_sensor.door', to: 'on' }],
    conditions: [],
    actions: [{
      type: 'choose',
      choose: [{
        conditions: [{ condition: 'trigger', trigger_id: 'door_opened' }],
        sequence: [{ type: 'service', service: 'turn_on', target_entity_key: 'light.entry' }]
      }]
    }],
    created_at: '', updated_at: ''
  }
  const wrapper = mount(AutomationEditorModal, { props: { isOpen: true, automation } })

  const remove = wrapper.find('[data-testid="remove-trigger-0"]')
  expect(remove.element.hasAttribute('disabled')).toBe(true)
  expect(wrapper.text()).toContain(i18n.global.t('automations.editor.triggerReferenced'))
  expect(JSON.parse((wrapper.find('textarea[name="dsl-json"]').element as HTMLTextAreaElement).value).triggers[0].id).toBe('door_opened')
})

it('blocks saving a simple trigger with no entity target', async () => {
  const wrapper = mount(AutomationEditorModal, { props: { isOpen: true } })
  await wrapper.find('input[name="auto-name"]').setValue('Trigger validation')
  await wrapper.find('[data-testid="trigger-entity-0"]').setValue('')
  await wrapper.find('form').trigger('submit.prevent')

  expect(wrapper.text()).toContain(i18n.global.t('automations.editor.errors.triggerIncomplete'))
  expect(wrapper.emitted('save')).toBeUndefined()
})


it('lets older rules without a conditions property add their first condition', async () => {
  const automation = {
    id: 'legacy-rule', name: 'Legacy rule', enabled: true,
    execution_mode: 'single' as const, cooldown_seconds: 0,
    triggers: [{ platform: 'time', at: '08:00:00' }],
    actions: [{ type: 'service', service: 'turn_on', target_entity_key: 'light.kitchen' }],
    created_at: '', updated_at: ''
  }
  const wrapper = mount(AutomationEditorModal, { props: { isOpen: true, automation } })

  expect(wrapper.find('[data-testid="add-condition"]').exists()).toBe(true)
  await wrapper.find('[data-testid="add-condition"]').trigger('click')

  const dsl = JSON.parse((wrapper.find('textarea[name="dsl-json"]').element as HTMLTextAreaElement).value)
  expect(dsl.conditions).toHaveLength(1)
  expect(dsl.conditions[0]).toMatchObject({
    condition: 'state', entity_key: '', state: 'on'
  })
})


it('keeps at least one weekday selected for a weekly time trigger', async () => {
  const wrapper = mount(AutomationEditorModal, { props: { isOpen: true } })
  await wrapper.find('[data-testid="trigger-platform-0"]').setValue('time')

  for (let index = 0; index < 6; index += 1) {
    await wrapper.findAll('.rule-weekdays input')[index].setValue(false)
  }
  const lastDay = wrapper.findAll('.rule-weekdays input')[6]
  await lastDay.setValue(false)

  expect((lastDay.element as HTMLInputElement).checked).toBe(true)
  const dsl = JSON.parse((wrapper.find('textarea[name="dsl-json"]').element as HTMLTextAreaElement).value)
  expect(dsl.triggers[0].days).toEqual([7])
  wrapper.unmount()
})

it('edits simple root conditions as AND, OR or NOT without losing their fields', async () => {
  const wrapper = mount(AutomationEditorModal, { props: { isOpen: true } })

  await wrapper.find('[data-testid="add-condition"]').trigger('click')
  await wrapper.find('[data-testid="condition-entity-0"]').setValue('binary_sensor.window')
  await wrapper.find('[data-testid="add-condition"]').trigger('click')
  await wrapper.find('[data-testid="condition-entity-1"]').setValue('binary_sensor.motion')

  const groupMode = wrapper.find('[data-testid="condition-group-mode"]')
  expect(groupMode.exists()).toBe(true)
  await groupMode.setValue('or')

  let dsl = JSON.parse((wrapper.find('textarea[name="dsl-json"]').element as HTMLTextAreaElement).value)
  expect(dsl.conditions).toEqual([{
    condition: 'or',
    conditions: [
      { condition: 'state', entity_key: 'binary_sensor.window', state: 'on' },
      { condition: 'state', entity_key: 'binary_sensor.motion', state: 'on' }
    ]
  }])
  await wrapper.find('[data-testid="remove-condition-1"]').trigger('click')
  await groupMode.setValue('not')
  dsl = JSON.parse((wrapper.find('textarea[name="dsl-json"]').element as HTMLTextAreaElement).value)
  expect(dsl.conditions).toEqual([{
    condition: 'not',
    conditions: [{ condition: 'state', entity_key: 'binary_sensor.window', state: 'on' }]
  }])

  await groupMode.setValue('and')
  dsl = JSON.parse((wrapper.find('textarea[name="dsl-json"]').element as HTMLTextAreaElement).value)
  expect(dsl.conditions).toEqual([{ condition: 'state', entity_key: 'binary_sensor.window', state: 'on' }])
  wrapper.unmount()
})

it('prevents selecting NOT for multiple conditions and rejects invalid NOT cardinality', async () => {
  const wrapper = mount(AutomationEditorModal, { props: { isOpen: true } })
  await wrapper.find('[data-testid="add-condition"]').trigger('click')
  await wrapper.find('[data-testid="add-condition"]').trigger('click')

  const groupMode = wrapper.find('[data-testid="condition-group-mode"]')
  expect(groupMode.find('option[value="not"]').attributes('disabled')).toBeDefined()

  const currentDsl = JSON.parse((wrapper.find('textarea[name="dsl-json"]').element as HTMLTextAreaElement).value)
  currentDsl.conditions = [{ condition: 'not', conditions: currentDsl.conditions }]
  await wrapper.find('textarea[name="dsl-json"]').setValue(JSON.stringify(currentDsl))
  await wrapper.find('input[name="auto-name"]').setValue('Invalid NOT cardinality')
  await wrapper.find('form').trigger('submit.prevent')

  expect(wrapper.text()).toContain(i18n.global.t('automations.editor.errors.conditionGroupIncomplete'))
  expect(wrapper.emitted('save')).toBeUndefined()
  wrapper.unmount()
})

it('rejects numeric conditions with inverted thresholds before sending them to the backend', async () => {
  const wrapper = mount(AutomationEditorModal, { props: { isOpen: true } })
  await wrapper.find('[data-testid="add-condition"]').trigger('click')
  await wrapper.find('[data-testid="condition-type-0"]').setValue('numeric_state')
  await wrapper.find('[data-testid="condition-entity-0"]').setValue('sensor.hall_temperature')
  const bounds = wrapper.findAll('[data-testid="condition-row-0"] input[type="number"]')
  await bounds[0].setValue('25')
  await bounds[1].setValue('18')
  await wrapper.find('input[name="auto-name"]').setValue('Invalid numeric condition')
  await wrapper.find('form').trigger('submit.prevent')

  expect(wrapper.text()).toContain(i18n.global.t('automations.editor.errors.conditionIncomplete'))
  expect(wrapper.emitted('save')).toBeUndefined()
  wrapper.unmount()
})

})

