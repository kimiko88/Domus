// Package config_test is the black-box test suite for the config package.
// Written BEFORE the implementation (TDD red phase).
package config_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/domus-hub/domus/internal/infrastructure/config"
)

// ─── Load ────────────────────────────────────────────────────────────────────

func TestLoad_Defaults(t *testing.T) {
	t.Run("returns sensible defaults when path is empty", func(t *testing.T) {
		cfg, err := config.Load("")
		require.NoError(t, err)

		assert.Equal(t, "0.0.0.0", cfg.Server.Host)
		assert.False(t, cfg.TOMLLoaded())
		assert.Equal(t, 8080, cfg.Server.Port)
		assert.False(t, cfg.Server.CookieSecure)

		assert.Equal(t, "./data/domus.db", cfg.Database.Path)
		assert.True(t, cfg.Database.WALMode)
		assert.Equal(t, 5000, cfg.Database.BusyTimeoutMs)
		assert.Equal(t, 1, cfg.Database.MaxOpenConns)

		assert.Equal(t, "info", cfg.Logging.Level)
		assert.Equal(t, "json", cfg.Logging.Format)

		assert.Equal(t, 30, cfg.Retention.StateHistoryDays)
		assert.Equal(t, 90, cfg.Retention.AuditLogDays)
		assert.Equal(t, 30, cfg.Retention.AutomationRunDays)
	})

	t.Run("returns defaults when file does not exist", func(t *testing.T) {
		cfg, err := config.Load("/nonexistent/config.toml")
		require.NoError(t, err)
		assert.Equal(t, 8080, cfg.Server.Port)
	})
}

func TestLoad_FromTOML(t *testing.T) {
	t.Run("overrides server port and host from file", func(t *testing.T) {
		f := writeTempConfig(t, `
[server]
port = 9090
host = "127.0.0.1"
`)
		cfg, err := config.Load(f)
		require.NoError(t, err)

		assert.Equal(t, 9090, cfg.Server.Port)
		assert.True(t, cfg.TOMLLoaded())
		assert.Equal(t, "127.0.0.1", cfg.Server.Host)
		// Unspecified fields keep defaults
		assert.Equal(t, "./data/domus.db", cfg.Database.Path)
	})

	t.Run("overrides database path from file", func(t *testing.T) {
		f := writeTempConfig(t, `
[database]
path = "/srv/domus/domus.db"
busy_timeout_ms = 3000
`)
		cfg, err := config.Load(f)
		require.NoError(t, err)

		assert.Equal(t, "/srv/domus/domus.db", cfg.Database.Path)
		assert.Equal(t, 3000, cfg.Database.BusyTimeoutMs)
	})

	t.Run("overrides logging from file", func(t *testing.T) {
		f := writeTempConfig(t, `
[logging]
level = "debug"
format = "text"
`)
		cfg, err := config.Load(f)
		require.NoError(t, err)

		assert.Equal(t, "debug", cfg.Logging.Level)
		assert.Equal(t, "text", cfg.Logging.Format)
	})

	t.Run("parses session TTL duration from file", func(t *testing.T) {
		f := writeTempConfig(t, `
[auth]
session_ttl = "12h"
`)
		cfg, err := config.Load(f)
		require.NoError(t, err)

		assert.Equal(t, 12*time.Hour, cfg.Auth.SessionTTL.Duration)
	})

	t.Run("returns error for malformed TOML", func(t *testing.T) {
		f := writeTempConfig(t, `
[server
port = not_a_number
`)
		_, err := config.Load(f)
		assert.Error(t, err)
	})
}

func TestLoad_EnvOverrides(t *testing.T) {
	t.Run("DOMUS_SERVER_PORT overrides port", func(t *testing.T) {
		t.Setenv("DOMUS_SERVER_PORT", "7777")

		cfg, err := config.Load("")
		require.NoError(t, err)
		assert.Equal(t, 7777, cfg.Server.Port)
	})

	t.Run("DOMUS_SERVER_HOST overrides host", func(t *testing.T) {
		t.Setenv("DOMUS_SERVER_HOST", "192.168.1.100")

		cfg, err := config.Load("")
		require.NoError(t, err)
		assert.Equal(t, "192.168.1.100", cfg.Server.Host)
	})

	t.Run("DOMUS_SERVER_WEB_DIR overrides web dir", func(t *testing.T) {
		t.Setenv("DOMUS_SERVER_WEB_DIR", "/usr/share/domus/web")

		cfg, err := config.Load("")
		require.NoError(t, err)
		assert.Equal(t, "/usr/share/domus/web", cfg.Server.WebDir)
	})

	t.Run("DOMUS_DATABASE_PATH overrides db path", func(t *testing.T) {
		t.Setenv("DOMUS_DATABASE_PATH", "/tmp/test.db")

		cfg, err := config.Load("")
		require.NoError(t, err)
		assert.Equal(t, "/tmp/test.db", cfg.Database.Path)
	})

	t.Run("DOMUS_LOG_LEVEL overrides log level", func(t *testing.T) {
		t.Setenv("DOMUS_LOG_LEVEL", "warn")

		cfg, err := config.Load("")
		require.NoError(t, err)
		assert.Equal(t, "warn", cfg.Logging.Level)
	})

	t.Run("DOMUS_LOG_FORMAT overrides log format", func(t *testing.T) {
		t.Setenv("DOMUS_LOG_FORMAT", "text")

		cfg, err := config.Load("")
		require.NoError(t, err)
		assert.Equal(t, "text", cfg.Logging.Format)
	})

	t.Run("invalid port env var is an error (C16)", func(t *testing.T) {
		t.Setenv("DOMUS_SERVER_PORT", "not-a-number")

		_, err := config.Load("")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "DOMUS_SERVER_PORT")
	})

	t.Run("env var takes precedence over file", func(t *testing.T) {
		t.Setenv("DOMUS_SERVER_PORT", "5000")

		f := writeTempConfig(t, "[server]\nport = 9000\n")
		cfg, err := config.Load(f)
		require.NoError(t, err)
		assert.Equal(t, 5000, cfg.Server.Port)
	})
}

// ─── ServerConfig ─────────────────────────────────────────────────────────────

func TestServerConfig_Addr(t *testing.T) {
	tests := []struct {
		name string
		host string
		port int
		want string
	}{
		{"default", "0.0.0.0", 8080, "0.0.0.0:8080"},
		{"localhost", "127.0.0.1", 9090, "127.0.0.1:9090"},
		{"empty host", "", 8080, ":8080"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.ServerConfig{Host: tc.host, Port: tc.port}
			assert.Equal(t, tc.want, cfg.Addr())
		})
	}
}

// ─── Auth defaults ────────────────────────────────────────────────────────────

func TestLoad_AuthDefaults(t *testing.T) {
	cfg, err := config.Load("")
	require.NoError(t, err)

	assert.Positive(t, cfg.Auth.Argon2Time, "Argon2 time must be > 0")
	assert.Positive(t, cfg.Auth.Argon2Memory, "Argon2 memory must be > 0")
	assert.Positive(t, cfg.Auth.Argon2Threads, "Argon2 threads must be > 0")
	assert.Greater(t, cfg.Auth.SessionTTL.Duration, time.Duration(0), "SessionTTL must be positive")
	assert.Positive(t, cfg.Auth.RateLimitLoginPerMin)
}

// ─── Helpers ─────────────────────────────────────────────────────────────────

func writeTempConfig(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "domus.toml")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func TestLoad_PresenceEnvironmentOverrides(t *testing.T) {
	t.Setenv("DOMUS_PRESENCE_HOME_LATITUDE", "45.4642")
	t.Setenv("DOMUS_PRESENCE_HOME_LONGITUDE", "9.1900")
	t.Setenv("DOMUS_PRESENCE_GEOFENCE_RADIUS_M", "250")
	t.Setenv("DOMUS_PRESENCE_GEOFENCE_ENABLED", "true")

	cfg, err := config.Load("")
	require.NoError(t, err)
	assert.InDelta(t, 45.4642, cfg.Presence.HomeLatitude, 0.000001)
	assert.InDelta(t, 9.19, cfg.Presence.HomeLongitude, 0.000001)
	assert.Equal(t, 250.0, cfg.Presence.GeofenceRadiusM)
	assert.True(t, cfg.Presence.GeofenceEnabled)
}

func TestLoad_RejectsInvalidConfiguredGeofence(t *testing.T) {
	t.Setenv("DOMUS_PRESENCE_GEOFENCE_ENABLED", "true")
	t.Setenv("DOMUS_PRESENCE_HOME_LATITUDE", "91")
	t.Setenv("DOMUS_PRESENCE_HOME_LONGITUDE", "9.19")

	_, err := config.Load("")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid presence home coordinates")
}


func TestLoad_RejectsSessionTTLAboveMaximumFromEnvironment(t *testing.T) {
	t.Setenv("DOMUS_AUTH_SESSION_TTL", "4320h")

	_, err := config.Load("")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "auth.session_ttl must not exceed")
}

func TestLoad_ReportsEnvironmentOverrideNamesWithoutValues(t *testing.T) {
	t.Setenv("DOMUS_SERVER_PORT", "7777")
	t.Setenv("DOMUS_SETUP_TOKEN", "test-secret-that-must-not-be-logged")

	cfg, err := config.Load("")
	require.NoError(t, err)
	assert.Contains(t, cfg.EnvOverrides(), "DOMUS_SERVER_PORT")
	assert.Contains(t, cfg.EnvOverrides(), "DOMUS_SETUP_TOKEN")
	for _, name := range cfg.EnvOverrides() {
		assert.NotContains(t, name, "test-secret")
	}
}

func TestLoad_AuthAndRetentionEnvironmentOverrides(t *testing.T) {
	t.Setenv("DOMUS_AUTH_SESSION_TTL", "720h")
	t.Setenv("DOMUS_AUTH_RATE_LIMIT_LOGIN_PER_MIN", "12")
	t.Setenv("DOMUS_RETENTION_STATE_HISTORY_DAYS", "45")
	t.Setenv("DOMUS_RETENTION_AUDIT_LOG_DAYS", "120")
	t.Setenv("DOMUS_RETENTION_AUTOMATION_RUN_DAYS", "60")

	cfg, err := config.Load("")
	require.NoError(t, err)
	assert.Equal(t, 720*time.Hour, cfg.Auth.SessionTTL.Duration)
	assert.Equal(t, 12, cfg.Auth.RateLimitLoginPerMin)
	assert.Equal(t, 45, cfg.Retention.StateHistoryDays)
	assert.Equal(t, 120, cfg.Retention.AuditLogDays)
	assert.Equal(t, 60, cfg.Retention.AutomationRunDays)
}
