// Package main provides the command-line administration tool for Domus.
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/domus-hub/domus/internal/application/backup"
)

var (
	// Version is populated at build time via -ldflags.
	Version = "1.0.0-dev"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	switch os.Args[1] {
	case "version":
		fmt.Printf("domus-cli version %s\n", Version)

	case "backup":
		runBackup(os.Args[2:])

	case "restore":
		runRestore(os.Args[2:])

	case "help":
		printUsage()

	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n", os.Args[1])
		printUsage()
		os.Exit(1)
	}
}

// ─── backup ───────────────────────────────────────────────────────────────────

func runBackup(args []string) {
	fs := flag.NewFlagSet("backup", flag.ExitOnError)
	dbPath := fs.String("db", "./data/domus.db", "Path to the SQLite database file")
	cfgPath := fs.String("config", "./domus.toml", "Path to the TOML configuration file")
	outDir := fs.String("out", ".", "Directory where the backup archive will be written")
	passphrase := fs.String("passphrase", "", "DEPRECATED: visible in ps/history; prefer DOMUS_BACKUP_PASSPHRASE or -passphrase-file")
	passphraseFile := fs.String("passphrase-file", "", "File containing the encryption passphrase")
	masterKey := fs.String("master-key", "", "Path to master.key (default: sibling of -db)")
	allowPlainKey := fs.Bool("allow-plain-master-key", false, "Allow embedding master.key in an unencrypted archive (dangerous)")
	_ = fs.Parse(args)
	pass, err := resolvePassphrase(*passphrase, *passphraseFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "backup failed: %v\n", err)
		os.Exit(1)
	}

	svc := backup.NewService()
	result, err := svc.Create(backup.CreateOptions{
		DBPath:                  *dbPath,
		ConfigPath:              *cfgPath,
		MasterKeyPath:           *masterKey,
		AllowPlaintextMasterKey: *allowPlainKey,
		OutputDir:               *outDir,
		Passphrase:              pass,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "backup failed: %v\n", err)
		os.Exit(1)
	}

	encStatus := "plain"
	if result.Encrypted {
		encStatus = "encrypted (AES-256-GCM)"
	}
	fmt.Printf("Backup created successfully\n")
	fmt.Printf("  File:      %s\n", result.FilePath)
	fmt.Printf("  Size:      %d bytes\n", result.SizeBytes)
	fmt.Printf("  Encrypted: %s\n", encStatus)
	fmt.Printf("  Timestamp: %s\n", result.CreatedAt.Format("2006-01-02 15:04:05 UTC"))
}

// ─── restore ──────────────────────────────────────────────────────────────────

func runRestore(args []string) {
	fs := flag.NewFlagSet("restore", flag.ExitOnError)
	archivePath := fs.String("archive", "", "Path to the backup archive (.tar.gz or .tar.gz.enc)")
	outDir := fs.String("out", ".", "Directory where the restored files will be written")
	passphrase := fs.String("passphrase", "", "DEPRECATED: visible in ps/history; prefer DOMUS_BACKUP_PASSPHRASE or -passphrase-file")
	passphraseFile := fs.String("passphrase-file", "", "File containing the decryption passphrase")
	_ = fs.Parse(args)
	pass, err := resolvePassphrase(*passphrase, *passphraseFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "restore failed: %v\n", err)
		os.Exit(1)
	}

	if *archivePath == "" {
		fmt.Fprintln(os.Stderr, "restore: -archive flag is required")
		fs.Usage()
		os.Exit(1)
	}

	svc := backup.NewService()
	err = svc.Restore(backup.RestoreOptions{
		ArchivePath: *archivePath,
		OutputDir:   *outDir,
		Passphrase:  pass,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "restore failed: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("Restore completed successfully\n")
	fmt.Printf("  Archive:   %s\n", *archivePath)
	fmt.Printf("  Output:    %s\n", *outDir)
}

// ─── help ─────────────────────────────────────────────────────────────────────

func printUsage() {
	fmt.Println(`Domus Administration CLI

Usage:
  domus-cli <command> [arguments]

Available Commands:
  version     Display Domus CLI version
  backup      Create a backup archive of the database and configuration
  restore     Restore Domus state from a backup archive
  help        Show this help message

backup flags:
  -db         Path to the SQLite database file   (default: ./data/domus.db)
  -config     Path to the TOML config file       (default: ./domus.toml)
  -out        Output directory                   (default: .)
  -passphrase-file File with encryption passphrase (or DOMUS_BACKUP_PASSPHRASE env)
  -master-key Path to master.key (default: sibling of -db)

restore flags:
  -archive    Path to the archive file           (required)
  -out        Output directory                   (default: .)
  -passphrase-file File with decryption passphrase (or DOMUS_BACKUP_PASSPHRASE env)

Examples:
  # Plain backup
  domus-cli backup -db /var/lib/domus/domus.db -out /backups

  # Encrypted backup
  DOMUS_BACKUP_PASSPHRASE=... domus-cli backup -db /var/lib/domus/domus.db -out /backups

  # Restore plain
  domus-cli restore -archive /backups/domus-backup-20260101-120000.tar.gz -out /var/lib/domus

  # Restore encrypted
  DOMUS_BACKUP_PASSPHRASE=... domus-cli restore -archive /backups/domus-backup-20260101-120000.tar.gz.enc -out /var/lib/domus`)
	flag.PrintDefaults()
}

// resolvePassphrase prefers -passphrase-file, then the
// DOMUS_BACKUP_PASSPHRASE environment variable. The legacy -passphrase
// flag is honoured but warned about: argv is world-readable via ps.
func resolvePassphrase(flagValue, file string) (string, error) {
	if file != "" {
		data, err := os.ReadFile(file)
		if err != nil {
			return "", fmt.Errorf("read passphrase file: %w", err)
		}
		return strings.TrimRight(string(data), "\r\n"), nil
	}
	if v := os.Getenv("DOMUS_BACKUP_PASSPHRASE"); v != "" {
		return v, nil
	}
	if flagValue != "" {
		fmt.Fprintln(os.Stderr, "warning: -passphrase is visible in the process list and shell history; use DOMUS_BACKUP_PASSPHRASE or -passphrase-file")
		return flagValue, nil
	}
	return "", nil
}
