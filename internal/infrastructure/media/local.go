package media

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	domainMedia "github.com/domus-hub/domus/internal/domain/media"
	"github.com/google/uuid"
)

type LocalDriver struct {
	mu       sync.Mutex
	sessions map[string]*mpvSession
}

type mpvSession struct {
	mu      sync.Mutex
	cmd     *exec.Cmd
	cancel  context.CancelFunc
	socket  string
	dir     string
	done    chan struct{}
}

func NewLocalDriver() *LocalDriver {
	return &LocalDriver{sessions: make(map[string]*mpvSession)}
}

func (d *LocalDriver) Platform() domainMedia.Platform { return domainMedia.PlatformLocal }

func (d *LocalDriver) Capabilities() []string {
	return mediaCapabilities("play", "pause", "stop", "volume", "status")
}

func (d *LocalDriver) Discover(ctx context.Context) ([]*domainMedia.MediaPlayer, error) {
	if _, err := exec.LookPath("mpv"); err != nil {
		return nil, errors.New("MPV is not installed; install mpv to enable local audio output")
	}
	aplay, err := exec.LookPath("aplay")
	if err != nil {
		return nil, errors.New("ALSA utilities are not installed; install alsa-utils to discover local sound outputs")
	}
	// -L enumerates PCM aliases (default, sysdefault, hw, plughw, front, etc.).
	// Several aliases can target the same physical output, so presenting that
	// list as independent speakers creates duplicate Domus players. Enumerate
	// only actual playback hardware and expose one plughw endpoint per card/device.
	cmd := exec.CommandContext(ctx, aplay, "-l")
	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("list ALSA hardware playback devices: %w", err)
	}
	result := parseALSAHardwareDevices(output)
	if len(result) == 0 {
		return nil, errors.New("ALSA reported no physical playback devices; virtual PCM aliases are not registered as separate speakers")
	}
	for _, player := range result {
		player.Capabilities = d.Capabilities()
	}
	return result, nil
}

var alsaPlaybackDevicePattern = regexp.MustCompile(
	`^card\\s+[0-9]+:\\s*([A-Za-z0-9_.-]+)\\s+\\[([^\\]]+)\\],\\s*device\\s+([0-9]+):\\s*([^\\[]+)(?:\\s+\\[([^\\]]+)\\])?package media

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	domainMedia "github.com/domus-hub/domus/internal/domain/media"
	"github.com/google/uuid"
)

type LocalDriver struct {
	mu       sync.Mutex
	sessions map[string]*mpvSession
}

type mpvSession struct {
	mu      sync.Mutex
	cmd     *exec.Cmd
	cancel  context.CancelFunc
	socket  string
	dir     string
	done    chan struct{}
}

func NewLocalDriver() *LocalDriver {
	return &LocalDriver{sessions: make(map[string]*mpvSession)}
}

func (d *LocalDriver) Platform() domainMedia.Platform { return domainMedia.PlatformLocal }

func (d *LocalDriver) Capabilities() []string {
	return mediaCapabilities("play", "pause", "stop", "volume", "status")
}

func (d *LocalDriver) Discover(ctx context.Context) ([]*domainMedia.MediaPlayer, error) {
	if _, err := exec.LookPath("mpv"); err != nil {
		return nil, errors.New("MPV is not installed; install mpv to enable local audio output")
	}
	aplay, err := exec.LookPath("aplay")
	if err != nil {
		return nil, errors.New("ALSA utilities are not installed; install alsa-utils to discover local sound outputs")
	}
	// -L enumerates PCM aliases (default, sysdefault, hw, plughw, front, etc.).
	// Several aliases can target the same physical output, so presenting that
	// list as independent speakers creates duplicate Domus players. Enumerate
	// only actual playback hardware and expose one plughw endpoint per card/device.
	cmd := exec.CommandContext(ctx, aplay, "-l")
	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("list ALSA hardware playback devices: %w", err)
	}
	result := parseALSAHardwareDevices(output)
	if len(result) == 0 {
		return nil, errors.New("ALSA reported no physical playback devices; virtual PCM aliases are not registered as separate speakers")
	}
	for _, player := range result {
		player.Capabilities = d.Capabilities()
	}
	return result, nil
}

,
)

// parseALSAHardwareDevices returns one stable renderer for each real ALSA
// card/device pair. The plughw wrapper performs sample-format/rate conversion,
// but does not create another speaker for the same underlying hardware.
func parseALSAHardwareDevices(output []byte) []*domainMedia.MediaPlayer {
	players := make([]*domainMedia.MediaPlayer, 0)
	seen := make(map[string]struct{})
	for _, line := range strings.Split(string(output), "\\n") {
		matches := alsaPlaybackDevicePattern.FindStringSubmatch(strings.TrimSpace(line))
		if len(matches) == 0 {
			continue
		}
		cardID := strings.TrimSpace(matches[1])
		cardName := strings.TrimSpace(matches[2])
		deviceNumber := strings.TrimSpace(matches[3])
		deviceName := strings.TrimSpace(matches[4])
		pcm := "plughw:CARD=" + cardID + ",DEV=" + deviceNumber
		if !safeALSADevice(pcm) {
			continue
		}
		if _, ok := seen[pcm]; ok {
			continue
		}
		seen[pcm] = struct{}{}
		name := cardName
		if deviceName != "" && !strings.EqualFold(deviceName, cardName) {
			name += " — " + deviceName
		}
		id := "alsa-" + uuid.NewSHA1(uuid.NameSpaceOID, []byte(cardID+":"+deviceNumber)).String()[:12]
		players = append(players, audioPlayer(name, domainMedia.PlatformLocal, id, "alsa:"+pcm))
	}
	return players
}

func safeALSADevice(device string) bool {
	if device == "" || len(device) > 160 {
		return false
	}
	for _, r := range device {
		if !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') &&
			!(r >= '0' && r <= '9') && !strings.ContainsRune("._,:=-", r) {
			return false
		}
	}
	return true
}

func (d *LocalDriver) ensureSession(ctx context.Context, player *domainMedia.MediaPlayer) (*mpvSession, error) {
	d.mu.Lock()
	if existing := d.sessions[player.ID]; existing != nil {
		select {
		case <-existing.done:
			delete(d.sessions, player.ID)
		default:
			d.mu.Unlock()
			return existing, nil
		}
	}
	d.mu.Unlock()

	if _, err := exec.LookPath("mpv"); err != nil {
		return nil, errors.New("MPV is not installed")
	}
	device := strings.TrimPrefix(player.Endpoint, "alsa:")
	if !safeALSADevice(device) {
		return nil, errors.New("invalid ALSA output device")
	}
	dir, err := os.MkdirTemp("", "domus-mpv-")
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(dir, 0700); err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	socket := filepath.Join(dir, "mpv.sock")
	processCtx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(processCtx, "mpv",
		"--no-video",
		"--idle=yes",
		"--force-window=no",
		"--no-terminal",
		"--msg-level=all=no",
		"--input-ipc-server="+socket,
		"--audio-device=alsa/"+device,
		"--volume=50",
	)
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		cancel()
		_ = os.RemoveAll(dir)
		return nil, fmt.Errorf("start MPV audio output: %w", err)
	}
	session := &mpvSession{cmd: cmd, cancel: cancel, socket: socket, dir: dir, done: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(session.done)
		_ = os.RemoveAll(dir)
	}()

	deadline := time.NewTimer(2500 * time.Millisecond)
	defer deadline.Stop()
	ticker := time.NewTicker(40 * time.Millisecond)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			cancel()
			return nil, ctx.Err()
		}
		conn, dialErr := net.DialTimeout("unix", socket, 100*time.Millisecond)
		if dialErr == nil {
			_ = conn.Close()
			break
		}
		select {
		case <-ctx.Done():
			cancel()
			return nil, ctx.Err()
		case <-session.done:
			return nil, errors.New("MPV exited before its control socket became ready")
		case <-deadline.C:
			cancel()
			return nil, errors.New("timed out waiting for MPV IPC socket")
		case <-ticker.C:
		}
	}

	d.mu.Lock()
	if current := d.sessions[player.ID]; current != nil {
		select {
		case <-current.done:
		default:
			d.mu.Unlock()
			cancel()
			return current, nil
		}
	}
	d.sessions[player.ID] = session
	d.mu.Unlock()
	return session, nil
}

func (s *mpvSession) command(ctx context.Context, args ...any) (json.RawMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	select {
	case <-s.done:
		return nil, errors.New("MPV audio session has exited")
	default:
	}
	conn, err := net.DialTimeout("unix", s.socket, 1500*time.Millisecond)
	if err != nil {
		return nil, fmt.Errorf("connect to MPV IPC: %w", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2500 * time.Millisecond))
	requestID := time.Now().UnixNano()
	request := map[string]any{"command": args, "request_id": requestID}
	if err := json.NewEncoder(conn).Encode(request); err != nil {
		return nil, err
	}
	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 4096), 128*1024)
	for scanner.Scan() {
		var response struct {
			RequestID int64           `json:"request_id"`
			Error     string          `json:"error"`
			Data      json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &response); err != nil {
			continue
		}
		if response.RequestID != requestID {
			continue
		}
		if response.Error != "success" {
			return nil, fmt.Errorf("MPV command failed: %s", response.Error)
		}
		return response.Data, nil
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return nil, errors.New("MPV IPC closed before returning a response")
}

func (d *LocalDriver) readStatus(ctx context.Context, player *domainMedia.MediaPlayer) (domainMedia.PlaybackStatus, error) {
	session, err := d.ensureSession(ctx, player)
	if err != nil {
		return domainMedia.PlaybackStatus{}, err
	}
	get := func(property string) json.RawMessage {
		value, _ := session.command(ctx, "get_property", property)
		return value
	}
	status := domainMedia.PlaybackStatus{
		State:        domainMedia.StateIdle,
		Capabilities: d.Capabilities(),
	}
	var volume float64
	if data := get("volume"); len(data) > 0 && json.Unmarshal(data, &volume) == nil {
		status.Volume = volume / 100
	}
	var idle bool
	_ = json.Unmarshal(get("idle-active"), &idle)
	if idle {
		status.State = domainMedia.StateIdle
	} else {
		var paused bool
		if data := get("pause"); len(data) > 0 && json.Unmarshal(data, &paused) == nil && paused {
			status.State = domainMedia.StatePaused
		} else {
			status.State = domainMedia.StatePlaying
		}
	}
	_ = json.Unmarshal(get("media-title"), &status.CurrentTitle)
	_ = json.Unmarshal(get("time-pos"), &status.PositionSeconds)
	_ = json.Unmarshal(get("duration"), &status.DurationSeconds)
	return status, nil
}

func (d *LocalDriver) Probe(ctx context.Context, player *domainMedia.MediaPlayer) (domainMedia.PlaybackStatus, error) {
	return d.readStatus(ctx, player)
}

func (d *LocalDriver) Play(ctx context.Context, player *domainMedia.MediaPlayer, request domainMedia.PlayRequest) (domainMedia.PlaybackStatus, error) {
	session, err := d.ensureSession(ctx, player)
	if err != nil {
		return domainMedia.PlaybackStatus{}, err
	}
	if _, err := session.command(ctx, "loadfile", request.URL, "replace"); err != nil {
		return domainMedia.PlaybackStatus{}, fmt.Errorf("load media on local output: %w", err)
	}
	status, err := d.readStatus(ctx, player)
	if err != nil {
		return domainMedia.PlaybackStatus{}, err
	}
	if status.CurrentTitle == "" {
		status.CurrentTitle = request.Title
	}
	status.State = domainMedia.StatePlaying
	return status, nil
}

func (d *LocalDriver) SetState(ctx context.Context, player *domainMedia.MediaPlayer, state domainMedia.PlayerState) (domainMedia.PlaybackStatus, error) {
	session, err := d.ensureSession(ctx, player)
	if err != nil {
		return domainMedia.PlaybackStatus{}, err
	}
	switch state {
	case domainMedia.StatePlaying:
		_, err = session.command(ctx, "set_property", "pause", false)
	case domainMedia.StatePaused:
		_, err = session.command(ctx, "set_property", "pause", true)
	case domainMedia.StateStopped:
		_, err = session.command(ctx, "stop")
	default:
		return domainMedia.PlaybackStatus{}, fmt.Errorf("unsupported local playback state %q", state)
	}
	if err != nil {
		return domainMedia.PlaybackStatus{}, err
	}
	return d.readStatus(ctx, player)
}

func (d *LocalDriver) SetVolume(ctx context.Context, player *domainMedia.MediaPlayer, volume float64) (domainMedia.PlaybackStatus, error) {
	session, err := d.ensureSession(ctx, player)
	if err != nil {
		return domainMedia.PlaybackStatus{}, err
	}
	if _, err := session.command(ctx, "set_property", "volume", math.Round(volume*100)); err != nil {
		return domainMedia.PlaybackStatus{}, err
	}
	return d.readStatus(ctx, player)
}

func (d *LocalDriver) Close(ctx context.Context, player *domainMedia.MediaPlayer) error {
	d.mu.Lock()
	session := d.sessions[player.ID]
	delete(d.sessions, player.ID)
	d.mu.Unlock()
	if session == nil {
		return nil
	}
	session.cancel()
	select {
	case <-session.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(2 * time.Second):
		return errors.New("timed out stopping local MPV session")
	}
}
