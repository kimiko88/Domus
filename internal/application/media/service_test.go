package media_test

import (
	"context"
	"errors"
	"testing"
	"time"

	appmedia "github.com/domus-hub/domus/internal/application/media"
	domainMedia "github.com/domus-hub/domus/internal/domain/media"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMediaService_CommandsFailClosedWithoutTransport(t *testing.T) {
	repo := appmedia.NewMemoryRepository()
	svc := appmedia.NewService(repo, nil)
	ctx := context.Background()

	player, err := svc.RegisterPlayer(ctx, "Speaker Salotto", domainMedia.PlatformDLNA, nil)
	require.NoError(t, err)
	assert.False(t, player.ControlAvailable)

	_, err = svc.SetState(ctx, player.ID, domainMedia.StatePlaying)
	require.ErrorIs(t, err, appmedia.ErrTransportUnavailable)

	_, err = svc.SetVolume(ctx, player.ID, 0.75)
	require.ErrorIs(t, err, appmedia.ErrTransportUnavailable)

	count, err := svc.BroadcastAnnouncement(ctx, &domainMedia.BroadcastAnnouncement{
		Message: "Qualcuno ha suonato al campanello!",
		Volume:  0.9,
	})
	require.ErrorIs(t, err, appmedia.ErrTransportUnavailable)
	assert.Zero(t, count)

	stored, err := repo.GetPlayer(ctx, player.ID)
	require.NoError(t, err)
	assert.Empty(t, stored.State)
	assert.Zero(t, stored.Volume)
	assert.Empty(t, stored.CurrentTitle)
	assert.Empty(t, stored.CurrentArtist)
	assert.False(t, stored.ControlAvailable)
}


type probeTimeoutTestDriver struct {
	probeTimeout time.Duration
	probeErr     error
	observed     chan time.Duration
}

func (d *probeTimeoutTestDriver) Platform() domainMedia.Platform { return domainMedia.PlatformAirPlay }
func (d *probeTimeoutTestDriver) Capabilities() []string { return []string{"play", "status"} }
func (d *probeTimeoutTestDriver) Probe(ctx context.Context, _ *domainMedia.MediaPlayer) (domainMedia.PlaybackStatus, error) {
	deadline, ok := ctx.Deadline()
	if ok {
		d.observed <- time.Until(deadline)
	}
	return domainMedia.PlaybackStatus{}, d.probeErr
}
func (d *probeTimeoutTestDriver) ProbeTimeout() time.Duration { return d.probeTimeout }
func (d *probeTimeoutTestDriver) Discover(context.Context) ([]*domainMedia.MediaPlayer, error) {
	return nil, nil
}
func (d *probeTimeoutTestDriver) Play(context.Context, *domainMedia.MediaPlayer, domainMedia.PlayRequest) (domainMedia.PlaybackStatus, error) {
	return domainMedia.PlaybackStatus{}, nil
}
func (d *probeTimeoutTestDriver) SetState(context.Context, *domainMedia.MediaPlayer, domainMedia.PlayerState) (domainMedia.PlaybackStatus, error) {
	return domainMedia.PlaybackStatus{}, nil
}
func (d *probeTimeoutTestDriver) SetVolume(context.Context, *domainMedia.MediaPlayer, float64) (domainMedia.PlaybackStatus, error) {
	return domainMedia.PlaybackStatus{}, nil
}

func TestMediaService_UsesDriverProbeTimeoutAndExposesConnectionError(t *testing.T) {
	ctx := context.Background()
	repo := appmedia.NewMemoryRepository()
	driver := &probeTimeoutTestDriver{
		probeTimeout: 15 * time.Second,
		probeErr:     errors.New("AirPlay bridge returned no response"),
		observed:     make(chan time.Duration, 2),
	}
	svc := appmedia.NewService(repo, nil, driver)
	_, err := svc.RegisterPlayerWithEndpoint(ctx, "HomePod mini", domainMedia.PlatformAirPlay, "homepod-id", "192.168.1.11", nil)
	require.NoError(t, err)

	players, err := svc.ListPlayers(ctx)
	require.NoError(t, err)
	require.Len(t, players, 1)
	assert.False(t, players[0].ControlAvailable)
	assert.Equal(t, "AirPlay bridge returned no response", players[0].ConnectionError)
	assert.GreaterOrEqual(t, <-driver.observed, 14*time.Second)

	driver.probeErr = nil
	players, err = svc.ListPlayers(ctx)
	require.NoError(t, err)
	require.Len(t, players, 1)
	assert.True(t, players[0].ControlAvailable)
	assert.Empty(t, players[0].ConnectionError, "a successful probe must clear the previous diagnostic")
}
