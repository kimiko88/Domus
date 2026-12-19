package webhook_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/domus-hub/domus/internal/application/webhook"
	domainWebhook "github.com/domus-hub/domus/internal/domain/webhook"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// SEC-07: 128-bit IDs, mandatory/generated secret, hash at rest, fail-closed
// legacy rows, list without secrets.
func TestWebhookSecurityDefaults(t *testing.T) {
	db := setupWebhookTestDB(t)
	defer db.Close()
	svc := webhook.NewService(db, nil)
	ctx := context.Background()

	_, err := svc.CreateWebhook(ctx, "weak", "short", "POST")
	assert.ErrorIs(t, err, domainWebhook.ErrSecretRequired)

	wh, err := svc.CreateWebhook(ctx, "generated", "", "POST")
	require.NoError(t, err)
	assert.Len(t, wh.WebhookID, len("wh_")+32, "128-bit hex ID")
	assert.Len(t, wh.SecretToken, 64, "generated secret returned once")

	var stored string
	require.NoError(t, db.QueryRowContext(ctx,
		`SELECT secret_token FROM webhooks WHERE id = ?`, wh.ID).Scan(&stored))
	assert.True(t, strings.HasPrefix(stored, "sha256:"))
	assert.NotEqual(t, wh.SecretToken, stored)

	list, err := svc.ListWebhooks(ctx)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Empty(t, list[0].SecretToken)

	// No credentials -> refused. Token header -> accepted.
	_, err = svc.ExecuteWebhook(ctx, wh.WebhookID, "POST", http.Header{}, nil, []byte(`{}`))
	assert.ErrorIs(t, err, domainWebhook.ErrInvalidSignature)
	headers := http.Header{}
	headers.Set("X-Domus-Token", wh.SecretToken)
	_, err = svc.ExecuteWebhook(ctx, wh.WebhookID, "POST", headers, nil, []byte(`{}`))
	require.NoError(t, err)

	// Legacy row with empty/plaintext secret fails closed.
	_, err = db.ExecContext(ctx, `INSERT INTO webhooks (id, name, webhook_id, secret_token, allowed_methods, enabled)
		VALUES ('legacy', 'legacy', 'wh_legacy', '', 'POST', 1)`)
	require.NoError(t, err)
	_, err = svc.ExecuteWebhook(ctx, "wh_legacy", "POST", http.Header{}, nil, []byte(`{}`))
	assert.ErrorIs(t, err, domainWebhook.ErrInvalidSignature)
}
