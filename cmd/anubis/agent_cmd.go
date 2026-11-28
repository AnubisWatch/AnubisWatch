package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/agent"
)

// newAgentSampler builds the sampler `anubis agent` uses; tests replace it.
var newAgentSampler = func(version string) agent.Sampler { return agent.NewCollector(version) }

const agentUsage = `Usage: anubis agent [options]

Runs on a server you want to watch. Every interval it reads CPU, memory, swap,
load and disk usage and pushes one sample to AnubisWatch over HTTPS (outbound
only; nothing listens on this host and the server never sends it commands).
Create the soul as a heartbeat monitor with an "agent" block, copy its ping
token from the soul's heartbeat details, then:

  ANUBIS_AGENT_SERVER=https://anubis.example.com \
  ANUBIS_AGENT_TOKEN_FILE=/etc/anubis/agent.token anubis agent

Options:
  --server URL       AnubisWatch base URL (env ANUBIS_AGENT_SERVER)
  --token-file PATH  file holding the soul's ping token (env ANUBIS_AGENT_TOKEN_FILE)
                     The token can also be given as env ANUBIS_AGENT_TOKEN.
                     There is deliberately no --token flag: command lines are
                     visible to every user through ps.
  --interval DUR     time between samples, 5s to 5m (default 15s); set the
                     soul's weight to the same value
  --once             push one sample and exit (connectivity check)
  --print            print one sample as JSON and exit; pushes nothing, needs
                     no server or token
`

// agentCommand runs `anubis agent` and returns the process exit code.
func agentCommand(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("agent", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, agentUsage) }
	server := fs.String("server", getenv("ANUBIS_AGENT_SERVER"), "")
	tokenFile := fs.String("token-file", getenv("ANUBIS_AGENT_TOKEN_FILE"), "")
	interval := fs.Duration("interval", 15*time.Second, "")
	once := fs.Bool("once", false, "")
	printOnly := fs.Bool("print", false, "")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if !agent.Supported {
		fmt.Fprintln(stderr, "anubis agent: the host agent is supported on Linux only")
		return 1
	}

	sampler := newAgentSampler(Version)
	if *printOnly {
		sample, err := sampler.Sample()
		if err != nil {
			fmt.Fprintf(stderr, "anubis agent: %v\n", err)
			return 1
		}
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(sample)
		return 0
	}

	if *interval < agent.MinInterval || *interval > agent.MaxInterval {
		fmt.Fprintf(stderr, "anubis agent: --interval must be between %s and %s\n", agent.MinInterval, agent.MaxInterval)
		return 2
	}
	token, err := agentToken(*tokenFile, getenv("ANUBIS_AGENT_TOKEN"))
	if err != nil {
		fmt.Fprintf(stderr, "anubis agent: %v\n", err)
		return 2
	}
	if *server == "" {
		fmt.Fprintln(stderr, "anubis agent: --server (or ANUBIS_AGENT_SERVER) is required")
		return 2
	}
	endpoint, err := agent.PushURL(*server, token)
	if err != nil {
		fmt.Fprintf(stderr, "anubis agent: %v\n", err)
		return 2
	}
	client := &http.Client{Timeout: 10 * time.Second}

	if *once {
		sample, err := sampler.Sample()
		if err == nil {
			err = agent.Push(ctx, client, endpoint, sample)
		}
		if err != nil {
			fmt.Fprintf(stderr, "anubis agent: %v\n", err)
			return 1
		}
		fmt.Fprintln(stdout, "sample pushed")
		return 0
	}

	logger := log.New(stderr, "", log.LstdFlags|log.LUTC)
	logger.Printf("anubis agent %s pushing every %s", Version, *interval)
	agent.Run(ctx, agent.Options{
		Endpoint: endpoint,
		Interval: *interval,
		Client:   client,
		Sampler:  sampler,
		Logf:     func(f string, a ...any) { logger.Printf(f, a...) },
	})
	logger.Printf("anubis agent stopped")
	return 0
}

// agentToken reads the ping token from a file or the environment.
func agentToken(file, env string) (string, error) {
	if file != "" {
		b, err := os.ReadFile(file)
		if err != nil {
			return "", fmt.Errorf("read token file: %w", err)
		}
		return strings.TrimSpace(string(b)), nil
	}
	if env = strings.TrimSpace(env); env != "" {
		return env, nil
	}
	return "", fmt.Errorf("a token is required: --token-file PATH, ANUBIS_AGENT_TOKEN_FILE or ANUBIS_AGENT_TOKEN")
}

func runAgentMain() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(agentCommand(ctx, os.Args[2:], os.Getenv, os.Stdout, os.Stderr))
}
