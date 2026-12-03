package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/domus-hub/domus/internal/infrastructure/crypto"

	"github.com/domus-hub/domus/internal/application/backup"
)

// RemoteBackupConfigModel represents database storage for offsite backup target configuration.
type RemoteBackupConfigModel struct {
	ID                string                    `json:"id"`
	Enabled           bool                      `json:"enabled"`
	Destination       backup.OffsiteDestination `json:"destination"`
	RetentionDays     int                       `json:"retention_days"`
	IntervalMinutes   int                       `json:"interval_minutes"`
	EncryptionEnabled bool                      `json:"encryption_enabled"`
	Passphrase        string                    `json:"passphrase,omitempty"`
	UpdatedAt         time.Time                 `json:"updated_at"`
}

// BackupRecordModel represents a single completed or failed backup archive record.
type BackupRecordModel struct {
	ID           string    `json:"id"`
	Filename     string    `json:"filename"`
	SizeBytes    int64     `json:"size_bytes"`
	Checksum     string    `json:"checksum"`
	Destination  string    `json:"destination"`
	Status       string    `json:"status"` // "completed", "failed"
	ErrorMessage string    `json:"error_message,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

// BackupRepository handles SQLite persistence for offsite backup settings and history records.
type BackupRepository struct {
	db     *sql.DB
	cipher *crypto.EnvelopeCipher
}

// NewBackupRepository creates a new SQLite BackupRepository.
func NewBackupRepository(db *sql.DB) *BackupRepository {
	return &BackupRepository{db: db}
}

// WithCipher configures envelope encryption for WebDAV/S3 credentials and backup passphrases.
func (r *BackupRepository) WithCipher(cipher *crypto.EnvelopeCipher) *BackupRepository {
	r.cipher = cipher
	return r
}

type backupSecrets struct {
	Username   string `json:"username,omitempty"`
	Password   string `json:"password,omitempty"`
	Token      string `json:"token,omitempty"`
	Passphrase string `json:"passphrase,omitempty"`
}

// GetConfig loads the offsite backup configuration from SQLite.
func (r *BackupRepository) GetConfig(ctx context.Context) (*RemoteBackupConfigModel, error) {
	query := `
		SELECT id, enabled, destination_type, endpoint, path, bucket, retention_days, interval_minutes, encryption_enabled, credentials_encrypted, updated_at
		FROM remote_backup_configs
		WHERE id = 'default';
	`
	row := r.db.QueryRowContext(ctx, query)

	var (
		cfg        RemoteBackupConfigModel
		enabledInt int
		encInt     int
		destType   string
		credentialsEncrypted string
		updatedStr string
	)
	if err := row.Scan(
		&cfg.ID, &enabledInt, &destType, &cfg.Destination.Endpoint,
		&cfg.Destination.Path, &cfg.Destination.Bucket, &cfg.RetentionDays, &cfg.IntervalMinutes,
		&encInt, &credentialsEncrypted, &updatedStr,
	); err != nil {
		if err == sql.ErrNoRows {
			// Return default configuration
			return &RemoteBackupConfigModel{
				ID:      "default",
				Enabled: false,
				Destination: backup.OffsiteDestination{
					Type:     backup.DestWebDAV,
					Endpoint: "",
					Path:     "/DomusBackups",
				},
				RetentionDays:     7,
				IntervalMinutes:   1440,
				EncryptionEnabled: true,
				UpdatedAt:         time.Now().UTC(),
			}, nil
		}
		return nil, fmt.Errorf("sqlite: failed to query backup config: %w", err)
	}

	cfg.Enabled = enabledInt == 1
	cfg.EncryptionEnabled = encInt == 1
	cfg.Destination.Type = backup.DestinationType(destType)
	if credentialsEncrypted != "" {
		if r.cipher == nil {
			return nil, fmt.Errorf("sqlite: backup credentials are encrypted but envelope cipher is not configured")
		}
		plain, err := r.cipher.Decrypt(credentialsEncrypted)
		if err != nil {
			return nil, fmt.Errorf("sqlite: decrypt remote backup credentials: %w", err)
		}
		var secrets backupSecrets
		if err := json.Unmarshal([]byte(plain), &secrets); err != nil {
			return nil, fmt.Errorf("sqlite: parse remote backup credentials: %w", err)
		}
		cfg.Destination.Username = secrets.Username
		cfg.Destination.Password = secrets.Password
		cfg.Destination.Token = secrets.Token
		cfg.Passphrase = secrets.Passphrase
	}
	if t, err := time.Parse(time.RFC3339, updatedStr); err == nil {
		cfg.UpdatedAt = t
	}
	return &cfg, nil
}

// SaveConfig persists the offsite backup settings into SQLite.
func (r *BackupRepository) SaveConfig(ctx context.Context, cfg *RemoteBackupConfigModel) error {
	if cfg.ID == "" {
		cfg.ID = "default"
	}

	// Empty fields in the settings form mean "keep the saved secret".
	previous, err := r.GetConfig(ctx)
	if err != nil {
		return fmt.Errorf("sqlite: load existing backup credentials before update: %w", err)
	}
	if previous != nil {
		sameDestination := cfg.Destination.Type == previous.Destination.Type &&
			strings.EqualFold(strings.TrimRight(strings.TrimSpace(cfg.Destination.Endpoint), "/"),
				strings.TrimRight(strings.TrimSpace(previous.Destination.Endpoint), "/")) &&
			strings.TrimRight(strings.TrimSpace(cfg.Destination.Path), "/") ==
				strings.TrimRight(strings.TrimSpace(previous.Destination.Path), "/") &&
				cfg.Destination.Bucket == previous.Destination.Bucket
		if sameDestination {
			if cfg.Destination.Username == "" { cfg.Destination.Username = previous.Destination.Username }
			if cfg.Destination.Password == "" { cfg.Destination.Password = previous.Destination.Password }
			if cfg.Destination.Token == "" { cfg.Destination.Token = previous.Destination.Token }
		}
		// The archive encryption passphrase is independent from the destination.
		if cfg.Passphrase == "" { cfg.Passphrase = previous.Passphrase }
	}

	secrets := backupSecrets{
		Username: cfg.Destination.Username,
		Password: cfg.Destination.Password,
		Token: cfg.Destination.Token,
		Passphrase: cfg.Passphrase,
	}
	var credentialsEncrypted string
	if secrets != (backupSecrets{}) {
		if r.cipher == nil {
			return fmt.Errorf("sqlite: envelope encryption is required before backup credentials can be saved")
		}
		plain, err := json.Marshal(secrets)
		if err != nil { return fmt.Errorf("sqlite: encode backup credentials: %w", err) }
		credentialsEncrypted, err = r.cipher.Encrypt(string(plain))
		if err != nil { return fmt.Errorf("sqlite: encrypt backup credentials: %w", err) }
	}

	if cfg.IntervalMinutes <= 0 { cfg.IntervalMinutes = 1440 }
	if cfg.Enabled {
		if cfg.IntervalMinutes < 5 || cfg.IntervalMinutes > 525600 {
			return fmt.Errorf("sqlite: backup interval_minutes must be between 5 and 525600")
		}
		if cfg.RetentionDays < 1 || cfg.RetentionDays > 3650 {
			return fmt.Errorf("sqlite: backup retention_days must be between 1 and 3650")
		}
		if strings.TrimSpace(cfg.Passphrase) == "" {
			return fmt.Errorf("sqlite: backup passphrase is required when remote backup is enabled")
		}
		if err := validateBackupDestination(cfg.Destination); err != nil { return err }
	}
	if cfg.Enabled && !cfg.EncryptionEnabled {
		return fmt.Errorf("sqlite: remote backups must be encrypted")
	}

	enabledInt, encInt := 0, 0
	if cfg.Enabled { enabledInt = 1 }
	if cfg.EncryptionEnabled { encInt = 1 }
	now := time.Now().UTC()
	cfg.UpdatedAt = now

	query := `
		INSERT INTO remote_backup_configs (
			id, enabled, destination_type, endpoint, path, bucket, retention_days,
			interval_minutes, encryption_enabled, credentials_encrypted, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			enabled = excluded.enabled,
			destination_type = excluded.destination_type,
			endpoint = excluded.endpoint,
			path = excluded.path,
			bucket = excluded.bucket,
			retention_days = excluded.retention_days,
			interval_minutes = excluded.interval_minutes,
			encryption_enabled = excluded.encryption_enabled,
			credentials_encrypted = excluded.credentials_encrypted,
			updated_at = excluded.updated_at;
	`
	_, err = r.db.ExecContext(ctx, query,
		cfg.ID, enabledInt, string(cfg.Destination.Type), cfg.Destination.Endpoint,
		cfg.Destination.Path, cfg.Destination.Bucket, cfg.RetentionDays, cfg.IntervalMinutes, encInt,
		credentialsEncrypted, now.Format(time.RFC3339),
	)
	return err
}

func validateBackupDestination(dest backup.OffsiteDestination) error {
	switch dest.Type {
	case backup.DestLocalPath:
		if strings.TrimSpace(dest.Path) == "" || !strings.HasPrefix(dest.Path, "/") {
			return fmt.Errorf("sqlite: local backup destination must be an absolute path")
		}
	case backup.DestWebDAV:
		if strings.TrimSpace(dest.Endpoint) == "" || strings.TrimSpace(dest.Path) == "" {
			return fmt.Errorf("sqlite: WebDAV endpoint and path are required")
		}
		if !strings.HasPrefix(strings.ToLower(dest.Endpoint), "https://") {
			return fmt.Errorf("sqlite: WebDAV credentials require an HTTPS endpoint")
		}
		if dest.Username == "" && dest.Password == "" && dest.Token == "" {
			return fmt.Errorf("sqlite: WebDAV username/password or bearer token is required")
		}
	case backup.DestS3:
		if strings.TrimSpace(dest.Endpoint) == "" || strings.TrimSpace(dest.Bucket) == "" || strings.TrimSpace(dest.Token) == "" {
			return fmt.Errorf("sqlite: S3-compatible endpoint, bucket and bearer token are required")
		}
		if !strings.HasPrefix(strings.ToLower(dest.Endpoint), "https://") {
			return fmt.Errorf("sqlite: S3-compatible endpoint must use HTTPS")
		}
	default:
		return fmt.Errorf("sqlite: unsupported remote backup destination type %q", dest.Type)
	}
	return nil
}

// SaveRecord logs a backup archive execution into SQLite.
func (r *BackupRepository) SaveRecord(ctx context.Context, rec *BackupRecordModel) error {
	if rec.CreatedAt.IsZero() {
		rec.CreatedAt = time.Now().UTC()
	}

	query := `
		INSERT INTO backup_records (id, filename, size_bytes, checksum, destination, status, error_message, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			status = excluded.status,
			error_message = excluded.error_message;
	`
	_, err := r.db.ExecContext(ctx, query,
		rec.ID, rec.Filename, rec.SizeBytes, rec.Checksum, rec.Destination,
		rec.Status, rec.ErrorMessage, rec.CreatedAt.Format(time.RFC3339),
	)
	return err
}

// ListRecords returns recent backup execution logs from SQLite.
func (r *BackupRepository) ListRecords(ctx context.Context, limit int) ([]*BackupRecordModel, error) {
	if limit <= 0 {
		limit = 20
	}
	query := `
		SELECT id, filename, size_bytes, checksum, destination, status, error_message, created_at
		FROM backup_records
		ORDER BY created_at DESC
		LIMIT ?;
	`
	rows, err := r.db.QueryContext(ctx, query, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var records []*BackupRecordModel
	for rows.Next() {
		var (
			rec        BackupRecordModel
			createdStr string
		)
		if err := rows.Scan(
			&rec.ID, &rec.Filename, &rec.SizeBytes, &rec.Checksum,
			&rec.Destination, &rec.Status, &rec.ErrorMessage, &createdStr,
		); err != nil {
			return nil, err
		}
		if t, err := time.Parse(time.RFC3339, createdStr); err == nil {
			rec.CreatedAt = t
		}
		records = append(records, &rec)
	}
	if records == nil {
		records = []*BackupRecordModel{}
	}
	return records, nil
}
