package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"
	// Embed the IANA time zone database: minimal container images may have
	// no /usr/share/zoneinfo, and settings validate zone names against it.
	_ "time/tzdata"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/memory"
)

var (
	Version   = "dev"
	Commit    = "unknown"
	BuildDate = "unknown"
)

func main() {
	if _, err := parseConfigPathFromArgs(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	// Parse CLI commands
	if len(os.Args) > 1 {
		if usage, ok := commandUsage[os.Args[1]]; ok && len(os.Args) > 2 && wantsHelp(os.Args[2:]) {
			if usage != "" {
				fmt.Println("Usage: anubis " + usage)
				return
			}
			os.Args = os.Args[:2] // without arguments the command prints its usage
		}
		switch os.Args[1] {
		case "serve":
			serve()
		case "init":
			initConfig()
		case "watch":
			quickWatch()
		case "judge", "check":
			judgeCommand()
		case "summon":
			summonNode()
		case "banish":
			banishNode()
		case "necropolis", "cluster-status":
			showCluster()
		case "version":
			showVersion()
		case "health":
			selfHealth()
		case "agent":
			runAgentMain()
		case "verdict":
			verdictCommand()
		case "backup":
			backupCommand()
		case "restore":
			restoreCommand()
		case "cluster":
			clusterCommand()
		case "upgrade":
			upgradeCommand()
		case "status":
			statusCommand()
		case "export":
			exportCommand()
		case "report", "reports":
			reportCommand()
		case "logs":
			logsCommand()
		case "config":
			configCommand()
		case "souls", "soul":
			soulsCommand()
		case "login":
			loginCommand()
		case "logout":
			logoutCommand()
		case "admin":
			adminCommand()
		case "apikey", "apikeys":
			apikeyCommand()
		case "help", "-h", "--help":
			printUsage()
		default:
			fmt.Fprintf(os.Stderr, "Unknown command: %s\n", os.Args[1])
			printUsage()
			os.Exit(1)
		}
		return
	}
	printUsage()
}

// commandUsage answers --help for commands that would otherwise take it for an
// argument and run. An empty text means the bare command prints its usage.
var commandUsage = map[string]string{
	"serve": `serve [options]

Starts the server. Options override the config file:
  --config, -c <file>        Config file
  --single                   Standalone, whatever the config says
  --cluster                  Cluster node
  --bootstrap                First node of a cluster
  --join <host:port>         Join through this member (repeatable)
  --node-name <name>         Node name
  --region <region>          Region
  --bind <host:port>         Cluster listen address
  --advertise-addr <host:port>  Address other nodes reach this one at
  --insecure-skip-verify     Allow monitors to skip TLS verification

Host, port and data directory come from the config file or ANUBIS_HOST,
ANUBIS_PORT and ANUBIS_DATA_DIR.`,
	"watch":          "watch <target> [--name <name>] [--interval <duration>] [--type <type>]\n\nAdds a monitor.",
	"summon":         "summon <address> [--name <node-id>] [--region <region>]\n\nAdds a node to the cluster.",
	"banish":         "banish <node-id>\n\nRemoves a node from the cluster.",
	"logout":         "logout\n\nEnds the session saved by anubis login.",
	"status":         "status\n\nShows the version, the data directory and the monitors' state.",
	"logs":           "logs [-n <lines>] [--follow]\n\nShows the end of the server's log file (default: 50 lines).",
	"health":         "health\n\nExits 0 when the server answers and its data directory is accessible.",
	"necropolis":     "necropolis\n\nShows the cluster's nodes.",
	"cluster-status": "necropolis\n\nShows the cluster's nodes.",
	"version":        "version [--json]",
	"config":         "",
	"export":         "",
	"souls":          "",
	"soul":           "",
	"verdict":        "",
}

func printUsage() {
	fmt.Print(`⚖️  AnubisWatch — The Judgment Never Sleeps

Usage: anubis <command> [options]

Commands:
  serve           Start AnubisWatch server
  init            Initialize new AnubisWatch instance
  watch <target>  Quick-add a monitor
  judge           Show all current verdicts (status table)
  judge <name>    Force-check a specific soul
  judge --all     Force-check all souls now
  check <name>    Alias for judge <name>
  cluster         Set up a cluster node (init, join, token)
  summon <addr>   Add node to cluster
  banish <id>     Remove node from cluster
  necropolis      Show cluster status
  cluster-status  Alias for necropolis
  version         Show version information
  health          Self health check
  agent           Push this host's CPU/memory/disk to AnubisWatch (Linux)
  backup          Create or manage backups
  restore         Restore from backup
  status          Show detailed system status
  upgrade         Install a newer release, with backup and automatic rollback
  export          Export souls/config, or a soul's judgments (export judgments)
  report sla      SLA report: availability, downtime, MTTR, error budget
  logs            View recent logs
  config          Configuration management
  souls           Souls management
  soul            Alias for souls
  login           Sign in and save a session token for client commands
  logout          End the saved session
  admin           Operator maintenance (admin reset-password)
  apikey          Manage API keys for automation (list, create, revoke)
  help            Show this help

Subcommands:
  verdict test <channel>    Send test notification to channel
  verdict history           Show recent alert history
  verdict ack <id>          Acknowledge an incident

Use "anubis <command> --help" for more information about a command.

Environment Variables:
  ANUBIS_CONFIG              Config file path (default: ./anubis.json)
  ANUBIS_HOST                Server bind host (client commands: server to contact)
  ANUBIS_PORT                Server bind port (client commands default to the config file's port)
  ANUBIS_API_TOKEN           API key (anb_...) or session token for client commands
                            (default: token saved by anubis login)
  ANUBIS_TOKEN_FILE          Where anubis login stores the token (default: next to the user config)
  ANUBIS_DATA_DIR            Data directory path
  ANUBIS_ENCRYPTION_KEY      Encryption key for storage
  ANUBIS_STORAGE_ENGINE      Storage engine when the config names none: feather or sqlite
  ANUBIS_ADVERTISE_ADDR      Address other cluster nodes reach this one at (host:port)
  ANUBIS_CLUSTER_SECRET      Cluster HMAC secret; same as necropolis.cluster_secret in the
                            config file. Required for multi-node, ignored in --single
  ANUBIS_ADMIN_PASSWORD      Initial admin password; same as auth.local.admin_password in
                            the config file. Used only on first run, when no admin exists
                            yet; ignored after that (see anubis admin reset-password)
  ANUBIS_LOG_LEVEL           Log level (debug, info, warn, error)
  ANUBIS_ALLOW_INSECURE_TLS  Allow per-soul InsecureSkipVerify (default: 0, MITM vector if 1)
  ANUBIS_SSRF_ALLOW_PRIVATE  Allow probes/alerts to reach private and loopback addresses (default: 0)

Security flags:
  --insecure-skip-verify   Master switch — enables per-soul InsecureSkipVerify
                            on TLS checks. Defaults to off. Use only in dev/test.
`)
}

func showVersion() {
	// `version --json` is the machine-readable form used to confirm which build
	// is actually running (a container, a release artifact). It used to be
	// documented but not implemented — the flag was accepted and ignored, so
	// anything parsing it got the banner text instead.
	for _, arg := range os.Args[2:] {
		if arg == "--json" || arg == "-json" {
			out, err := json.MarshalIndent(map[string]string{
				"version":    Version,
				"commit":     Commit,
				"build_date": BuildDate,
				"go_version": runtime.Version(),
				"platform":   fmt.Sprintf("%s/%s", runtime.GOOS, runtime.GOARCH),
			}, "", "  ")
			if err != nil {
				fmt.Fprintf(os.Stderr, "failed to encode version: %v\n", err)
				os.Exit(1)
			}
			fmt.Println(string(out))
			return
		}
	}
	fmt.Printf(`⚖️  AnubisWatch — The Judgment Never Sleeps
Version:    %s
Commit:     %s
Build Date: %s
Go Version: %s
`, Version, Commit, BuildDate, getGoVersion())
}

func getGoVersion() string {
	return fmt.Sprintf("%s %s/%s", runtime.Version(), runtime.GOOS, runtime.GOARCH)
}

// initConfig handles the 'init' command with full flag support
func initConfig() {
	// Parse flags
	interactive := false
	configLocation := "local" // local, user, system
	configPath := ""

	for i := 1; i < len(os.Args); i++ {
		switch os.Args[i] {
		case "--interactive", "-i":
			interactive = true
		case "--location", "-l":
			if i+1 < len(os.Args) {
				configLocation = os.Args[i+1]
				i++
			}
			if configLocation != "local" && configLocation != "user" && configLocation != "system" {
				fmt.Fprintf(os.Stderr, "Error: unknown location %q (want local, user or system)\n", configLocation)
				os.Exit(1)
			}
		case "--output", "-o":
			if i+1 < len(os.Args) {
				configPath = os.Args[i+1]
				i++
			}
		case "--help", "-h":
			printInitHelp()
			return
		default:
			if i > 1 { // os.Args[1] is the command
				exitUnknownOption("init", os.Args[i])
			}
		}
	}

	// Determine config path if not explicitly set
	if configPath == "" {
		switch configLocation {
		case "user":
			configPath = getUserConfigPath()
		case "system":
			configPath = getSystemConfigPath()
		default: // local
			configPath = "./anubis.json"
		}
	}

	// Check if exists
	if _, err := os.Stat(configPath); err == nil {
		fmt.Fprintf(os.Stderr, "⚠️  Config already exists: %s\n", configPath)
		fmt.Println("   Use --output to specify a different location")
		fmt.Println("   Or delete the existing file first")
		os.Exit(1)
	}

	// Ensure directory exists
	if err := ensureConfigDir(configPath); err != nil {
		fmt.Fprintf(os.Stderr, "❌ Cannot create config directory: %v\n", err)
		os.Exit(1)
	}

	if interactive {
		initInteractiveWithPath(configPath)
	} else {
		initSimpleWithPath(configPath)
	}
}

func printInitHelp() {
	fmt.Println("Usage: anubis init [OPTIONS]")
	fmt.Println()
	fmt.Println("Initialize a new AnubisWatch instance")
	fmt.Println()
	fmt.Println("Options:")
	fmt.Println("  --interactive, -i     Interactive configuration wizard")
	fmt.Println("  --location, -l        Config location: local, user, system (default: local)")
	fmt.Println("  --output, -o          Specific config file path")
	fmt.Println("  --help, -h            Show this help")
	fmt.Println()
	fmt.Println("Examples:")
	fmt.Println("  anubis init                          # Quick local setup")
	fmt.Println("  anubis init --interactive            # Full wizard")
	fmt.Println("  anubis init -l user                  # User-wide config")
	fmt.Println("  anubis init -o /etc/anubis/prod.json # Specific path")
	fmt.Println()
	fmt.Println("Config locations:")
	fmt.Printf("  local:  ./anubis.json\n")
	fmt.Printf("  user:   %s\n", getUserConfigPath())
	fmt.Printf("  system: %s\n", getSystemConfigPath())
	fmt.Println()
	fmt.Println("Multiple instances:")
	fmt.Println("  anubis init -o ./anubis-prod.json    # Production instance")
	fmt.Println("  anubis init -o ./anubis-staging.json # Staging instance")
	fmt.Println("  ANUBIS_CONFIG=./anubis-prod.json anubis serve")
}

func serve() {
	serveOpts := parseServeOptions(os.Args)

	// Determine config path
	configPath := serveOpts.ConfigPath
	if configPath == "" {
		configPath = findConfig()
	}
	// Defaults are for a server that was given no config file. One that was
	// named but is missing would start an empty instance on another port.
	if serveOpts.ConfigPath != "" || os.Getenv("ANUBIS_CONFIG") != "" {
		if _, err := os.Stat(configPath); err != nil {
			fmt.Fprintf(os.Stderr, "Error: cannot read config %s: %v\nCreate one with: anubis init --output %s\n", configPath, err, configPath)
			os.Exit(1)
		}
	}

	// The logging section shapes the logger, so read it before anything is
	// logged. A config that fails to load is reported by
	// BuildServerDependencies below; until then log JSON to stdout.
	var logCfg *core.Config
	if info, err := os.Stat(configPath); err == nil && !info.IsDir() {
		logCfg, _ = core.LoadConfig(configPath)
	}
	logger, logCloser, err := newServerLogger(logCfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	defer logCloser.Close()

	instanceName := getInstanceName(configPath)

	logger.Info("⚖️  AnubisWatch — The Judgment Never Sleeps",
		"version", Version,
		"commit", Commit,
		"instance", instanceName,
		"config", configPath,
	)

	if len(serveOpts.Unknown) > 0 {
		logger.Warn("unknown options are ignored; see anubis serve --help", "options", serveOpts.Unknown)
	}

	memory.ApplyLimit(logger)

	// Use the refactored server initialization
	opts := ServerOptions{
		ConfigPath:         configPath,
		Logger:             logger,
		SingleNode:         serveOpts.SingleNode,
		Cluster:            serveOpts.Cluster,
		ClusterSet:         serveOpts.ClusterSet,
		Bootstrap:          serveOpts.Bootstrap,
		BootstrapSet:       serveOpts.BootstrapSet,
		JoinAddrs:          serveOpts.JoinAddrs,
		NodeName:           serveOpts.NodeName,
		Region:             serveOpts.Region,
		BindAddr:           serveOpts.BindAddr,
		AdvertiseAddr:      serveOpts.AdvertiseAddr,
		InsecureSkipVerify: serveOpts.InsecureSkipVerify,
	}

	if serveOpts.InsecureSkipVerify {
		logger.Warn("InsecureSkipVerify enabled — TLS verification is disabled for any check that requests it. THIS IS A MITM VECTOR IN PRODUCTION.",
			"event", "k7_insecure_skip_verify_enabled",
			"source", "cli",
			"flag", "--insecure-skip-verify",
		)
	}

	deps, err := BuildServerDependencies(opts)
	if err != nil {
		logger.Error("failed to build server dependencies", "err", err)
		os.Exit(1)
	}

	server := NewServer(deps)

	// Start server
	ctx := context.Background()
	if err := server.Start(ctx); err != nil {
		logger.Error("failed to start server", "err", err)
		os.Exit(1)
	}

	go watchMemory(ctx, logger, deps, time.Minute, memory.Usage)
	go watchDisk(ctx, logger, deps, 15*time.Second, func() { memory.ReadDisk(deps.Config.Storage.Path) }, memory.Usage)

	// Wait for shutdown signal
	server.WaitForShutdown()

	// Graceful shutdown
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := server.Stop(shutdownCtx); err != nil {
		logger.Error("error during shutdown", "err", err)
	}

	// If shutdown was triggered by a critical component failing to start
	// (e.g. the REST listener could not bind), exit non-zero so supervisors
	// and orchestrators treat it as a crash rather than a successful run.
	if err := server.StartupError(); err != nil {
		logger.Error("server exited due to component failure", "err", err)
		os.Exit(1)
	}
}

type serveOptions struct {
	ConfigPath    string
	SingleNode    bool
	Cluster       bool
	ClusterSet    bool
	Bootstrap     bool
	BootstrapSet  bool
	JoinAddrs     []string
	NodeName      string
	Region        string
	BindAddr      string
	AdvertiseAddr string

	// InsecureSkipVerify is the K7 master switch. When true, the probe
	// engine honours per-soul InsecureSkipVerify=true on TLS checks
	// (HTTP/SMTP/IMAP/gRPC/WebSocket). When false (the default), the
	// engine forces every check to do full TLS verification, logging
	// a warning for any soul that asked for insecure mode.
	// Overridable via ANUBIS_ALLOW_INSECURE_TLS=1.
	InsecureSkipVerify bool

	// Unknown holds arguments no option has, or options without their value.
	Unknown []string
}

func parseServeOptions(args []string) serveOptions {
	opts := serveOptions{ConfigPath: configPathFromArgs(args)}
	insecureSkipVerifySet := false
	for i := 1; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--single":
			opts.SingleNode = true
		case arg == "--cluster":
			opts.Cluster = true
			opts.ClusterSet = true
		case strings.HasPrefix(arg, "--cluster="):
			opts.Cluster = parseBoolFlagValue(strings.TrimPrefix(arg, "--cluster="))
			opts.ClusterSet = true
		case arg == "--bootstrap":
			opts.Cluster = true
			opts.ClusterSet = true
			opts.Bootstrap = true
			opts.BootstrapSet = true
		case strings.HasPrefix(arg, "--bootstrap="):
			opts.Bootstrap = parseBoolFlagValue(strings.TrimPrefix(arg, "--bootstrap="))
			opts.BootstrapSet = true
			if opts.Bootstrap {
				opts.Cluster = true
				opts.ClusterSet = true
			}
		case arg == "--join" && i+1 < len(args):
			opts.Cluster = true
			opts.ClusterSet = true
			opts.JoinAddrs = append(opts.JoinAddrs, args[i+1])
			i++
		case strings.HasPrefix(arg, "--join="):
			opts.Cluster = true
			opts.ClusterSet = true
			opts.JoinAddrs = append(opts.JoinAddrs, strings.TrimPrefix(arg, "--join="))
		case (arg == "--node-name" || arg == "--node-id") && i+1 < len(args):
			opts.NodeName = args[i+1]
			i++
		case strings.HasPrefix(arg, "--node-name="):
			opts.NodeName = strings.TrimPrefix(arg, "--node-name=")
		case strings.HasPrefix(arg, "--node-id="):
			opts.NodeName = strings.TrimPrefix(arg, "--node-id=")
		case arg == "--region" && i+1 < len(args):
			opts.Region = args[i+1]
			i++
		case strings.HasPrefix(arg, "--region="):
			opts.Region = strings.TrimPrefix(arg, "--region=")
		case (arg == "--bind" || arg == "--bind-addr") && i+1 < len(args):
			opts.BindAddr = args[i+1]
			i++
		case strings.HasPrefix(arg, "--bind="):
			opts.BindAddr = strings.TrimPrefix(arg, "--bind=")
		case strings.HasPrefix(arg, "--bind-addr="):
			opts.BindAddr = strings.TrimPrefix(arg, "--bind-addr=")
		case arg == "--advertise-addr" && i+1 < len(args):
			opts.AdvertiseAddr = args[i+1]
			i++
		case strings.HasPrefix(arg, "--advertise-addr="):
			opts.AdvertiseAddr = strings.TrimPrefix(arg, "--advertise-addr=")

		// K7: master TLS-verification toggle. Also honour
		// ANUBIS_ALLOW_INSECURE_TLS as a fallback for container envs
		// where the CLI is generated from an image entrypoint.
		case arg == "--insecure-skip-verify":
			opts.InsecureSkipVerify = true
			insecureSkipVerifySet = true
		case strings.HasPrefix(arg, "--insecure-skip-verify="):
			opts.InsecureSkipVerify = parseBoolFlagValue(strings.TrimPrefix(arg, "--insecure-skip-verify="))
			insecureSkipVerifySet = true

		case arg == "--config" || arg == "-c": // read by configPathFromArgs
			i++
		case strings.HasPrefix(arg, "--config="), i == 1 && arg == "serve":
		default:
			opts.Unknown = append(opts.Unknown, arg)
		}
	}

	// Env var fallback. Only applies when the CLI flag was not set,
	// so explicit --insecure-skip-verify=false still wins.
	if !insecureSkipVerifySet {
		if v := os.Getenv("ANUBIS_ALLOW_INSECURE_TLS"); v != "" {
			opts.InsecureSkipVerify = parseBoolFlagValue(v)
		}
	}

	return opts
}

func parseBoolFlagValue(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
