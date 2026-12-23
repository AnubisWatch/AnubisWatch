package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/backup"
)

const (
	clusterEnvFile      = "/etc/anubis/anubis.env" // read by the installed unit
	clusterPort         = "7946"
	joinTokenPrefix     = "anubis-join-"
	clusterReadyTimeout = 90 * time.Second
)

// joinToken is what a new node needs to know. It holds the cluster secret.
type joinToken struct {
	Address string `json:"a"`
	Secret  string `json:"s"`
}

func (t joinToken) String() string {
	// #nosec G117 -- the token exists to carry the secret to another node.
	raw, _ := json.Marshal(t) // two strings always encode
	return joinTokenPrefix + base64.RawURLEncoding.EncodeToString(raw)
}

func parseJoinToken(s string) (joinToken, error) {
	var t joinToken
	encoded, ok := strings.CutPrefix(strings.TrimSpace(s), joinTokenPrefix)
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if !ok || err != nil || json.Unmarshal(raw, &t) != nil ||
		!dialableHostPort(t.Address) || strings.ContainsAny(t.Address, " \t\r\n") || !validClusterSecret(t.Secret) {
		return joinToken{}, errors.New("this is not a complete join token; print one with: sudo anubis cluster token")
	}
	return t, nil
}

// validClusterSecret accepts secrets that need no quoting in an EnvironmentFile.
func validClusterSecret(s string) bool {
	if len(s) < 16 {
		return false
	}
	return strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_.") == ""
}

type clusterSetup struct {
	envFile      string
	systemctl    func(args ...string) (string, error)
	ready        func() bool
	reachable    func(addr string) error
	backup       func() (*backup.Backup, string, error)
	readyTimeout time.Duration
	in           io.Reader
	out          io.Writer
}

type clusterSetupOptions struct {
	Token     string
	Advertise string
	Name      string
	Region    string
	Yes       bool
}

func clusterCommand() {
	if err := runClusterCommand(os.Args[2:]); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func printClusterHelp(out io.Writer) {
	fmt.Fprint(out, `Usage: sudo anubis cluster <command> [options]

Turns the service installed by install.sh into a cluster node. Use three nodes
that reach each other on TCP 7946. Clustering is still experimental.

Commands:
  init            Make this server the first node and print the join token.
                  Its monitors and accounts become the cluster's.
  join <token>    Add this server to the cluster ("-" reads the token from
                  standard input). Its own monitors and accounts are replaced
                  by the cluster's; they are backed up first.
  token           Print this cluster's join token again

Options for init and join:
  --advertise-addr <host[:port]>  Address the other nodes reach this one at
                                  (default: detected)
  --name <name>                   Node name (default: from the host name)
  --region <region>               Region of this node
  --yes                           Do not ask before replacing monitors

The join token contains the cluster secret: treat it like a password.
See also: anubis necropolis, anubis banish
`)
}

func runClusterCommand(args []string) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		printClusterHelp(os.Stdout)
		return nil
	}
	opts, err := parseClusterOptions(args[1:])
	if err != nil {
		return err
	}
	c := &clusterSetup{
		envFile:      clusterEnvFile,
		systemctl:    newUpgrader().systemctl,
		ready:        func() bool { return localServerAnswers("/ready") },
		reachable:    dialTCP,
		backup:       func() (*backup.Backup, string, error) { return createBackup(true, false) },
		readyTimeout: clusterReadyTimeout,
		in:           os.Stdin,
		out:          os.Stdout,
	}
	switch args[0] {
	case "init":
		return c.init(opts)
	case "join":
		return c.join(opts)
	case "token":
		return c.token()
	}
	return fmt.Errorf("unknown command %q; see anubis cluster --help", args[0])
}

func parseClusterOptions(args []string) (opts clusterSetupOptions, err error) {
	values := map[string]*string{"--advertise-addr": &opts.Advertise, "--name": &opts.Name, "--region": &opts.Region}
	for i := 0; i < len(args); i++ {
		if args[i] == "--yes" || args[i] == "-y" {
			opts.Yes = true
			continue
		}
		name, value, inline := strings.Cut(args[i], "=")
		target, ok := values[name]
		if !ok {
			if opts.Token != "" || (strings.HasPrefix(args[i], "-") && args[i] != "-") {
				return opts, fmt.Errorf("unknown option %q; see anubis cluster --help", args[i])
			}
			opts.Token = args[i]
			continue
		}
		if !inline {
			if i+1 >= len(args) {
				return opts, fmt.Errorf("%s needs a value", name)
			}
			i++
			value = args[i]
		}
		// The values end up in ANUBIS_ARGS, which systemd splits at spaces.
		if value == "" || strings.HasPrefix(value, "-") || strings.ContainsAny(value, " \t\r\n\"'\\$/") {
			return opts, fmt.Errorf("invalid value %q for %s", value, name)
		}
		*target = value
	}
	return opts, nil
}

func dialTCP(addr string) error {
	conn, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(context.Background(), "tcp", addr)
	if err != nil {
		return err
	}
	return conn.Close()
}

func (c *clusterSetup) say(format string, args ...any) { fmt.Fprintf(c.out, format+"\n", args...) }

func (c *clusterSetup) init(opts clusterSetupOptions) error {
	if opts.Token != "" {
		return fmt.Errorf("unexpected argument %q; see anubis cluster --help", opts.Token)
	}
	lines, err := c.standaloneEnv()
	if err != nil {
		return err
	}
	addr, err := advertiseAddress(opts.Advertise, "")
	if err != nil {
		return err
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return err
	}
	token := joinToken{Address: addr, Secret: hex.EncodeToString(secret)}
	if err := c.apply(lines, token.Secret, "--bootstrap", addr, opts); err != nil {
		return err
	}
	c.say("✓ This server is the first node, at %s", addr)
	c.say("")
	c.say("The other nodes must reach that address. On each of them, install and join with:")
	c.say("")
	c.say("  curl -fsSL https://raw.githubusercontent.com/AnubisWatch/anubiswatch/main/install.sh | ANUBIS_JOIN=%s bash", token)
	c.say("")
	c.say("or, where AnubisWatch is already installed:")
	c.say("")
	c.say("  sudo anubis cluster join %s", token)
	c.say("")
	c.say("The token contains the cluster secret: treat it like a password.")
	return nil
}

func (c *clusterSetup) join(opts clusterSetupOptions) error {
	input := bufio.NewReader(c.in)
	fromStdin := opts.Token == "-"
	if fromStdin {
		line, err := input.ReadString('\n')
		if err != nil && line == "" {
			return fmt.Errorf("read the token: %w", err)
		}
		opts.Token = line
	}
	token, err := parseJoinToken(opts.Token)
	if err != nil {
		return err
	}
	lines, err := c.standaloneEnv()
	if err != nil {
		return err
	}
	addr, err := advertiseAddress(opts.Advertise, token.Address)
	if err != nil {
		return err
	}
	if addr == token.Address {
		return fmt.Errorf("this server is %s itself; run this on another one", addr)
	}
	if err := c.reachable(token.Address); err != nil {
		return fmt.Errorf("the cluster node does not answer (is TCP %s open between the servers?): %w", clusterPort, err)
	}

	saved, path, err := c.backup()
	if err != nil {
		return fmt.Errorf("back up this server's data before it is replaced: %w", err)
	}
	c.say("✓ This server's data is backed up in %s", path)
	if n := saved.Metadata.Souls; n > 0 && !opts.Yes {
		if fromStdin {
			return fmt.Errorf("this server has %d monitor(s) that joining replaces; pass --yes to go on", n)
		}
		fmt.Fprintf(c.out, "This server has %d monitor(s). Joining replaces them with the cluster's. Continue? [y/N]: ", n)
		answer, _ := input.ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
			return errors.New("cancelled; nothing was changed")
		}
	}
	if err := c.apply(lines, token.Secret, "--join "+token.Address, addr, opts); err != nil {
		return err
	}
	c.say("✓ Joined the cluster at %s as %s", token.Address, addr)
	c.say("  Sign in with the cluster's accounts; this server's own no longer apply.")
	return nil
}

func (c *clusterSetup) token() error {
	lines, err := c.readEnv()
	if err != nil {
		return err
	}
	fields := strings.Fields(envValue(lines, "ANUBIS_ARGS"))
	t := joinToken{Secret: envValue(lines, "ANUBIS_CLUSTER_SECRET")}
	for i := range len(fields) - 1 {
		if fields[i] == "--advertise-addr" {
			t.Address = fields[i+1]
		}
	}
	if _, err := parseJoinToken(t.String()); err != nil {
		return fmt.Errorf("%s does not describe a cluster node set up with anubis cluster", c.envFile)
	}
	c.say("%s", t)
	return nil
}

func (c *clusterSetup) readEnv() ([]string, error) {
	data, err := os.ReadFile(c.envFile)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%w (run with sudo?)", err)
	}
	return strings.Split(strings.TrimRight(string(data), "\n"), "\n"), nil
}

// standaloneEnv returns the unit's extra settings, or an error when this is
// not the installed service or it is already a cluster node.
func (c *clusterSetup) standaloneEnv() ([]string, error) {
	files, err := c.systemctl("show", "anubis", "--property=EnvironmentFiles", "--value")
	if err != nil || !strings.Contains(files, c.envFile) {
		return nil, errors.New("this command needs the service set up by install.sh; for other setups see docs/deployment/guide.md")
	}
	lines, err := c.readEnv()
	if err != nil {
		return nil, err
	}
	if args := envValue(lines, "ANUBIS_ARGS"); args != "" {
		return nil, fmt.Errorf("%s already sets ANUBIS_ARGS=%s", c.envFile, args)
	}
	if cfg := loadCLIConfig(); cfg != nil && cfg.Necropolis.Enabled {
		return nil, errors.New("the config file already makes this a cluster node")
	}
	return lines, nil
}

func envValue(lines []string, key string) string {
	value := ""
	for _, line := range lines {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), key+"="); ok {
			value = strings.Trim(v, `"'`)
		}
	}
	return value
}

// apply writes the node's settings, restarts the service and waits until the
// node is ready.
func (c *clusterSetup) apply(lines []string, secret, mode, addr string, opts clusterSetupOptions) error {
	name := opts.Name
	if name == "" {
		var err error
		if name, err = defaultNodeName(); err != nil {
			return err
		}
	}
	args := "--cluster " + mode + " --node-name " + name + " --advertise-addr " + addr
	if _, port, err := net.SplitHostPort(addr); err == nil && port != clusterPort {
		args += " --bind-addr 0.0.0.0:" + port
	}
	if opts.Region != "" {
		args += " --region " + opts.Region
	}
	var kept []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" && !strings.HasPrefix(trimmed, "ANUBIS_ARGS=") && !strings.HasPrefix(trimmed, "ANUBIS_CLUSTER_SECRET=") {
			kept = append(kept, line)
		}
	}
	kept = append(kept, "ANUBIS_CLUSTER_SECRET="+secret, "ANUBIS_ARGS="+args)
	if err := writeSecretFile(c.envFile, strings.Join(kept, "\n")+"\n"); err != nil {
		return err
	}
	c.say("Restarting as %s...", name)
	undo := fmt.Sprintf("see journalctl -u anubis. To undo, remove the ANUBIS_ARGS and ANUBIS_CLUSTER_SECRET lines from %s and restart; if `anubis necropolis` on another node lists %s, also banish it there", c.envFile, name)
	if out, err := c.systemctl("restart", "anubis"); err != nil {
		return fmt.Errorf("restart: %w: %s; %s", err, out, undo)
	}
	for deadline := time.Now().Add(c.readyTimeout); !c.ready(); time.Sleep(300 * time.Millisecond) {
		if time.Now().After(deadline) {
			return fmt.Errorf("the node is not ready after %s; it keeps trying. %s", c.readyTimeout, undo)
		}
	}
	return nil
}

func writeSecretFile(path, content string) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*") // mode 0600
	if err != nil {
		return fmt.Errorf("%w (run with sudo?)", err)
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString(content)
	if err == nil {
		err = tmp.Sync()
	}
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// advertiseAddress completes the operator's address, or detects the one this
// host uses to reach target.
func advertiseAddress(given, target string) (string, error) {
	if given == "" {
		ip := detectOutboundIP([]string{target})
		if ip == nil || ip.IsLoopback() {
			return "", errors.New("cannot tell which address the other nodes reach this server at; pass --advertise-addr")
		}
		return net.JoinHostPort(ip.String(), clusterPort), nil
	}
	if _, _, err := net.SplitHostPort(given); err != nil {
		given = net.JoinHostPort(strings.Trim(given, "[]"), clusterPort)
	}
	if !dialableHostPort(given) {
		return "", fmt.Errorf("%s is not an address other nodes can reach", given)
	}
	return given, nil
}

// defaultNodeName adds a random suffix: two servers often share a host name,
// but two nodes must never share an ID.
func defaultNodeName() (string, error) {
	suffix := make([]byte, 3)
	if _, err := rand.Read(suffix); err != nil {
		return "", err
	}
	host, _ := os.Hostname()
	host, _, _ = strings.Cut(host, ".")
	clean := strings.Map(func(r rune) rune {
		if r == '-' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			return r
		}
		return -1
	}, host)
	if clean = strings.Trim(clean, "-"); clean == "" {
		clean = "node"
	}
	return clean + "-" + hex.EncodeToString(suffix), nil
}
