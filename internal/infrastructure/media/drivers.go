package media

import (
	"context"
	"errors"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"

	appmedia "github.com/domus-hub/domus/internal/application/media"
	domainMedia "github.com/domus-hub/domus/internal/domain/media"
	"go2tv.app/go2tv/v2/devices"
)

// NewDrivers returns the concrete LAN, AirPlay RAOP and local ALSA/MPV drivers.
func NewDrivers() []appmedia.Driver {
	scanner := &LANScanner{}
	local := NewLocalDriver()
	return []appmedia.Driver{
		NewCastDriver(scanner),
		NewDLNADriver(scanner),
		NewAirPlayDriver(),
		local,
		NewBluetoothDriver(local),
	}
}

type LANScanner struct {
	mu       sync.Mutex
	cached   []devices.Device
	expires  time.Time
	inflight chan struct{}
	lastErr  error
}

func (s *LANScanner) Scan(ctx context.Context) ([]devices.Device, error) {
	for {
		s.mu.Lock()
		if time.Now().Before(s.expires) {
			items := append([]devices.Device(nil), s.cached...)
			err := s.lastErr
			s.mu.Unlock()
			return items, err
		}
		if wait := s.inflight; wait != nil {
			s.mu.Unlock()
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-wait:
				continue
			}
		}
		wait := make(chan struct{})
		s.inflight = wait
		s.mu.Unlock()

		items, err := devices.ScanAllDevices(ctx, 2)

		s.mu.Lock()
		s.cached = append([]devices.Device(nil), items...)
		s.lastErr = err
		s.expires = time.Now().Add(5 * time.Second)
		s.inflight = nil
		close(wait)
		s.mu.Unlock()
		return items, err
	}
}

func networkURL(raw string, defaultPort string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("device endpoint is empty")
	}
	if !strings.Contains(raw, "://") {
		if _, _, err := net.SplitHostPort(raw); err != nil {
			raw = net.JoinHostPort(raw, defaultPort)
		}
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil {
		return nil, errors.New("invalid device endpoint")
	}
	return u, nil
}

// validatePrivateHost rejects public destinations before any device-description
// or renderer request. SSDP/mDNS endpoints are treated as untrusted network data.
func validatePrivateHost(ctx context.Context, host string) error {
	if strings.TrimSpace(host) == "" {
		return errors.New("device host is empty")
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(ips) == 0 {
		return errors.New("device host did not resolve")
	}
	for _, item := range ips {
		ip := item.IP
		if ip == nil || !ip.IsPrivate() || ip.IsLoopback() || ip.IsUnspecified() || ip.IsMulticast() {
			return errors.New("media devices must resolve only to private LAN addresses")
		}
	}
	return nil
}

func validatePrivateHTTPURL(ctx context.Context, raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("device description must be an HTTP(S) URL")
	}
	if err := validatePrivateHost(ctx, u.Hostname()); err != nil {
		return nil, err
	}
	return u, nil
}

func mediaCapabilities(values ...string) []string {
	return append([]string(nil), values...)
}

func audioPlayer(name string, platform domainMedia.Platform, id, endpoint string) *domainMedia.MediaPlayer {
	return &domainMedia.MediaPlayer{
		ID:       id,
		Name:     name,
		Platform: platform,
		DeviceID: id,
		Endpoint: endpoint,
	}
}
