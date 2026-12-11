package media

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	appmedia "github.com/domus-hub/domus/internal/application/media"
	domainMedia "github.com/domus-hub/domus/internal/domain/media"
)

const (
	bluetoothIdleTimeout = 30 * time.Minute
	bluetoothMonitorInterval = time.Minute
	bluetoothScanTimeout = 6
)

var bluetoothAddressPattern = regexp.MustCompile(`(?i)^[0-9a-f]{2}(:[0-9a-f]{2}){5}$`)

type bluetoothCommandRunner interface {
	Run(context.Context, []string, string) (string, error)
}

type execBluetoothCommandRunner struct{}

func (execBluetoothCommandRunner) Run(ctx context.Context, args []string, input string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cmd := exec.CommandContext(ctx, "bluetoothctl", args...)
	if input != "" {
		cmd.Stdin = strings.NewReader(input)
	}
	output, err := cmd.CombinedOutput()
	if err != nil {
		detail := strings.TrimSpace(string(output))
		if detail != "" {
			return detail, fmt.Errorf("bluetoothctl %s: %w: %s", strings.Join(args, " "), err, detail)
		}
		return detail, fmt.Errorf("bluetoothctl %s: %w", strings.Join(args, " "), err)
	}
	return string(output), nil
}

// BluetoothDriver exposes paired A2DP speakers as regular Domus media players.
// BlueALSA provides the ALSA PCM; the existing MPV driver handles playback.
type BluetoothDriver struct {
	local  *LocalDriver
	runner bluetoothCommandRunner

	mu           sync.Mutex
	lastActivity time.Time
	manualOff    bool
	wasPowered   bool
	stopMonitor  chan struct{}
	monitorOnce  sync.Once
}

func NewBluetoothDriver(local *LocalDriver) *BluetoothDriver {
	driver := newBluetoothDriver(local, execBluetoothCommandRunner{}, false)
	driver.startIdleMonitor()
	return driver
}

func newBluetoothDriver(local *LocalDriver, runner bluetoothCommandRunner, startMonitor bool) *BluetoothDriver {
	if local == nil {
		local = NewLocalDriver()
	}
	driver := &BluetoothDriver{
		local:        local,
		runner:       runner,
		lastActivity: time.Now(),
		stopMonitor:  make(chan struct{}),
	}
	if startMonitor {
		driver.startIdleMonitor()
	}
	return driver
}

func (d *BluetoothDriver) Platform() domainMedia.Platform { return domainMedia.PlatformBluetooth }

func (d *BluetoothDriver) ProbeTimeout() time.Duration { return 20 * time.Second }

func (d *BluetoothDriver) DiscoveryTimeout() time.Duration { return 10 * time.Second }

func (d *BluetoothDriver) Capabilities() []string { return d.local.Capabilities() }

func (d *BluetoothDriver) startIdleMonitor() {
	d.monitorOnce.Do(func() {
		go func() {
			ticker := time.NewTicker(bluetoothMonitorInterval)
			defer ticker.Stop()
			for {
				select {
				case <-d.stopMonitor:
					return
				case <-ticker.C:
					d.checkIdlePowerOff()
				}
			}
		}()
	})
}

// Shutdown stops the idle-monitor goroutine. The system-wide BlueZ pairing agent
// is managed separately by systemd and is not tied to this driver's lifecycle.
func (d *BluetoothDriver) Shutdown() {
	select {
	case <-d.stopMonitor:
	default:
		close(d.stopMonitor)
	}
}

func (d *BluetoothDriver) run(ctx context.Context, input string, args ...string) (string, error) {
	if d.runner == nil {
		return "", errors.New("Bluetooth command runner is unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if _, ok := ctx.Deadline(); !ok {
		timeout := 5 * time.Second
		if strings.Contains(input, "pair ") || strings.Contains(input, "connect ") {
			timeout = 30 * time.Second
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	return d.runner.Run(ctx, args, input)
}

func (d *BluetoothDriver) command(ctx context.Context, command string) (string, error) {
	return d.commandWithTimeout(ctx, 5*time.Second, command)
}

func (d *BluetoothDriver) commandWithTimeout(ctx context.Context, timeout time.Duration, command string) (string, error) {
	fields := strings.Fields(command)
	if len(fields) == 0 {
		return "", errors.New("empty bluetoothctl command")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	return d.run(ctx, "", fields...)
}

func parseBluetoothController(output string) (powered, discoverable, pairable, discovering bool) {
	for _, line := range strings.Split(output, "\n") {
		parts := strings.SplitN(strings.TrimSpace(line), ":", 2)
		if len(parts) != 2 {
			continue
		}
		value := strings.EqualFold(strings.TrimSpace(parts[1]), "yes")
		switch strings.ToLower(strings.TrimSpace(parts[0])) {
		case "powered":
			powered = value
		case "discoverable":
			discoverable = value
		case "pairable":
			pairable = value
		case "discovering":
			discovering = value
		}
	}
	return powered, discoverable, pairable, discovering
}

type bluetoothDeviceInfo struct {
	Address       string
	Name          string
	Paired        bool
	Connected     bool
	Trusted       bool
	AudioSink     bool
}

func parseBluetoothDevices(output string) []bluetoothDeviceInfo {
	seen := make(map[string]bool)
	devices := make([]bluetoothDeviceInfo, 0)
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 3 || !strings.EqualFold(fields[0], "Device") || !bluetoothAddressPattern.MatchString(fields[1]) {
			continue
		}
		address := strings.ToUpper(fields[1])
		if seen[address] {
			continue
		}
		seen[address] = true
		devices = append(devices, bluetoothDeviceInfo{
			Address: address,
			Name:    strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), fields[0]+" "+fields[1])),
		})
	}
	return devices
}

func parseBluetoothDeviceDetails(output string, device bluetoothDeviceInfo) bluetoothDeviceInfo {
	for _, line := range strings.Split(output, "\n") {
		parts := strings.SplitN(strings.TrimSpace(line), ":", 2)
		if len(parts) != 2 {
			continue
		}
		key, value := strings.ToLower(strings.TrimSpace(parts[0])), strings.TrimSpace(parts[1])
		switch key {
		case "name":
			if value != "" {
				device.Name = value
			}
		case "alias":
			if device.Name == "" && value != "" {
				device.Name = value
			}
		case "paired":
			device.Paired = strings.EqualFold(value, "yes")
		case "connected":
			device.Connected = strings.EqualFold(value, "yes")
		case "trusted":
			device.Trusted = strings.EqualFold(value, "yes")
		case "uuid":
			if strings.Contains(strings.ToLower(value), "audio sink") || strings.Contains(strings.ToLower(value), "0000110b") {
				device.AudioSink = true
			}
		case "icon":
			if strings.Contains(strings.ToLower(value), "audio") || strings.Contains(strings.ToLower(value), "speaker") {
				device.AudioSink = true
			}
		}
	}
	if strings.Contains(strings.ToLower(device.Name), "echo") {
		device.AudioSink = true
	}
	return device
}

func bluetoothAudioEndpoint(address string) string {
	return "alsa:bluealsa:DEV=" + strings.ToUpper(address) + ",PROFILE=a2dp"
}

func validBluetoothAddress(address string) bool {
	return bluetoothAddressPattern.MatchString(strings.TrimSpace(address))
}

func shouldAutoPowerOff(powered, discovering, manualOff bool, connectedDevices int, idleFor time.Duration) bool {
	return powered && !discovering && !manualOff && connectedDevices == 0 && idleFor >= bluetoothIdleTimeout
}

func (d *BluetoothDriver) touchActivity() {
	d.mu.Lock()
	d.lastActivity = time.Now()
	d.mu.Unlock()
}

func (d *BluetoothDriver) getControllerState(ctx context.Context) (powered, discoverable, pairable, discovering bool, err error) {
	output, err := d.command(ctx, "show")
	if err != nil {
		return false, false, false, false, err
	}
	powered, discoverable, pairable, discovering = parseBluetoothController(output)
	d.mu.Lock()
	if powered && !d.wasPowered {
		d.lastActivity = time.Now()
		d.manualOff = false
	}
	d.wasPowered = powered
	d.mu.Unlock()
	return powered, discoverable, pairable, discovering, nil
}

func (d *BluetoothDriver) listDeviceDetails(ctx context.Context) ([]bluetoothDeviceInfo, error) {
	output, err := d.command(ctx, "devices")
	if err != nil {
		return nil, err
	}
	devices := parseBluetoothDevices(output)
	if len(devices) == 0 {
		return devices, nil
	}
	if len(devices) > 32 {
		devices = devices[:32]
	}
	var commands strings.Builder
	for _, device := range devices {
		commands.WriteString("info ")
		commands.WriteString(device.Address)
		commands.WriteByte('\n')
	}
	commands.WriteString("quit\n")
	details, err := d.run(ctx, commands.String())
	if err != nil {
		return nil, err
	}
	sections := splitBluetoothInfoSections(details)
	for i := range devices {
		if section := sections[devices[i].Address]; section != "" {
			devices[i] = parseBluetoothDeviceDetails(section, devices[i])
		}
	}
	return devices, nil
}

func splitBluetoothInfoSections(output string) map[string]string {
	sections := make(map[string]string)
	current := ""
	var content strings.Builder
	flush := func() {
		if current != "" {
			sections[current] = content.String()
		}
		content.Reset()
	}
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) >= 2 && strings.EqualFold(fields[0], "Device") && bluetoothAddressPattern.MatchString(fields[1]) {
			flush()
			current = strings.ToUpper(fields[1])
			continue
		}
		if current != "" {
			content.WriteString(line)
			content.WriteByte('\n')
		}
	}
	flush()
	return sections
}

func (d *BluetoothDriver) BluetoothStatus(ctx context.Context) (appmedia.BluetoothStatus, error) {
	powered, discoverable, pairable, discovering, err := d.getControllerState(ctx)
	if err != nil {
		return appmedia.BluetoothStatus{}, err
	}
	devices, err := d.listDeviceDetails(ctx)
	if err != nil {
		return appmedia.BluetoothStatus{}, err
	}
	result := appmedia.BluetoothStatus{
		Powered:             powered,
		Discoverable:        discoverable,
		Discovering:         discovering,
		Pairable:            pairable,
		AutoPowerOffMinutes: int(bluetoothIdleTimeout.Minutes()),
		ConnectedDevices:    make([]appmedia.BluetoothDevice, 0),
	}
	for _, device := range devices {
		if device.Connected {
			result.ConnectedDevices = append(result.ConnectedDevices, appmedia.BluetoothDevice{
				Address: device.Address,
				Name:    device.Name,
				Paired:  device.Paired,
				Connected: true,
			})
		}
	}
	if len(result.ConnectedDevices) > 0 {
		d.touchActivity()
	}
	d.mu.Lock()
	result.IdleSeconds = int64(time.Since(d.lastActivity).Seconds())
	if result.IdleSeconds < 0 {
		result.IdleSeconds = 0
	}
	d.mu.Unlock()
	return result, nil
}

func (d *BluetoothDriver) SetBluetoothPower(ctx context.Context, powered bool) error {
	commands := []string{"discoverable off", "pairable off", "power off"}
	if powered {
		commands = []string{"power on", "pairable off", "discoverable off"}
	}
	for _, command := range commands {
		if _, err := d.command(ctx, command); err != nil {
			return fmt.Errorf("could not turn Bluetooth %s (%s): %w", map[bool]string{true: "on", false: "off"}[powered], command, err)
		}
	}
	d.mu.Lock()
	d.wasPowered = powered
	d.lastActivity = time.Now()
	d.manualOff = !powered
	d.mu.Unlock()
	return nil
}

func (d *BluetoothDriver) SetBluetoothDiscoverable(ctx context.Context, discoverable bool) error {
	powered, _, _, _, err := d.getControllerState(ctx)
	if err != nil {
		return err
	}
	if !powered && discoverable {
		return errors.New("Bluetooth must be powered on before enabling discoverability")
	}
	commands := []string{"discoverable off", "pairable off"}
	if discoverable {
		commands = []string{"pairable-timeout 180", "discoverable-timeout 180", "pairable on", "discoverable on"}
	}
	for _, command := range commands {
		if _, err := d.command(ctx, command); err != nil {
			return fmt.Errorf("could not change Bluetooth discoverability (%s): %w", command, err)
		}
	}
	d.touchActivity()
	return nil
}

func (d *BluetoothDriver) PairBluetooth(ctx context.Context, address string) error {
	address = strings.ToUpper(strings.TrimSpace(address))
	if !validBluetoothAddress(address) {
		return errors.New("invalid Bluetooth device address")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	powered, _, _, _, err := d.getControllerState(ctx)
	if err != nil {
		return err
	}
	if !powered {
		if err := d.SetBluetoothPower(ctx, true); err != nil {
			return err
		}
	}
	infoOutput, infoErr := d.command(ctx, "info "+address)
	paired := infoErr == nil && strings.Contains(strings.ToLower(infoOutput), "paired: yes")
	if !paired {
		if _, err := d.commandWithTimeout(ctx, 30*time.Second, "pair "+address); err != nil {
			return fmt.Errorf("pair Bluetooth device %s: %w", address, err)
		}
	}
	if _, err := d.command(ctx, "trust "+address); err != nil {
		return fmt.Errorf("trust Bluetooth device %s: %w", address, err)
	}
	_, connectErr := d.commandWithTimeout(ctx, 30*time.Second, "connect "+address)
	verifyCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	verified, verifyErr := d.command(verifyCtx, "info "+address)
	if verifyErr != nil {
		return fmt.Errorf("could not verify Bluetooth link to %s: %w", address, verifyErr)
	}
	details := parseBluetoothDeviceDetails(verified, bluetoothDeviceInfo{Address: address})
	if !details.Paired {
		return fmt.Errorf("Bluetooth pairing did not complete for %s", address)
	}
	if !details.Connected {
		if connectErr != nil {
			return fmt.Errorf("Bluetooth device %s is paired but not connected: %w", address, connectErr)
		}
		return fmt.Errorf("Bluetooth device %s is paired but not connected", address)
	}
	d.touchActivity()
	return nil
}

func (d *BluetoothDriver) Discover(ctx context.Context) ([]*domainMedia.MediaPlayer, error) {
	powered, _, _, _, err := d.getControllerState(ctx)
	if err != nil {
		return nil, err
	}
	if !powered {
		if err := d.SetBluetoothPower(ctx, true); err != nil {
			return nil, err
		}
	}
	// A short, bounded scan lets the general media discovery endpoint include
	// A2DP speakers without keeping the controller in scan mode.
	if _, err := d.run(ctx, "", "--timeout", fmt.Sprint(bluetoothScanTimeout), "scan", "on"); err != nil {
		return nil, fmt.Errorf("Bluetooth scan failed: %w", err)
	}
	d.touchActivity()
	devices, err := d.listDeviceDetails(ctx)
	if err != nil {
		return nil, err
	}
	players := make([]*domainMedia.MediaPlayer, 0)
	for _, device := range devices {
		if !device.AudioSink {
			continue
		}
		id := "bluetooth-" + strings.ReplaceAll(strings.ToLower(device.Address), ":", "")
		player := audioPlayer(device.Name, domainMedia.PlatformBluetooth, id, bluetoothAudioEndpoint(device.Address))
		player.DeviceID = device.Address
		player.PairingRequired = !device.Paired
		player.Capabilities = d.Capabilities()
		players = append(players, player)
	}
	return players, nil
}

func bluetoothPlayerAddress(player *domainMedia.MediaPlayer) string {
	if player == nil {
		return ""
	}
	address := strings.ToUpper(strings.TrimSpace(player.DeviceID))
	if address == "" {
		endpoint := strings.TrimPrefix(player.Endpoint, "alsa:bluealsa:DEV=")
		if index := strings.IndexByte(endpoint, ','); index >= 0 {
			endpoint = endpoint[:index]
		}
		address = strings.ToUpper(strings.TrimSpace(endpoint))
	}
	return address
}

func (d *BluetoothDriver) ensureConnected(ctx context.Context, player *domainMedia.MediaPlayer) error {
	address := bluetoothPlayerAddress(player)
	if !validBluetoothAddress(address) {
		return errors.New("Bluetooth media player has an invalid device address")
	}
	output, err := d.command(ctx, "info "+address)
	if err == nil && strings.Contains(strings.ToLower(output), "connected: yes") {
		d.touchActivity()
		return nil
	}
	if err := d.PairBluetooth(ctx, address); err != nil {
		return err
	}
	return nil
}

func (d *BluetoothDriver) Probe(ctx context.Context, player *domainMedia.MediaPlayer) (domainMedia.PlaybackStatus, error) {
	address := strings.ToUpper(strings.TrimSpace(player.DeviceID))
	if !validBluetoothAddress(address) {
		return domainMedia.PlaybackStatus{}, errors.New("Bluetooth media player has an invalid device address")
	}
	powered, _, _, _, err := d.getControllerState(ctx)
	if err != nil {
		return domainMedia.PlaybackStatus{}, err
	}
	if !powered {
		return domainMedia.PlaybackStatus{}, errors.New("Bluetooth controller is powered off")
	}
	output, err := d.command(ctx, "info "+address)
	if err != nil {
		return domainMedia.PlaybackStatus{}, err
	}
	details := parseBluetoothDeviceDetails(output, bluetoothDeviceInfo{Address: address})
	if !details.Paired {
		return domainMedia.PlaybackStatus{}, errors.New("Bluetooth speaker is not paired")
	}
	if details.Connected {
		d.touchActivity()
	}
	if !d.local.hasSession(player.ID) {
		return domainMedia.PlaybackStatus{State: domainMedia.StateIdle, Capabilities: d.Capabilities()}, nil
	}
	return d.local.Probe(ctx, player)
}

func (d *BluetoothDriver) Play(ctx context.Context, player *domainMedia.MediaPlayer, request domainMedia.PlayRequest) (domainMedia.PlaybackStatus, error) {
	if err := d.ensureConnected(ctx, player); err != nil {
		return domainMedia.PlaybackStatus{}, err
	}
	return d.local.Play(ctx, player, request)
}

func (d *BluetoothDriver) SetState(ctx context.Context, player *domainMedia.MediaPlayer, state domainMedia.PlayerState) (domainMedia.PlaybackStatus, error) {
	if err := d.ensureConnected(ctx, player); err != nil {
		return domainMedia.PlaybackStatus{}, err
	}
	return d.local.SetState(ctx, player, state)
}

func (d *BluetoothDriver) SetVolume(ctx context.Context, player *domainMedia.MediaPlayer, volume float64) (domainMedia.PlaybackStatus, error) {
	if err := d.ensureConnected(ctx, player); err != nil {
		return domainMedia.PlaybackStatus{}, err
	}
	return d.local.SetVolume(ctx, player, volume)
}

func (d *BluetoothDriver) Close(ctx context.Context, player *domainMedia.MediaPlayer) error {
	return d.local.Close(ctx, player)
}

func (d *BluetoothDriver) checkIdlePowerOff() {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	status, err := d.BluetoothStatus(ctx)
	if err != nil {
		// Fail closed: if the controller state cannot be inspected, never power
		// it down while another system component might be using Bluetooth.
		return
	}
	d.mu.Lock()
	idleFor := time.Since(d.lastActivity)
	manualOff := d.manualOff
	d.mu.Unlock()
	if !shouldAutoPowerOff(status.Powered, status.Discovering, manualOff, len(status.ConnectedDevices), idleFor) {
		return
	}
	if err := d.SetBluetoothPower(ctx, false); err != nil {
		return
	}
	// The automatic transition is not a manual override; the next explicit
	// discovery or power-on action is allowed to enable the adapter again.
	d.mu.Lock()
	d.manualOff = false
	d.mu.Unlock()
}
