package media

import (
	"context"
	"strings"
	"testing"
	"time"

	domainMedia "github.com/domus-hub/domus/internal/domain/media"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testEchoAddress = "28:73:F6:33:8A:51"

func TestParseBluetoothController(t *testing.T) {
	powered, discoverable, pairable, discovering := parseBluetoothController(`
Controller DC:A6:32:66:1B:86 (public)
	Powered: yes
	Discoverable: yes
	Pairable: yes
	Discovering: no
`)
	assert.True(t, powered)
	assert.True(t, discoverable)
	assert.True(t, pairable)
	assert.False(t, discovering)

	powered, discoverable, pairable, discovering = parseBluetoothController(`
Controller DC:A6:32:66:1B:86 (public)
	Powered: no
	Discoverable: no
	Pairable: no
	Discovering: yes
`)
	assert.False(t, powered)
	assert.False(t, discoverable)
	assert.False(t, pairable)
	assert.True(t, discovering)
}

func TestParseBluetoothDevicesDeduplicatesAndPreservesFriendlyName(t *testing.T) {
	devices := parseBluetoothDevices(`
Device 28:73:F6:33:8A:51 Echo Pop-6A8
Device 28:73:F6:33:8A:51 Echo Pop-6A8
Device DC:23:50:42:02:4A TH05
Device malformed Not-A-MAC
`)
	require.Len(t, devices, 2)
	assert.Equal(t, testEchoAddress, devices[0].Address)
	assert.Equal(t, "Echo Pop-6A8", devices[0].Name)
	assert.Equal(t, "TH05", devices[1].Name)
}

func TestParseBluetoothDeviceDetailsRecognizesEchoPopA2DPSink(t *testing.T) {
	device := parseBluetoothDeviceDetails(`
Device 28:73:F6:33:8A:51 (public)
	Name: Echo Pop-6A8
	Alias: Echo Pop-6A8
	Paired: yes
	Trusted: yes
	Blocked: no
	Connected: yes
	UUID: Audio Sink (0000110b-0000-1000-8000-00805f9b34fb)
`, bluetoothDeviceInfo{Address: testEchoAddress})

	assert.Equal(t, "Echo Pop-6A8", device.Name)
	assert.True(t, device.Paired)
	assert.True(t, device.Trusted)
	assert.True(t, device.Connected)
	assert.True(t, device.AudioSink)
}

func TestBluetoothAudioEndpointUsesPerDeviceBlueALSAProfile(t *testing.T) {
	assert.Equal(
		t,
		"alsa:bluealsa:DEV=28:73:F6:33:8A:51,PROFILE=a2dp",
		bluetoothAudioEndpoint("28:73:f6:33:8a:51"),
	)
}

func TestValidBluetoothAddressRejectsCommandInjection(t *testing.T) {
	for _, address := range []string{
		testEchoAddress,
		"dc:a6:32:66:1b:86",
	} {
		assert.True(t, validBluetoothAddress(address), address)
	}
	for _, address := range []string{
		"",
		"28:73:F6:33:8A",
		"28:73:F6:33:8A:51;power off",
		"28:73:F6:33:8A:51\nquit",
		"$(id)",
	} {
		assert.False(t, validBluetoothAddress(address), address)
	}
}

func TestShouldAutoPowerOffOnlyAfterThirtyMinutesOfSafeIdle(t *testing.T) {
	for _, tc := range []struct {
		name           string
		powered        bool
		discovering    bool
		manualOff      bool
		connected      int
		idle           time.Duration
		wantPowerOff   bool
	}{
		{name: "idle for less than threshold", powered: true, idle: bluetoothIdleTimeout - time.Second, wantPowerOff: false},
		{name: "idle for thirty minutes", powered: true, idle: bluetoothIdleTimeout, wantPowerOff: true},
		{name: "connected speaker", powered: true, connected: 1, idle: 2 * bluetoothIdleTimeout, wantPowerOff: false},
		{name: "two connected speakers", powered: true, connected: 2, idle: 2 * bluetoothIdleTimeout, wantPowerOff: false},
		{name: "active scan", powered: true, discovering: true, idle: 2 * bluetoothIdleTimeout, wantPowerOff: false},
		{name: "manual off is not overridden", powered: true, manualOff: true, idle: 2 * bluetoothIdleTimeout, wantPowerOff: false},
		{name: "already powered off", powered: false, idle: 2 * bluetoothIdleTimeout, wantPowerOff: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.wantPowerOff, shouldAutoPowerOff(
				tc.powered,
				tc.discovering,
				tc.manualOff,
				tc.connected,
				tc.idle,
			))
		})
	}
}

type bluetoothTestRunner struct {
	calls []string
}

func (r *bluetoothTestRunner) Run(_ context.Context, args []string, input string) (string, error) {
	call := strings.Join(args, " ")+"|"+input
	r.calls = append(r.calls, call)
	switch {
	case strings.Contains(call, "show"):
		return "Powered: yes\nDiscoverable: no\nPairable: no\nDiscovering: no\n", nil
	case strings.Contains(call, "info "+testEchoAddress):
		return "Device "+testEchoAddress+" (public)\n\tName: Echo Pop-6A8\n\tPaired: yes\n\tConnected: no\n", nil
	case strings.Contains(call, "pair "+testEchoAddress):
		return "Pairing successful\n", nil
	case strings.Contains(call, "connect "+testEchoAddress):
		return "Connection successful\n", nil
	case strings.Contains(call, "trust "+testEchoAddress):
		return "Changing trust succeeded\n", nil
	default:
		return "", nil
	}
}

func TestBluetoothDiscoverabilityEnablesPairableMode(t *testing.T) {
	runner := &bluetoothTestRunner{}
	driver := newBluetoothDriver(NewLocalDriver(), runner, false)
	defer driver.Shutdown()

	require.NoError(t, driver.SetBluetoothDiscoverable(context.Background(), true))
	require.Len(t, runner.calls, 5)
	assert.Equal(t, "show|", runner.calls[0])
	assert.Equal(t, "pairable-timeout 180|", runner.calls[1])
	assert.Equal(t, "discoverable-timeout 180|", runner.calls[2])
	assert.Equal(t, "pairable on|", runner.calls[3])
	assert.Equal(t, "discoverable on|", runner.calls[4])
}

func TestBluetoothPowerOnAndOffAlwaysClearPairingVisibility(t *testing.T) {
	runner := &bluetoothTestRunner{}
	driver := newBluetoothDriver(NewLocalDriver(), runner, false)
	defer driver.Shutdown()

	require.NoError(t, driver.SetBluetoothPower(context.Background(), true))
	require.Len(t, runner.calls, 3)
	assert.Equal(t, "power on|", runner.calls[0])
	assert.Equal(t, "pairable off|", runner.calls[1])
	assert.Equal(t, "discoverable off|", runner.calls[2])

	runner.calls = nil
	require.NoError(t, driver.SetBluetoothPower(context.Background(), false))
	require.Len(t, runner.calls, 3)
	assert.Equal(t, "discoverable off|", runner.calls[0])
	assert.Equal(t, "pairable off|", runner.calls[1])
	assert.Equal(t, "power off|", runner.calls[2])
}

func TestBluetoothProbeDoesNotReconnectIdleSpeakerOrStartMPV(t *testing.T) {
	local := NewLocalDriver()
	runner := &bluetoothTestRunner{}
	driver := newBluetoothDriver(local, runner, false)
	defer driver.Shutdown()

	player := &domainMedia.MediaPlayer{
		ID:       "bluetooth-echopop",
		Name:     "Echo Pop-6A8",
		Platform: domainMedia.PlatformBluetooth,
		DeviceID: testEchoAddress,
		Endpoint: bluetoothAudioEndpoint(testEchoAddress),
	}

	status, err := driver.Probe(context.Background(), player)
	require.NoError(t, err)
	assert.Equal(t, domainMedia.StateIdle, status.State)
	assert.NotEmpty(t, status.Capabilities)
	assert.False(t, local.hasSession(player.ID), "a status probe must not open the Bluetooth audio stream")
	require.Len(t, runner.calls, 2)
	assert.Contains(t, runner.calls[0], "show")
	assert.Contains(t, runner.calls[1], "info "+testEchoAddress)
}
