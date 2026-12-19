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
// environment variable overrides on top.
// If path is empty or the file does not exist, built-in defaults are used.
func Load(path string) (Config, error) {
	cfg := defaults()

	if path != "" {
		if _, err := os.Stat(path); err == nil {
			if _, err := toml.DecodeFile(path, &cfg); err != nil {
				return Config{}, fmt.Errorf("parse config %q: %w", path, err)
			}
		}
		// file not found → silently use defaults (not an error)
	}

	applyEnvOverrides(&cfg)
	if err := validateAuthConfig(&cfg); err != nil {
		return Config{}, err
	}
	if err := validatePresenceConfig(cfg.Presence); err != nil {
		return Config{}, err
	}
	if err := validateLANServerConfig(cfg.Server); err != nil {
		return Config{}, err
	}
	if err := validateEnergyConfig(cfg.Energy); err != nil {
		return Config{}, err
	}
	return cfg, nil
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
	if cfg.LoadSheddingMaxPowerWatts <= 0 || math.IsNaN(cfg.LoadSheddingMaxPowerWatts) {
		return fmt.Errorf("energy.load_shedding_max_power_watts must be positive")
	}
	if cfg.LoadSheddingRecoveryWatts < 0 || cfg.LoadSheddingRecoveryWatts >= cfg.LoadSheddingMaxPowerWatts {
		return fmt.Errorf("energy.load_shedding_recovery_watts must be below load_shedding_max_power_watts")
	}
	if cfg.LoadSheddingOverloadSeconds < 0 || cfg.LoadSheddingRecoveryDelaySec < 0 {
		return fmt.Errorf("energy load shedding durations must not be negative")
	}
	return nil
}

// applyEnvOverrides applies DOMUS_* environment variables on top of cfg.
// Invalid values are silently ignored (keeping the existing value).
func applyEnvOverrides(cfg *Config) {
	if v := os.Getenv("DOMUS_SERVER_HOST"); v != "" {
		cfg.Server.Host = v
	}
	if v := os.Getenv("DOMUS_SERVER_PORT"); v != "" {
		if port, err := strconv.Atoi(v); err == nil {
			cfg.Server.Port = port
		}
	}
	if v := os.Getenv("DOMUS_LAN_ENABLED"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.Server.LAN.Enabled = b
		}
	}
	if v := os.Getenv("DOMUS_LAN_HOST"); v != "" {
		cfg.Server.LAN.Host = v
	}
	if v := os.Getenv("DOMUS_LAN_PORT"); v != "" {
		if port, err := strconv.Atoi(v); err == nil {
			cfg.Server.LAN.Port = port
		}
	}
	if v := os.Getenv("DOMUS_LAN_TLS_CERT_FILE"); v != "" {
		cfg.Server.LAN.TLSCertFile = v
	}
	if v := os.Getenv("DOMUS_LAN_TLS_KEY_FILE"); v != "" {
		cfg.Server.LAN.TLSKeyFile = v
	}
	if v := os.Getenv("DOMUS_LAN_MDNS_ENABLED"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.Server.LAN.MDNSEnabled = b
		}
	}
	if v := os.Getenv("DOMUS_SERVER_COOKIE_SECURE"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.Server.CookieSecure = b
		}
	}
	if v := os.Getenv("DOMUS_SERVER_WEB_DIR"); v != "" {
		cfg.Server.WebDir = v
	}
	if v := os.Getenv("DOMUS_DATABASE_PATH"); v != "" {
		cfg.Database.Path = v
	}
	if v := os.Getenv("DOMUS_DATABASE_WAL_MODE"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.Database.WALMode = b
		}
	}
	if v := os.Getenv("DOMUS_LOG_LEVEL"); v != "" {
		cfg.Logging.Level = v
	}
	if v := os.Getenv("DOMUS_LOG_FORMAT"); v != "" {
		cfg.Logging.Format = v
	}
	if v := os.Getenv("DOMUS_LOAD_SHEDDING_ENABLED"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.Energy.LoadSheddingEnabled = b
		}
	}
	if v := os.Getenv("DOMUS_LOAD_SHEDDING_METER_ENTITY_KEY"); v != "" {
		cfg.Energy.LoadSheddingMeterEntityKey = v
	}
	if v := os.Getenv("DOMUS_LOAD_SHEDDING_PRIORITY_LOADS"); v != "" {
		cfg.Energy.LoadSheddingPriorityLoads = nil
		for _, part := range strings.Split(v, ",") {
			if part = strings.TrimSpace(part); part != "" {
				cfg.Energy.LoadSheddingPriorityLoads = append(cfg.Energy.LoadSheddingPriorityLoads, part)
			}
		}
	}
	if v := os.Getenv("DOMUS_LOAD_SHEDDING_MAX_POWER_WATTS"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			cfg.Energy.LoadSheddingMaxPowerWatts = f
		}
	}
	if v := os.Getenv("DOMUS_LOAD_SHEDDING_RECOVERY_WATTS"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			cfg.Energy.LoadSheddingRecoveryWatts = f
		}
	}

	if v := os.Getenv("DOMUS_SETUP_TOKEN"); v != "" {
		cfg.Auth.SetupToken = v
	}
	if v := os.Getenv("DOMUS_TRUSTED_PROXIES"); v != "" {
		cfg.Server.TrustedProxies = nil
		for _, part := range strings.Split(v, ",") {
			if part = strings.TrimSpace(part); part != "" {
				cfg.Server.TrustedProxies = append(cfg.Server.TrustedProxies, part)
			}
		}
	}
	if v := os.Getenv("DOMUS_AUTH_SESSION_TTL"); v != "" {
		if duration, err := time.ParseDuration(v); err == nil && duration > 0 {
			cfg.Auth.SessionTTL = Duration{Duration: duration}
		}
	}
	if v := os.Getenv("DOMUS_AUTH_RATE_LIMIT_LOGIN_PER_MIN"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.Auth.RateLimitLoginPerMin = n
		}
	}
	if v := os.Getenv("DOMUS_RETENTION_STATE_HISTORY_DAYS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			cfg.Retention.StateHistoryDays = n
		}
	}
	if v := os.Getenv("DOMUS_RETENTION_AUDIT_LOG_DAYS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			cfg.Retention.AuditLogDays = n
		}
	}
	if v := os.Getenv("DOMUS_RETENTION_AUTOMATION_RUN_DAYS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			cfg.Retention.AutomationRunDays = n
		}
	}
	if v := os.Getenv("DOMUS_PRESENCE_HOME_LATITUDE"); v != "" {
		if n, err := strconv.ParseFloat(v, 64); err == nil {
			cfg.Presence.HomeLatitude = n
		}
	}
	if v := os.Getenv("DOMUS_PRESENCE_HOME_LONGITUDE"); v != "" {
		if n, err := strconv.ParseFloat(v, 64); err == nil {
			cfg.Presence.HomeLongitude = n
		}
	}
	if v := os.Getenv("DOMUS_PRESENCE_GEOFENCE_RADIUS_M"); v != "" {
		if n, err := strconv.ParseFloat(v, 64); err == nil {
			cfg.Presence.GeofenceRadiusM = n
		}
	}
	if v := os.Getenv("DOMUS_PRESENCE_GEOFENCE_ENABLED"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.Presence.GeofenceEnabled = b
		}
	}
}
