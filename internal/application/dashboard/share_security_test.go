package dashboard_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"database/sql"
	appdash "github.com/domus-hub/domus/internal/application/dashboard"
	"github.com/domus-hub/domus/internal/domain/dashboard"
	"github.com/domus-hub/domus/internal/infrastructure/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

// SEC-16: share duration is capped, tokens carry a JTI and can be revoked.
func TestShareTokenCapAndRevocation(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "domus.db"))
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, sqlite.Migrate(context.Background(), db))
	repo := sqlite.NewDashboardRepository(db)
	svc := appdash.NewService(repo).WithSecretKey([]byte("01234567890123456789012345678901"))
	ctx := context.Background()
	d := &dashboard.Dashboard{Title: "Home"}
	require.NoError(t, svc.Create(ctx, d))
	token, payload, err := svc.CreateShareToken(ctx, d.ID, 365*24*time.Hour, true)
	require.NoError(t, err)
	assert.NotEmpty(t, payload.JTI)
	assert.LessOrEqual(t, payload.ExpiresAt.Sub(payload.CreatedAt), appdash.MaxShareDuration)
	_, _, err = svc.GetShared(ctx, token)
	require.NoError(t, err)
	require.NoError(t, svc.RevokeShareToken(ctx, token))
	_, _, err = svc.GetShared(ctx, token)
	require.Error(t, err)
}
