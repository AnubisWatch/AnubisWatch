package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/AnubisWatch/anubiswatch/internal/backup"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

// errorLogger returns a logger that only outputs errors (for backup operations)
func errorLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		Level: slog.LevelError,
	}))
}

// backupCommand handles backup subcommands
func backupCommand() {
	if len(os.Args) < 3 || wantsHelp(os.Args[2:]) {
		fmt.Println("⚖️  Backup Management")
		fmt.Println("────────────────────────────────────────────")
		fmt.Println()
		fmt.Println("Usage: anubis backup <subcommand> [options]")
		fmt.Println()
		fmt.Println("Subcommands:")
		fmt.Println("  create              Create a new backup")
		fmt.Println("  list                List available backups")
		fmt.Println("  delete <file>       Delete a backup file")
		fmt.Println("  info <file>         Show backup information")
		fmt.Println()
		fmt.Println("create works while the server runs. restore needs the server stopped.")
		fmt.Println()
		fmt.Println("Options for create:")
		fmt.Println("  --compress          Compress the backup (default: true)")
		fmt.Println("  --no-compress       Do not compress the backup")
		fmt.Println("  --include-history   Include the last 7 days of judgments, uptime summaries,")
		fmt.Println("                      journey runs and alert events")
		fmt.Println("  --output <path>     File or directory to write it to")
		fmt.Println()
		fmt.Println("Examples:")
		fmt.Println("  anubis backup create")
		fmt.Println("  anubis backup list")
		fmt.Println("  anubis backup info anubis_backup_20260115_143022.json.gz")
		fmt.Println("  anubis backup delete anubis_backup_20260115_143022.json.gz")
		return
	}

	subcmd := os.Args[2]
	switch subcmd {
	case "create":
		backupCreate()
	case "list":
		backupList()
	case "delete":
		backupDelete()
	case "info":
		backupInfo()
	default:
		fmt.Fprintf(os.Stderr, "Unknown backup subcommand: %s\n", subcmd)
		fmt.Println("Run 'anubis backup' for usage information")
		os.Exit(1)
	}
}

func wantsHelp(args []string) bool {
	return slices.Contains(args, "--help") || slices.Contains(args, "-h") || (len(args) > 0 && args[0] == "help")
}

// exitUnknownOption stops at a misspelled option: ignored, it left out the
// history of a backup, or restored what was to be skipped.
func exitUnknownOption(command, option string) {
	fmt.Fprintf(os.Stderr, "Error: unknown option %q\nRun 'anubis %s --help' for the options.\n", option, command)
	os.Exit(1)
}

// exitStorageError explains why the data could not be opened.
func exitStorageError(action string, err error) {
	fmt.Fprintf(os.Stderr, "Error %s: %v\n", action, err)
	if errors.Is(err, os.ErrPermission) {
		fmt.Fprintln(os.Stderr, "Run this command with sudo.")
	}
	os.Exit(1)
}

// outputFile returns the file --output names: path itself, or name inside it
// when it is a directory or ends in a slash. A missing directory is created.
func outputFile(path, name string) (string, error) {
	info, err := os.Stat(path)
	if (err == nil && info.IsDir()) || os.IsPathSeparator(path[len(path)-1]) {
		path = filepath.Join(path, name)
	}
	return path, os.MkdirAll(filepath.Dir(path), 0o700)
}

// backupCreate creates a new backup
func backupCreate() {
	compress := true
	includeHistory := false
	outputPath := ""

	// Parse flags
	for i := 3; i < len(os.Args); i++ {
		switch os.Args[i] {
		case "--no-compress":
			compress = false
		case "--compress":
			compress = true
		case "--include-history":
			includeHistory = true
		case "--output", "-o":
			if i+1 >= len(os.Args) || os.Args[i+1] == "" {
				fmt.Fprintln(os.Stderr, "Error: --output needs a path")
				os.Exit(1)
			}
			i++
			outputPath = os.Args[i]
		case "--config", "-c": // read by loadLocalCLIConfig
			i++
		default:
			if !strings.HasPrefix(os.Args[i], "--config=") {
				exitUnknownOption("backup", os.Args[i])
			}
		}
	}

	fmt.Println("⚖️  Creating backup...")

	created, path, err := createBackup(compress, includeHistory)
	if err != nil {
		exitStorageError("creating backup", err)
	}

	// Move to custom path if specified
	if outputPath != "" {
		dest, err := outputFile(outputPath, filepath.Base(path))
		if err == nil {
			err = moveFile(path, dest)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error moving backup to output path: %v\nThe backup is kept at %s\n", err, path)
			os.Exit(1)
		}
		path = dest
	}

	fmt.Println("✓ Backup created successfully")
	fmt.Println()
	fmt.Printf("File:      %s\n", filepath.Base(path))
	fmt.Printf("Path:      %s\n", path)
	fmt.Printf("Size:      %s\n", formatBytes(getFileSize(path)))
	fmt.Printf("Version:   %s\n", created.Version)
	fmt.Printf("Created:   %s\n", created.CreatedAt.Format("2006-01-02 15:04:05"))
	fmt.Println()
	fmt.Println("Backup Contents:")
	fmt.Printf("  Workspaces:     %d\n", created.Metadata.Workspaces)
	fmt.Printf("  Souls:          %d\n", created.Metadata.Souls)
	fmt.Printf("  Alert Channels: %d\n", created.Metadata.AlertChannels)
	fmt.Printf("  Alert Rules:    %d\n", created.Metadata.AlertRules)
	fmt.Printf("  Status Pages:   %d\n", created.Metadata.StatusPages)
	fmt.Printf("  Journeys:       %d\n", created.Metadata.Journeys)
	if includeHistory {
		fmt.Println("  History:        last 7 days")
	} else {
		fmt.Println("  History:        not included (add --include-history)")
	}
}

// createBackup writes a backup to <data>/backups: directly when the server is
// stopped, through the server when it runs.
func createBackup(compress, includeHistory bool) (*backup.Backup, string, error) {
	store, err := openLocalStorage()
	if errors.Is(err, storage.ErrDataDirLocked) {
		return requestLiveBackup(getDataDir(), liveBackupRequest{Compress: compress, IncludeHistory: includeHistory})
	}
	if err != nil {
		return nil, "", fmt.Errorf("open storage: %w", err)
	}
	defer store.Close()
	mgr := backup.NewManager(store, getDataDir(), errorLogger())
	if runsClustered(clusterEnvFile) {
		mgr.UseClusterAccounts()
	}
	if err := mgr.Init(); err != nil {
		return nil, "", err
	}
	return mgr.Create(context.Background(), backupOptions(compress, includeHistory))
}

// runsClustered reports whether the installed server is a cluster node:
// `anubis cluster` writes that to envFile, other setups to the config file.
func runsClustered(envFile string) bool {
	if cfg := loadCLIConfig(); cfg != nil && cfg.Necropolis.Enabled {
		return true
	}
	lines, err := (&clusterSetup{envFile: envFile}).readEnv()
	return err == nil && slices.Contains(strings.Fields(envValue(lines, "ANUBIS_ARGS")), "--cluster")
}

// openLocalBackupManager validates the selected configuration even for
// commands that operate on backup files without opening the database.
func openLocalBackupManager() (*backup.Manager, error) {
	cfg, err := loadLocalCLIConfig()
	if err != nil {
		return nil, err
	}
	mgr := backup.NewManager(nil, dataDirForConfig(cfg), errorLogger())
	if err := mgr.Init(); err != nil {
		return nil, err
	}
	return mgr, nil
}

// backupList lists available backups
func backupList() {
	mgr, err := openLocalBackupManager()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error initializing backup manager: %v\n", err)
		os.Exit(1)
	}

	backups, err := mgr.List()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error listing backups: %v\n", err)
		os.Exit(1)
	}

	if len(backups) == 0 {
		fmt.Println("No backups found.")
		fmt.Println()
		fmt.Println("Create a backup with: anubis backup create")
		return
	}

	fmt.Println("⚖️  Available Backups")
	fmt.Println("────────────────────────────────────────────────────────────")
	fmt.Println()
	fmt.Printf("%-70s %-12s %-20s\n", "Filename", "Size", "Created")
	fmt.Println("────────────────────────────────────────────────────────────")

	for _, b := range backups {
		// The full name: backup info and delete need it.
		fmt.Printf("%-70s %-12s %-20s\n",
			b.Filename,
			formatBytes(b.Size),
			b.CreatedAt.Format("2006-01-02 15:04"))
	}

	fmt.Println()
	fmt.Printf("Total: %d backups\n", len(backups))
}

// backupDelete deletes a backup file
func backupDelete() {
	if len(os.Args) < 4 {
		fmt.Fprintf(os.Stderr, "Usage: anubis backup delete <filename>\n")
		os.Exit(1)
	}

	filename := os.Args[3]

	fmt.Printf("⚖️  Deleting backup: %s\n", filename)

	mgr, err := openLocalBackupManager()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error initializing backup manager: %v\n", err)
		os.Exit(1)
	}

	if err := mgr.Delete(filename); err != nil {
		fmt.Fprintf(os.Stderr, "Error deleting backup: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("✓ Backup deleted successfully")
}

// backupInfo shows backup information
func backupInfo() {
	if len(os.Args) < 4 {
		fmt.Fprintf(os.Stderr, "Usage: anubis backup info <filename>\n")
		os.Exit(1)
	}

	filename := os.Args[3]

	mgr, err := openLocalBackupManager()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error initializing backup manager: %v\n", err)
		os.Exit(1)
	}

	open := mgr.Get
	if filepath.Base(filename) != filename {
		open = mgr.Open // a path, such as one given to --output
	}
	b, err := open(filename)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error reading backup: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("⚖️  Backup Information")
	fmt.Println("────────────────────────────────────────────")
	fmt.Println()
	fmt.Printf("File:      %s\n", filename)
	fmt.Printf("Version:   %s\n", b.Version)
	fmt.Printf("Type:      %s\n", b.BackupType)
	fmt.Printf("Created:   %s\n", b.CreatedAt.Format("2006-01-02 15:04:05 UTC"))
	fmt.Printf("Checksum:  %.16s...\n", b.Checksum)
	fmt.Println()
	fmt.Println("Contents:")
	fmt.Printf("  Workspaces:     %d\n", b.Metadata.Workspaces)
	fmt.Printf("  Souls:          %d\n", b.Metadata.Souls)
	fmt.Printf("  Alert Channels: %d\n", b.Metadata.AlertChannels)
	fmt.Printf("  Alert Rules:    %d\n", b.Metadata.AlertRules)
	fmt.Printf("  Status Pages:   %d\n", b.Metadata.StatusPages)
	fmt.Printf("  Journeys:       %d\n", b.Metadata.Journeys)
	fmt.Printf("  User Accounts:  %d\n", b.Users())
	fmt.Printf("  Check Results:  %d\n", len(b.Data.Judgments))
	warnMissingPasswords(b)
}

// warnMissingPasswords tells which accounts an old archive cannot restore.
func warnMissingPasswords(b *backup.Backup) {
	if n := b.UsersWithoutPassword(); n > 0 {
		fmt.Println()
		fmt.Printf("⚠️  This backup was made before v0.5.7 and lacks the passwords and roles of %d\n", n)
		fmt.Println("   user account(s) besides the administrator. Members this server does not know")
		fmt.Println("   yet cannot sign in: remove them under Settings and add them again.")
	}
}

// restoreCommand handles restore operations
func restoreCommand() {
	if len(os.Args) < 3 || wantsHelp(os.Args[2:]) {
		fmt.Println("⚖️  Restore from Backup")
		fmt.Println("────────────────────────────────────────────")
		fmt.Println()
		fmt.Println("Usage: anubis restore <backup-file> [options]")
		fmt.Println()
		fmt.Println("Options:")
		fmt.Println("  --skip-souls        Do not restore souls")
		fmt.Println("  --skip-alerts       Do not restore alert channels/rules")
		fmt.Println("  --skip-status-pages Do not restore status pages")
		fmt.Println("  --skip-journeys     Do not restore journeys")
		fmt.Println("  --force             Continue on errors")
		fmt.Println("  --allow-unsigned    Restore an archive whose signature this node cannot")
		fmt.Println("                      verify (unsigned, or no backup key here)")
		fmt.Println()
		fmt.Println("Examples:")
		fmt.Println("  anubis restore anubis_backup_20260115_143022.json.gz")
		fmt.Println("  anubis restore backup.json --skip-alerts")
		fmt.Println()
		fmt.Println("⚠️  Warning: Restore will overwrite existing data!")
		return
	}

	backupFile := os.Args[2]

	skipSouls := false
	skipAlerts := false
	skipStatusPages := false
	skipJourneys := false
	force := false
	allowUnsigned := false

	// Parse flags
	for i := 3; i < len(os.Args); i++ {
		switch os.Args[i] {
		case "--skip-souls":
			skipSouls = true
		case "--skip-alerts":
			skipAlerts = true
		case "--skip-status-pages":
			skipStatusPages = true
		case "--skip-journeys":
			skipJourneys = true
		case "--force":
			force = true
		case "--allow-unsigned":
			allowUnsigned = true
		case "--config", "-c": // read by loadLocalCLIConfig
			i++
		default:
			if !strings.HasPrefix(os.Args[i], "--config=") {
				exitUnknownOption("restore", os.Args[i])
			}
		}
	}

	fmt.Println("⚖️  Restore from Backup")
	fmt.Println("────────────────────────────────────────────")
	fmt.Println()
	fmt.Printf("Backup file: %s\n", backupFile)
	fmt.Println()

	// A bare name, as anubis backup list prints it, is also looked up there.
	if _, err := os.Stat(backupFile); errors.Is(err, os.ErrNotExist) && filepath.Base(backupFile) == backupFile {
		if listed := filepath.Join(getDataDir(), "backups", backupFile); getFileSize(listed) > 0 {
			backupFile = listed
		}
	}

	// Verify backup file exists
	if _, err := os.Stat(backupFile); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			err = fmt.Errorf("backup file not found: %s", backupFile)
		}
		exitStorageError("opening the backup", err)
	}

	// Open storage first: nobody should confirm a restore that cannot start.
	store, err := openLocalStorage()
	if errors.Is(err, storage.ErrDataDirLocked) {
		fmt.Fprintln(os.Stderr, "Error: the server is running. Stop it, restore, and start it again:")
		fmt.Fprintln(os.Stderr, "  sudo systemctl stop anubis")
		fmt.Fprintf(os.Stderr, "  sudo anubis restore %s\n", strings.Join(os.Args[2:], " "))
		fmt.Fprintln(os.Stderr, "  sudo systemctl start anubis")
		os.Exit(1)
	}
	if err != nil {
		exitStorageError("opening storage", err)
	}
	defer store.Close()

	// Confirm with user
	if !force {
		fmt.Println("⚠️  Warning: records and user accounts in the backup replace the current ones")
		fmt.Println("   with the same IDs; everyone is signed out. Other existing records are kept.")
		fmt.Print("Continue? [y/N]: ")
		var response string
		// A scan failure (EOF, no input) leaves response empty, which
		// the confirmation check below already treats as "no".
		_, _ = fmt.Scanln(&response)
		if response != "y" && response != "Y" {
			fmt.Println("Restore cancelled.")
			_ = store.Close()
			os.Exit(1) // a script must not take this for a restore
		}
		fmt.Println()
	}

	// Create backup manager
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		Level: slog.LevelError,
	}))

	mgr := backup.NewManager(nil, getDataDir(), logger)

	opts := backup.RestoreOptions{
		IncludeWorkspaces:   true,
		IncludeSouls:        !skipSouls,
		IncludeAlerts:       !skipAlerts,
		IncludeStatusPages:  !skipStatusPages,
		IncludeJourneys:     !skipJourneys,
		IncludeSystemConfig: true,
		IncludeUsers:        true,
		ContinueOnError:     force,
		// --force only continues past record errors; trusting an
		// unverifiable archive is a separate, explicit choice.
		AllowUnauthenticated: allowUnsigned,
	}

	ctx := context.Background()

	fmt.Println("Restoring...")
	if err := mgr.Restore(ctx, store, backupFile, opts); err != nil {
		fmt.Fprintf(os.Stderr, "Error during restore: %v\n", err)
		os.Exit(1)
	}

	fmt.Println()
	fmt.Println("✓ Restore completed successfully")
	fmt.Println()
	fmt.Println("Now start the server: sudo systemctl start anubis")
	fmt.Println()
	fmt.Println("Members sign in with their passwords from the backup. The administrator does too,")
	fmt.Println("unless this server's config file has another password (auth.local.admin_password):")
	fmt.Println("then that one applies.")
	if restored, err := mgr.Open(backupFile); err == nil {
		warnMissingPasswords(restored)
	}
}
