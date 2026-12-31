package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
	"gopkg.in/yaml.v3"
)

func quickWatch() {
	if len(os.Args) < 3 {
		fmt.Fprintf(os.Stderr, "Usage: anubis watch <target> [--name <name>] [--interval <duration>] [--type <http|tcp|icmp|dns|smtp|grpc|websocket|tls|heartbeat>] [--retries <0-5>] [--retry-interval <duration>]\n")
		os.Exit(1)
	}

	target := os.Args[2]
	name := target
	interval := 60 * time.Second
	checkType := ""
	retries := 0
	var retryInterval time.Duration

	// Parse flags
	for i := 3; i < len(os.Args); i++ {
		switch os.Args[i] {
		case "--name", "--interval", "-i", "--type", "-t", "--retries", "--retry-interval", "--config", "-c":
			if i+1 == len(os.Args) {
				exitError(fmt.Errorf("%s needs a value", os.Args[i]))
			}
		}
		switch os.Args[i] {
		case "--name":
			if i+1 < len(os.Args) {
				name = os.Args[i+1]
				i++
			}
		case "--interval", "-i":
			if i+1 < len(os.Args) {
				d, err := time.ParseDuration(os.Args[i+1])
				if err != nil {
					fmt.Fprintf(os.Stderr, "Error: invalid interval: %v\n", err)
					os.Exit(1)
				}
				interval = d
				i++
			}
		case "--type", "-t":
			if i+1 < len(os.Args) {
				checkType = os.Args[i+1]
				i++
			}
		case "--retries":
			if i+1 < len(os.Args) {
				n, err := strconv.Atoi(os.Args[i+1])
				if err != nil {
					fmt.Fprintf(os.Stderr, "Error: invalid retries: %v\n", err)
					os.Exit(1)
				}
				retries = n
				i++
			}
		case "--retry-interval":
			if i+1 < len(os.Args) {
				d, err := time.ParseDuration(os.Args[i+1])
				if err != nil {
					fmt.Fprintf(os.Stderr, "Error: invalid retry interval: %v\n", err)
					os.Exit(1)
				}
				retryInterval = d
				i++
			}
		case "--config", "-c": // read by loadLocalCLIConfig
			i++
		default:
			if !strings.HasPrefix(os.Args[i], "--config=") {
				exitUnknownOption("watch", os.Args[i])
			}
		}
	}

	checkType, target = watchTarget(checkType, target)

	fmt.Printf("⚖️  Adding soul: %s (%s, %s)\n", name, checkType, target)

	// Determine soul type
	var soulType core.CheckType
	switch checkType {
	case "tcp":
		soulType = core.CheckTCP
	case "icmp":
		soulType = core.CheckICMP
	case "dns":
		soulType = core.CheckDNS
	case "smtp":
		soulType = core.CheckSMTP
	case "grpc":
		soulType = core.CheckGRPC
	case "websocket":
		soulType = core.CheckWebSocket
	case "tls":
		soulType = core.CheckTLS
	case "heartbeat":
		// A push monitor: <target> is only its name; the job pings us.
		soulType = core.CheckHeartbeat
	case "http":
		soulType = core.CheckHTTP
	default:
		exitError(fmt.Errorf("unknown --type %q; run 'anubis watch' for the list", checkType))
	}

	soul := &core.Soul{
		ID:            core.GenerateID(),
		Name:          name,
		Type:          soulType,
		Target:        target,
		Weight:        core.Duration{Duration: interval},
		Timeout:       core.Duration{Duration: 10 * time.Second},
		Retries:       retries,
		RetryInterval: core.Duration{Duration: retryInterval},
		Enabled:       true,
		WorkspaceID:   "default",
		Tags:          []string{"cli-added"},
		CreatedAt:     time.Now(),
		UpdatedAt:     time.Now(),
	}
	switch soulType {
	case core.CheckHTTP:
		soul.HTTP = &core.HTTPConfig{Method: "GET", ValidStatus: []int{200}, FollowRedirects: true}
	case core.CheckTCP:
		soul.TCP = &core.TCPConfig{}
	case core.CheckICMP:
		soul.ICMP = &core.ICMPConfig{Count: 3, Interval: core.Duration{Duration: 200 * time.Millisecond}}
	case core.CheckDNS:
		soul.DNS = &core.DNSConfig{RecordType: "A"}
	case core.CheckSMTP:
		soul.SMTP = &core.SMTPConfig{}
	case core.CheckGRPC:
		soul.GRPC = &core.GRPCConfig{}
	case core.CheckWebSocket:
		soul.WebSocket = &core.WebSocketConfig{}
	case core.CheckTLS:
		soul.TLS = &core.TLSConfig{ExpiryWarnDays: 30, ExpiryCriticalDays: 7, MinProtocol: "TLS1.2"}
	case core.CheckHeartbeat:
		soul.Target = ""
		_ = soul.EnsureHeartbeatToken()
	}
	// Use the same Soul schema for the API and direct storage.
	apiURL := getAPIURL()
	token := getAPIToken()
	var apiErr error
	if token != "" {
		reqBody, _ := json.Marshal(soul)
		resp, err := httpPost(apiURL+"/api/v1/souls", "application/json", reqBody, token)
		if err == nil && resp.StatusCode == http.StatusCreated {
			resp.Body.Close()
			fmt.Println("✓ Soul added successfully via API")
			if soulType == core.CheckHeartbeat {
				fmt.Println("  Its ping URL is shown on the soul's page in the dashboard")
				fmt.Println("  (or GET /api/v1/souls/<id>/heartbeat).")
			}
			return
		}
		if err != nil {
			apiErr = err
		} else {
			apiErr = apiError(resp)
			resp.Body.Close()
			// The server refused this monitor; storing it locally would not help.
			if resp.StatusCode >= 400 && resp.StatusCode < 500 {
				exitError(apiErr)
			}
		}
	}

	// Fall back to direct storage access
	store, err := openLocalStorage()
	if err != nil {
		if apiErr != nil {
			err = apiErr
		}
		exitError(err)
	}
	defer store.Close()

	// A stopped server cannot refuse a monitor that will never run.
	if err := soul.Validate(); err != nil {
		_ = store.Close()
		exitError(err)
	}

	ctx := context.Background()

	if err := store.SaveSoul(ctx, soul); err != nil {
		fmt.Fprintf(os.Stderr, "Error saving soul: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("✓ Soul added successfully (ID: %s)\n", soul.ID)
	if soulType == core.CheckHeartbeat {
		fmt.Printf("  Ping URL: %s/api/v1/heartbeat/%s\n", apiURL, soul.Heartbeat.Token)
	}
	fmt.Println("\nNote: The new soul will be picked up on next server restart,")
	fmt.Println("      or immediately if the server is running with hot-reload.")
}

// soulsCommand handles souls management subcommands
func soulsCommand() {
	if len(os.Args) < 3 {
		fmt.Println("⚖️  Souls Management")
		fmt.Println("────────────────────────────────────────────")
		fmt.Println()
		fmt.Println("Usage: anubis souls <subcommand> [options]")
		fmt.Println()
		fmt.Println("Subcommands:")
		fmt.Println("  list         Show all souls with their status")
		fmt.Println("  export       Export all souls to JSON or YAML")
		fmt.Println("  import       Import souls from JSON or YAML file")
		fmt.Println("  add <file>   Add souls from a YAML/JSON file (merge)")
		fmt.Println("  remove <name|id>  Remove a soul by name or ID")
		fmt.Println()
		fmt.Println("Options for export:")
		fmt.Println("  --format json|yaml   Output format (default: json)")
		fmt.Println("  --output <file>      Write to file instead of stdout")
		fmt.Println()
		fmt.Println("Options for import:")
		fmt.Println("  --replace            Replace existing souls (default: merge)")
		fmt.Println()
		fmt.Println("Examples:")
		fmt.Println("  anubis souls export > souls.json")
		fmt.Println("  anubis souls export --format yaml --output souls.yaml")
		fmt.Println("  anubis souls import souls.json")
		fmt.Println("  anubis souls import --replace souls.yaml")
		fmt.Println("  anubis souls add monitors.yaml")
		fmt.Println("  anubis souls remove my-api")
		fmt.Println("  anubis souls remove soul_abc123")
		return
	}

	subcmd := os.Args[2]

	switch subcmd {
	case "list":
		showJudgments()
		return
	case "add", "remove", "export", "import":
	default:
		fmt.Fprintf(os.Stderr, "Unknown souls subcommand: %s\n", subcmd)
		fmt.Println("Run 'anubis souls' for usage information")
		os.Exit(1)
	}
	if err := checkSoulsOptions(subcmd, os.Args[3:]); err != nil {
		exitError(err)
	}

	store, err := openLocalStorage()
	if errors.Is(err, storage.ErrDataDirLocked) {
		// The running server owns the data.
		if err := liveSoulsCommand(subcmd, os.Args[3:]); err != nil {
			exitError(err)
		}
		return
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error opening storage: %v\n", err)
		os.Exit(1)
	}
	defer store.Close()

	err = storedSoulsCommand(context.Background(), store, subcmd, os.Args[3:])
	if errors.Is(err, errNoSouls) {
		fmt.Println("No souls found in input file")
		return
	}
	if err != nil {
		_ = store.Close()
		exitError(err)
	}
}

// checkSoulsOptions refuses options the subcommand does not know. A misspelled
// --replace merged instead, and a misspelled --output wrote no file.
func checkSoulsOptions(subcmd string, args []string) error {
	takesValue := map[string]bool{"--config": true, "-c": true} // read by loadLocalCLIConfig
	switch subcmd {
	case "export":
		for _, name := range []string{"--format", "-f", "--output", "-o"} {
			takesValue[name] = true
		}
	case "import":
		takesValue["--replace"] = false
	}
	for i := 0; i < len(args); i++ {
		if !strings.HasPrefix(args[i], "-") || strings.HasPrefix(args[i], "--config=") {
			continue
		}
		value, known := takesValue[args[i]]
		if !known {
			return fmt.Errorf("unknown option %q; run 'anubis souls' for the options", args[i])
		}
		if value {
			if i++; i == len(args) {
				return fmt.Errorf("%s needs a value", args[i-1])
			}
		}
	}
	return nil
}

func writeSoulsExport(souls []*core.Soul) {
	format := "json"
	outputPath := ""

	for i := 3; i < len(os.Args); i++ {
		switch os.Args[i] {
		case "--format", "-f":
			if i+1 < len(os.Args) {
				format = os.Args[i+1]
				i++
			}
		case "--output", "-o":
			if i+1 < len(os.Args) {
				outputPath = os.Args[i+1]
				i++
			}
		}
	}

	if format != "json" && format != "yaml" {
		fmt.Fprintf(os.Stderr, "Error: unsupported format %q (use json or yaml)\n", format)
		os.Exit(1)
	}

	var output []byte
	var err error
	if format == "yaml" {
		output, err = yaml.Marshal(souls)
	} else {
		output, err = json.MarshalIndent(souls, "", "  ")
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error marshaling souls: %v\n", err)
		os.Exit(1)
	}

	if outputPath != "" {
		if err := os.WriteFile(outputPath, output, 0o600); err != nil {
			fmt.Fprintf(os.Stderr, "Error writing file: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("✓ Exported %d souls to %s\n", len(souls), outputPath)
	} else {
		fmt.Println(string(output))
	}
}
