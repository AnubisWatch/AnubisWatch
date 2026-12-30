package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/diskspace"
)

const (
	upgradeMaxBinarySize  = 512 << 20
	upgradeReadyTimeout   = 90 * time.Second
	upgradeMaxCrashes     = 3
	upgradeDownloadLimit  = 10 * time.Minute
	upgradeLogsDir        = "logs"
	upgradeFailedDataName = ".failed-upgrade-"
)

type upgradeOptions struct {
	Version  string // release tag; "" is the latest
	Binary   string // install this file instead of downloading
	Target   string // binary to replace
	Service  string // systemd unit
	DataDir  string
	NoBackup bool
	Check    bool
}

// upgrader holds what tests replace.
type upgrader struct {
	apiBase      string // GitHub API of the repository
	downloadBase string // release downloads of the repository
	client       *http.Client
	systemctl    func(args ...string) (string, error)
	serverUp     func(path string) bool // whether the server answers 200 on path
	procDir      string
	readyTimeout time.Duration
	out          io.Writer
}

func newUpgrader() *upgrader {
	// Taken before serviceData adds the service's variables: this runs as root,
	// and the service user must not decide how programs started here behave.
	environ := os.Environ()
	return &upgrader{
		apiBase:      "https://api.github.com/repos/AnubisWatch/anubiswatch",
		downloadBase: "https://github.com/AnubisWatch/anubiswatch/releases/download",
		client:       &http.Client{Timeout: upgradeDownloadLimit},
		systemctl: func(args ...string) (string, error) {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()
			cmd := exec.CommandContext(ctx, "systemctl", args...) // #nosec G204 -- fixed program, unit name from the operator
			cmd.Env = environ
			out, err := cmd.CombinedOutput()
			return strings.TrimSpace(string(out)), err
		},
		serverUp:     localServerAnswers,
		procDir:      "/proc",
		readyTimeout: upgradeReadyTimeout,
		out:          os.Stdout,
	}
}

func upgradeCommand() {
	opts, help, err := parseUpgradeOptions(os.Args[2:])
	if help {
		printUpgradeHelp()
		return
	}
	if err == nil {
		err = newUpgrader().run(opts)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func printUpgradeHelp() {
	fmt.Print(`Usage: anubis upgrade [options]

Installs a newer release over this binary. When AnubisWatch runs as a systemd
service it is stopped, its data directory is copied, and the new version must
become ready; otherwise the previous version (and, on a standalone node, the
copied data) is put back. Upgrade cluster nodes one at a time.

Options:
  --check             Only say whether a newer release exists
  --version <tag>     Install this release (default: the latest)
  --binary <file>     Install this file instead of downloading a release
  --target <file>     Binary to replace (default: this one)
  --service <name>    systemd unit (default: anubis)
  --data-dir <dir>    Data directory to copy (default: from the unit's config)
  --no-backup         Do not copy the data directory
`)
}

func parseUpgradeOptions(args []string) (opts upgradeOptions, help bool, err error) {
	opts.Service = "anubis"
	values := map[string]*string{
		"--version": &opts.Version, "--binary": &opts.Binary, "--target": &opts.Target,
		"--service": &opts.Service, "--data-dir": &opts.DataDir,
	}
	for i := 0; i < len(args); i++ {
		name, value, inline := strings.Cut(args[i], "=")
		switch name {
		case "--check":
			opts.Check = true
			continue
		case "--no-backup":
			opts.NoBackup = true
			continue
		case "--help", "-h":
			return opts, true, nil
		}
		target, ok := values[name]
		if !ok {
			return opts, false, fmt.Errorf("unknown option %q; see anubis upgrade --help", args[i])
		}
		if !inline {
			if i+1 >= len(args) {
				return opts, false, fmt.Errorf("%s needs a value", name)
			}
			i++
			value = args[i]
		}
		if value == "" {
			return opts, false, fmt.Errorf("%s needs a value", name)
		}
		*target = value
	}
	if opts.Version != "" && !strings.HasPrefix(opts.Version, "v") {
		opts.Version = "v" + opts.Version
	}
	if strings.ContainsAny(opts.Version, "/\\?#% ") {
		return opts, false, fmt.Errorf("invalid version %q", opts.Version)
	}
	return opts, false, nil
}

func (u *upgrader) say(format string, args ...any) { fmt.Fprintf(u.out, format+"\n", args...) }

func (u *upgrader) run(opts upgradeOptions) error {
	if _, err := os.Stat("/.dockerenv"); err == nil && opts.Target == "" && !u.managed(opts.Service) {
		return errors.New("this is a container: pull the new image and recreate the container instead")
	}
	target := opts.Target
	if target == "" {
		exe, err := os.Executable()
		if err != nil {
			return fmt.Errorf("find this binary: %w", err)
		}
		target = exe
	}
	target, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(target); err == nil {
		target = resolved
	}

	current := Version
	if opts.Target != "" {
		if current, err = binaryVersion(target); err != nil {
			return fmt.Errorf("read the installed version: %w", err)
		}
	}

	wanted := opts.Version
	if opts.Binary == "" && wanted == "" {
		if wanted, err = u.latestVersion(); err != nil {
			return err
		}
	}
	if opts.Binary != "" {
		if wanted, err = binaryVersion(opts.Binary); err != nil {
			return fmt.Errorf("%s does not run here: %w", opts.Binary, err)
		}
	}
	u.say("Installed: %s", current)
	u.say("Available: %s", wanted)
	order, known := compareVersions(wanted, current)
	if known && order == 0 {
		u.say("✓ Already up to date")
		return nil
	}
	if known && order < 0 && opts.Binary == "" && opts.Version == "" {
		u.say("✓ Already newer than the latest release")
		return nil
	}
	if known && order < 0 {
		return fmt.Errorf("%s is older than the installed %s: an older version may not read the data a newer one wrote. To go back, restore the copy made by the upgrade", wanted, current)
	}
	if opts.Check {
		u.say("Run 'sudo anubis upgrade' to install it.")
		return nil
	}

	dir := filepath.Dir(target)
	work, err := os.MkdirTemp(dir, ".anubis-upgrade-")
	if err != nil {
		return fmt.Errorf("cannot write to %s (run with sudo?): %w", dir, err)
	}
	defer os.RemoveAll(work)

	fresh := filepath.Join(work, "anubis")
	if opts.Binary != "" {
		if err := copyRegularFile(opts.Binary, fresh, 0o755); err != nil {
			return err
		}
	} else {
		if runtime.GOOS == "windows" {
			return errors.New("on Windows, stop AnubisWatch and run install.ps1 again")
		}
		u.say("Downloading %s...", wanted)
		if err := u.download(wanted, work, fresh); err != nil {
			return err
		}
		got, err := binaryVersion(fresh)
		if err != nil {
			return fmt.Errorf("the downloaded binary does not run here: %w", err)
		}
		if got != wanted {
			return fmt.Errorf("the downloaded binary reports version %s, not %s", got, wanted)
		}
		u.say("✓ Checksum verified")
	}

	if !u.managed(opts.Service) {
		if err := swapBinary(fresh, target); err != nil {
			return err
		}
		u.say("✓ Installed %s to %s (previous version: %s)", wanted, target, previousPath(target))
		u.say("No running systemd service %q was found, so nothing was restarted and the data was not copied.", opts.Service)
		u.say("Restart AnubisWatch to run the new version.")
		return nil
	}
	return u.upgradeService(opts, fresh, target, current, wanted)
}

// managed reports whether the unit is active.
func (u *upgrader) managed(service string) bool {
	if runtime.GOOS != "linux" {
		return false
	}
	state, err := u.systemctl("is-active", service)
	return err == nil && state == "active"
}

func (u *upgrader) upgradeService(opts upgradeOptions, fresh, target, current, wanted string) (err error) {
	dataDir, clustered, err := u.serviceData(opts)
	if err != nil {
		return err
	}
	// A cluster node may be unready because of its peers; then only its own
	// health can be asked of the new version.
	probe := "/ready"
	if !u.serverUp(probe) {
		probe = "/health"
		u.say("⚠ The server is not ready before the upgrade; only its health will be checked after it.")
	}

	copyDir := ""
	if !opts.NoBackup {
		copyDir = fmt.Sprintf("%s.backup-%s-%s", strings.TrimRight(dataDir, string(filepath.Separator)), current, time.Now().UTC().Format("20060102T150405Z"))
		if err := checkFreeSpace(dataDir, filepath.Dir(copyDir)); err != nil {
			return err
		}
	}

	u.say("Stopping %s...", opts.Service)
	if out, err := u.systemctl("stop", opts.Service); err != nil {
		return fmt.Errorf("stop %s: %w: %s", opts.Service, err, out)
	}
	start := func() error {
		if out, err := u.systemctl("start", opts.Service); err != nil {
			return fmt.Errorf("start %s: %w: %s", opts.Service, err, out)
		}
		return nil
	}

	if copyDir != "" {
		if err := copyTree(dataDir, copyDir, map[string]bool{upgradeLogsDir: true}); err != nil {
			_ = os.RemoveAll(copyDir) // incomplete, and created just now
			return errors.Join(fmt.Errorf("copy the data directory: %w; nothing was changed", err), start())
		}
		u.say("✓ Data copied to %s", copyDir)
	}
	if err := swapBinary(fresh, target); err != nil {
		return errors.Join(err, start())
	}

	u.say("Starting %s...", wanted)
	failure := start()
	if failure == nil {
		failure = u.waitUp(opts.Service, probe)
	}
	if failure == nil {
		u.say("✓ Upgraded %s → %s", current, wanted)
		if copyDir != "" {
			u.say("  Delete %s once you are satisfied with the new version.", copyDir)
		}
		return nil
	}

	u.say("✗ %s did not come up: %v", wanted, failure)
	u.say("Putting %s back...", current)
	_, _ = u.systemctl("stop", opts.Service)
	if err := os.Rename(previousPath(target), target); err != nil {
		return fmt.Errorf("could not put the previous binary back (it is %s): %w", previousPath(target), err)
	}
	switch {
	case copyDir == "":
	case clustered:
		// Rewinding a voter could forget entries and votes it already
		// acknowledged to its peers.
		u.say("  The data was left as it is: a cluster node must not go back in time. Its copy is %s", copyDir)
	default:
		if err := restoreTree(copyDir, dataDir); err != nil {
			return fmt.Errorf("could not put the data back (its copy is %s): %w", copyDir, err)
		}
	}
	if err := start(); err != nil {
		return err
	}
	if err := u.waitUp(opts.Service, "/health"); err != nil {
		return fmt.Errorf("%s was put back but does not answer either: %w; see journalctl -u %s", current, err, opts.Service)
	}
	return fmt.Errorf("the upgrade to %s failed and %s is running again; see journalctl -u %s", wanted, current, opts.Service)
}

// serviceProcess reads the arguments and environment of the unit's running
// process. The unit file is not enough: both may come from an EnvironmentFile.
func (u *upgrader) serviceProcess(service string) (args []string, env map[string]string, err error) {
	out, err := u.systemctl("show", service, "--property=MainPID", "--value")
	if err != nil {
		return nil, nil, err
	}
	pid, err := strconv.Atoi(out)
	if err != nil || pid <= 0 {
		return nil, nil, fmt.Errorf("no main process (%q)", out)
	}
	dir := filepath.Join(u.procDir, strconv.Itoa(pid))
	cmdline, err := os.ReadFile(filepath.Join(dir, "cmdline")) // #nosec G304 -- procfs of the service
	if err != nil {
		return nil, nil, err
	}
	environ, err := os.ReadFile(filepath.Join(dir, "environ")) // #nosec G304 -- procfs of the service
	if err != nil {
		return nil, nil, fmt.Errorf("%w (run with sudo?)", err)
	}
	env = map[string]string{}
	for _, entry := range strings.Split(string(environ), "\x00") {
		if key, value, ok := strings.Cut(entry, "="); ok {
			env[key] = value
		}
	}
	return strings.Split(strings.TrimRight(string(cmdline), "\x00"), "\x00"), env, nil
}

// serviceData finds the data directory and mode the unit runs with, and points
// this process at the same config so it asks the right server.
func (u *upgrader) serviceData(opts upgradeOptions) (dataDir string, clustered bool, err error) {
	args, env, err := u.serviceProcess(opts.Service)
	if err != nil {
		return "", false, fmt.Errorf("read how %s was started: %w", opts.Service, err)
	}
	// The unit's own settings (/etc/anubis/anubis.env) decide which port the
	// server answers on, and its config file may refer to any of them.
	for key, value := range env {
		if key == "PATH" {
			continue // decides which systemctl runs
		}
		if _, set := os.LookupEnv(key); !set || strings.HasPrefix(key, "ANUBIS_") {
			if err := os.Setenv(key, value); err != nil {
				return "", false, err
			}
		}
	}
	configPath := env["ANUBIS_CONFIG"]
	for i, arg := range args {
		if arg == "--config" && i+1 < len(args) {
			configPath = args[i+1]
		} else if value, ok := strings.CutPrefix(arg, "--config="); ok {
			configPath = value
		}
		if arg == "--cluster" || arg == "--bootstrap" || arg == "--join" || strings.HasPrefix(arg, "--join=") {
			clustered = true
		}
	}
	var cfg *core.Config
	if configPath != "" {
		if err := os.Setenv("ANUBIS_CONFIG", configPath); err != nil {
			return "", false, err
		}
	}
	cfg = loadCLIConfig()
	if cfg != nil && cfg.Necropolis.Enabled {
		clustered = true
	}

	switch {
	case opts.DataDir != "":
		dataDir = opts.DataDir
	case env["ANUBIS_DATA_DIR"] != "":
		dataDir = env["ANUBIS_DATA_DIR"]
	default:
		dataDir = dataDirForConfig(cfg)
	}
	if opts.NoBackup {
		return dataDir, clustered, nil
	}
	if _, err := os.Stat(filepath.Join(dataDir, "wal.log")); err != nil {
		return "", false, fmt.Errorf("no AnubisWatch data in %s; pass --data-dir with the service's data directory, or --no-backup", dataDir)
	}
	return dataDir, clustered, nil
}

func (u *upgrader) waitUp(service, path string) error {
	deadline := time.Now().Add(u.readyTimeout)
	for {
		if u.serverUp(path) && u.managed(service) {
			return nil
		}
		// systemd counts its own restarts since the last manual start.
		if out, err := u.systemctl("show", service, "--property=NRestarts", "--value"); err == nil {
			if n, err := strconv.Atoi(out); err == nil && n >= upgradeMaxCrashes {
				return fmt.Errorf("it stopped %d times right after starting", n)
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("no answer on %s within %s", path, u.readyTimeout)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func (u *upgrader) get(url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := u.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s is larger than expected", url)
	}
	return data, nil
}

func (u *upgrader) latestVersion() (string, error) {
	data, err := u.get(u.apiBase+"/releases/latest", 4<<20)
	if err != nil {
		return "", fmt.Errorf("look up the latest release: %w", err)
	}
	var release struct {
		Tag string `json:"tag_name"`
	}
	if err := json.Unmarshal(data, &release); err != nil || release.Tag == "" {
		return "", errors.New("look up the latest release: unexpected answer")
	}
	return release.Tag, nil
}

// download fetches the release archive for this platform, checks it against
// the release's checksums and extracts the binary to dest.
func (u *upgrader) download(version, work, dest string) error {
	binary := fmt.Sprintf("anubis-%s-%s", runtime.GOOS, runtime.GOARCH)
	archive := binary + ".tar.gz"
	base := u.downloadBase + "/" + version + "/"
	sums, err := u.get(base+"checksums.txt", 1<<20)
	if err != nil {
		return fmt.Errorf("download the checksums: %w", err)
	}
	want := ""
	for _, line := range strings.Split(string(sums), "\n") {
		if fields := strings.Fields(line); len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == archive {
			want = fields[0]
		}
	}
	if want == "" {
		return fmt.Errorf("release %s has no build for %s/%s", version, runtime.GOOS, runtime.GOARCH)
	}
	data, err := u.get(base+archive, upgradeMaxBinarySize)
	if err != nil {
		return fmt.Errorf("download the release: %w", err)
	}
	if sum := sha256.Sum256(data); !strings.EqualFold(hex.EncodeToString(sum[:]), want) {
		return fmt.Errorf("checksum mismatch for %s: the download is damaged or was tampered with", archive)
	}
	path := filepath.Join(work, archive)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return err
	}
	return extractBinary(path, binary, dest)
}

func extractBinary(archive, name, dest string) error {
	f, err := os.Open(archive) // #nosec G304 -- a file this command just wrote
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	for tr := tar.NewReader(gz); ; {
		header, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("the archive does not contain %s", name)
		}
		if err != nil {
			return err
		}
		if header.Typeflag != tar.TypeReg || filepath.Base(header.Name) != name {
			continue
		}
		if header.Size > upgradeMaxBinarySize {
			return fmt.Errorf("%s is larger than expected", name)
		}
		return writeFile(dest, tr, 0o755)
	}
}

// binaryVersion runs `<path> version --json`.
func binaryVersion(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, abs, "version", "--json").Output() // #nosec G204 -- the AnubisWatch binary being installed
	if err != nil {
		return "", err
	}
	var info struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(out, &info); err != nil || info.Version == "" {
		return "", errors.New("it is not an AnubisWatch binary")
	}
	return info.Version, nil
}

// compareVersions orders two release tags. Development builds do not compare.
func compareVersions(a, b string) (int, bool) {
	left, okA := parseReleaseVersion(a)
	right, okB := parseReleaseVersion(b)
	if !okA || !okB {
		return 0, false
	}
	for i := range left {
		if left[i] != right[i] {
			if left[i] < right[i] {
				return -1, true
			}
			return 1, true
		}
	}
	return 0, true
}

func parseReleaseVersion(v string) (out [3]int, ok bool) {
	parts := strings.Split(strings.TrimPrefix(v, "v"), ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

func previousPath(target string) string { return target + ".previous" }

// swapBinary moves fresh to target and keeps the old file as target.previous.
// Both renames stay in one directory, so target is never half written.
func swapBinary(fresh, target string) error {
	if err := os.Rename(target, previousPath(target)); err != nil {
		return fmt.Errorf("set the installed binary aside: %w", err)
	}
	if err := os.Rename(fresh, target); err != nil {
		return errors.Join(fmt.Errorf("install the new binary: %w", err), os.Rename(previousPath(target), target))
	}
	return nil
}

// writeFile creates dest with exactly mode, whatever the umask is.
func writeFile(dest string, r io.Reader, mode fs.FileMode) error {
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_EXCL, mode) // #nosec G304 -- paths this command chose
	if err != nil {
		return err
	}
	_, err = io.Copy(out, r) // #nosec G110 -- sizes are bounded by the callers
	if err == nil {
		// The umask narrowed mode: with 077 the service user could not run the
		// new binary.
		err = out.Chmod(mode)
	}
	if err == nil {
		err = out.Sync()
	}
	return errors.Join(err, out.Close())
}

func copyRegularFile(src, dest string, mode fs.FileMode) error {
	in, err := os.Open(src) // #nosec G304 -- operator-supplied path
	if err != nil {
		return err
	}
	defer in.Close()
	return writeFile(dest, in, mode)
}

// copyTree copies the regular files under src to the new directory dest with
// their modes and owners, leaving out the top-level entries in skip.
func copyTree(src, dest string, skip map[string]bool) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if skip[rel] || strings.HasPrefix(rel, upgradeFailedDataName) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		to := filepath.Join(dest, rel)
		switch {
		case d.IsDir():
			if err := os.Mkdir(to, info.Mode().Perm()); err != nil {
				return err
			}
		case info.Mode().IsRegular():
			if err := copyRegularFile(path, to, info.Mode().Perm()); err != nil {
				return err
			}
		default:
			return nil // sockets and the like are not data
		}
		return copyOwner(info, to)
	})
}

// restoreTree puts a copyTree copy back. What the failed version left is moved
// into the data directory's .failed-upgrade-<time>, never deleted. The copy
// itself is kept.
func restoreTree(copyDir, dataDir string) error {
	aside := filepath.Join(dataDir, upgradeFailedDataName+time.Now().UTC().Format("20060102T150405Z"))
	if err := os.Mkdir(aside, 0o700); err != nil {
		return err
	}
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.Name() == upgradeLogsDir || strings.HasPrefix(entry.Name(), upgradeFailedDataName) {
			continue
		}
		if err := os.Rename(filepath.Join(dataDir, entry.Name()), filepath.Join(aside, entry.Name())); err != nil {
			return err
		}
	}
	saved, err := os.ReadDir(copyDir)
	if err != nil {
		return err
	}
	for _, entry := range saved {
		from, to := filepath.Join(copyDir, entry.Name()), filepath.Join(dataDir, entry.Name())
		if entry.IsDir() {
			err = copyTree(from, to, nil)
		} else {
			var info fs.FileInfo
			if info, err = entry.Info(); err == nil {
				if err = copyRegularFile(from, to, info.Mode().Perm()); err == nil {
					err = copyOwner(info, to)
				}
			}
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func checkFreeSpace(dataDir, dest string) error {
	need := dirSize(dataDir)
	free, _, ok := diskspace.Of(dest)
	if ok && need+need/10 > free {
		return fmt.Errorf("not enough free space in %s to copy the data: need %s, have %s; free some space or pass --no-backup", dest, formatBytes(need), formatBytes(free))
	}
	return nil
}
