package media_test

import (
	"context"
	"testing"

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
	assert.Equal(t, domainMedia.StateIdle, stored.State)
	assert.Equal(t, 0.5, stored.Volume)
	assert.Empty(t, stored.CurrentTitle)
	assert.Empty(t, stored.CurrentArtist)
	assert.False(t, stored.ControlAvailable)
}
