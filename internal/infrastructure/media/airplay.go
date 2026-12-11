package media

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	domainMedia "github.com/domus-hub/domus/internal/domain/media"
)

//go:embed airplay_bridge.py
var airplayBridgeScript []byte

type AirPlayDriver struct {
	mu       sync.Mutex
	sessions map[string]*raopSession
}

type raopSession struct {
	mu          sync.Mutex
	cmd         *exec.Cmd
	stdin       io.WriteCloser
	scan        *bufio.Scanner
	cancel      context.CancelFunc
	done        chan struct{}
	responses   chan airPlayReply
	readerError chan error
	waitError   error
}

type airPlayRequest struct {
	Action  string  `json:"action"`
	Host    string  `json:"host,omitempty"`
	URL     string  `json:"url,omitempty"`
	Volume  float64 `json:"volume,omitempty"`
	Pin     string  `json:"pin,omitempty"`
}

type airPlayDevice struct {
	Name            string `json:"name"`
	Model           string `json:"model,omitempty"`
	DeviceID        string `json:"device_id"`
	Endpoint        string `json:"endpoint"`
	PairingRequired bool   `json:"pairing_required"`
	Paired          bool   `json:"paired"`
}

type airPlayReply struct {
	OK           bool            `json:"ok"`
	Error        string          `json:"error,omitempty"`
	Devices      []airPlayDevice `json:"devices,omitempty"`
	Paired       bool            `json:"paired,omitempty"`
	Volume       *float64        `json:"volume,omitempty"`
	State        string          `json:"state,omitempty"`
	Finished     bool            `json:"finished,omitempty"`
	Event        string          `json:"event,omitempty"`
	Capabilities []string        `json:"capabilities,omitempty"`
}

// airPlayFriendlyName combines the advertised room/name with pyatv's
// detected model so users can distinguish a HomePod from an Apple TV.
func airPlayFriendlyName(model, name string) string {
	model = strings.TrimSpace(model)
	name = strings.TrimSpace(name)
	switch strings.ToLower(model) {
	case "homepod mini":
		model = "HomePod mini"
	case "homepod":
		model = "HomePod"
	case "homepod gen2":
		model = "HomePod (2ª generazione)"
	}
	if model == "" {
		return name
	}
	if name == "" {
		return model
	}
	if strings.Contains(strings.ToLower(name), strings.ToLower(model)) {
		return name
	}
	return model + " — " + name
}

func NewAirPlayDriver() *AirPlayDriver {
	return &AirPlayDriver{sessions: make(map[string]*raopSession)}
}

func (d *AirPlayDriver) Platform() domainMedia.Platform { return domainMedia.PlatformAirPlay }

// ProbeTimeout covers the unicast pyatv scan (up to 8s), RAOP connection
// setup, and the initial volume query. The application's generic 3s timeout
// is too short for HomePod receivers that answer unicast discovery slowly.
func (d *AirPlayDriver) ProbeTimeout() time.Duration {
	return 15 * time.Second
}

// Discovery includes multicast scanning, Avahi service resolution and a direct
// per-host fallback for RAOP devices missed by multicast pyatv discovery.
func (d *AirPlayDriver) DiscoveryTimeout() time.Duration {
	return 18 * time.Second
}


// RAOP supports streaming, stop and volume control. It does not expose a
// reliable pause/resume command, so the capability is intentionally omitted.
func (d *AirPlayDriver) Capabilities() []string {
	return mediaCapabilities("play", "stop", "volume", "status")
}

func (d *AirPlayDriver) pythonPath() (string, error) {
	if configured := strings.TrimSpace(os.Getenv("DOMUS_MEDIA_PYTHON")); configured != "" {
		if filepath.IsAbs(configured) {
			if _, err := os.Stat(configured); err != nil {
				return "", fmt.Errorf("configured pyatv interpreter is unavailable: %w", err)
			}
			return configured, nil
		}
		return exec.LookPath(configured)
	}
	return exec.LookPath("python3")
}

func (d *AirPlayDriver) runOnce(ctx context.Context, request airPlayRequest) (airPlayReply, error) {
	python, err := d.pythonPath()
	if err != nil {
		return airPlayReply{}, fmt.Errorf("AirPlay RAOP bridge requires Python 3 and pyatv: %w", err)
	}
	cmd := exec.CommandContext(ctx, python, "-c", string(airplayBridgeScript))
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return airPlayReply{}, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return airPlayReply{}, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return airPlayReply{}, fmt.Errorf("start AirPlay RAOP bridge: %w", err)
	}
	if err := json.NewEncoder(stdin).Encode(request); err != nil {
		_ = stdin.Close()
		_ = cmd.Wait()
		return airPlayReply{}, fmt.Errorf("send AirPlay request: %w", err)
	}
	_ = stdin.Close()
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 4096), 256*1024)
	if !scanner.Scan() {
		waitErr := cmd.Wait()
		if ctx.Err() != nil {
			return airPlayReply{}, ctx.Err()
		}
		if waitErr != nil {
			return airPlayReply{}, fmt.Errorf("AirPlay bridge exited: %w (%s)", waitErr, strings.TrimSpace(stderr.String()))
		}
		return airPlayReply{}, errors.New("AirPlay bridge returned no response")
	}
	var reply airPlayReply
	if err := json.Unmarshal(scanner.Bytes(), &reply); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return airPlayReply{}, fmt.Errorf("decode AirPlay bridge response: %w", err)
	}
	waitErr := cmd.Wait()
	if !reply.OK {
		return reply, errors.New(strings.TrimSpace(reply.Error))
	}
	if waitErr != nil {
		return reply, fmt.Errorf("AirPlay bridge failed: %w (%s)", waitErr, strings.TrimSpace(stderr.String()))
	}
	return reply, nil
}

func (d *AirPlayDriver) Discover(ctx context.Context) ([]*domainMedia.MediaPlayer, error) {
	reply, err := d.runOnce(ctx, airPlayRequest{Action: "scan"})
	if err != nil {
		return nil, err
	}
	if len(reply.Devices) == 0 {
		return nil, errors.New("pyatv found no RAOP speakers; check that Domus and the HomePod are on the same LAN, mDNS multicast (UDP 5353) is allowed, and Wi-Fi client isolation/VLAN filtering is disabled")
	}
	players := make([]*domainMedia.MediaPlayer, 0, len(reply.Devices))
	rejected := make([]string, 0)
	for _, device := range reply.Devices {
		if strings.TrimSpace(device.Endpoint) == "" || strings.TrimSpace(device.DeviceID) == "" {
			rejected = append(rejected, device.Name+": missing endpoint or device identifier")
			continue
		}
		if err := validatePrivateHost(ctx, device.Endpoint); err != nil {
			rejected = append(rejected, fmt.Sprintf("%s (%s): %v", device.Name, device.Endpoint, err))
			continue
		}
		player := audioPlayer(airPlayFriendlyName(device.Model, device.Name), domainMedia.PlatformAirPlay, device.DeviceID, device.Endpoint)
		player.PairingRequired = device.PairingRequired && !device.Paired
		player.Capabilities = d.Capabilities()
		players = append(players, player)
	}
	if len(players) == 0 && len(rejected) > 0 {
		return nil, fmt.Errorf("pyatv found AirPlay/RAOP candidates but Domus rejected all of them: %s", strings.Join(rejected, "; "))
	}
	return players, nil
}

// Pair completes RAOP PIN pairing and persists credentials in pyatv FileStorage.
func (d *AirPlayDriver) Pair(ctx context.Context, host, pin string) error {
	if err := validatePrivateHost(ctx, host); err != nil {
		return err
	}
	reply, err := d.runOnce(ctx, airPlayRequest{Action: "pair", Host: host, Pin: strings.TrimSpace(pin)})
	if err != nil {
		return err
	}
	if !reply.OK || !reply.Paired {
		return errors.New("AirPlay RAOP pairing did not complete")
	}
	return nil
}

func (d *AirPlayDriver) Probe(ctx context.Context, player *domainMedia.MediaPlayer) (domainMedia.PlaybackStatus, error) {
	if err := validatePrivateHost(ctx, player.Endpoint); err != nil {
		return domainMedia.PlaybackStatus{}, err
	}
	if session := d.currentSession(player.ID); session != nil {
		reply, err := session.command(ctx, map[string]any{"command": "status"})
		if err != nil {
			return domainMedia.PlaybackStatus{}, err
		}
		state := domainMedia.StatePlaying
		if reply.Finished || reply.Event == "finished" || reply.State == "stopped" {
			state = domainMedia.StateStopped
		}
		status := domainMedia.PlaybackStatus{
			State:        state,
			Capabilities: d.Capabilities(),
		}
		if reply.Volume != nil {
			status.Volume = *reply.Volume
		}
		return status, nil
	}
	reply, err := d.runOnce(ctx, airPlayRequest{Action: "probe", Host: player.Endpoint})
	if err != nil {
		return domainMedia.PlaybackStatus{}, err
	}
	status := domainMedia.PlaybackStatus{Capabilities: d.Capabilities()}
	if reply.Volume != nil {
		status.Volume = *reply.Volume
	}
	// RAOP does not report current track metadata or a complete transport state.
	return status, nil
}

func (d *AirPlayDriver) Play(ctx context.Context, player *domainMedia.MediaPlayer, request domainMedia.PlayRequest) (domainMedia.PlaybackStatus, error) {
	if err := validatePrivateHost(ctx, player.Endpoint); err != nil {
		return domainMedia.PlaybackStatus{}, err
	}
	if !supportsRAOPMedia(request.URL, request.ContentType) {
		return domainMedia.PlaybackStatus{}, errors.New("AirPlay RAOP accepts MP3, WAV, FLAC or OGG streams over HTTP(S)")
	}
	if err := d.closeSession(ctx, player.ID); err != nil {
		return domainMedia.PlaybackStatus{}, err
	}
	python, err := d.pythonPath()
	if err != nil {
		return domainMedia.PlaybackStatus{}, fmt.Errorf("AirPlay RAOP bridge requires Python 3 and pyatv: %w", err)
	}
	processCtx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(processCtx, python, "-c", string(airplayBridgeScript))
	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return domainMedia.PlaybackStatus{}, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return domainMedia.PlaybackStatus{}, err
	}
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		cancel()
		return domainMedia.PlaybackStatus{}, fmt.Errorf("start AirPlay RAOP bridge: %w", err)
	}
	session := &raopSession{
		cmd: cmd, stdin: stdin, scan: bufio.NewScanner(stdout), cancel: cancel, done: make(chan struct{}),
	}
	session.scan.Buffer(make([]byte, 4096), 256*1024)
	if err := json.NewEncoder(stdin).Encode(airPlayRequest{Action: "play", Host: player.Endpoint, URL: request.URL}); err != nil {
		cancel()
		_ = cmd.Wait()
		return domainMedia.PlaybackStatus{}, fmt.Errorf("start AirPlay stream: %w", err)
	}

	session.responses = make(chan airPlayReply, 8)
	session.readerError = make(chan error, 1)
	d.mu.Lock()
	d.sessions[player.ID] = session
	d.mu.Unlock()
	go d.readSessionOutput(player.ID, session)

	select {
	case <-ctx.Done():
		cancel()
		return domainMedia.PlaybackStatus{}, ctx.Err()
	case result := <-session.responses:
		if !result.OK {
			cancel()
			return domainMedia.PlaybackStatus{}, errors.New(result.Error)
		}
		if result.Finished || result.Event == "finished" {
			return domainMedia.PlaybackStatus{State: domainMedia.StateStopped, Capabilities: d.Capabilities()}, nil
		}
		status := domainMedia.PlaybackStatus{
			State:        domainMedia.StatePlaying,
			Capabilities: d.Capabilities(),
		}
		if result.Volume != nil {
			status.Volume = *result.Volume
		}
		select {
		case <-session.done:
			return domainMedia.PlaybackStatus{}, errors.New("AirPlay stream ended immediately after startup")
		default:
		}
		return status, nil
	case err := <-session.readerError:
		cancel()
		return domainMedia.PlaybackStatus{}, err
	}
}

func supportsRAOPMedia(rawURL, contentType string) bool {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	mime := strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	if mime != "" {
		switch mime {
		case "audio/mpeg", "audio/mp3", "audio/wav", "audio/x-wav", "audio/flac", "audio/ogg", "application/ogg":
			return true
		default:
			return false
		}
	}
	ext := strings.ToLower(filepath.Ext(u.Path))
	switch ext {
	case ".mp3", ".wav", ".flac", ".ogg":
		return true
	default:
		return false
	}
}

func (d *AirPlayDriver) SetState(ctx context.Context, player *domainMedia.MediaPlayer, state domainMedia.PlayerState) (domainMedia.PlaybackStatus, error) {
	switch state {
	case domainMedia.StatePlaying:
		if player.CurrentURL == "" {
			return domainMedia.PlaybackStatus{}, errors.New("no previous AirPlay stream is available to resume")
		}
		return d.Play(ctx, player, domainMedia.PlayRequest{
			URL: player.CurrentURL, Title: player.CurrentTitle, Artist: player.CurrentArtist,
			ContentType: domainMedia.InferContentType(player.CurrentURL),
		})
	case domainMedia.StateStopped:
		if err := d.closeSession(ctx, player.ID); err != nil {
			return domainMedia.PlaybackStatus{}, err
		}
		return domainMedia.PlaybackStatus{State: domainMedia.StateStopped, Capabilities: d.Capabilities()}, nil
	case domainMedia.StatePaused:
		return domainMedia.PlaybackStatus{}, fmt.Errorf("%w: RAOP does not implement pause", appUnsupportedOperation())
	default:
		return domainMedia.PlaybackStatus{}, fmt.Errorf("unsupported AirPlay state %q", state)
	}
}

func appUnsupportedOperation() error {
	return errors.New("operation is unsupported by this AirPlay protocol")
}

func (d *AirPlayDriver) SetVolume(ctx context.Context, player *domainMedia.MediaPlayer, volume float64) (domainMedia.PlaybackStatus, error) {
	if volume < 0 || volume > 1 {
		return domainMedia.PlaybackStatus{}, errors.New("volume must be between 0 and 1")
	}
	if err := validatePrivateHost(ctx, player.Endpoint); err != nil {
		return domainMedia.PlaybackStatus{}, err
	}
	if session := d.currentSession(player.ID); session != nil {
		reply, err := session.command(ctx, map[string]any{"command": "volume", "volume": volume})
		if err != nil {
			return domainMedia.PlaybackStatus{}, err
		}
		status := domainMedia.PlaybackStatus{Capabilities: d.Capabilities()}
		if reply.Volume != nil {
			status.Volume = *reply.Volume
		} else {
			status.Volume = volume
		}
		return status, nil
	}
	reply, err := d.runOnce(ctx, airPlayRequest{Action: "volume", Host: player.Endpoint, Volume: volume})
	if err != nil {
		return domainMedia.PlaybackStatus{}, err
	}
	status := domainMedia.PlaybackStatus{Capabilities: d.Capabilities(), Volume: volume}
	if reply.Volume != nil {
		status.Volume = *reply.Volume
	}
	return status, nil
}

// Close stops any Domus-owned RAOP stream before a player is removed.
func (d *AirPlayDriver) Close(ctx context.Context, player *domainMedia.MediaPlayer) error {
	return d.closeSession(ctx, player.ID)
}

func (d *AirPlayDriver) currentSession(playerID string) *raopSession {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.sessions[playerID]
}

func (d *AirPlayDriver) readSessionOutput(playerID string, session *raopSession) {
	for session.scan.Scan() {
		var reply airPlayReply
		if err := json.Unmarshal(session.scan.Bytes(), &reply); err != nil {
			select {
			case session.readerError <- err:
			default:
			}
			continue
		}
		select {
		case session.responses <- reply:
		case <-session.done:
			return
		}
	}
	if err := session.scan.Err(); err != nil {
		select {
		case session.readerError <- err:
		default:
		}
	}
	// Wait only after stdout has been fully consumed; StdoutPipe must be read
	// to EOF before os/exec.Wait closes the pipe.
	session.waitError = session.cmd.Wait()
	close(session.done)
	d.mu.Lock()
	if d.sessions[playerID] == session {
		delete(d.sessions, playerID)
	}
	d.mu.Unlock()
}

func (d *AirPlayDriver) closeSession(ctx context.Context, playerID string) error {
	session := d.currentSession(playerID)
	if session == nil {
		return nil
	}
	reply, err := session.command(ctx, map[string]any{"command": "stop"})
	if err != nil {
		session.cancel()
	}
	select {
	case <-session.done:
	case <-ctx.Done():
		session.cancel()
		return ctx.Err()
	case <-time.After(2 * time.Second):
		session.cancel()
		return errors.New("timed out stopping AirPlay RAOP stream")
	}
	d.mu.Lock()
	if d.sessions[playerID] == session {
		delete(d.sessions, playerID)
	}
	d.mu.Unlock()
	if err != nil {
		return err
	}
	if !reply.OK {
		return errors.New(reply.Error)
	}
	return nil
}

func (s *raopSession) command(ctx context.Context, command map[string]any) (airPlayReply, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	select {
	case <-s.done:
		if s.waitError != nil {
			return airPlayReply{}, fmt.Errorf("AirPlay RAOP stream exited: %w", s.waitError)
		}
		return airPlayReply{}, errors.New("AirPlay RAOP stream has exited")
	default:
	}
	stop := context.AfterFunc(ctx, s.cancel)
	defer stop()
	if err := json.NewEncoder(s.stdin).Encode(command); err != nil {
		return airPlayReply{}, err
	}
	select {
	case <-ctx.Done():
		return airPlayReply{}, ctx.Err()
	case err := <-s.readerError:
		return airPlayReply{}, err
	case <-s.done:
		return airPlayReply{}, errors.New("AirPlay RAOP stream exited before replying")
	case reply := <-s.responses:
		if !reply.OK {
			return reply, errors.New(reply.Error)
		}
		return reply, nil
	}
}
