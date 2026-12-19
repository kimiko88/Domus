// Package backup provides Domus database and configuration backup/restore.
//
// Plain backup:     .tar.gz      (domus.db, domus.toml, master.key,
//
//	backup_manifest.json)
//
// Encrypted backup: .tar.gz.enc  (tar.gz encrypted AES-256-GCM/Argon2id,
//
//	see internal/infrastructure/config)
//
// Restore is crash-safe (C12/SEC-17): the archive is fully validated
// (allowlisted regular files only, size/count limits, manifest SHA-256
// per file, SQLite integrity_check, master.key format) in a staging
// directory on the destination filesystem before anything is touched.
// The commit phase renames each staged file over its target (atomic per
// file) under a fsynced journal; if the process dies mid-commit, the
// next Restore/RecoverInterruptedRestore rolls back to the pre-restore
// copies. A multi-file rename cannot be one atomic operation, so the
// journal+rollback is what makes the set crash-safe.
package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/domus-hub/domus/internal/infrastructure/config"
	"modernc.org/sqlite"
)

// Archive member names. Restore accepts exactly these regular files.
const (
	memberDB       = "domus.db"
	memberConfig   = "domus.toml"
	memberMaster   = "master.key"
	memberManifest = "backup_manifest.json"
)

var allowedMembers = map[string]bool{
	memberDB: true, memberConfig: true, memberMaster: true, memberManifest: true,
}

// Restore limits (SEC-17 zip-bomb / hostile archive defence).
const (
	maxArchiveMembers  = 8
	maxMemberBytes     = 4 << 30 // 4 GiB per file
	maxTotalBytes      = 6 << 30 // 6 GiB total uncompressed
	maxManifestBytes   = 1 << 20
	journalName        = ".domus-restore-journal.json"
	stagingPrefix      = ".domus-restore-staging-"
	rollbackPrefix     = ".domus-restore-rollback-"
	manifestVersion    = "2"
	legacyManifestVers = "1"
)

// CreateOptions configures a backup creation run.
type CreateOptions struct {
	// DBPath is the path to the SQLite database file.
	DBPath string
	// ConfigPath is the path to the TOML configuration file (may be empty).
	ConfigPath string
	// MasterKeyPath is the envelope master key. Empty means the sibling
	// "master.key" of DBPath, included when it exists. Without the key a
	// restored hub cannot decrypt DB secrets (C12), so callers that know
	// a key must exist set RequireMasterKey.
	MasterKeyPath string
	// RequireMasterKey fails creation when no master key is found.
	RequireMasterKey bool
	// AllowPlaintextMasterKey permits embedding master.key in an
	// unencrypted archive. Refused by default: a plain archive holding
	// the key defeats envelope encryption for anyone who copies it.
	AllowPlaintextMasterKey bool
	// OutputDir is the directory where the archive will be written.
	OutputDir string
	// Passphrase, if non-empty, enables AES-256-GCM/Argon2id encryption
	// (minimum config.MinPassphraseLength characters).
	Passphrase string
}

// RestoreOptions configures a restore run.
type RestoreOptions struct {
	ArchivePath string
	OutputDir   string
	Passphrase  string
	// SelectiveFiles optionally filters which files are committed
	// (e.g. ["domus.db"]). The whole archive is still validated.
	SelectiveFiles []string
}

// CreateResult holds information about the created backup.
type CreateResult struct {
	FilePath          string
	SizeBytes         int64
	Encrypted         bool
	IncludesMasterKey bool
	CreatedAt         time.Time
}

type manifestFile struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type manifest struct {
	Version   string    `json:"version"`
	CreatedAt time.Time `json:"created_at"`
	Encrypted bool      `json:"encrypted"`
	// Files is the v1 name list, kept for readers of old manifests.
	Files []string `json:"files"`
	// Entries carries per-file size+SHA-256 (v2). Absent in v1 archives.
	Entries           []manifestFile `json:"entries,omitempty"`
	IncludesMasterKey bool           `json:"includes_master_key,omitempty"`
}

// Service provides backup and restore operations.
type Service struct{}

// NewService constructs a backup Service.
func NewService() *Service { return &Service{} }

// Create produces a backup archive in OutputDir, written atomically
// (temp file + fsync + rename).
func (s *Service) Create(opts CreateOptions) (CreateResult, error) {
	if opts.DBPath == "" {
		return CreateResult{}, fmt.Errorf("backup: DBPath is required")
	}
	if opts.OutputDir == "" {
		return CreateResult{}, fmt.Errorf("backup: OutputDir is required")
	}
	if opts.Passphrase != "" {
		if err := config.ValidatePassphrase(opts.Passphrase); err != nil {
			return CreateResult{}, fmt.Errorf("backup: %w", err)
		}
	}
	masterKeyPath := opts.MasterKeyPath
	if masterKeyPath == "" {
		masterKeyPath = filepath.Join(filepath.Dir(opts.DBPath), memberMaster)
	}
	masterKeyExists := false
	if info, err := os.Lstat(masterKeyPath); err == nil {
		if !info.Mode().IsRegular() {
			return CreateResult{}, fmt.Errorf("backup: master key %s is not a regular file", masterKeyPath)
		}
		masterKeyExists = true
	} else if opts.RequireMasterKey {
		return CreateResult{}, fmt.Errorf("backup: master key required but not found at %s", masterKeyPath)
	}
	if masterKeyExists && opts.Passphrase == "" && !opts.AllowPlaintextMasterKey {
		return CreateResult{}, fmt.Errorf("backup: refusing to embed master.key in a plain (unencrypted) archive; set a passphrase or AllowPlaintextMasterKey")
	}
	if err := os.MkdirAll(opts.OutputDir, 0o700); err != nil {
		return CreateResult{}, fmt.Errorf("backup: failed to create output directory: %w", err)
	}
	now := time.Now().UTC()
	tarBytes, includesMaster, err := buildTarGz(opts, masterKeyPath, masterKeyExists, now)
	if err != nil {
		return CreateResult{}, err
	}
	encrypted := opts.Passphrase != ""
	outBytes := tarBytes
	if encrypted {
		outBytes, err = config.Encrypt(tarBytes, opts.Passphrase)
		if err != nil {
			return CreateResult{}, fmt.Errorf("backup: encryption failed: %w", err)
		}
	}
	ext := "tar.gz"
	if encrypted {
		ext = "tar.gz.enc"
	}
	filename := fmt.Sprintf("domus-backup-%s.%s", now.Format("20060102-150405.000000000"), ext)
	outPath := filepath.Join(opts.OutputDir, filename)
	if err := writeFileAtomic(outPath, outBytes, 0o600); err != nil {
		return CreateResult{}, fmt.Errorf("backup: failed to write archive: %w", err)
	}
	info, err := os.Stat(outPath)
	if err != nil {
		return CreateResult{}, fmt.Errorf("backup: failed to stat output file: %w", err)
	}
	return CreateResult{FilePath: outPath, SizeBytes: info.Size(), Encrypted: encrypted, IncludesMasterKey: includesMaster, CreatedAt: now}, nil
}

// Restore validates the archive in staging, then commits it under a
// journal with rollback copies (see package doc). Existing WAL/SHM side
// files of a replaced database are removed so stale pages cannot be
// replayed over the restored DB. The hub must be stopped during restore.
func (s *Service) Restore(opts RestoreOptions) error {
	if opts.ArchivePath == "" {
		return fmt.Errorf("restore: ArchivePath is required")
	}
	if opts.OutputDir == "" {
		return fmt.Errorf("restore: OutputDir is required")
	}
	if err := os.MkdirAll(opts.OutputDir, 0o750); err != nil {
		return fmt.Errorf("restore: failed to create output dir: %w", err)
	}
	if err := RecoverInterruptedRestore(opts.OutputDir); err != nil {
		return err
	}
	staged, err := s.stageArchive(opts.ArchivePath, opts.Passphrase, opts.OutputDir)
	if err != nil {
		return err
	}
	defer os.RemoveAll(staged.dir)
	commit := staged.commitList(opts.SelectiveFiles)
	if len(commit) == 0 {
		return fmt.Errorf("restore: no selected files present in archive")
	}
	return commitStaged(opts.OutputDir, staged.dir, commit)
}

// VerifyResult reports the integrity check outcome of a backup archive.
type VerifyResult struct {
	Valid             bool      `json:"valid"`
	Encrypted         bool      `json:"encrypted"`
	Files             []string  `json:"files"`
	IncludesMasterKey bool      `json:"includes_master_key"`
	CreatedAt         time.Time `json:"created_at"`
	SizeBytes         int64     `json:"size_bytes"`
	Error             string    `json:"error,omitempty"`
}

// VerifyArchive fully validates an archive (decryption, member allowlist
// and limits, manifest hashes, SQLite integrity, master.key format) in a
// temporary staging directory without touching any live files.
func (s *Service) VerifyArchive(archivePath, passphrase string) (VerifyResult, error) {
	fi, err := os.Stat(archivePath)
	if err != nil {
		return VerifyResult{Valid: false, Error: err.Error()}, fmt.Errorf("verify: archive not found: %w", err)
	}
	tmpDir, err := os.MkdirTemp("", "domus-verify-*")
	if err != nil {
		return VerifyResult{Valid: false, Error: err.Error()}, err
	}
	defer os.RemoveAll(tmpDir)
	staged, err := s.stageArchive(archivePath, passphrase, tmpDir)
	if err != nil {
		return VerifyResult{Valid: false, Encrypted: strings.HasSuffix(archivePath, ".enc"), Error: err.Error(), SizeBytes: fi.Size()}, err
	}
	defer os.RemoveAll(staged.dir)
	files := make([]string, 0, len(staged.members))
	for name := range staged.members {
		files = append(files, name)
	}
	sort.Strings(files)
	return VerifyResult{
		Valid: true, Encrypted: staged.encrypted, Files: files,
		IncludesMasterKey: staged.members[memberMaster],
		CreatedAt:         staged.manifest.CreatedAt, SizeBytes: fi.Size(),
	}, nil
}

// TestRestoreIntegrity validates the archive and runs SQLite
// integrity_check on the staged database (part of staging validation).
func (s *Service) TestRestoreIntegrity(ctx context.Context, archivePath, passphrase string) error {
	_ = ctx
	tmpDir, err := os.MkdirTemp("", "domus_restore_check_*")
	if err != nil {
		return fmt.Errorf("test_restore: cannot create temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)
	if err := s.Restore(RestoreOptions{ArchivePath: archivePath, OutputDir: tmpDir, Passphrase: passphrase, SelectiveFiles: []string{memberDB}}); err != nil {
		return fmt.Errorf("test_restore: %w", err)
	}
	return checkSQLiteIntegrity(filepath.Join(tmpDir, memberDB))
}

// ─── staging / validation ─────────────────────────────────────────────────────

type stagedArchive struct {
	dir       string
	encrypted bool
	manifest  manifest
	members   map[string]bool
}

func (st *stagedArchive) commitList(selective []string) []string {
	// Commit order: config and key first, database last, so a crash
	// observed by a restarting hub never pairs a new DB with an old key
	// without the journal rollback also applying.
	order := []string{memberConfig, memberMaster, memberDB}
	var out []string
	for _, name := range order {
		if !st.members[name] {
			continue
		}
		if len(selective) > 0 {
			matched := false
			for _, f := range selective {
				if f == name {
					matched = true
				}
			}
			if !matched {
				continue
			}
		}
		out = append(out, name)
	}
	return out
}

func (s *Service) stageArchive(archivePath, passphrase, parentDir string) (*stagedArchive, error) {
	raw, err := os.ReadFile(archivePath)
	if err != nil {
		return nil, fmt.Errorf("restore: failed to read archive: %w", err)
	}
	encrypted := strings.HasSuffix(archivePath, ".enc")
	tarBytes := raw
	if encrypted {
		if passphrase == "" {
			return nil, fmt.Errorf("restore: passphrase is required for encrypted archives")
		}
		tarBytes, err = config.Decrypt(raw, passphrase)
		if err != nil {
			return nil, fmt.Errorf("restore: decryption failed: %w", err)
		}
	}
	dir, err := os.MkdirTemp(parentDir, stagingPrefix)
	if err != nil {
		return nil, fmt.Errorf("restore: create staging dir: %w", err)
	}
	st := &stagedArchive{dir: dir, encrypted: encrypted, members: map[string]bool{}}
	fail := func(err error) (*stagedArchive, error) {
		os.RemoveAll(dir)
		return nil, err
	}
	gz, err := gzip.NewReader(bytes.NewReader(tarBytes))
	if err != nil {
		return fail(fmt.Errorf("restore: invalid gzip data: %w", err))
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	hashes := map[string]manifestFile{}
	var total int64
	var manifestBytes []byte
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fail(fmt.Errorf("restore: tar read error: %w", err))
		}
		if len(st.members) >= maxArchiveMembers {
			return fail(fmt.Errorf("restore: archive has too many members"))
		}
		name := hdr.Name
		if !allowedMembers[name] {
			return fail(fmt.Errorf("restore: unexpected member %q in archive", name))
		}
		if st.members[name] {
			return fail(fmt.Errorf("restore: duplicate member %q in archive", name))
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != 0 {
			return fail(fmt.Errorf("restore: member %q is not a regular file", name))
		}
		if hdr.Size < 0 || hdr.Size > maxMemberBytes {
			return fail(fmt.Errorf("restore: member %q exceeds size limit", name))
		}
		total += hdr.Size
		if total > maxTotalBytes {
			return fail(fmt.Errorf("restore: archive exceeds total size limit"))
		}
		st.members[name] = true
		out, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return fail(fmt.Errorf("restore: stage %s: %w", name, err))
		}
		h := sha256.New()
		written, copyErr := io.Copy(io.MultiWriter(out, h), io.LimitReader(tr, hdr.Size+1))
		syncErr := out.Sync()
		closeErr := out.Close()
		if copyErr != nil || syncErr != nil || closeErr != nil {
			return fail(fmt.Errorf("restore: stage %s: %v %v %v", name, copyErr, syncErr, closeErr))
		}
		if written != hdr.Size {
			return fail(fmt.Errorf("restore: member %q truncated", name))
		}
		hashes[name] = manifestFile{Name: name, Size: written, SHA256: hex.EncodeToString(h.Sum(nil))}
		if name == memberManifest {
			if hdr.Size > maxManifestBytes {
				return fail(fmt.Errorf("restore: manifest too large"))
			}
			manifestBytes, err = os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				return fail(err)
			}
		}
	}
	if !st.members[memberManifest] {
		return fail(fmt.Errorf("restore: missing %s", memberManifest))
	}
	if !st.members[memberDB] {
		return fail(fmt.Errorf("restore: archive contains no %s", memberDB))
	}
	var m manifest
	if err := json.Unmarshal(manifestBytes, &m); err != nil {
		return fail(fmt.Errorf("restore: invalid manifest: %w", err))
	}
	st.manifest = m
	if m.Version != manifestVersion && m.Version != legacyManifestVers {
		return fail(fmt.Errorf("restore: unsupported manifest version %q", m.Version))
	}
	if m.Version == manifestVersion {
		seen := map[string]bool{}
		for _, e := range m.Entries {
			actual, ok := hashes[e.Name]
			if !ok || e.Name == memberManifest {
				return fail(fmt.Errorf("restore: manifest lists %q which is not a data member", e.Name))
			}
			if actual.Size != e.Size || actual.SHA256 != e.SHA256 {
				return fail(fmt.Errorf("restore: integrity check failed for %q (size/hash mismatch)", e.Name))
			}
			seen[e.Name] = true
		}
		for name := range st.members {
			if name != memberManifest && !seen[name] {
				return fail(fmt.Errorf("restore: member %q not covered by manifest hashes", name))
			}
		}
		if m.IncludesMasterKey != st.members[memberMaster] {
			return fail(fmt.Errorf("restore: manifest master.key flag does not match archive contents"))
		}
	}
	if st.members[memberMaster] {
		keyBytes, err := os.ReadFile(filepath.Join(dir, memberMaster))
		if err != nil {
			return fail(err)
		}
		if !validMasterKeyFormat(keyBytes) {
			return fail(fmt.Errorf("restore: %s in archive is malformed", memberMaster))
		}
	}
	if err := checkSQLiteIntegrity(filepath.Join(dir, memberDB)); err != nil {
		return fail(fmt.Errorf("restore: staged database failed verification: %w", err))
	}
	return st, nil
}

// validMasterKeyFormat mirrors envelope.LoadOrCreateMasterKey acceptance:
// 32 raw bytes, 64 hex chars, or base64 for 32 bytes (trimmed).
func validMasterKeyFormat(b []byte) bool {
	trimmed := bytes.TrimSpace(b)
	if len(b) == 32 {
		return true
	}
	if len(trimmed) == 64 {
		if _, err := hex.DecodeString(string(trimmed)); err == nil {
			return true
		}
	}
	// base64 (std or raw) decoding to 32 bytes
	if decoded, err := decodeBase64(string(trimmed)); err == nil && len(decoded) == 32 {
		return true
	}
	return false
}

func checkSQLiteIntegrity(dbPath string) error {
	dsn := sqliteFileURI(dbPath) + "?mode=ro&_query_only=1"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	var result string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check;").Scan(&result); err != nil {
		return fmt.Errorf("integrity_check query failed: %w", err)
	}
	if result != "ok" {
		return fmt.Errorf("SQLite database corruption detected: %s", result)
	}
	return nil
}

// ─── journal commit / recovery ────────────────────────────────────────────────

type restoreJournal struct {
	StartedAt   time.Time `json:"started_at"`
	RollbackDir string    `json:"rollback_dir"`
	Files       []string  `json:"files"`
	// Existed records which targets existed before the commit, so
	// rollback can delete files the restore created.
	Existed map[string]bool `json:"existed"`
}

func commitStaged(destDir, stagingDir string, files []string) error {
	rollbackDir, err := os.MkdirTemp(destDir, rollbackPrefix)
	if err != nil {
		return fmt.Errorf("restore: create rollback dir: %w", err)
	}
	journal := restoreJournal{StartedAt: time.Now().UTC(), RollbackDir: filepath.Base(rollbackDir), Files: files, Existed: map[string]bool{}}
	for _, name := range files {
		target := filepath.Join(destDir, name)
		if info, err := os.Lstat(target); err == nil {
			if !info.Mode().IsRegular() {
				os.RemoveAll(rollbackDir)
				return fmt.Errorf("restore: target %s exists and is not a regular file (refusing to follow symlink/special file)", target)
			}
			journal.Existed[name] = true
			if err := copyFileSync(target, filepath.Join(rollbackDir, name), 0o600); err != nil {
				os.RemoveAll(rollbackDir)
				return fmt.Errorf("restore: snapshot current %s for rollback: %w", name, err)
			}
		}
	}
	journalBytes, _ := json.Marshal(journal)
	if err := writeFileAtomic(filepath.Join(destDir, journalName), journalBytes, 0o600); err != nil {
		os.RemoveAll(rollbackDir)
		return fmt.Errorf("restore: write journal: %w", err)
	}
	rollback := func(cause error) error {
		if rbErr := applyRollback(destDir, journal); rbErr != nil {
			return fmt.Errorf("restore: %w (rollback also failed: %v; journal kept for recovery)", cause, rbErr)
		}
		return cause
	}
	for _, name := range files {
		if err := os.Rename(filepath.Join(stagingDir, name), filepath.Join(destDir, name)); err != nil {
			return rollback(fmt.Errorf("restore: commit %s: %w", name, err))
		}
		if err := syncDir(destDir); err != nil {
			return rollback(fmt.Errorf("restore: sync destination dir: %w", err))
		}
	}
	// Remove stale WAL/SHM so old pages cannot replay over the new DB.
	for _, suffix := range []string{"-wal", "-shm"} {
		_ = os.Remove(filepath.Join(destDir, memberDB+suffix))
	}
	if err := os.Remove(filepath.Join(destDir, journalName)); err != nil {
		return fmt.Errorf("restore: remove journal: %w", err)
	}
	_ = syncDir(destDir)
	os.RemoveAll(rollbackDir)
	return nil
}

func applyRollback(destDir string, journal restoreJournal) error {
	rollbackDir := filepath.Join(destDir, journal.RollbackDir)
	for _, name := range journal.Files {
		target := filepath.Join(destDir, name)
		if journal.Existed[name] {
			tmp := target + ".rollback-tmp"
			if err := copyFileSync(filepath.Join(rollbackDir, name), tmp, 0o600); err != nil {
				return err
			}
			if err := os.Rename(tmp, target); err != nil {
				return err
			}
		} else {
			_ = os.Remove(target)
		}
	}
	_ = os.Remove(filepath.Join(destDir, journalName))
	_ = syncDir(destDir)
	os.RemoveAll(rollbackDir)
	return nil
}

// RecoverInterruptedRestore rolls back a restore that died mid-commit.
// It is a no-op when no journal exists. Callers: Restore itself and hub
// startup (before opening the database).
func RecoverInterruptedRestore(destDir string) error {
	raw, err := os.ReadFile(filepath.Join(destDir, journalName))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("restore recovery: read journal: %w", err)
	}
	var journal restoreJournal
	if err := json.Unmarshal(raw, &journal); err != nil {
		return fmt.Errorf("restore recovery: corrupt journal %s: %w", journalName, err)
	}
	if filepath.Base(journal.RollbackDir) != journal.RollbackDir || !strings.HasPrefix(journal.RollbackDir, rollbackPrefix) {
		return fmt.Errorf("restore recovery: journal rollback dir %q is invalid", journal.RollbackDir)
	}
	for _, name := range journal.Files {
		if !allowedMembers[name] || name == memberManifest {
			return fmt.Errorf("restore recovery: journal lists invalid file %q", name)
		}
	}
	if err := applyRollback(destDir, journal); err != nil {
		return fmt.Errorf("restore recovery: rollback failed: %w", err)
	}
	return nil
}

// ─── archive creation helpers ─────────────────────────────────────────────────

func buildTarGz(opts CreateOptions, masterKeyPath string, masterKeyExists bool, now time.Time) ([]byte, bool, error) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	var entries []manifestFile
	add := func(name string, data []byte) error {
		hdr := &tar.Header{Name: name, Mode: 0o600, Size: int64(len(data)), ModTime: now}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if _, err := tw.Write(data); err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		entries = append(entries, manifestFile{Name: name, Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:])})
		return nil
	}
	// SQLite online snapshot (WAL-consistent) into a temp file, then add.
	snapshotPath, cleanup, err := sqliteSnapshot(opts.DBPath)
	if err != nil {
		return nil, false, fmt.Errorf("backup: failed to add db snapshot: %w", err)
	}
	defer cleanup()
	dbBytes, err := os.ReadFile(snapshotPath)
	if err != nil {
		return nil, false, err
	}
	if err := add(memberDB, dbBytes); err != nil {
		return nil, false, err
	}
	if opts.ConfigPath != "" {
		if data, err := os.ReadFile(opts.ConfigPath); err == nil {
			if err := add(memberConfig, data); err != nil {
				return nil, false, err
			}
		}
	}
	includesMaster := false
	if masterKeyExists {
		data, err := os.ReadFile(masterKeyPath)
		if err != nil {
			return nil, false, fmt.Errorf("backup: read master key: %w", err)
		}
		if !validMasterKeyFormat(data) {
			return nil, false, fmt.Errorf("backup: master key at %s is malformed; refusing to archive it", masterKeyPath)
		}
		if err := add(memberMaster, data); err != nil {
			return nil, false, err
		}
		includesMaster = true
	}
	names := make([]string, 0, len(entries)+1)
	for _, e := range entries {
		names = append(names, e.Name)
	}
	m := manifest{Version: manifestVersion, CreatedAt: now, Encrypted: opts.Passphrase != "", Files: append(names, memberManifest), Entries: entries, IncludesMasterKey: includesMaster}
	mBytes, _ := json.MarshalIndent(m, "", "  ")
	mBytes = append(mBytes, '\n')
	hdr := &tar.Header{Name: memberManifest, Mode: 0o600, Size: int64(len(mBytes)), ModTime: now}
	if err := tw.WriteHeader(hdr); err != nil {
		return nil, false, err
	}
	if _, err := tw.Write(mBytes); err != nil {
		return nil, false, err
	}
	if err := tw.Close(); err != nil {
		return nil, false, err
	}
	if err := gz.Close(); err != nil {
		return nil, false, err
	}
	return buf.Bytes(), includesMaster, nil
}

// sqliteFileURI returns an absolute, URL-escaped file URI suitable for modernc.org/sqlite.
func sqliteFileURI(path string) string {
	absPath, err := filepath.Abs(path)
	if err == nil {
		path = absPath
	}
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
}

// sqliteSnapshot uses SQLite's online backup API to create a consistent
// snapshot, including transactions that have not yet been checkpointed
// from WAL. Caller must invoke cleanup.
func sqliteSnapshot(sourcePath string) (string, func(), error) {
	info, err := os.Stat(sourcePath)
	if err != nil {
		return "", nil, fmt.Errorf("stat source database: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", nil, fmt.Errorf("source database is not a regular file")
	}

	tmpDir, err := os.MkdirTemp("", "domus-backup-snapshot-*")
	if err != nil {
		return "", nil, fmt.Errorf("create snapshot directory: %w", err)
	}
	cleanup := func() { os.RemoveAll(tmpDir) }
	snapshotPath := filepath.Join(tmpDir, "domus.db")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	sourceDB, err := sql.Open("sqlite", sqliteFileURI(sourcePath)+"?_busy_timeout=5000")
	if err != nil {
		return "", nil, fmt.Errorf("open source database: %w", err)
	}
	defer sourceDB.Close()
	sourceDB.SetMaxOpenConns(1)
	if err := sourceDB.PingContext(ctx); err != nil {
		return "", nil, fmt.Errorf("connect to source database: %w", err)
	}

	sourceConn, err := sourceDB.Conn(ctx)
	if err != nil {
		return "", nil, fmt.Errorf("acquire source database connection: %w", err)
	}
	defer sourceConn.Close()

	// Keep the entire backup lifecycle inside Conn.Raw: modernc's Backup
	// object uses the pinned driver connection and must not outlive this callback.
	err = sourceConn.Raw(func(driverConn any) error {
		backupper, ok := driverConn.(interface {
			NewBackup(dstURI string) (*sqlite.Backup, error)
		})
		if !ok {
			return fmt.Errorf("SQLite driver does not expose the online backup API")
		}
		onlineBackup, err := backupper.NewBackup(sqliteFileURI(snapshotPath))
		if err != nil {
			return fmt.Errorf("start SQLite online backup: %w", err)
		}

		finished := false
		defer func() {
			if !finished {
				_ = onlineBackup.Finish()
			}
		}()
		for {
			select {
			case <-ctx.Done():
				return fmt.Errorf("copy SQLite pages: %w", ctx.Err())
			default:
			}
			more, stepErr := onlineBackup.Step(256)
			if stepErr != nil {
				return fmt.Errorf("copy SQLite pages: %w", stepErr)
			}
			if !more {
				break
			}
		}
		if err := onlineBackup.Finish(); err != nil {
			finished = true
			return fmt.Errorf("finish SQLite online backup: %w", err)
		}
		finished = true
		return nil
	})
	if err != nil {
		return "", cleanup, err
	}

	return snapshotPath, cleanup, nil
}

func decodeBase64(s string) ([]byte, error) {
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil {
			return b, nil
		}
	}
	return nil, fmt.Errorf("invalid base64")
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".domus-atomic-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(perm); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	return syncDir(dir)
}

func copyFileSync(src, dst string, perm os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
