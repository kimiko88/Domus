package media

import (
	"context"
	"testing"

	domainMedia "github.com/domus-hub/domus/internal/domain/media"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBluetoothControlReportsUnavailableWhenDriverIsMissing(t *testing.T) {
	svc := NewService(NewMemoryRepository(), nil)

	_, err := svc.GetBluetoothStatus(context.Background())
	require.ErrorIs(t, err, ErrTransportUnavailable)

	err = svc.PairBluetooth(context.Background(), "28:73:F6:33:8A:51")
	require.ErrorIs(t, err, ErrTransportUnavailable)
}

type testBluetoothDriver struct {
	powered bool
}

func (d *testBluetoothDriver) Platform() domainMedia.Platform { return domainMedia.PlatformBluetooth }
func (d *testBluetoothDriver) Capabilities() []string { return []string{"play", "pause", "stop", "volume", "status"} }
func (d *testBluetoothDriver) Discover(context.Context) ([]*domainMedia.MediaPlayer, error) {
	return []*domainMedia.MediaPlayer{{
		ID: "bluetooth-echopop",
		Name: "Echo Pop-6A8",
		Platform: domainMedia.PlatformBluetooth,
		DeviceID: "28:73:F6:33:8A:51",
		Endpoint: "alsa:bluealsa:DEV=28:73:F6:33:8A:51,PROFILE=a2dp",
	}}, nil
}
func (d *testBluetoothDriver) Probe(context.Context, *domainMedia.MediaPlayer) (domainMedia.PlaybackStatus, error) {
	return domainMedia.PlaybackStatus{State: domainMedia.StateIdle}, nil
}
func (d *testBluetoothDriver) Play(context.Context, *domainMedia.MediaPlayer, domainMedia.PlayRequest) (domainMedia.PlaybackStatus, error) {
	return domainMedia.PlaybackStatus{State: domainMedia.StatePlaying}, nil
}
func (d *testBluetoothDriver) SetState(context.Context, *domainMedia.MediaPlayer, domainMedia.PlayerState) (domainMedia.PlaybackStatus, error) {
	return domainMedia.PlaybackStatus{State: domainMedia.StateIdle}, nil
}
func (d *testBluetoothDriver) SetVolume(context.Context, *domainMedia.MediaPlayer, float64) (domainMedia.PlaybackStatus, error) {
	return domainMedia.PlaybackStatus{State: domainMedia.StateIdle}, nil
}
func (d *testBluetoothDriver) BluetoothStatus(context.Context) (BluetoothStatus, error) {
	return BluetoothStatus{
		Powered: d.powered,
		AutoPowerOffMinutes: 30,
		ConnectedDevices: []BluetoothDevice{},
	}, nil
}
func (d *testBluetoothDriver) SetBluetoothPower(_ context.Context, powered bool) error {
	d.powered = powered
	return nil
}
func (d *testBluetoothDriver) SetBluetoothDiscoverable(context.Context, bool) error { return nil }
func (d *testBluetoothDriver) PairBluetooth(context.Context, string) error { return nil }

func TestBluetoothControlAndRegistrationUseIndependentRendererPlatform(t *testing.T) {
	ctx := context.Background()
	repo := NewMemoryRepository()
	driver := &testBluetoothDriver{powered: true}
	svc := NewService(repo, nil, driver)

	player, err := svc.RegisterPlayerWithEndpoint(
		ctx,
		"Echo Pop-6A8",
		domainMedia.PlatformBluetooth,
		"bluetooth-echopop",
		"alsa:bluealsa:DEV=28:73:F6:33:8A:51,PROFILE=a2dp",
		nil,
	)
	require.NoError(t, err)
	assert.Equal(t, domainMedia.PlatformBluetooth, player.Platform)

	status, err := svc.GetBluetoothStatus(ctx)
	require.NoError(t, err)
	assert.True(t, status.Powered)

	status, err = svc.SetBluetoothPower(ctx, false)
	require.NoError(t, err)
	assert.False(t, status.Powered)

	require.NoError(t, svc.PairBluetooth(ctx, "28:73:F6:33:8A:51"))
	players, err := svc.ListPlayers(ctx)
	require.NoError(t, err)
	require.Len(t, players, 1)
	assert.Equal(t, "Echo Pop-6A8", players[0].Name)
}
