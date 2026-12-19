package assistant_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/domus-hub/domus/internal/domain/entity"

	"github.com/domus-hub/domus/internal/application/assistant"
	"github.com/domus-hub/domus/internal/domain/events"
	"github.com/domus-hub/domus/internal/infrastructure/eventbus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeEntityRepo struct{ items map[string]*entity.Entity }

func newFakeRepo(ents ...*entity.Entity) *fakeEntityRepo {
	r := &fakeEntityRepo{items: map[string]*entity.Entity{}}
	for _, e := range ents {
		r.items[e.EntityKey] = e
	}
	return r
}
func (r *fakeEntityRepo) Create(context.Context, *entity.Entity) error { return nil }
func (r *fakeEntityRepo) GetByID(_ context.Context, id string) (*entity.Entity, error) {
	for _, e := range r.items {
		if e.ID == id {
			return e, nil
		}
	}
	return nil, fmt.Errorf("not found")
}
func (r *fakeEntityRepo) GetByKey(_ context.Context, key string) (*entity.Entity, error) {
	if e, ok := r.items[key]; ok {
		return e, nil
	}
	return nil, fmt.Errorf("not found")
}
func (r *fakeEntityRepo) List(_ context.Context, f entity.ListFilter) ([]*entity.Entity, error) {
	var out []*entity.Entity
	for _, e := range r.items {
		if f.Domain == "" || e.Domain == f.Domain {
			out = append(out, e)
		}
	}
	return out, nil
}
func (r *fakeEntityRepo) Update(context.Context, *entity.Entity) error { return nil }
func (r *fakeEntityRepo) UpdateState(context.Context, string, string, string, bool, time.Time) error {
	return nil
}
func (r *fakeEntityRepo) Delete(context.Context, string) error { return nil }

func testRepo() *fakeEntityRepo {
	return newFakeRepo(
		&entity.Entity{ID: "1", EntityKey: "light.cucina", Domain: "light", Name: "Luce cucina", Writable: true, Available: true, State: "off"},
		&entity.Entity{ID: "2", EntityKey: "light.salotto", Domain: "light", Name: "Luce salotto", Writable: true, Available: true, State: "off"},
		&entity.Entity{ID: "3", EntityKey: "light.studio", Domain: "light", Name: "Luce studio", Writable: true, Available: true, State: "off"},
		&entity.Entity{ID: "4", EntityKey: "climate.salotto", Domain: "climate", Name: "Termostato salotto", Writable: true, Available: true, State: "heat", Attributes: `{"current_temperature":20.0}`},
		&entity.Entity{ID: "5", EntityKey: "climate.camera", Domain: "climate", Name: "Termostato camera", Writable: true, Available: true, State: "heat", Attributes: `{"current_temperature":19.0}`},
		&entity.Entity{ID: "6", EntityKey: "scene.buonanotte", Domain: "scene", Name: "Buonanotte", Writable: true, Available: true},
		&entity.Entity{ID: "7", EntityKey: "scene.cinema", Domain: "scene", Name: "Cinema", Writable: true, Available: true},
	)
}

func TestAssistantService_HeuristicNLP(t *testing.T) {
	bus := eventbus.NewMemoryBus(eventbus.Config{BufferSize: 64, Workers: 2})
	cfg := assistant.Config{
		Enabled: false, // force heuristic engine for deterministic testing
	}
	svc := assistant.NewService(cfg, bus, testRepo())
	ctx := context.Background()

	// Capture CommandRequested on bus
	cmdCh := make(chan map[string]any, 10)
	bus.Subscribe(events.CommandRequested, func(c context.Context, e events.Event) error {
		if payload, ok := e.Payload.(map[string]any); ok {
			cmdCh <- payload
		}
		return nil
	})

	// 1. Accendi luce in cucina
	res, err := svc.ProcessPrompt(ctx, "accendi la luce in cucina al 75%")
	require.NoError(t, err)
	assert.Contains(t, res.ResponseText, "cucina")
	assert.NotEmpty(t, res.ActionsExecuted)
	assert.Equal(t, "light.cucina", res.ActionsExecuted[0].EntityKey)
	assert.Equal(t, "turn_on", res.ActionsExecuted[0].Service)
	assert.Equal(t, 75, res.ActionsExecuted[0].Params["brightness"])

	captured := <-cmdCh
	assert.Equal(t, "light.cucina", captured["entity_key"])

	// 2. Spegni tutto: dispatch to every real light, no invented group
	res, err = svc.ProcessPrompt(ctx, "spegni tutto")
	require.NoError(t, err)
	assert.Contains(t, res.ResponseText, "spegnimento")
	assert.Len(t, res.ActionsExecuted, 3)
	for _, a := range res.ActionsExecuted {
		assert.Equal(t, "turn_off", a.Service)
		assert.True(t, a.Success)
		assert.NotEqual(t, "group.all_lights", a.EntityKey)
	}
	for range res.ActionsExecuted {
		<-cmdCh
	}

	// 3. Regola termostato
	res, err = svc.ProcessPrompt(ctx, "imposta la temperatura a 21.5 gradi in salotto")
	require.NoError(t, err)
	assert.Contains(t, res.ResponseText, "21.5°C")
	assert.Equal(t, "climate.salotto", res.ActionsExecuted[0].EntityKey)
	assert.Equal(t, 21.5, res.ActionsExecuted[0].Params["temperature"])

	// 4. Contextual Natural Language: "Fa un po' freddo qui"
	res, err = svc.ProcessPrompt(ctx, "Fa un po' freddo qui in salotto")
	require.NoError(t, err)
	assert.Contains(t, res.ResponseText, "riscaldare")
	assert.Equal(t, "climate.salotto", res.ActionsExecuted[0].EntityKey)
	assert.Equal(t, "increase_temperature", res.ActionsExecuted[0].Service)

	// 5. Contextual Routine: "Vado a dormire"
	res, err = svc.ProcessPrompt(ctx, "Vado a dormire")
	require.NoError(t, err)
	assert.Contains(t, res.ResponseText, "Buonanotte")
	assert.Equal(t, "scene.buonanotte", res.ActionsExecuted[0].EntityKey)

	// 6. Empty prompt
	res, err = svc.ProcessPrompt(ctx, "")
	require.NoError(t, err)
	assert.Contains(t, res.ResponseText, "Non ho capito")
}

func TestAssistantService_ToolCalling(t *testing.T) {
	bus := eventbus.NewMemoryBus(eventbus.Config{BufferSize: 64, Workers: 2})
	cfg := assistant.Config{
		Enabled: true,
	}
	svc := assistant.NewService(cfg, bus, testRepo())
	ctx := context.Background()

	// 1. Verify schema definition
	tools := svc.BuildTools()
	assert.Len(t, tools, 4)

	// 2. Test direct ExecuteToolCall - control_device
	cmdCh := make(chan map[string]any, 10)
	bus.Subscribe(events.CommandRequested, func(c context.Context, e events.Event) error {
		if payload, ok := e.Payload.(map[string]any); ok {
			cmdCh <- payload
		}
		return nil
	})

	act, err := svc.ExecuteToolCall(ctx, "control_device", []byte(`{"entity_key":"light.studio","service":"turn_on","brightness":80}`))
	require.NoError(t, err)
	assert.True(t, act.Success)
	assert.Equal(t, "light.studio", act.EntityKey)
	assert.Equal(t, "turn_on", act.Service)
	assert.Equal(t, 80, act.Params["brightness"])

	captured := <-cmdCh
	assert.Equal(t, "light.studio", captured["entity_key"])
	assert.Equal(t, "turn_on", captured["service"])

	// 3. Test direct ExecuteToolCall - set_climate
	act, err = svc.ExecuteToolCall(ctx, "set_climate", []byte(`{"entity_key":"climate.camera","temperature":22.5}`))
	require.NoError(t, err)
	assert.True(t, act.Success)
	assert.Equal(t, "climate.camera", act.EntityKey)
	assert.Equal(t, "set_temperature", act.Service)
	assert.Equal(t, 22.5, act.Params["temperature"])

	capturedClimate := <-cmdCh
	assert.Equal(t, "climate.camera", capturedClimate["entity_key"])

	// 4. Test direct ExecuteToolCall - activate_scene
	act, err = svc.ExecuteToolCall(ctx, "activate_scene", []byte(`{"scene_id":"scene.cinema"}`))
	require.NoError(t, err)
	assert.True(t, act.Success)
	assert.Equal(t, "scene.cinema", act.EntityKey)
	assert.Equal(t, "activate", act.Service)

	capturedScene := <-cmdCh
	assert.Equal(t, "scene.cinema", capturedScene["entity_key"])
}

func TestConfigureSatellitesJSONRegistersRoomContext(t *testing.T) {
	svc := assistant.NewService(assistant.Config{}, nil, nil)
	err := svc.ConfigureSatellitesJSON(`[{"id":"sat_kitchen","name":"Microfono cucina","area_name":"Cucina","wake_word":"hey_jarvis"}]`)
	require.NoError(t, err)
	var found *assistant.VoiceSatellite
	for _, satellite := range svc.ListSatellites() {
		if satellite.ID == "sat_kitchen" {
			copy := satellite
			found = &copy
		}
	}
	require.NotNil(t, found)
	require.Equal(t, "Cucina", found.AreaName)
	require.Equal(t, "hey_jarvis", found.WakeWord)
	require.Equal(t, "online", found.Status)
}

func TestConfigureSatellitesJSONRejectsUnsafeAndInvalidConfiguration(t *testing.T) {
	svc := assistant.NewService(assistant.Config{}, nil, nil)
	for _, raw := range []string{
		`[{"id":"../admin","name":"bad","area_name":"Cucina"}]`,
		`[{"id":"sat_x","name":"missing area","area_name":""}]`,
		`[{"id":"sat_x","name":"one","area_name":"Cucina"},{"id":"sat_x","name":"two","area_name":"Bagno"}]`,
		`[{"id":"sat_x","name":"unknown field","area_name":"Cucina","token":"secret"}]`,
		`[] {}`,
	} {
		require.Error(t, svc.ConfigureSatellitesJSON(raw), "raw=%s", raw)
	}
	require.NoError(t, svc.ConfigureSatellitesJSON(""))
	require.NoError(t, svc.ConfigureSatellitesJSON("[]"))
}

func TestAssistantService_HonestFailures(t *testing.T) {
	bus := eventbus.NewMemoryBus(eventbus.Config{BufferSize: 64, Workers: 2})
	ctx := context.Background()
	// No entities at all: no fabricated temperature/success.
	svc := assistant.NewService(assistant.Config{Enabled: false}, bus, newFakeRepo())
	res, err := svc.ProcessPrompt(ctx, "quanti gradi ci sono?")
	require.NoError(t, err)
	assert.NotContains(t, res.ResponseText, "21.5")
	assert.Empty(t, res.ActionsExecuted)
	res, err = svc.ProcessPrompt(ctx, "accendi la luce in cucina")
	require.NoError(t, err)
	assert.Empty(t, res.ActionsExecuted)
	assert.Contains(t, res.ResponseText, "non ho eseguito nulla")
	// Negation and out-of-range must not dispatch.
	svc2 := assistant.NewService(assistant.Config{Enabled: false}, bus, testRepo())
	for _, prompt := range []string{"non accendere la luce in cucina", "accendi la luce in cucina al 150%", "imposta la temperatura a 40 gradi in salotto", "accendi e spegni la luce in cucina"} {
		res, err = svc2.ProcessPrompt(ctx, prompt)
		require.NoError(t, err, prompt)
		assert.Empty(t, res.ActionsExecuted, prompt)
	}
	// Real temperature query averages real readings (20 and 19 -> 19.5).
	res, err = svc2.ProcessPrompt(ctx, "quanti gradi ci sono?")
	require.NoError(t, err)
	assert.Contains(t, res.ResponseText, "19.5°C")
	// Tool calls to nonexistent / wrong-domain entities fail.
	_, err = svc2.ExecuteToolCall(ctx, "control_device", []byte(`{"entity_key":"light.inesistente","service":"turn_on"}`))
	assert.Error(t, err)
	_, err = svc2.ExecuteToolCall(ctx, "control_device", []byte(`{"entity_key":"climate.salotto","service":"turn_on"}`))
	assert.Error(t, err)
	_, err = svc2.ExecuteToolCall(ctx, "query_entity_state", []byte(`{"entity_key":"lock.portone"}`))
	assert.Error(t, err)
	_, err = svc2.ExecuteToolCall(ctx, "set_climate", []byte(`{"entity_key":"climate.salotto","temperature":99}`))
	assert.Error(t, err)
	// No fake default satellite.
	assert.Empty(t, svc2.ListSatellites())
}
