package media

import (
	"context"
	"errors"
	"fmt"
	"strings"

	domainMedia "github.com/domus-hub/domus/internal/domain/media"
	"go2tv.app/go2tv/v2/castprotocol"
	"go2tv.app/go2tv/v2/devices"
	"go2tv.app/go2tv/v2/metadata"
)

type CastDriver struct {
	scanner *LANScanner
}

func NewCastDriver(scanner *LANScanner) *CastDriver {
	return &CastDriver{scanner: scanner}
}

func (d *CastDriver) Platform() domainMedia.Platform { return domainMedia.PlatformCast }

func (d *CastDriver) Capabilities() []string {
	return mediaCapabilities("play", "pause", "stop", "volume", "status")
}

func (d *CastDriver) Discover(ctx context.Context) ([]*domainMedia.MediaPlayer, error) {
	found, err := d.scanner.Scan(ctx)
	if err != nil && len(found) == 0 {
		return nil, err
	}
	result := make([]*domainMedia.MediaPlayer, 0)
	for _, item := range found {
		if !strings.EqualFold(item.Type, devices.DeviceTypeChromecast) {
			continue
		}
		u, parseErr := networkURL(item.Addr, "8009")
		if parseErr != nil || u.Port() != "8009" {
			continue
		}
		if err := validatePrivateHost(ctx, u.Hostname()); err != nil {
			continue
		}
		p := audioPlayer(item.Name, domainMedia.PlatformCast, item.ID, u.Host)
		p.Capabilities = d.Capabilities()
		result = append(result, p)
	}
	return result, nil
}

func (d *CastDriver) withClient(ctx context.Context, player *domainMedia.MediaPlayer, call func(*castprotocol.CastClient) (domainMedia.PlaybackStatus, error)) (domainMedia.PlaybackStatus, error) {
	u, err := networkURL(player.Endpoint, "8009")
	if err != nil {
		return domainMedia.PlaybackStatus{}, err
	}
	if u.Port() != "8009" {
		return domainMedia.PlaybackStatus{}, errors.New("Google Cast control must use TCP port 8009")
	}
	if err := validatePrivateHost(ctx, u.Hostname()); err != nil {
		return domainMedia.PlaybackStatus{}, err
	}
	client, err := castprotocol.NewCastClient("http://" + u.Host)
	if err != nil {
		return domainMedia.PlaybackStatus{}, fmt.Errorf("create Cast client: %w", err)
	}
	defer func() { _ = client.Close(false) }()
	if err := client.ConnectContext(ctx); err != nil {
		return domainMedia.PlaybackStatus{}, fmt.Errorf("connect to Google Cast: %w", err)
	}
	return call(client)
}

func castStatus(status *castprotocol.CastStatus) domainMedia.PlaybackStatus {
	if status == nil {
		return domainMedia.PlaybackStatus{State: domainMedia.StateIdle}
	}
	state := domainMedia.StateIdle
	switch strings.ToUpper(status.PlayerState) {
	case "PLAYING":
		state = domainMedia.StatePlaying
	case "PAUSED":
		state = domainMedia.StatePaused
	case "BUFFERING":
		state = domainMedia.StateBuffering
	case "IDLE":
		state = domainMedia.StateIdle
	}
	return domainMedia.PlaybackStatus{
		State:           state,
		Volume:          float64(status.Volume),
		Muted:           status.Muted,
		CurrentTitle:    status.MediaTitle,
		PositionSeconds: float64(status.CurrentTime),
		DurationSeconds: float64(status.Duration),
		Capabilities:    mediaCapabilities("play", "pause", "stop", "volume", "status"),
	}
}

func (d *CastDriver) Probe(ctx context.Context, player *domainMedia.MediaPlayer) (domainMedia.PlaybackStatus, error) {
	return d.withClient(ctx, player, func(client *castprotocol.CastClient) (domainMedia.PlaybackStatus, error) {
		status, err := client.GetStatus()
		if err != nil {
			return domainMedia.PlaybackStatus{}, fmt.Errorf("read Google Cast status: %w", err)
		}
		return castStatus(status), nil
	})
}

func (d *CastDriver) Play(ctx context.Context, player *domainMedia.MediaPlayer, request domainMedia.PlayRequest) (domainMedia.PlaybackStatus, error) {
	return d.withClient(ctx, player, func(client *castprotocol.CastClient) (domainMedia.PlaybackStatus, error) {
		if err := client.LoadMediaContext(ctx, castprotocol.LoadRequest{
			MediaURL:    request.URL,
			ContentType: request.ContentType,
			Metadata: metadata.Media{
				Title:  request.Title,
				Artist: request.Artist,
			},
		}); err != nil {
			return domainMedia.PlaybackStatus{}, fmt.Errorf("load media on Google Cast: %w", err)
		}
		status, err := client.GetStatus()
		if err != nil || status == nil {
			return domainMedia.PlaybackStatus{
				State:        domainMedia.StatePlaying,
				Capabilities: d.Capabilities(),
			}, nil
		}
		return castStatus(status), nil
	})
}

func (d *CastDriver) SetState(ctx context.Context, player *domainMedia.MediaPlayer, state domainMedia.PlayerState) (domainMedia.PlaybackStatus, error) {
	return d.withClient(ctx, player, func(client *castprotocol.CastClient) (domainMedia.PlaybackStatus, error) {
		var err error
		switch state {
		case domainMedia.StatePlaying:
			err = client.Play()
		case domainMedia.StatePaused:
			err = client.Pause()
		case domainMedia.StateStopped:
			err = client.Stop()
		default:
			return domainMedia.PlaybackStatus{}, fmt.Errorf("unsupported Cast state %q", state)
		}
		if err != nil {
			return domainMedia.PlaybackStatus{}, err
		}
		status, statusErr := client.GetStatus()
		if statusErr != nil || status == nil {
			return domainMedia.PlaybackStatus{State: state, Capabilities: d.Capabilities()}, nil
		}
		return castStatus(status), nil
	})
}

func (d *CastDriver) SetVolume(ctx context.Context, player *domainMedia.MediaPlayer, volume float64) (domainMedia.PlaybackStatus, error) {
	return d.withClient(ctx, player, func(client *castprotocol.CastClient) (domainMedia.PlaybackStatus, error) {
		if err := client.SetVolume(float32(volume)); err != nil {
			return domainMedia.PlaybackStatus{}, fmt.Errorf("set Google Cast volume: %w", err)
		}
		status, err := client.GetStatus()
		if err != nil || status == nil {
			return domainMedia.PlaybackStatus{Volume: volume, Capabilities: d.Capabilities()}, nil
		}
		return castStatus(status), nil
	})
}
