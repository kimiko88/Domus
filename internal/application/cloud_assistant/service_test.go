package cloud_assistant_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	appCloud "github.com/domus-hub/domus/internal/application/cloud_assistant"
	domainCloud "github.com/domus-hub/domus/internal/domain/cloud_assistant"
	"github.com/domus-hub/domus/internal/domain/entity"
	"github.com/domus-hub/domus/internal/infrastructure/eventbus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type mockEntityRepo struct {
	items map[string]*entity.Entity
}

func newMockEntityRepo() *mockEntityRepo {
	return &mockEntityRepo{
		items: map[string]*entity.Entity{
			"light.living_room": {
				ID:         "light.living_room",
				Name:       "Luce Soggiorno",
				Domain:     "light",
				State:      `"on"`,
				Attributes: `{"brightness": 204.0}`,
			},
			"switch.coffee": {
				ID:     "switch.coffee",
				Name:   "Macchina Caffè",
				Domain: "switch",
				State:  `"off"`,
			},
			"climate.bedroom": {
				ID:         "climate.bedroom",
				Name:       "Termostato Camera",
				Domain:     "climate",
				State:      `"auto"`,
				Attributes: `{"temperature": 21.5, "current_temperature": 20.2}`,
			},
		},
	}
}

func (m *mockEntityRepo) Create(ctx context.Context, e *entity.Entity) error {
	m.items[e.ID] = e
	return nil
}

func (m *mockEntityRepo) GetByID(ctx context.Context, id string) (*entity.Entity, error) {
	if it, ok := m.items[id]; ok {
		return it, nil
	}
	return nil, entity.ErrEntityNotFound
}

func (m *mockEntityRepo) GetByKey(ctx context.Context, key string) (*entity.Entity, error) {
	for _, it := range m.items {
		if it.EntityKey == key {
			return it, nil
		}
	}
	return nil, entity.ErrEntityNotFound
}

func (m *mockEntityRepo) List(ctx context.Context, filter entity.ListFilter) ([]*entity.Entity, error) {
	res := make([]*entity.Entity, 0, len(m.items))
	for _, it := range m.items {
		if filter.Domain != "" && it.Domain != filter.Domain {
			continue
		}
		res = append(res, it)
	}
	return res, nil
}

func (m *mockEntityRepo) Update(ctx context.Context, e *entity.Entity) error {
	m.items[e.ID] = e
	return nil
}

func (m *mockEntityRepo) UpdateState(ctx context.Context, id string, stateJSON, attributesJSON string, available bool, at time.Time) error {
	if it, ok := m.items[id]; ok {
		it.State = stateJSON
		it.Attributes = attributesJSON
		it.Available = available
		it.LastUpdatedAt = at
		return nil
	}
	return entity.ErrEntityNotFound
}

func (m *mockEntityRepo) Delete(ctx context.Context, id string) error {
	delete(m.items, id)
	return nil
}

func TestCloudAssistant_AlexaDirectives(t *testing.T) {
	repo := newMockEntityRepo()
	bus := eventbus.NewMemoryBus(eventbus.Config{BufferSize: 64, Workers: 1})
	svc := appCloud.NewService(repo, bus, "test-cloud-token-0123456789abcdef", true)

	assert.True(t, svc.ValidateToken("Bearer test-cloud-token-0123456789abcdef"))
	assert.False(t, svc.ValidateToken("Bearer wrong-token"))

	// 1. Alexa.Discovery
	discoveryPayload := []byte(`{
		"directive": {
			"header": {
				"namespace": "Alexa.Discovery",
				"name": "Discover",
				"payloadVersion": "3",
				"messageId": "msg-1",
				"correlationToken": "token-1"
			},
			"payload": {}
		}
	}`)
	resp, err := svc.HandleAlexa(context.Background(), discoveryPayload)
	require.NoError(t, err)
	assert.Equal(t, "Discover.Response", resp.Event.Header.Name)
	assert.Equal(t, "token-1", resp.Event.Header.CorrelationToken)

	// 2. Alexa.PowerController TurnOn
	powerOnPayload := []byte(`{
		"directive": {
			"header": {
				"namespace": "Alexa.PowerController",
				"name": "TurnOn",
				"payloadVersion": "3",
				"messageId": "msg-2",
				"correlationToken": "token-2"
			},
			"endpoint": {
				"endpointId": "switch.coffee"
			},
			"payload": {}
		}
	}`)
	resp, err = svc.HandleAlexa(context.Background(), powerOnPayload)
	require.NoError(t, err)
	assert.Equal(t, "Response", resp.Event.Header.Name)
	require.NotNil(t, resp.Context)
	assert.Equal(t, "ON", resp.Context.Properties[0].Value)

	// 3. Alexa.BrightnessController SetBrightness
	brightPayload := []byte(`{
		"directive": {
			"header": {
				"namespace": "Alexa.BrightnessController",
				"name": "SetBrightness",
				"payloadVersion": "3",
				"messageId": "msg-3",
				"correlationToken": "token-3"
			},
			"endpoint": {
				"endpointId": "light.living_room"
			},
			"payload": {
				"brightness": 75
			}
		}
	}`)
	resp, err = svc.HandleAlexa(context.Background(), brightPayload)
	require.NoError(t, err)
	assert.Equal(t, "Response", resp.Event.Header.Name)
	assert.Equal(t, 75, resp.Context.Properties[0].Value)

	// 4. Alexa.ThermostatController SetTargetTemperature
	thermoPayload := []byte(`{
		"directive": {
			"header": {
				"namespace": "Alexa.ThermostatController",
				"name": "SetTargetTemperature",
				"payloadVersion": "3",
				"messageId": "msg-4",
				"correlationToken": "token-4"
			},
			"endpoint": {
				"endpointId": "climate.bedroom"
			},
			"payload": {
				"targetSetpoint": {
					"value": 22.0,
					"scale": "CELSIUS"
				}
			}
		}
	}`)
	resp, err = svc.HandleAlexa(context.Background(), thermoPayload)
	require.NoError(t, err)
	assert.Equal(t, "Response", resp.Event.Header.Name)

	// 5. Alexa ReportState
	reportPayload := []byte(`{
		"directive": {
			"header": {
				"namespace": "Alexa",
				"name": "ReportState",
				"payloadVersion": "3",
				"messageId": "msg-5",
				"correlationToken": "token-5"
			},
			"endpoint": {
				"endpointId": "light.living_room"
			},
			"payload": {}
		}
	}`)
	resp, err = svc.HandleAlexa(context.Background(), reportPayload)
	require.NoError(t, err)
	assert.Equal(t, "StateReport", resp.Event.Header.Name)
	assert.Equal(t, "ON", resp.Context.Properties[0].Value)
}

func TestCloudAssistant_GoogleActions(t *testing.T) {
	repo := newMockEntityRepo()
	bus := eventbus.NewMemoryBus(eventbus.Config{BufferSize: 64, Workers: 1})
	svc := appCloud.NewService(repo, bus, "test-cloud-token-0123456789abcdef", true)

	// 1. SYNC
	syncReq := &domainCloud.GoogleRequest{
		RequestID: "req-sync-1",
		Inputs: []domainCloud.GoogleRequestInput{
			{Intent: "action.devices.SYNC"},
		},
	}
	resp, err := svc.HandleGoogle(context.Background(), syncReq)
	require.NoError(t, err)
	assert.Equal(t, "req-sync-1", resp.RequestID)

	// 2. QUERY
	queryPayload, _ := json.Marshal(map[string]any{
		"devices": []map[string]string{
			{"id": "light.living_room"},
			{"id": "switch.coffee"},
		},
	})
	queryReq := &domainCloud.GoogleRequest{
		RequestID: "req-query-1",
		Inputs: []domainCloud.GoogleRequestInput{
			{Intent: "action.devices.QUERY", Payload: queryPayload},
		},
	}
	resp, err = svc.HandleGoogle(context.Background(), queryReq)
	require.NoError(t, err)
	assert.Equal(t, "req-query-1", resp.RequestID)

	// 3. EXECUTE
	executePayload, _ := json.Marshal(map[string]any{
		"commands": []map[string]any{
			{
				"devices": []map[string]string{{"id": "switch.coffee"}},
				"execution": []map[string]any{
					{
						"command": "action.devices.commands.OnOff",
						"params":  map[string]any{"on": true},
					},
				},
			},
		},
	})
	execReq := &domainCloud.GoogleRequest{
		RequestID: "req-exec-1",
		Inputs: []domainCloud.GoogleRequestInput{
			{Intent: "action.devices.EXECUTE", Payload: executePayload},
		},
	}
	resp, err = svc.HandleGoogle(context.Background(), execReq)
	require.NoError(t, err)
	assert.Equal(t, "req-exec-1", resp.RequestID)
}

func TestCloudAssistant_Disabled(t *testing.T) {
	repo := newMockEntityRepo()
	bus := eventbus.NewMemoryBus(eventbus.Config{BufferSize: 16, Workers: 1})
	svc := appCloud.NewService(repo, bus, "my-token", false)

	_, err := svc.HandleAlexa(context.Background(), []byte(`{}`))
	assert.ErrorIs(t, err, appCloud.ErrCloudDisabled)

	_, err = svc.HandleGoogle(context.Background(), &domainCloud.GoogleRequest{})
	assert.ErrorIs(t, err, appCloud.ErrCloudDisabled)
}

func TestCloudAssistant_EmptyTokenFailsClosed(t *testing.T) {
	svc := appCloud.NewService(newMockEntityRepo(), nil, "", true)
	assert.False(t, svc.ValidateToken(""))
	assert.False(t, svc.ValidateToken("Bearer any-value"))
	_, err := svc.HandleAlexa(context.Background(), []byte(`{}`))
	assert.ErrorIs(t, err, appCloud.ErrCloudDisabled)
}

func TestCloudAssistant_ThermostatStateIsReportedToSmartHome(t *testing.T) {
	repo := newMockEntityRepo()
	bus := eventbus.NewMemoryBus(eventbus.Config{BufferSize: 32, Workers: 1})
	defer bus.Close()
	svc := appCloud.NewService(repo, bus, "thermostat-token-0123456789abcdef", true)

	alexaPayload := []byte(`{
		"directive": {
			"header": {
				"namespace": "Alexa",
				"name": "ReportState",
				"payloadVersion": "3",
				"messageId": "thermostat-report",
				"correlationToken": "thermostat-token-0123456789abcdef"
			},
			"endpoint": {"endpointId": "climate.bedroom"},
			"payload": {}
		}
	}`)
	alexaResponse, err := svc.HandleAlexa(context.Background(), alexaPayload)
	require.NoError(t, err)
	require.NotNil(t, alexaResponse.Context)
	require.Len(t, alexaResponse.Context.Properties, 3)

	alexaProperties := make(map[string]any)
	for _, property := range alexaResponse.Context.Properties {
		alexaProperties[property.Namespace+"."+property.Name] = property.Value
	}
	setpoint, ok := alexaProperties["Alexa.ThermostatController.targetSetpoint"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, 21.5, setpoint["value"])
	assert.Equal(t, "CELSIUS", setpoint["scale"])
	ambient, ok := alexaProperties["Alexa.TemperatureSensor.temperature"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, 20.2, ambient["value"])

	queryPayload, err := json.Marshal(map[string]any{
		"devices": []map[string]string{{"id": "climate.bedroom"}},
	})
	require.NoError(t, err)
	googleResponse, err := svc.HandleGoogle(context.Background(), &domainCloud.GoogleRequest{
		RequestID: "thermostat-query",
		Inputs: []domainCloud.GoogleRequestInput{{
			Intent:  "action.devices.QUERY",
			Payload: queryPayload,
		}},
	})
	require.NoError(t, err)

	googlePayload, ok := googleResponse.Payload.(map[string]any)
	require.True(t, ok)
	devices, ok := googlePayload["devices"].(map[string]any)
	require.True(t, ok)
	status, ok := devices["climate.bedroom"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, 21.5, status["thermostatTemperatureSetpoint"])
	assert.Equal(t, 20.2, status["thermostatTemperatureAmbient"])
	assert.Equal(t, "C", status["thermostatTemperatureUnit"])
}

func TestCloudAssistant_AlexaConvertsFahrenheitSetpointToCelsius(t *testing.T) {
	repo := newMockEntityRepo()
	bus := eventbus.NewMemoryBus(eventbus.Config{BufferSize: 16, Workers: 1})
	defer bus.Close()
	svc := appCloud.NewService(repo, bus, "thermostat-token-0123456789abcdef", true)

	payload := []byte(`{
		"directive": {
			"header": {
				"namespace": "Alexa.ThermostatController",
				"name": "SetTargetTemperature",
				"payloadVersion": "3",
				"messageId": "fahrenheit-setpoint",
				"correlationToken": "fahrenheit-token"
			},
			"endpoint": {"endpointId": "climate.bedroom"},
			"payload": {
				"targetSetpoint": {"value": 72, "scale": "FAHRENHEIT"}
			}
		}
	}`)
	response, err := svc.HandleAlexa(context.Background(), payload)
	require.NoError(t, err)
	require.NotNil(t, response.Context)
	require.Len(t, response.Context.Properties, 1)
	value, ok := response.Context.Properties[0].Value.(map[string]any)
	require.True(t, ok)
	assert.InDelta(t, 22.2222, value["value"], 0.001)
	assert.Equal(t, "CELSIUS", value["scale"])
}

func TestCloudAssistant_ThermostatModesAreAdvertisedAndQueryable(t *testing.T) {
	svc := appCloud.NewService(newMockEntityRepo(), nil, "thermostat-token-0123456789abcdef", true)

	googleSync, err := svc.HandleGoogle(context.Background(), &domainCloud.GoogleRequest{
		RequestID: "thermostat-sync",
		Inputs:    []domainCloud.GoogleRequestInput{{Intent: "action.devices.SYNC"}},
	})
	require.NoError(t, err)
	syncPayload, ok := googleSync.Payload.(map[string]any)
	require.True(t, ok)
	devices, ok := syncPayload["devices"].([]domainCloud.GoogleDevice)
	require.True(t, ok)
	var thermostat *domainCloud.GoogleDevice
	for i := range devices {
		if devices[i].ID == "climate.bedroom" {
			thermostat = &devices[i]
			break
		}
	}
	require.NotNil(t, thermostat)
	modes, ok := thermostat.Attributes["availableThermostatModes"].([]string)
	require.True(t, ok)
	assert.Equal(t, []string{"off", "heat", "cool", "auto"}, modes)
	rangeAttrs, ok := thermostat.Attributes["thermostatTemperatureRange"].(map[string]any)
	require.True(t, ok)
	assert.InDelta(t, 5.0, rangeAttrs["minThresholdCelsius"], 0.001)
	assert.InDelta(t, 35.0, rangeAttrs["maxThresholdCelsius"], 0.001)

	alexaDiscovery, err := svc.HandleAlexa(context.Background(), []byte(`{
		"directive":{"header":{"namespace":"Alexa.Discovery","name":"Discover","payloadVersion":"3","messageId":"discover-mode","correlationToken":"mode-token"},"payload":{}}
	}`))
	require.NoError(t, err)
	require.NotEmpty(t, alexaDiscovery.Event.Payload)
	payload, ok := alexaDiscovery.Event.Payload.(map[string]any)
	require.True(t, ok)
	endpoints, ok := payload["endpoints"].([]domainCloud.AlexaDiscoveredEndpoint)
	require.True(t, ok)
	var foundModeCapability bool
	for _, endpoint := range endpoints {
		if endpoint.EndpointID != "climate.bedroom" {
			continue
		}
		for _, capability := range endpoint.Capabilities {
			if capability.Interface == "Alexa.ThermostatController" {
				require.NotNil(t, capability.Configuration)
				assert.NotEmpty(t, capability.Configuration["supportedModes"])
				foundModeCapability = true
			}
		}
	}
	assert.True(t, foundModeCapability, "Alexa discovery should advertise thermostat modes")
}

func TestCloudAssistant_GoogleCanSetThermostatMode(t *testing.T) {
	bus := eventbus.NewMemoryBus(eventbus.Config{BufferSize: 16, Workers: 1})
	defer bus.Close()
	svc := appCloud.NewService(newMockEntityRepo(), bus, "thermostat-token-0123456789abcdef", true)

	payload, err := json.Marshal(map[string]any{
		"commands": []map[string]any{{
			"devices": []map[string]string{{"id": "climate.bedroom"}},
			"execution": []map[string]any{{
				"command": "action.devices.commands.ThermostatSetMode",
				"params":  map[string]any{"thermostatMode": "heat"},
			}},
		}},
	})
	require.NoError(t, err)
	response, err := svc.HandleGoogle(context.Background(), &domainCloud.GoogleRequest{
		RequestID: "thermostat-mode-execute",
		Inputs:    []domainCloud.GoogleRequestInput{{Intent: "action.devices.EXECUTE", Payload: payload}},
	})
	require.NoError(t, err)
	encoded, err := json.Marshal(response.Payload)
	require.NoError(t, err)
	var responsePayload map[string]any
	require.NoError(t, json.Unmarshal(encoded, &responsePayload))
	commands, ok := responsePayload["commands"].([]any)
	require.True(t, ok)
	require.Len(t, commands, 1)
	command, ok := commands[0].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "SUCCESS", command["status"])
	states, ok := command["states"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "heat", states["thermostatMode"])
}

func TestCloudAssistant_GoogleRejectsNonClimateThermostatTarget(t *testing.T) {
	bus := eventbus.NewMemoryBus(eventbus.Config{BufferSize: 16, Workers: 1})
	defer bus.Close()
	svc := appCloud.NewService(newMockEntityRepo(), bus, "thermostat-token-0123456789abcdef", true)

	payload, err := json.Marshal(map[string]any{
		"commands": []map[string]any{{
			"devices": []map[string]string{{"id": "switch.coffee"}},
			"execution": []map[string]any{{
				"command": "action.devices.commands.ThermostatSetMode",
				"params":  map[string]any{"thermostatMode": "heat"},
			}},
		}},
	})
	require.NoError(t, err)
	_, err = svc.HandleGoogle(context.Background(), &domainCloud.GoogleRequest{
		RequestID: "invalid-thermostat-target",
		Inputs:    []domainCloud.GoogleRequestInput{{Intent: "action.devices.EXECUTE", Payload: payload}},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "cannot perform this action")
}

func TestCloudAssistant_GoogleRejectsOutOfRangeThermostatSetpoint(t *testing.T) {
	bus := eventbus.NewMemoryBus(eventbus.Config{BufferSize: 16, Workers: 1})
	defer bus.Close()
	svc := appCloud.NewService(newMockEntityRepo(), bus, "thermostat-token-0123456789abcdef", true)

	payload, err := json.Marshal(map[string]any{
		"commands": []map[string]any{{
			"devices": []map[string]string{{"id": "climate.bedroom"}},
			"execution": []map[string]any{{
				"command": "action.devices.commands.ThermostatTemperatureSetpoint",
				"params":  map[string]any{"thermostatTemperatureSetpoint": 40.0},
			}},
		}},
	})
	require.NoError(t, err)
	_, err = svc.HandleGoogle(context.Background(), &domainCloud.GoogleRequest{
		RequestID: "invalid-thermostat-setpoint",
		Inputs:    []domainCloud.GoogleRequestInput{{Intent: "action.devices.EXECUTE", Payload: payload}},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "between 5.0 and 35.0")
}

func TestCloudAssistant_GoogleRejectsUnsupportedThermostatMode(t *testing.T) {
	repo := newMockEntityRepo()
	repo.items["climate.bedroom"].Attributes = `{"temperature":21.5,"current_temperature":20.2,"hvac_modes":["off","heat"]}`
	bus := eventbus.NewMemoryBus(eventbus.Config{BufferSize: 16, Workers: 1})
	defer bus.Close()
	svc := appCloud.NewService(repo, bus, "thermostat-token-0123456789abcdef", true)

	payload, err := json.Marshal(map[string]any{
		"commands": []map[string]any{{
			"devices": []map[string]string{{"id": "climate.bedroom"}},
			"execution": []map[string]any{{
				"command": "action.devices.commands.ThermostatSetMode",
				"params":  map[string]any{"thermostatMode": "cool"},
			}},
		}},
	})
	require.NoError(t, err)
	_, err = svc.HandleGoogle(context.Background(), &domainCloud.GoogleRequest{
		RequestID: "unsupported-thermostat-mode",
		Inputs:    []domainCloud.GoogleRequestInput{{Intent: "action.devices.EXECUTE", Payload: payload}},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "does not support mode")
}

func TestCloudAssistant_GoogleSyncAdvertisesDeviceSupportedThermostatModes(t *testing.T) {
	repo := newMockEntityRepo()
	repo.items["climate.bedroom"].Attributes = `{"temperature":21.5,"current_temperature":20.2,"hvac_modes":["off","heat"]}`
	bus := eventbus.NewMemoryBus(eventbus.Config{BufferSize: 16, Workers: 1})
	defer bus.Close()
	svc := appCloud.NewService(repo, bus, "thermostat-token-0123456789abcdef", true)

	response, err := svc.HandleGoogle(context.Background(), &domainCloud.GoogleRequest{
		RequestID: "device-modes-sync",
		Inputs:    []domainCloud.GoogleRequestInput{{Intent: "action.devices.SYNC"}},
	})
	require.NoError(t, err)
	encoded, err := json.Marshal(response.Payload)
	require.NoError(t, err)
	var payload map[string]any
	require.NoError(t, json.Unmarshal(encoded, &payload))
	devices := payload["devices"].([]any)
	for _, raw := range devices {
		device := raw.(map[string]any)
		if device["id"] != "climate.bedroom" {
			continue
		}
		attributes := device["attributes"].(map[string]any)
		assert.Equal(t, []any{"off", "heat"}, attributes["availableThermostatModes"])
		return
	}
	t.Fatal("thermostat was not included in Google SYNC")
}

func TestCloudAssistant_GoogleHonorsThermostatSpecificTemperatureRange(t *testing.T) {
	repo := newMockEntityRepo()
	repo.items["climate.bedroom"].Attributes = `{"temperature":21.5,"current_temperature":20.2,"min_temp":16,"max_temp":25}`
	bus := eventbus.NewMemoryBus(eventbus.Config{BufferSize: 16, Workers: 1})
	defer bus.Close()
	svc := appCloud.NewService(repo, bus, "thermostat-token-0123456789abcdef", true)

	payload, err := json.Marshal(map[string]any{
		"commands": []map[string]any{{
			"devices": []map[string]string{{"id": "climate.bedroom"}},
			"execution": []map[string]any{{
				"command": "action.devices.commands.ThermostatTemperatureSetpoint",
				"params":  map[string]any{"thermostatTemperatureSetpoint": 26.0},
			}},
		}},
	})
	require.NoError(t, err)
	_, err = svc.HandleGoogle(context.Background(), &domainCloud.GoogleRequest{
		RequestID: "outside-device-range",
		Inputs:    []domainCloud.GoogleRequestInput{{Intent: "action.devices.EXECUTE", Payload: payload}},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "between 16.0 and 25.0")
}
