package alarm_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/domus-hub/domus/internal/application/alarm"
	domainAlarm "github.com/domus-hub/domus/internal/domain/alarm"
	"github.com/domus-hub/domus/internal/domain/events"
	"github.com/domus-hub/domus/internal/infrastructure/crypto"
	"github.com/domus-hub/domus/internal/infrastructure/eventbus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

type mockSirenController struct {
	lastEntityKey string
	lastService   string
}

func (m *mockSirenController) ControlEntity(ctx context.Context, entityKey, service string) error {
	m.lastEntityKey = entityKey
	m.lastService = service
	return nil
}

func setupTestDB(t *testing.T) *sql.DB {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)

	_, err = db.Exec(`
		CREATE TABLE alarm_control_panels (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			state TEXT NOT NULL DEFAULT 'disarmed',
			pin_hash TEXT,
			entry_delay_seconds INTEGER NOT NULL DEFAULT 30,
			exit_delay_seconds INTEGER NOT NULL DEFAULT 60,
			trigger_delay_seconds INTEGER NOT NULL DEFAULT 0,
			perimeter_sensors_json TEXT NOT NULL DEFAULT '[]',
			interior_sensors_json TEXT NOT NULL DEFAULT '[]',
			siren_entities_json TEXT NOT NULL DEFAULT '[]',
			last_changed_by TEXT,
			last_triggered_reason TEXT,
			triggered_at TIMESTAMP,
			updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			pending_ends_at TIMESTAMP,
			pending_target_state TEXT NOT NULL DEFAULT ''
		);
	`)
	require.NoError(t, err)
	return db
}

func TestAlarmService_Lifecycle(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	bus := eventbus.NewMemoryBus(eventbus.Config{BufferSize: 64, Workers: 2})
	sirenCtrl := &mockSirenController{}
	svc := alarm.NewService(db, bus, sirenCtrl).WithPINHasher(crypto.NewArgon2Hasher(crypto.DefaultArgon2Params()))
	ctx := context.Background()

	// 1. Get initial panel
	panel, err := svc.GetPanel(ctx)
	require.NoError(t, err)
	assert.Equal(t, domainAlarm.StateDisarmed, panel.State)
	assert.Empty(t, panel.PinHash)

	// 2. Configure sensors and sirens
	panel, err = svc.UpdateConfig(ctx, 0, 0, []string{"binary_sensor.front_door"}, []string{"binary_sensor.living_motion"}, []string{"switch.siren"}, "432198")
	require.NoError(t, err)
	assert.Contains(t, panel.PinHash, "$argon2id$")
	assert.Contains(t, panel.PerimeterSensors, "binary_sensor.front_door")

	// 3. Arm with incorrect PIN should fail
	_, err = svc.Arm(ctx, domainAlarm.StateArmedHome, "wrong", "user1")
	assert.ErrorIs(t, err, domainAlarm.ErrInvalidPin)

	// 4. Arm with correct PIN
	panel, err = svc.Arm(ctx, domainAlarm.StateArmedHome, "432198", "user1")
	require.NoError(t, err)
	assert.Equal(t, domainAlarm.StateArmedHome, panel.State)
	assert.Equal(t, "user1", panel.LastChangedBy)

	// 5. Trigger perimeter sensor
	svc.HandleSensorEvent(ctx, "binary_sensor.front_door", true)

	panel, err = svc.GetPanel(ctx)
	require.NoError(t, err)
	assert.Equal(t, domainAlarm.StateTriggered, panel.State)
	assert.Equal(t, "switch.siren", sirenCtrl.lastEntityKey)
	assert.Equal(t, "turn_on", sirenCtrl.lastService)

	// 6. Disarm
	panel, err = svc.Disarm(ctx, "432198", "user1")
	require.NoError(t, err)
	assert.Equal(t, domainAlarm.StateDisarmed, panel.State)
	assert.Equal(t, "switch.siren", sirenCtrl.lastEntityKey)
	assert.Equal(t, "turn_off", sirenCtrl.lastService)
}

func TestAlarmService_RequiresConfiguredPIN(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()
	svc := alarm.NewService(db, nil, nil).WithPINHasher(crypto.NewArgon2Hasher(crypto.DefaultArgon2Params()))
	_, err := svc.Arm(context.Background(), domainAlarm.StateArmedHome, "", "user")
	require.ErrorIs(t, err, domainAlarm.ErrPinNotConfigured)
	_, err = svc.Disarm(context.Background(), "", "user")
	require.ErrorIs(t, err, domainAlarm.ErrPinNotConfigured)
}

func TestAlarmService_ExitDelayPendingThenArmed(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()
	sirenCtrl := &mockSirenController{}
	svc := alarm.NewService(db, nil, sirenCtrl).WithPINHasher(crypto.NewArgon2Hasher(crypto.DefaultArgon2Params()))
	ctx := context.Background()

	_, err := svc.UpdateConfig(ctx, 0, 1, []string{"binary_sensor.front_door"}, nil, []string{"switch.siren"}, "432198")
	require.NoError(t, err)

	panel, err := svc.Arm(ctx, domainAlarm.StateArmedAway, "432198", "user1")
	require.NoError(t, err)
	assert.Equal(t, domainAlarm.StatePending, panel.State, "exit delay must hold the panel pending")
	assert.Equal(t, domainAlarm.StateArmedAway, panel.PendingTargetState)
	require.NotNil(t, panel.PendingEndsAt)

	// Sensors must not trigger while leaving during the exit delay.
	svc.HandleSensorEvent(ctx, "binary_sensor.front_door", true)
	panel, err = svc.GetPanel(ctx)
	require.NoError(t, err)
	assert.Equal(t, domainAlarm.StatePending, panel.State)

	require.Eventually(t, func() bool {
		p, err := svc.GetPanel(ctx)
		return err == nil && p.State == domainAlarm.StateArmedAway && p.PendingEndsAt == nil
	}, 3*time.Second, 50*time.Millisecond, "panel must arm when the exit delay expires")
}

func TestAlarmService_TriggerWithoutSirenFailsClosed(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()
	svc := alarm.NewService(db, nil, nil).WithPINHasher(crypto.NewArgon2Hasher(crypto.DefaultArgon2Params()))
	ctx := context.Background()

	_, err := svc.UpdateConfig(ctx, 0, 0, []string{"binary_sensor.front_door"}, nil, nil, "432198")
	require.NoError(t, err)
	panel, err := svc.Trigger(ctx, "test")
	require.ErrorIs(t, err, alarm.ErrSirenUnavailable)
	require.NotNil(t, panel)
	assert.Equal(t, domainAlarm.StateTriggered, panel.State, "panel state is honest even though nothing sounded")
}

func TestBusSirenControllerDispatchesCommandRequested(t *testing.T) {
	bus := eventbus.NewMemoryBus(eventbus.Config{BufferSize: 16, Workers: 1})
	defer bus.Close()
	got := make(chan map[string]any, 1)
	bus.Subscribe("command.requested", func(ctx context.Context, e events.Event) error {
		if payload, ok := e.Payload.(map[string]any); ok {
			got <- payload
		}
		return nil
	})
	ctrl := &alarm.BusSirenController{Bus: bus}
	require.NoError(t, ctrl.ControlEntity(context.Background(), "switch.siren", "turn_on"))
	select {
	case payload := <-got:
		assert.Equal(t, "switch.siren", payload["entity_key"])
		assert.Equal(t, "turn_on", payload["service"])
	case <-time.After(2 * time.Second):
		t.Fatal("no CommandRequested dispatched for siren")
	}
	require.ErrorIs(t, (&alarm.BusSirenController{}).ControlEntity(context.Background(), "switch.siren", "turn_on"), alarm.ErrSirenUnavailable)
}
