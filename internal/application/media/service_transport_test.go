package media_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	appmedia "github.com/domus-hub/domus/internal/application/media"
	domainMedia "github.com/domus-hub/domus/internal/domain/media"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeMediaDriver struct {
	platform      domainMedia.Platform
	capabilities  []string
	status        domainMedia.PlaybackStatus
	lastRequest   domainMedia.PlayRequest
	lastState     domainMedia.PlayerState
	lastVolume    float64
	probeError    error
}

func (d *fakeMediaDriver) Platform() domainMedia.Platform { return d.platform }
func (d *fakeMediaDriver) Capabilities() []string { return append([]string(nil), d.capabilities...) }

func (d *fakeMediaDriver) Discover(context.Context) ([]*domainMedia.MediaPlayer, error) {
	return []*domainMedia.MediaPlayer{{
		ID: "device-1", Name: "Renderer", Platform: d.platform, Endpoint: "192.168.1.25",
	}}, nil
}

func (d *fakeMediaDriver) Probe(context.Context, *domainMedia.MediaPlayer) (domainMedia.PlaybackStatus, error) {
	if d.probeError != nil {
		return domainMedia.PlaybackStatus{}, d.probeError
	}
	status := d.status
	status.Capabilities = append([]string(nil), d.capabilities...)
	return status, nil
}

func (d *fakeMediaDriver) Play(_ context.Context, _ *domainMedia.MediaPlayer, request domainMedia.PlayRequest) (domainMedia.PlaybackStatus, error) {
	d.lastRequest = request
	status := d.status
	status.State = domainMedia.StatePlaying
	status.CurrentTitle = request.Title
	status.CurrentArtist = request.Artist
	status.Capabilities = append([]string(nil), d.capabilities...)
	return status, nil
}

func (d *fakeMediaDriver) SetState(_ context.Context, _ *domainMedia.MediaPlayer, state domainMedia.PlayerState) (domainMedia.PlaybackStatus, error) {
	d.lastState = state
	status := d.status
	status.State = state
	status.Capabilities = append([]string(nil), d.capabilities...)
	return status, nil
}

func (d *fakeMediaDriver) SetVolume(_ context.Context, _ *domainMedia.MediaPlayer, volume float64) (domainMedia.PlaybackStatus, error) {
	d.lastVolume = volume
	status := d.status
	status.Volume = volume
	status.Capabilities = append([]string(nil), d.capabilities...)
	return status, nil
}

func TestMediaService_UsesRealDriverAndPersistsConfirmedState(t *testing.T) {
	ctx := context.Background()
	repo := appmedia.NewMemoryRepository()
	driver := &fakeMediaDriver{
		platform: domainMedia.PlatformDLNA,
		capabilities: []string{"play", "pause", "stop", "volume", "status"},
		status: domainMedia.PlaybackStatus{State: domainMedia.StateIdle, Volume: 0.3},
	}
	svc := appmedia.NewService(repo, nil, driver)

	player, err := svc.RegisterPlayerWithEndpoint(ctx, "Renderer Salotto", domainMedia.PlatformDLNA, "uuid:renderer-1", "192.168.1.25:1400/desc.xml", nil)
	require.NoError(t, err)
	require.NotEmpty(t, player.Endpoint)
	assert.False(t, player.ControlAvailable)

	updated, err := svc.Play(ctx, player.ID, domainMedia.PlayRequest{
		URL: "https://music.example.test/stream.mp3", Title: "Jazz", Artist: "Domus",
	})
	require.NoError(t, err)
	assert.Equal(t, "https://music.example.test/stream.mp3", driver.lastRequest.URL)
	assert.Equal(t, domainMedia.StatePlaying, updated.State)
	assert.True(t, updated.ControlAvailable)
	assert.Contains(t, updated.Capabilities, "pause")

	updated, err = svc.SetVolume(ctx, player.ID, 0.7)
	require.NoError(t, err)
	assert.InDelta(t, 0.7, driver.lastVolume, 0.001)
	assert.InDelta(t, 0.7, updated.Volume, 0.001)

	updated, err = svc.SetState(ctx, player.ID, domainMedia.StatePaused)
	require.NoError(t, err)
	assert.Equal(t, domainMedia.StatePaused, driver.lastState)
	assert.Equal(t, domainMedia.StatePaused, updated.State)

	stored, err := repo.GetPlayer(ctx, player.ID)
	require.NoError(t, err)
	assert.Equal(t, player.Endpoint, stored.Endpoint)
	assert.Equal(t, "https://music.example.test/stream.mp3", stored.CurrentURL)
	assert.Equal(t, "Jazz", stored.CurrentTitle)
	assert.Equal(t, domainMedia.StatePaused, stored.State)
}

func TestMediaService_RejectsOperationsNotAdvertisedByRenderer(t *testing.T) {
	ctx := context.Background()
	repo := appmedia.NewMemoryRepository()
	driver := &fakeMediaDriver{
		platform: domainMedia.PlatformAirPlay,
		capabilities: []string{"play", "stop", "volume", "status"},
		status: domainMedia.PlaybackStatus{State: domainMedia.StatePlaying, Volume: 0.4},
	}
	svc := appmedia.NewService(repo, nil, driver)
	player, err := svc.RegisterPlayerWithEndpoint(ctx, "AirPlay RAOP", domainMedia.PlatformAirPlay, "airplay-1", "192.168.1.35", nil)
	require.NoError(t, err)

	_, err = svc.SetState(ctx, player.ID, domainMedia.StatePaused)
	require.ErrorIs(t, err, appmedia.ErrUnsupportedOperation)
	assert.Empty(t, driver.lastState)

	updated, err := svc.SetState(ctx, player.ID, domainMedia.StateStopped)
	require.NoError(t, err)
	assert.Equal(t, domainMedia.StateStopped, updated.State)
	assert.Equal(t, domainMedia.StateStopped, driver.lastState)
}

func TestMediaService_ProbeFailureNeverEnablesControls(t *testing.T) {
	ctx := context.Background()
	repo := appmedia.NewMemoryRepository()
	driver := &fakeMediaDriver{
		platform: domainMedia.PlatformDLNA,
		capabilities: []string{"play", "pause", "stop", "volume", "status"},
		probeError: errors.New("connection refused"),
	}
	svc := appmedia.NewService(repo, nil, driver)
	player, err := svc.RegisterPlayerWithEndpoint(ctx, "Offline renderer", domainMedia.PlatformDLNA, "offline-1", "192.168.1.25", nil)
	require.NoError(t, err)

	players, err := svc.ListPlayers(ctx)
	require.NoError(t, err)
	require.Len(t, players, 1)
	assert.False(t, players[0].ControlAvailable)
	assert.Empty(t, players[0].State)

	_, err = svc.Play(ctx, player.ID, domainMedia.PlayRequest{URL: "https://music.example.test/stream.mp3"})
	require.ErrorIs(t, err, appmedia.ErrTransportUnavailable)
}

func TestMediaService_RejectsNonHTTPMediaURL(t *testing.T) {
	ctx := context.Background()
	repo := appmedia.NewMemoryRepository()
	driver := &fakeMediaDriver{
		platform: domainMedia.PlatformDLNA,
		capabilities: []string{"play", "pause", "stop", "volume", "status"},
	}
	svc := appmedia.NewService(repo, nil, driver)
	player, err := svc.RegisterPlayerWithEndpoint(ctx, "Renderer", domainMedia.PlatformDLNA, "renderer-1", "192.168.1.25", nil)
	require.NoError(t, err)

	_, err = svc.Play(ctx, player.ID, domainMedia.PlayRequest{URL: "file:///etc/passwd"})
	require.ErrorIs(t, err, appmedia.ErrInvalidMediaURL)
}

func TestMediaPlayerJSONDoesNotExposeSignedSourceURL(t *testing.T) {
	player := domainMedia.MediaPlayer{
		ID: "media-1",
		Name: "Renderer",
		Platform: domainMedia.PlatformDLNA,
		CurrentURL: "https://music.example.test/stream.mp3?token=secret",
	}
	encoded, err := json.Marshal(player)
	require.NoError(t, err)
	assert.NotContains(t, string(encoded), "current_url")
	assert.NotContains(t, string(encoded), "secret")
}

func TestMediaServiceInfersContentTypeWhenClientLeavesItAutomatic(t *testing.T) {
	ctx := context.Background()
	repo := appmedia.NewMemoryRepository()
	driver := &fakeMediaDriver{
		platform:     domainMedia.PlatformDLNA,
		capabilities: []string{"play", "pause", "stop", "volume", "status"},
		status:       domainMedia.PlaybackStatus{State: domainMedia.StateIdle},
	}
	svc := appmedia.NewService(repo, nil, driver)
	player, err := svc.RegisterPlayerWithEndpoint(ctx, "Renderer", domainMedia.PlatformDLNA, "renderer-1", "192.168.1.25", nil)
	require.NoError(t, err)

	_, err = svc.Play(ctx, player.ID, domainMedia.PlayRequest{
		URL: "https://music.example.test/album/track.flac?token=short-lived",
	})
	require.NoError(t, err)
	assert.Equal(t, "audio/flac", driver.lastRequest.ContentType)
}

func TestMediaServiceRejectsUnsafeLocalAndLinkLocalStreamTargets(t *testing.T) {
	ctx := context.Background()
	repo := appmedia.NewMemoryRepository()
	driver := &fakeMediaDriver{
		platform:     domainMedia.PlatformDLNA,
		capabilities: []string{"play", "pause", "stop", "volume", "status"},
	}
	svc := appmedia.NewService(repo, nil, driver)
	player, err := svc.RegisterPlayerWithEndpoint(ctx, "Renderer", domainMedia.PlatformDLNA, "renderer-1", "192.168.1.25", nil)
	require.NoError(t, err)

	for _, rawURL := range []string{
		"http://127.0.0.1:8080/health",
		"http://[::1]:8080/health",
		"http://0.0.0.0:8080/health",
		"http://169.254.169.254/latest/meta-data/",
		"http://localhost:3000/api/v1/",
		"http://user:password@192.168.1.20:4533/track.mp3",
	} {
		t.Run(rawURL, func(t *testing.T) {
			_, err := svc.Play(ctx, player.ID, domainMedia.PlayRequest{URL: rawURL})
			require.ErrorIs(t, err, appmedia.ErrInvalidMediaURL)
		})
	}
}

func TestMediaServiceAllowsPrivateLANMusicSources(t *testing.T) {
	ctx := context.Background()
	repo := appmedia.NewMemoryRepository()
	driver := &fakeMediaDriver{
		platform:     domainMedia.PlatformDLNA,
		capabilities: []string{"play", "pause", "stop", "volume", "status"},
		status:       domainMedia.PlaybackStatus{State: domainMedia.StateIdle},
	}
	svc := appmedia.NewService(repo, nil, driver)
	player, err := svc.RegisterPlayerWithEndpoint(ctx, "Renderer", domainMedia.PlatformDLNA, "renderer-1", "192.168.1.25", nil)
	require.NoError(t, err)

	_, err = svc.Play(ctx, player.ID, domainMedia.PlayRequest{
		URL: "http://192.168.1.20:4533/stream.mp3",
	})
	require.NoError(t, err)
	assert.Equal(t, "http://192.168.1.20:4533/stream.mp3", driver.lastRequest.URL)
}

func TestMediaServiceRejectsUnknownPlatform(t *testing.T) {
	svc := appmedia.NewService(appmedia.NewMemoryRepository(), nil)
	_, err := svc.RegisterPlayerWithEndpoint(
		context.Background(),
		"Unknown renderer",
		domainMedia.Platform("chromecast"),
		"device-1",
		"192.168.1.25:8009",
		nil,
	)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unsupported media platform")
}
