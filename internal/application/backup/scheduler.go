// Package backup provides automated scheduled backup orchestration and offsite replication.
package backup

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/domus-hub/domus/internal/domain/events"
	"github.com/google/uuid"
)

// SchedulerConfig defines configuration for automated night-time backups.
type SchedulerConfig struct {
	Enabled       bool                `json:"enabled"`
	Interval      time.Duration       `json:"interval"` // e.g. 24 * time.Hour
	DBPath        string              `json:"db_path"`
	MasterKeyPath string              `json:"master_key_path,omitempty"`
	ConfigPath    string              `json:"config_path"`
	OutputDir     string              `json:"output_dir"`
	Passphrase    string              `json:"passphrase"` // AES-256-GCM encryption key
	RetentionDays int                 `json:"retention_days"`
	Offsite       *OffsiteDestination `json:"offsite,omitempty"`
}

// Scheduler handles periodic backup execution and offsite export.
type Scheduler struct {
	service *Service
	cfg     SchedulerConfig
	bus     events.Bus
	logger  *slog.Logger

	mu       sync.Mutex
	runMu    sync.Mutex
	cfgMu    sync.RWMutex
	stopCh   chan struct{}
	doneCh   chan struct{}
	stopping bool
	wakeCh   chan struct{}
}

// NewScheduler creates a backup Scheduler.
func NewScheduler(service *Service, cfg SchedulerConfig, bus events.Bus, logger *slog.Logger) *Scheduler {
	if logger == nil {
		logger = slog.Default()
	}
	if cfg.Interval <= 0 {
		cfg.Interval = 24 * time.Hour
	}
	if cfg.RetentionDays <= 0 {
		cfg.RetentionDays = 7
	}
	return &Scheduler{
		service: service,
		cfg:     cfg,
		bus:     bus,
		logger:  logger,
		wakeCh:  make(chan struct{}, 1),
	}
}

// RunOnce executes a single backup, encrypts it, exports offsite, and cleans old files.
func (s *Scheduler) configSnapshot() SchedulerConfig {
	s.cfgMu.RLock()
	defer s.cfgMu.RUnlock()
	return s.cfg
}

// Reconfigure changes the active schedule without restarting the HTTP server.
// Required secrets and an offsite destination are checked before enabling it.
func (s *Scheduler) Reconfigure(cfg SchedulerConfig) error {
	if cfg.Interval <= 0 {
		cfg.Interval = 24 * time.Hour
	}
	if cfg.RetentionDays <= 0 {
		cfg.RetentionDays = 7
	}
	if cfg.Enabled {
		if cfg.DBPath == "" || cfg.OutputDir == "" {
			return fmt.Errorf("backup: database path and output directory are required")
		}
		if strings.TrimSpace(cfg.Passphrase) == "" {
			return fmt.Errorf("backup: an encryption passphrase is required")
		}
		if cfg.Offsite == nil || cfg.Offsite.Type == "" {
			return fmt.Errorf("backup: an offsite destination is required")
		}
	}
	s.cfgMu.Lock()
	s.cfg = cfg
	s.cfgMu.Unlock()
	select {
	case s.wakeCh <- struct{}{}:
	default:
	}
	return nil
}

// ReconfigureRemote updates only user-controlled remote settings while preserving
// the database and configuration paths supplied by the process entrypoint.
func (s *Scheduler) ReconfigureRemote(enabled bool, destination *OffsiteDestination, passphrase string, retentionDays int, interval time.Duration) error {
	cfg := s.configSnapshot()
	cfg.Enabled = enabled
	cfg.Offsite = destination
	cfg.Passphrase = passphrase
	cfg.RetentionDays = retentionDays
	cfg.Interval = interval
	return s.Reconfigure(cfg)
}

// RunOnce creates an encrypted archive and exports it to the configured offsite destination.
func (s *Scheduler) RunOnce(ctx context.Context) (*CreateResult, error) {
	s.runMu.Lock()
	defer s.runMu.Unlock()
	cfg := s.configSnapshot()
	if !cfg.Enabled {
		return nil, fmt.Errorf("backup: remote backup is disabled")
	}
	if cfg.DBPath == "" || cfg.OutputDir == "" {
		return nil, fmt.Errorf("backup: database path and output directory are required")
	}
	if strings.TrimSpace(cfg.Passphrase) == "" {
		return nil, fmt.Errorf("backup: an encryption passphrase is required")
	}
	if cfg.Offsite == nil || cfg.Offsite.Type == "" {
		return nil, fmt.Errorf("backup: an offsite destination is required")
	}

	s.logger.InfoContext(ctx, "executing scheduled backup run", "output_dir", cfg.OutputDir)
	res, err := s.service.Create(CreateOptions{
		DBPath: cfg.DBPath, ConfigPath: cfg.ConfigPath,
		MasterKeyPath: cfg.MasterKeyPath, RequireMasterKey: cfg.MasterKeyPath != "",
		OutputDir: cfg.OutputDir, Passphrase: cfg.Passphrase,
	})
	if err != nil {
		return nil, fmt.Errorf("scheduled backup failed: %w", err)
	}

	s.logger.InfoContext(ctx, "exporting backup to offsite destination",
		"type", cfg.Offsite.Type, "endpoint", cfg.Offsite.Endpoint, "path", cfg.Offsite.Path)
	if err := s.service.ExportOffsite(ctx, res, *cfg.Offsite); err != nil {
		s.logger.ErrorContext(ctx, "offsite backup export failed", "error", err)
		return nil, fmt.Errorf("offsite backup export failed: %w", err)
	}

	s.pruneOldBackups(ctx, cfg)
	if s.bus != nil {
		_ = s.bus.Publish(ctx, events.Event{
			ID: uuid.NewString(), Type: events.EventType("backup.created"),
			OccurredAt: time.Now().UTC(), Source: "backup:scheduler",
			Payload: map[string]any{
				"file_path": res.FilePath, "size_bytes": res.SizeBytes,
				"encrypted": res.Encrypted, "destination": string(cfg.Offsite.Type),
			},
		})
	}
	return &res, nil
}

// Start begins periodic background execution.
func (s *Scheduler) Start(ctx context.Context) {
	s.mu.Lock()
	if s.stopCh != nil {
		s.mu.Unlock()
		return
	}
	stopCh := make(chan struct{})
	doneCh := make(chan struct{})
	s.stopCh = stopCh
	s.doneCh = doneCh
	s.stopping = false
	s.mu.Unlock()

	go func() {
		defer close(doneCh)
		ticker := time.NewTicker(s.configSnapshot().Interval)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ctx.Done():
				return
			case <-s.wakeCh:
				ticker.Reset(s.configSnapshot().Interval)
			case <-ticker.C:
				if _, err := s.RunOnce(ctx); err != nil {
					s.logger.ErrorContext(ctx, "scheduled remote backup failed", "error", err)
				}
			}
		}
	}()
}

// Stop closes the scheduler loop and waits until any in-flight run has returned.
func (s *Scheduler) Stop() {
	s.mu.Lock()
	stopCh, doneCh := s.stopCh, s.doneCh
	if stopCh != nil && !s.stopping {
		close(stopCh)
		s.stopping = true
	}
	s.mu.Unlock()
	if doneCh != nil {
		<-doneCh
	}
	s.mu.Lock()
	if s.doneCh == doneCh {
		s.stopCh = nil
		s.doneCh = nil
		s.stopping = false
	}
	s.mu.Unlock()
}

func (s *Scheduler) pruneOldBackups(ctx context.Context, cfg SchedulerConfig) {
	cutoff := time.Now().Add(-time.Duration(cfg.RetentionDays) * 24 * time.Hour)
	entries, err := os.ReadDir(cfg.OutputDir)
	if err != nil {
		return
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, "domus-backup-") ||
			!(strings.HasSuffix(name, ".tar.gz") || strings.HasSuffix(name, ".tar.gz.enc")) {
			continue
		}
		if info.ModTime().Before(cutoff) {
			path := filepath.Join(cfg.OutputDir, name)
			_ = os.Remove(path)
			s.logger.InfoContext(ctx, "pruned expired backup", "path", path)
		}
	}
}
