// Package config loads and validates Domus configuration.
// Sources are applied in order of increasing priority:
//  1. Built-in defaults
//  2. TOML configuration file
//  3. Environment variables (DOMUS_* prefix)
package config

import (
	"fmt"
	"math"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

// ─── Top-level config ─────────────────────────────────────────────────────────

// Config is the root configuration for Domus.
type Config struct {
	// envOverrides records names (never values) of recognized environment
	// overrides applied during Load. It is intentionally excluded from TOML.
	envOverrides []string
	tomlLoaded   bool

	Server    ServerConfig    `toml:"server"`
	Database  DatabaseConfig  `toml:"database"`
	Auth      AuthConfig      `toml:"auth"`
	Logging   LoggingConfig   `toml:"logging"`
	Retention RetentionConfig `toml:"retention"`
	Presence  PresenceConfig  `toml:"presence"`
	Energy    EnergyConfig    `toml:"energy"`
}

// ─── Sub-configs ──────────────────────────────────────────────────────────────

// ServerConfig holds HTTP server settings.
type ServerConfig struct {
	Host         string          `toml:"host"`
	Port         int             `toml:"port"`
	CookieSecure bool            `toml:"cookie_secure"`
	WebDir       string          `toml:"web_dir"`
	LAN          LANServerConfig `toml:"lan"`
	// TrustedProxies lists peer IPs/CIDRs allowed to assert
	// X-Forwarded-Proto (SEC-02). Empty means the header is never trusted.
	TrustedProxies []string `toml:"trusted_proxies"`
}

// LANServerConfig enables a separate HTTPS listener for trusted home networks.
type LANServerConfig struct {
	Enabled bool   `toml:"enabled"`
	Host    string `toml:"host"`
	Port    int    `toml:"port"`
	// TLSCertFile/TLSKeyFile may be empty: a persistent self-signed
	// certificate is generated under data/tls/ (secure opt-in).
	TLSCertFile string `toml:"tls_cert_file"`
	TLSKeyFile  string `toml:"tls_key_file"`
	// MDNSEnabled announces _domus._tcp (TLS port + cert fingerprint)
	// for mobile discovery. Only honoured when Enabled. Default true.
	MDNSEnabled bool `toml:"mdns_enabled"`
}

// Addr returns the LAN listener address.
func (s LANServerConfig) Addr() string { return fmt.Sprintf("%s:%d", s.Host, s.Port) }

// Addr returns the "host:port" string used by net/http.
func (s ServerConfig) Addr() string {
	return fmt.Sprintf("%s:%d", s.Host, s.Port)
}

// DatabaseConfig holds SQLite connection settings.
type DatabaseConfig struct {
	Path          string `toml:"path"`
	WALMode       bool   `toml:"wal_mode"`
	BusyTimeoutMs int    `toml:"busy_timeout_ms"`
	MaxOpenConns  int    `toml:"max_open_conns"`
}

// AuthConfig holds authentication and session settings.
type AuthConfig struct {
	SessionTTL Duration `toml:"session_ttl"`
	// SetupToken is the one-time first-boot setup token (SEC-01), normally
	// supplied via DOMUS_SETUP_TOKEN. Never log it.
	SetupToken           string `toml:"-"`
	RateLimitLoginPerMin int    `toml:"rate_limit_login_per_min"`
	Argon2Time           uint32 `toml:"argon2_time"`
	Argon2Memory         uint32 `toml:"argon2_memory"`
	Argon2Threads        uint8  `toml:"argon2_threads"`
}

// PresenceConfig configures the physical home location used for geofencing and solar calculations.
type PresenceConfig struct {
	HomeLatitude    float64 `toml:"home_latitude"`
	HomeLongitude   float64 `toml:"home_longitude"`
	GeofenceRadiusM float64 `toml:"geofence_radius_m"`
	GeofenceEnabled bool    `toml:"geofence_enabled"`
}

// EnergyConfig configures load shedding. It is disabled by default and
// stays disabled until a real meter entity and real priority loads are
// named: the hub must never shed invented entity keys (audit C08).
type EnergyConfig struct {
	LoadSheddingEnabled          bool     `toml:"load_shedding_enabled"`
	LoadSheddingMeterEntityKey   string   `toml:"load_shedding_meter_entity_key"`
	LoadSheddingMaxPowerWatts    float64  `toml:"load_shedding_max_power_watts"`
	LoadSheddingOverloadSeconds  int      `toml:"load_shedding_overload_seconds"`
	LoadSheddingRecoveryWatts    float64  `toml:"load_shedding_recovery_watts"`
	LoadSheddingRecoveryDelaySec int      `toml:"load_shedding_recovery_delay_seconds"`
	LoadSheddingPriorityLoads    []string `toml:"load_shedding_priority_loads"`
}

// LoggingConfig controls structured logging output.
type LoggingConfig struct {
	Level  string `toml:"level"`  // debug | info | warn | error
	Format string `toml:"format"` // json | text
}

// RetentionConfig controls how long historical data is kept.
type RetentionConfig struct {
	StateHistoryDays  int `toml:"state_history_days"`
	AuditLogDays      int `toml:"audit_log_days"`
	AutomationRunDays int `toml:"automation_run_days"`
}

// ─── Duration ─────────────────────────────────────────────────────────────────

// Duration wraps time.Duration to support TOML string unmarshaling (e.g. "24h").
type Duration struct {
	time.Duration
}

// UnmarshalText implements encoding.TextUnmarshaler for TOML/JSON.
func (d *Duration) UnmarshalText(text []byte) error {
	dur, err := time.ParseDuration(string(text))
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", string(text), err)
	}
	d.Duration = dur
	return nil
}

// MarshalText implements encoding.TextMarshaler.
func (d Duration) MarshalText() ([]byte, error) {
	return []byte(d.Duration.String()), nil
}

// ─── Loader ───────────────────────────────────────────────────────────────────

// Load loads configuration from the given TOML file path, then applies
// environment variable overrides on top. An empty path, or a path that does
// not exist, yields built-in defaults; use LoadExplicit when the operator
// named the file and a typo must not silently boot with defaults (C16).
// Unknown TOML keys and malformed DOMUS_* values are errors, never ignored.
// The final merged configuration is validated once, regardless of its source.
// EnvOverrides returns the names of recognized DOMUS_* variables that
// overrode file/default values. Values are deliberately never exposed.
func (c Config) EnvOverrides() []string {
	return append([]string(nil), c.envOverrides...)
}

// TOMLLoaded reports whether Load successfully decoded the requested TOML file.
// A false value means the configuration is using built-in defaults plus any
// environment overrides.
func (c Config) TOMLLoaded() bool { return c.tomlLoaded }

func Load(path string) (Config, error) { return load(path, false) }

// LoadExplicit is Load but a missing file is an error.
func LoadExplicit(path string) (Config, error) { return load(path, true) }

func load(path string, explicit bool) (Config, error) {
	cfg := defaults()

	if path != "" {
		if _, err := os.Stat(path); err != nil {
			if explicit {
				return Config{}, fmt.Errorf("config file %q: %w", path, err)
			}
			// not explicit: silently use defaults (documented behaviour)
		} else {
			md, err := toml.DecodeFile(path, &cfg)
			if err != nil {
				return Config{}, fmt.Errorf("parse config %q: %w", path, err)
			}
			if undecoded := md.Undecoded(); len(undecoded) > 0 {
				keys := make([]string, len(undecoded))
				for i, k := range undecoded {
					keys[i] = k.String()
				}
				return Config{}, fmt.Errorf("parse config %q: unknown key(s) %s", path, strings.Join(keys, ", "))
			}
			cfg.tomlLoaded = true
		}
	}

	if err := applyEnvOverrides(&cfg); err != nil {
		return Config{}, err
	}
	if err := validateConfig(&cfg); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// validateConfig rejects values that would otherwise fail obscurely at
// runtime (bad ports, Argon2 parameters that panic or hash weakly, negative
// retention interpreted inconsistently, ...).
func validateConfig(cfg *Config) error {
	if strings.TrimSpace(cfg.Server.Host) == "" {
		return fmt.Errorf("server.host must not be empty")
	}
	if cfg.Server.Port < 1 || cfg.Server.Port > 65535 {
		return fmt.Errorf("server.port must be between 1 and 65535, got %d", cfg.Server.Port)
	}
	if strings.TrimSpace(cfg.Database.Path) == "" {
		return fmt.Errorf("database.path must not be empty")
	}
	if cfg.Database.BusyTimeoutMs < 0 || cfg.Database.BusyTimeoutMs > 600000 {
		return fmt.Errorf("database.busy_timeout_ms must be between 0 and 600000, got %d", cfg.Database.BusyTimeoutMs)
	}
	if cfg.Database.MaxOpenConns < 1 || cfg.Database.MaxOpenConns > 64 {
		return fmt.Errorf("database.max_open_conns must be between 1 and 64, got %d", cfg.Database.MaxOpenConns)
	}
	if cfg.Auth.RateLimitLoginPerMin < 1 || cfg.Auth.RateLimitLoginPerMin > 10000 {
		return fmt.Errorf("auth.rate_limit_login_per_min must be between 1 and 10000, got %d", cfg.Auth.RateLimitLoginPerMin)
	}
	if cfg.Auth.Argon2Time < 1 || cfg.Auth.Argon2Time > 10 {
		return fmt.Errorf("auth.argon2_time must be between 1 and 10, got %d", cfg.Auth.Argon2Time)
	}
	if cfg.Auth.Argon2Threads < 1 || cfg.Auth.Argon2Threads > 32 {
		return fmt.Errorf("auth.argon2_threads must be between 1 and 32, got %d", cfg.Auth.Argon2Threads)
	}
	// Argon2 requires at least 8*parallelism KiB; cap at 1 GiB so a typo
	// cannot OOM the hub on every login.
	if min := 8 * uint32(cfg.Auth.Argon2Threads); cfg.Auth.Argon2Memory < min || cfg.Auth.Argon2Memory > 1024*1024 {
		return fmt.Errorf("auth.argon2_memory must be between %d and %d KiB, got %d", min, 1024*1024, cfg.Auth.Argon2Memory)
	}
	for name, days := range map[string]int{
		"retention.state_history_days":  cfg.Retention.StateHistoryDays,
		"retention.audit_log_days":      cfg.Retention.AuditLogDays,
		"retention.automation_run_days": cfg.Retention.AutomationRunDays,
	} {
		if days < 0 || days > 3650 {
			return fmt.Errorf("%s must be between 0 (disabled) and 3650, got %d", name, days)
		}
	}
	cfg.Logging.Level = strings.ToLower(strings.TrimSpace(cfg.Logging.Level))
	switch cfg.Logging.Level {
	case "debug", "info", "warn", "warning", "error":
	default:
		return fmt.Errorf("logging.level must be debug|info|warn|error, got %q", cfg.Logging.Level)
	}
	cfg.Logging.Format = strings.ToLower(strings.TrimSpace(cfg.Logging.Format))
	switch cfg.Logging.Format {
	case "json", "text":
	default:
		return fmt.Errorf("logging.format must be json|text, got %q", cfg.Logging.Format)
	}
	if err := validateAuthConfig(cfg); err != nil {
		return err
	}
	if err := validatePresenceConfig(cfg.Presence); err != nil {
		return err
	}
	if err := validateLANServerConfig(cfg.Server); err != nil {
		return err
	}
	return validateEnergyConfig(cfg.Energy)
}

// defaults returns the built-in default configuration.
func defaults() Config {
	return Config{
		Server: ServerConfig{
			Host:         "0.0.0.0",
			Port:         8080,
			CookieSecure: false,
			LAN:          LANServerConfig{Host: "0.0.0.0", Port: 8081, MDNSEnabled: true},
		},
		Database: DatabaseConfig{
			Path:          "./data/domus.db",
			WALMode:       true,
			BusyTimeoutMs: 5000,
			MaxOpenConns:  1,
		},
		Auth: AuthConfig{
			SessionTTL:           Duration{7 * 24 * time.Hour}, // SEC-02: bounded by default, 30d hard max
			RateLimitLoginPerMin: 10,
			Argon2Time:           1,
			Argon2Memory:         64 * 1024, // 64 MiB
			Argon2Threads:        4,
		},
		Logging: LoggingConfig{
			Level:  "info",
			Format: "json",
		},
		Retention: RetentionConfig{
			StateHistoryDays:  30,
			AuditLogDays:      90,
			AutomationRunDays: 30,
		},
		Presence: PresenceConfig{
			GeofenceRadiusM: 150,
			GeofenceEnabled: false,
		},
		Energy: EnergyConfig{
			LoadSheddingEnabled:          false,
			LoadSheddingMaxPowerWatts:    3300,
			LoadSheddingOverloadSeconds:  60,
			LoadSheddingRecoveryWatts:    2500,
			LoadSheddingRecoveryDelaySec: 120,
		},
	}
}

// MaxSessionTTL is the hard ceiling for session lifetime (SEC-02).
const MaxSessionTTL = 30 * 24 * time.Hour

func validateAuthConfig(cfg *Config) error {
	if cfg.Auth.SessionTTL.Duration <= 0 {
		return fmt.Errorf("auth.session_ttl must be positive")
	}
	if cfg.Auth.SessionTTL.Duration > MaxSessionTTL {
		// Fail closed on absurd lifetimes instead of silently honouring them.
		return fmt.Errorf("auth.session_ttl must not exceed %s", MaxSessionTTL)
	}
	for _, proxy := range cfg.Server.TrustedProxies {
		proxy = strings.TrimSpace(proxy)
		if net.ParseIP(proxy) == nil {
			if _, _, err := net.ParseCIDR(proxy); err != nil {
				return fmt.Errorf("server.trusted_proxies entry %q is not an IP or CIDR", proxy)
			}
		}
	}
	return nil
}

// SecurityWarnings returns loud operator warnings for insecure-but-supported
// configurations (SEC-02). Callers must log every entry at startup.
func (c Config) SecurityWarnings() []string {
	var warnings []string
	host := strings.TrimSpace(c.Server.Host)
	loopbackOnly := host == "127.0.0.1" || host == "::1" || strings.EqualFold(host, "localhost")
	if !loopbackOnly && !c.Server.CookieSecure {
		warnings = append(warnings, "SECURITY: server listens on "+host+" over plain HTTP with cookie_secure=false; session cookies can be sniffed on the network. Enable HTTPS (LAN listener or trusted reverse proxy), set cookie_secure=true, and never expose this port beyond a trusted LAN/Tailscale.")
	}
	if !loopbackOnly && strings.TrimSpace(c.Auth.SetupToken) == "" {
		warnings = append(warnings, "SECURITY: DOMUS_SETUP_TOKEN is not set; first-boot setup is loopback-only until an admin exists. Set a >=32 character one-time setup token to provision from the LAN.")
	}
	return warnings
}

// validateLANServerConfig ensures the optional LAN endpoint uses HTTPS and secure cookies.
func validateLANServerConfig(server ServerConfig) error {
	lan := server.LAN
	if !lan.Enabled {
		return nil
	}
	if lan.Host == "" || lan.Port < 1 || lan.Port > 65535 {
		return fmt.Errorf("invalid LAN listener: host and a port between 1 and 65535 are required")
	}
	if lan.Port == server.Port && (lan.Host == server.Host || lan.Host == "0.0.0.0" || server.Host == "0.0.0.0") {
		return fmt.Errorf("LAN listener must not overlap the primary listener address and port")
	}
	if !server.CookieSecure {
		return fmt.Errorf("server.cookie_secure must be true when the HTTPS LAN listener is enabled")
	}
	if (lan.TLSCertFile == "") != (lan.TLSKeyFile == "") {
		return fmt.Errorf("server.lan.tls_cert_file and server.lan.tls_key_file must be set together, or both omitted for a generated self-signed certificate")
	}
	return nil
}

// validatePresenceConfig prevents invalid home coordinates from silently
// producing incorrect geofence and solar calculations.
func validatePresenceConfig(cfg PresenceConfig) error {
	configured := cfg.GeofenceEnabled || cfg.HomeLatitude != 0 || cfg.HomeLongitude != 0
	if !configured {
		return nil
	}
	if math.IsNaN(cfg.HomeLatitude) || math.IsInf(cfg.HomeLatitude, 0) ||
		math.IsNaN(cfg.HomeLongitude) || math.IsInf(cfg.HomeLongitude, 0) ||
		cfg.HomeLatitude < -90 || cfg.HomeLatitude > 90 ||
		cfg.HomeLongitude < -180 || cfg.HomeLongitude > 180 {
		return fmt.Errorf("invalid presence home coordinates: latitude must be -90..90 and longitude -180..180")
	}
	if math.IsNaN(cfg.GeofenceRadiusM) || math.IsInf(cfg.GeofenceRadiusM, 0) || cfg.GeofenceRadiusM <= 0 {
		return fmt.Errorf("invalid presence geofence radius: must be a finite value greater than zero")
	}
	return nil
}

func validateEnergyConfig(cfg EnergyConfig) error {
	if !cfg.LoadSheddingEnabled {
		return nil
	}
	if strings.TrimSpace(cfg.LoadSheddingMeterEntityKey) == "" {
		return fmt.Errorf("energy.load_shedding_meter_entity_key is required when load shedding is enabled")
	}
	if len(cfg.LoadSheddingPriorityLoads) == 0 {
		return fmt.Errorf("energy.load_shedding_priority_loads must not be empty when load shedding is enabled")
	}
	if cfg.LoadSheddingMaxPowerWatts <= 0 || math.IsNaN(cfg.LoadSheddingMaxPowerWatts) || math.IsInf(cfg.LoadSheddingMaxPowerWatts, 0) {
		return fmt.Errorf("energy.load_shedding_max_power_watts must be positive")
	}
	if cfg.LoadSheddingRecoveryWatts < 0 || math.IsNaN(cfg.LoadSheddingRecoveryWatts) || math.IsInf(cfg.LoadSheddingRecoveryWatts, 0) || cfg.LoadSheddingRecoveryWatts >= cfg.LoadSheddingMaxPowerWatts {
		return fmt.Errorf("energy.load_shedding_recovery_watts must be below load_shedding_max_power_watts")
	}
	if cfg.LoadSheddingOverloadSeconds < 0 || cfg.LoadSheddingOverloadSeconds > 86400 || cfg.LoadSheddingRecoveryDelaySec < 0 || cfg.LoadSheddingRecoveryDelaySec > 86400 {
		return fmt.Errorf("energy load shedding durations must not be negative")
	}
	return nil
}

// applyEnvOverrides applies DOMUS_* environment variables on top of cfg.
// A malformed value is an error naming the variable: silently ignoring it
// booted hubs on the wrong port/DB after an operator typo (C16).
func applyEnvOverrides(cfg *Config) error {
	str := func(name string, dst *string) {
		if v := os.Getenv(name); v != "" {
			*dst = v
		}
	}
	boolean := func(name string, dst *bool) error {
		v := os.Getenv(name)
		if v == "" {
			return nil
		}
		b, err := strconv.ParseBool(v)
		if err != nil {
			return fmt.Errorf("environment %s=%q is not a boolean", name, v)
		}
		*dst = b
		return nil
	}
	integer := func(name string, dst *int) error {
		v := os.Getenv(name)
		if v == "" {
			return nil
		}
		n, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("environment %s=%q is not an integer", name, v)
		}
		*dst = n
		return nil
	}
	float := func(name string, dst *float64) error {
		v := os.Getenv(name)
		if v == "" {
			return nil
		}
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return fmt.Errorf("environment %s=%q is not a finite number", name, v)
		}
		*dst = f
		return nil
	}
	csv := func(name string, dst *[]string) {
		v := os.Getenv(name)
		if v == "" {
			return
		}
		*dst = nil
		for _, part := range strings.Split(v, ",") {
			if part = strings.TrimSpace(part); part != "" {
				*dst = append(*dst, part)
			}
		}
	}

	str("DOMUS_SERVER_HOST", &cfg.Server.Host)
	str("DOMUS_SERVER_WEB_DIR", &cfg.Server.WebDir)
	str("DOMUS_LAN_HOST", &cfg.Server.LAN.Host)
	str("DOMUS_LAN_TLS_CERT_FILE", &cfg.Server.LAN.TLSCertFile)
	str("DOMUS_LAN_TLS_KEY_FILE", &cfg.Server.LAN.TLSKeyFile)
	str("DOMUS_DATABASE_PATH", &cfg.Database.Path)
	str("DOMUS_LOG_LEVEL", &cfg.Logging.Level)
	str("DOMUS_LOG_FORMAT", &cfg.Logging.Format)
	str("DOMUS_LOAD_SHEDDING_METER_ENTITY_KEY", &cfg.Energy.LoadSheddingMeterEntityKey)
	str("DOMUS_SETUP_TOKEN", &cfg.Auth.SetupToken)
	csv("DOMUS_LOAD_SHEDDING_PRIORITY_LOADS", &cfg.Energy.LoadSheddingPriorityLoads)
	csv("DOMUS_TRUSTED_PROXIES", &cfg.Server.TrustedProxies)

	for _, step := range []func() error{
		func() error { return integer("DOMUS_SERVER_PORT", &cfg.Server.Port) },
		func() error { return integer("DOMUS_LAN_PORT", &cfg.Server.LAN.Port) },
		func() error { return integer("DOMUS_AUTH_RATE_LIMIT_LOGIN_PER_MIN", &cfg.Auth.RateLimitLoginPerMin) },
		func() error { return integer("DOMUS_RETENTION_STATE_HISTORY_DAYS", &cfg.Retention.StateHistoryDays) },
		func() error { return integer("DOMUS_RETENTION_AUDIT_LOG_DAYS", &cfg.Retention.AuditLogDays) },
		func() error { return integer("DOMUS_RETENTION_AUTOMATION_RUN_DAYS", &cfg.Retention.AutomationRunDays) },
		func() error { return boolean("DOMUS_LAN_ENABLED", &cfg.Server.LAN.Enabled) },
		func() error { return boolean("DOMUS_LAN_MDNS_ENABLED", &cfg.Server.LAN.MDNSEnabled) },
		func() error { return boolean("DOMUS_SERVER_COOKIE_SECURE", &cfg.Server.CookieSecure) },
		func() error { return boolean("DOMUS_DATABASE_WAL_MODE", &cfg.Database.WALMode) },
		func() error { return boolean("DOMUS_LOAD_SHEDDING_ENABLED", &cfg.Energy.LoadSheddingEnabled) },
		func() error { return boolean("DOMUS_PRESENCE_GEOFENCE_ENABLED", &cfg.Presence.GeofenceEnabled) },
		func() error {
			return float("DOMUS_LOAD_SHEDDING_MAX_POWER_WATTS", &cfg.Energy.LoadSheddingMaxPowerWatts)
		},
		func() error {
			return float("DOMUS_LOAD_SHEDDING_RECOVERY_WATTS", &cfg.Energy.LoadSheddingRecoveryWatts)
		},
		func() error { return float("DOMUS_PRESENCE_HOME_LATITUDE", &cfg.Presence.HomeLatitude) },
		func() error { return float("DOMUS_PRESENCE_HOME_LONGITUDE", &cfg.Presence.HomeLongitude) },
		func() error { return float("DOMUS_PRESENCE_GEOFENCE_RADIUS_M", &cfg.Presence.GeofenceRadiusM) },
	} {
		if err := step(); err != nil {
			return err
		}
	}
	if v := os.Getenv("DOMUS_AUTH_SESSION_TTL"); v != "" {
		duration, err := time.ParseDuration(v)
		if err != nil {
			return fmt.Errorf("environment DOMUS_AUTH_SESSION_TTL=%q is not a duration", v)
		}
		cfg.Auth.SessionTTL = Duration{Duration: duration}
	}

	// Record recognized overrides by name only. Never retain or log values:
	// several variables contain credentials or other sensitive material.
	for _, name := range []string{
		"DOMUS_SERVER_HOST", "DOMUS_SERVER_PORT", "DOMUS_SERVER_COOKIE_SECURE",
		"DOMUS_SERVER_WEB_DIR", "DOMUS_DATABASE_PATH", "DOMUS_DATABASE_WAL_MODE",
		"DOMUS_LOG_LEVEL", "DOMUS_LOG_FORMAT", "DOMUS_LAN_ENABLED", "DOMUS_LAN_HOST",
		"DOMUS_LAN_PORT", "DOMUS_LAN_MDNS_ENABLED", "DOMUS_LAN_TLS_CERT_FILE",
		"DOMUS_LAN_TLS_KEY_FILE", "DOMUS_AUTH_SESSION_TTL",
		"DOMUS_AUTH_RATE_LIMIT_LOGIN_PER_MIN", "DOMUS_RETENTION_STATE_HISTORY_DAYS",
		"DOMUS_RETENTION_AUDIT_LOG_DAYS", "DOMUS_RETENTION_AUTOMATION_RUN_DAYS",
		"DOMUS_PRESENCE_HOME_LATITUDE", "DOMUS_PRESENCE_HOME_LONGITUDE",
		"DOMUS_PRESENCE_GEOFENCE_RADIUS_M", "DOMUS_PRESENCE_GEOFENCE_ENABLED",
		"DOMUS_TRUSTED_PROXIES", "DOMUS_SETUP_TOKEN",
		"DOMUS_LOAD_SHEDDING_ENABLED", "DOMUS_LOAD_SHEDDING_METER_ENTITY_KEY",
		"DOMUS_LOAD_SHEDDING_MAX_POWER_WATTS", "DOMUS_LOAD_SHEDDING_RECOVERY_WATTS",
		"DOMUS_LOAD_SHEDDING_PRIORITY_LOADS",
	} {
		if v, ok := os.LookupEnv(name); ok && v != "" {
			cfg.envOverrides = append(cfg.envOverrides, name)
		}
	}
	return nil
}
