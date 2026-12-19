package config_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/domus-hub/domus/internal/infrastructure/config"
)

// C16: unknown keys, invalid ranges and malformed env values fail loudly;
// an explicitly named missing file is an error.
func TestLoad_StrictValidation(t *testing.T) {
	_, err := config.LoadExplicit("/nonexistent/domus.toml")
	require.Error(t, err)

	_, err = config.Load(writeTempConfig(t, "[server]\nprot = 9090\n"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown key")

	cases := map[string]string{
		"port zero":        "[server]\nport = 0\n",
		"port too large":   "[server]\nport = 70000\n",
		"negative busy":    "[database]\nbusy_timeout_ms = -1\n",
		"zero conns":       "[database]\nmax_open_conns = 0\n",
		"argon2 zero time": "[auth]\nargon2_time = 0\n",
		"argon2 weak mem":  "[auth]\nargon2_memory = 8\nargon2_threads = 4\n",
		"negative retent":  "[retention]\nstate_history_days = -5\n",
		"bad log level":    "[logging]\nlevel = \"verbose\"\n",
		"bad log format":   "[logging]\nformat = \"xml\"\n",
		"zero rate limit":  "[auth]\nrate_limit_login_per_min = 0\n",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := config.Load(writeTempConfig(t, body))
			require.Error(t, err)
		})
	}

	t.Run("malformed bool env", func(t *testing.T) {
		t.Setenv("DOMUS_DATABASE_WAL_MODE", "maybe")
		_, err := config.Load("")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "DOMUS_DATABASE_WAL_MODE")
	})
	t.Run("negative retention env", func(t *testing.T) {
		t.Setenv("DOMUS_RETENTION_STATE_HISTORY_DAYS", "-3")
		_, err := config.Load("")
		require.Error(t, err)
	})
	t.Run("example-shaped config loads", func(t *testing.T) {
		cfg, err := config.Load(writeTempConfig(t, "[auth]\nsession_ttl = \"168h\"\nargon2_memory = 65536\n"))
		require.NoError(t, err)
		assert.Equal(t, 8080, cfg.Server.Port)
	})
}
