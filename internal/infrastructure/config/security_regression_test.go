package config_test

import (
	"testing"
	"time"

	"github.com/domus-hub/domus/internal/infrastructure/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// SEC-02: bounded default TTL, hard max enforced, loud warnings, trusted
// proxy validation.
func TestConfigSecurityDefaults(t *testing.T) {
	cfg, err := config.Load("")
	require.NoError(t, err)
	assert.Equal(t, 7*24*time.Hour, cfg.Auth.SessionTTL.Duration)
	assert.NotEmpty(t, cfg.SecurityWarnings(), "0.0.0.0 + insecure cookie must warn loudly")

	t.Setenv("DOMUS_AUTH_SESSION_TTL", "2160h") // 90 days
	_, err = config.Load("")
	assert.Error(t, err, "session TTL above 30 days fails closed")
}

func TestConfigTrustedProxies(t *testing.T) {
	t.Setenv("DOMUS_TRUSTED_PROXIES", "127.0.0.1, 10.0.0.0/8")
	cfg, err := config.Load("")
	require.NoError(t, err)
	assert.Equal(t, []string{"127.0.0.1", "10.0.0.0/8"}, cfg.Server.TrustedProxies)

	t.Setenv("DOMUS_TRUSTED_PROXIES", "not-an-ip")
	_, err = config.Load("")
	assert.Error(t, err)
}
