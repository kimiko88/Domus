package media

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/domus-hub/domus/internal/domain/events"
	domainMedia "github.com/domus-hub/domus/internal/domain/media"
	"github.com/google/uuid"
)

var (
	ErrTransportUnavailable = errors.New("no real media transport provider is configured")
	ErrUnsupportedOperation = errors.New("the selected media transport does not support this operation")
	ErrInvalidMediaURL      = errors.New("media URL must be a valid HTTP or HTTPS URL")
)

// Driver is implemented by a real protocol adapter. Probe must query the
// renderer; it must not infer device state from values stored in SQLite.
type Driver interface {
	Platform() domainMedia.Platform
	Capabilities() []string
	Discover(context.Context) ([]*domainMedia.MediaPlayer, error)
	Probe(context.Context, *domainMedia.MediaPlayer) (domainMedia.PlaybackStatus, error)
	Play(context.Context, *domainMedia.MediaPlayer, domainMedia.PlayRequest) (domainMedia.PlaybackStatus, error)
	SetState(context.Context, *domainMedia.MediaPlayer, domainMedia.PlayerState) (domainMedia.PlaybackStatus, error)
	SetVolume(context.Context, *domainMedia.MediaPlayer, float64) (domainMedia.PlaybackStatus, error)
}

type Repository interface {
	SavePlayer(ctx context.Context, p *domainMedia.MediaPlayer) error
	GetPlayer(ctx context.Context, id string) (*domainMedia.MediaPlayer, error)
	ListPlayers(ctx context.Context) ([]*domainMedia.MediaPlayer, error)
	DeletePlayer(ctx context.Context, id string) error
}

type MemoryRepository struct {
	mu      sync.RWMutex
	players map[string]*domainMedia.MediaPlayer
}

func NewMemoryRepository() *MemoryRepository {
	return &MemoryRepository{players: make(map[string]*domainMedia.MediaPlayer)}
}

func (m *MemoryRepository) SavePlayer(ctx context.Context, p *domainMedia.MediaPlayer) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	copy := *p
	m.players[p.ID] = &copy
	return nil
}

func (m *MemoryRepository) GetPlayer(ctx context.Context, id string) (*domainMedia.MediaPlayer, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	p, ok := m.players[id]
	if !ok {
		return nil, fmt.Errorf("media player not found: %s", id)
	}
	copy := *p
	return &copy, nil
}

func (m *MemoryRepository) ListPlayers(ctx context.Context) ([]*domainMedia.MediaPlayer, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	list := make([]*domainMedia.MediaPlayer, 0, len(m.players))
	for _, p := range m.players {
		copy := *p
		list = append(list, &copy)
	}
	return list, nil
}

func (m *MemoryRepository) DeletePlayer(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.players, id)
	return nil
}

type DiscoveryReport struct {
	Devices []*domainMedia.MediaPlayer `json:"devices"`
	Errors  map[string]string          `json:"errors,omitempty"`
}

type Service struct {
	repo    Repository
	bus     events.Bus
	drivers map[domainMedia.Platform]Driver
}

func NewService(repo Repository, bus events.Bus, drivers ...Driver) *Service {
	s := &Service{
		repo:    repo,
		bus:     bus,
		drivers: make(map[domainMedia.Platform]Driver, len(drivers)),
	}
	for _, driver := range drivers {
		if driver != nil {
			s.drivers[driver.Platform()] = driver
		}
	}
	return s
}

func (s *Service) RegisterPlayer(ctx context.Context, name string, platform domainMedia.Platform, areaID *string) (*domainMedia.MediaPlayer, error) {
	return s.RegisterPlayerWithEndpoint(ctx, name, platform, "", "", areaID)
}

// RegisterPlayerWithEndpoint saves a real renderer identity. An empty endpoint
// is retained for compatibility with old/manual records but is never enabled.
func (s *Service) RegisterPlayerWithEndpoint(ctx context.Context, name string, platform domainMedia.Platform, deviceID, endpoint string, areaID *string) (*domainMedia.MediaPlayer, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("media player name is required")
	}
	switch platform {
	case domainMedia.PlatformCast, domainMedia.PlatformAirPlay, domainMedia.PlatformDLNA, domainMedia.PlatformLocal, domainMedia.PlatformBluetooth:
	default:
		return nil, fmt.Errorf("unsupported media platform %q", platform)
	}
	if _, ok := s.drivers[platform]; !ok && endpoint != "" {
		return nil, ErrTransportUnavailable
	}
	p := &domainMedia.MediaPlayer{
		ID:        "media_" + uuid.NewString()[:8],
		Name:      name,
		DeviceID:  strings.TrimSpace(deviceID),
		Endpoint:  strings.TrimSpace(endpoint),
		Platform:  platform,
		AreaID:    areaID,
		CreatedAt: time.Now().UTC(),
	}
	if err := s.repo.SavePlayer(ctx, p); err != nil {
		return nil, err
	}
	return p, nil
}

// PairAirPlay completes RAOP PIN pairing and stores the credentials with pyatv.
// PairAirPlay completes RAOP PIN pairing and stores the credentials with pyatv.
func (s *Service) PairAirPlay(ctx context.Context, endpoint, pin string) error {
	driver := s.drivers[domainMedia.PlatformAirPlay]
	if driver == nil {
		return ErrTransportUnavailable
	}
	pairer, ok := driver.(interface {
		Pair(context.Context, string, string) error
	})
	if !ok {
		return ErrUnsupportedOperation
	}
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		return errors.New("AirPlay endpoint is required")
	}
	if len(pin) > 16 {
		return errors.New("AirPlay PIN is too long")
	}
	return pairer.Pair(ctx, endpoint, strings.TrimSpace(pin))
}


func (s *Service) Discover(ctx context.Context) DiscoveryReport {
	type result struct {
		platform domainMedia.Platform
		devices  []*domainMedia.MediaPlayer
		err      error
	}
	results := make(chan result, len(s.drivers))
	var wg sync.WaitGroup
	for platform, driver := range s.drivers {
		platform, driver := platform, driver
		wg.Add(1)
		go func() {
			defer wg.Done()
			scanTimeout := driverDiscoveryTimeout(driver)
			scanCtx, cancel := context.WithTimeout(ctx, scanTimeout)
			defer cancel()
			devices, err := driver.Discover(scanCtx)
			results <- result{platform: platform, devices: devices, err: err}
		}()
	}
	wg.Wait()
	close(results)

	report := DiscoveryReport{Devices: []*domainMedia.MediaPlayer{}, Errors: map[string]string{}}
	for item := range results {
		if item.err != nil {
			report.Errors[string(item.platform)] = item.err.Error()
			continue
		}
		for _, p := range item.devices {
			if p == nil {
				continue
			}
			p.Platform = item.platform
			if len(p.Capabilities) == 0 {
				p.Capabilities = append([]string(nil), s.drivers[item.platform].Capabilities()...)
			}
			report.Devices = append(report.Devices, p)
		}
	}
	if len(report.Errors) == 0 {
		report.Errors = nil
	}
	return report
}

func (s *Service) ListPlayers(ctx context.Context) ([]*domainMedia.MediaPlayer, error) {
	players, err := s.repo.ListPlayers(ctx)
	if err != nil {
		return nil, err
	}
	var wg sync.WaitGroup
	for _, player := range players {
		player := player
		driver := s.drivers[player.Platform]
		if driver == nil {
			player.ControlAvailable = false
			player.Capabilities = nil
			player.State = ""
			player.Volume = 0
			player.ConnectionError = fmt.Sprintf("No transport driver is configured for %q.", player.Platform)
			continue
		}
		if strings.TrimSpace(player.Endpoint) == "" {
			player.ControlAvailable = false
			player.Capabilities = nil
			player.State = ""
			player.Volume = 0
			player.ConnectionError = "No renderer address is stored. Remove and rediscover this device."
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			probeCtx, cancel := context.WithTimeout(ctx, driverProbeTimeout(driver))
			defer cancel()
			status, probeErr := driver.Probe(probeCtx, player)
			if probeErr != nil {
				player.ControlAvailable = false
				player.ConnectionError = probeErr.Error()
				player.Capabilities = append([]string(nil), driver.Capabilities()...)
				player.State = ""
				player.Volume = 0
				return
			}
			player.ConnectionError = ""
			applyStatus(player, status)
			player.ControlAvailable = true
			if len(player.Capabilities) == 0 {
				player.Capabilities = append([]string(nil), driver.Capabilities()...)
			}
		}()
	}
	wg.Wait()
	return players, nil
}

func (s *Service) GetPlayer(ctx context.Context, id string) (*domainMedia.MediaPlayer, error) {
	return s.repo.GetPlayer(ctx, id)
}

func (s *Service) DeletePlayer(ctx context.Context, id string) error {
	player, playerErr := s.repo.GetPlayer(ctx, id)
	if playerErr == nil {
		if closer, ok := s.drivers[player.Platform].(interface {
			Close(context.Context, *domainMedia.MediaPlayer) error
		}); ok {
			_ = closer.Close(ctx, player)
		}
	}
	return s.repo.DeletePlayer(ctx, id)
}

func (s *Service) Play(ctx context.Context, id string, request domainMedia.PlayRequest) (*domainMedia.MediaPlayer, error) {
	player, driver, err := s.getControllablePlayer(ctx, id)
	if err != nil {
		return nil, err
	}
	request.URL = strings.TrimSpace(request.URL)
	if err := validateMediaURL(ctx, request.URL); err != nil {
		return nil, err
	}
	if strings.TrimSpace(request.Title) == "" {
		parsed, _ := url.Parse(request.URL)
		request.Title = parsed.Path
	}
	if request.ContentType == "" {
		request.ContentType = domainMedia.InferContentType(request.URL)
	}
	status, err := driver.Play(ctx, player, request)
	if err != nil {
		return nil, err
	}
	applyStatus(player, status)
	if player.CurrentTitle == "" {
		player.CurrentTitle = request.Title
	}
	if player.CurrentArtist == "" {
		player.CurrentArtist = request.Artist
	}
	player.CurrentURL = request.URL
	player.ControlAvailable = true
	if len(player.Capabilities) == 0 {
		player.Capabilities = append([]string(nil), driver.Capabilities()...)
	}
	if err := s.repo.SavePlayer(ctx, player); err != nil {
		return nil, err
	}
	s.publishChange(ctx, player)
	return player, nil
}

func (s *Service) SetState(ctx context.Context, id string, state domainMedia.PlayerState) (*domainMedia.MediaPlayer, error) {
	player, driver, err := s.getControllablePlayer(ctx, id)
	if err != nil {
		return nil, err
	}
	if state != domainMedia.StatePlaying && state != domainMedia.StatePaused && state != domainMedia.StateStopped {
		return nil, fmt.Errorf("unsupported playback state %q", state)
	}
	capability := ""
	switch state {
	case domainMedia.StatePlaying:
		capability = "play"
	case domainMedia.StatePaused:
		capability = "pause"
	case domainMedia.StateStopped:
		capability = "stop"
	}
	if !hasCapability(player.Capabilities, capability) {
		return nil, fmt.Errorf("%w: %s", ErrUnsupportedOperation, state)
	}
	status, err := driver.SetState(ctx, player, state)
	if err != nil {
		return nil, err
	}
	applyStatus(player, status)
	player.ControlAvailable = true
	if len(player.Capabilities) == 0 {
		player.Capabilities = append([]string(nil), driver.Capabilities()...)
	}
	if err := s.repo.SavePlayer(ctx, player); err != nil {
		return nil, err
	}
	s.publishChange(ctx, player)
	return player, nil
}

func (s *Service) SetVolume(ctx context.Context, id string, volume float64) (*domainMedia.MediaPlayer, error) {
	if volume < 0 || volume > 1 {
		return nil, errors.New("volume must be between 0 and 1")
	}
	player, driver, err := s.getControllablePlayer(ctx, id)
	if err != nil {
		return nil, err
	}
	if !hasCapability(player.Capabilities, "volume") {
		return nil, fmt.Errorf("%w: volume", ErrUnsupportedOperation)
	}
	status, err := driver.SetVolume(ctx, player, volume)
	if err != nil {
		return nil, err
	}
	applyStatus(player, status)
	player.ControlAvailable = true
	if len(player.Capabilities) == 0 {
		player.Capabilities = append([]string(nil), driver.Capabilities()...)
	}
	if err := s.repo.SavePlayer(ctx, player); err != nil {
		return nil, err
	}
	s.publishChange(ctx, player)
	return player, nil
}

func (s *Service) BroadcastAnnouncement(ctx context.Context, announcement *domainMedia.BroadcastAnnouncement) (int, error) {
	// Voice announcements need a generated audio URL from the configured Piper
	// pipeline. Text alone is not playable media and is never written as a track.
	if announcement == nil || strings.TrimSpace(announcement.AudioURL) == "" {
		return 0, ErrTransportUnavailable
	}
	return 0, ErrTransportUnavailable
}

func driverProbeTimeout(driver Driver) time.Duration {
	if provider, ok := driver.(interface{ ProbeTimeout() time.Duration }); ok {
		if configured := provider.ProbeTimeout(); configured > 0 {
			return configured
		}
	}
	return 3 * time.Second
}

func driverDiscoveryTimeout(driver Driver) time.Duration {
	if provider, ok := driver.(interface{ DiscoveryTimeout() time.Duration }); ok {
		if configured := provider.DiscoveryTimeout(); configured > 0 {
			return configured
		}
	}
	return 10 * time.Second
}

func (s *Service) getControllablePlayer(ctx context.Context, id string) (*domainMedia.MediaPlayer, Driver, error) {
	player, err := s.repo.GetPlayer(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	driver := s.drivers[player.Platform]
	if driver == nil || player.Endpoint == "" {
		return nil, nil, ErrTransportUnavailable
	}
	probeCtx, cancel := context.WithTimeout(ctx, driverProbeTimeout(driver))
	defer cancel()
	status, probeErr := driver.Probe(probeCtx, player)
	if probeErr != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrTransportUnavailable, probeErr)
	}
	applyStatus(player, status)
	player.ControlAvailable = true
	if len(player.Capabilities) == 0 {
		player.Capabilities = append([]string(nil), driver.Capabilities()...)
	}
	return player, driver, nil
}

func validateMediaURL(ctx context.Context, raw string) error {
	u, err := url.ParseRequestURI(raw)
	if err != nil || u.Host == "" || u.Hostname() == "" || u.User != nil ||
		(u.Scheme != "http" && u.Scheme != "https") || u.Fragment != "" {
		return ErrInvalidMediaURL
	}

	unsafeIP := func(ip net.IP) bool {
		if ip == nil {
			return true
		}
		if ipv4 := ip.To4(); ipv4 != nil {
			ip = ipv4
		}
		return ip.IsLoopback() || ip.IsUnspecified() || ip.IsMulticast() ||
			ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast()
	}
	host := u.Hostname()
	if ip := net.ParseIP(host); ip != nil {
		if unsafeIP(ip) {
			return ErrInvalidMediaURL
		}
		return nil
	}

	// Resolve hostnames when possible so aliases such as "localhost" cannot
	// bypass the literal-IP checks. An unresolvable .local name is still allowed
	// because a Cast/DLNA renderer may resolve it using mDNS on its own network.
	lookupCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	addresses, lookupErr := net.DefaultResolver.LookupIPAddr(lookupCtx, host)
	if lookupErr == nil {
		for _, address := range addresses {
			if unsafeIP(address.IP) {
				return ErrInvalidMediaURL
			}
		}
	}
	return nil
}

func hasCapability(capabilities []string, name string) bool {
	for _, capability := range capabilities {
		if capability == name {
			return true
		}
	}
	return false
}

func applyStatus(player *domainMedia.MediaPlayer, status domainMedia.PlaybackStatus) {
	player.State = status.State
	player.Volume = status.Volume
	player.Muted = status.Muted
	player.PositionSeconds = status.PositionSeconds
	player.DurationSeconds = status.DurationSeconds
	if status.CurrentTitle != "" {
		player.CurrentTitle = status.CurrentTitle
	}
	if status.CurrentArtist != "" {
		player.CurrentArtist = status.CurrentArtist
	}
	if len(status.Capabilities) > 0 {
		player.Capabilities = append([]string(nil), status.Capabilities...)
	}
}

func (s *Service) publishChange(ctx context.Context, p *domainMedia.MediaPlayer) {
	if s.bus != nil {
		_ = s.bus.Publish(ctx, events.Event{
			ID:         uuid.NewString(),
			Type:       events.MediaStateChanged,
			Payload:    p,
			OccurredAt: time.Now().UTC(),
		})
	}
}
