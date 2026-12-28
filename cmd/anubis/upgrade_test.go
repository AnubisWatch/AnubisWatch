//go:build !windows

package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

func fakeBinary(version string) []byte {
	return []byte(fmt.Sprintf("#!/bin/sh\necho '{\"version\":\"%s\"}'\n", version))
}

// upgradeRig is an installed "service" whose systemctl and server are fakes.
type upgradeRig struct {
	u       *upgrader
	target  string
	data    string
	running bool
	broken  string // a version that never comes up
	exec    string
	out     bytes.Buffer
	onStart func()
}

func newUpgradeRig(t *testing.T, installed, released string) *upgradeRig {
	t.Helper()
	t.Setenv("ANUBIS_DATA_DIR", os.Getenv("ANUBIS_DATA_DIR")) // the upgrade takes over the unit's; restore it
	dir := t.TempDir()
	r := &upgradeRig{target: filepath.Join(dir, "anubis"), data: filepath.Join(dir, "data"), running: true, exec: "anubis serve"}
	if err := os.WriteFile(r.target, fakeBinary(installed), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(r.data, "raft"), 0o700); err != nil {
		t.Fatal(err)
	}
	r.write(t, "wal.log", "old data")
	r.write(t, "raft/meta", "meta")

	name := fmt.Sprintf("anubis-%s-%s", runtime.GOOS, runtime.GOARCH)
	var archive bytes.Buffer
	gz := gzip.NewWriter(&archive)
	tw := tar.NewWriter(gz)
	body := fakeBinary(released)
	_ = tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg})
	_, _ = tw.Write(body)
	_ = tw.Close()
	_ = gz.Close()
	sum := sha256.Sum256(archive.Bytes())
	mux := http.NewServeMux()
	mux.HandleFunc("/api/releases/latest", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprintf(w, `{"tag_name":%q}`, released) })
	mux.HandleFunc("/dl/"+released+"/checksums.txt", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, "%s  %s.tar.gz\n", hex.EncodeToString(sum[:]), name)
	})
	mux.HandleFunc("/dl/"+released+"/"+name+".tar.gz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(archive.Bytes()) })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	r.u = &upgrader{
		apiBase: srv.URL + "/api", downloadBase: srv.URL + "/dl", client: srv.Client(),
		procDir: filepath.Join(dir, "proc"), readyTimeout: 50 * time.Millisecond, out: &r.out,
		serverUp: func(string) bool {
			v, err := binaryVersion(r.target)
			return r.running && err == nil && v != r.broken
		},
		systemctl: func(args ...string) (string, error) {
			switch args[0] {
			case "is-active":
				if r.running {
					return "active", nil
				}
				return "inactive", fmt.Errorf("exit 3")
			case "stop":
				r.running = false
			case "start":
				r.running = true
				if r.onStart != nil {
					r.onStart()
				}
			case "show":
				if strings.Contains(args[2], "MainPID") {
					return "7", r.writeProc(filepath.Join(dir, "proc", "7"))
				}
			}
			return "", nil
		},
	}
	return r
}

func (r *upgradeRig) writeProc(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	cmdline := strings.ReplaceAll(r.exec, " ", "\x00") + "\x00"
	if err := os.WriteFile(filepath.Join(dir, "cmdline"), []byte(cmdline), 0o600); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "environ"), []byte("HOME=/\x00ANUBIS_DATA_DIR="+r.data+"\x00"), 0o600)
}

func (r *upgradeRig) write(t *testing.T, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(r.data, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (r *upgradeRig) read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (r *upgradeRig) installed(t *testing.T) string {
	t.Helper()
	v, err := binaryVersion(r.target)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func (r *upgradeRig) options() upgradeOptions {
	return upgradeOptions{Target: r.target, Service: "anubis"}
}

func skipOutsideLinux(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("systemd services exist only on Linux")
	}
}

func TestUpgradeServiceCopiesDataAndRestarts(t *testing.T) {
	skipOutsideLinux(t)
	r := newUpgradeRig(t, "v0.3.7", "v0.3.10")
	if err := r.u.run(r.options()); err != nil {
		t.Fatalf("%v\n%s", err, &r.out)
	}
	if got := r.installed(t); got != "v0.3.10" || !r.running {
		t.Fatalf("installed %s, running %v", got, r.running)
	}
	copies, _ := filepath.Glob(r.data + ".backup-v0.3.7-*")
	if len(copies) != 1 || r.read(t, filepath.Join(copies[0], "wal.log")) != "old data" || r.read(t, filepath.Join(copies[0], "raft", "meta")) != "meta" {
		t.Fatalf("copies: %v", copies)
	}
}

// The service runs as its own user, which must be able to run what root installed.
func TestUpgradeInstallsARunnableBinaryUnderAStrictUmask(t *testing.T) {
	old := syscall.Umask(0o077)
	t.Cleanup(func() { syscall.Umask(old) })
	for _, fromFile := range []bool{false, true} {
		r := newUpgradeRig(t, "v1.0.0", "v1.1.0")
		opts := upgradeOptions{Service: "anubis", Target: r.target}
		if fromFile {
			opts.Binary = filepath.Join(t.TempDir(), "anubis")
			if err := os.WriteFile(opts.Binary, fakeBinary("v1.1.0"), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		if err := r.u.run(opts); err != nil {
			t.Fatalf("upgrade: %v\n%s", err, r.out.String())
		}
		info, err := os.Stat(r.target)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != 0o755 {
			t.Errorf("from file %v: installed with mode %o, want 755", fromFile, got)
		}
	}
}

func TestUpgradeRollsBackBinaryAndData(t *testing.T) {
	skipOutsideLinux(t)
	for _, clustered := range []bool{false, true} {
		t.Run(fmt.Sprintf("clustered=%v", clustered), func(t *testing.T) {
			r := newUpgradeRig(t, "v0.3.7", "v0.4.0")
			r.broken = "v0.4.0"
			if clustered {
				r.exec = "anubis serve --cluster --join a:7946"
			}
			r.onStart = func() {
				if r.installed(t) == r.broken {
					r.write(t, "wal.log", "written by v0.4.0")
				}
			}
			err := r.u.run(r.options())
			if err == nil || !strings.Contains(err.Error(), "v0.3.7 is running again") {
				t.Fatalf("error %v\n%s", err, &r.out)
			}
			if got := r.installed(t); got != "v0.3.7" || !r.running {
				t.Fatalf("installed %s, running %v", got, r.running)
			}
			want := "old data"
			if clustered {
				want = "written by v0.4.0" // a voter must not go back in time
			}
			if got := r.read(t, filepath.Join(r.data, "wal.log")); got != want {
				t.Errorf("data %q, want %q", got, want)
			}
			if !clustered {
				aside, _ := filepath.Glob(filepath.Join(r.data, upgradeFailedDataName+"*", "wal.log"))
				if len(aside) != 1 || r.read(t, aside[0]) != "written by v0.4.0" {
					t.Errorf("the failed version's data was not kept: %v", aside)
				}
			}
		})
	}
}

func TestUpgradeGivesUpOnACrashLoop(t *testing.T) {
	skipOutsideLinux(t)
	r := newUpgradeRig(t, "v0.3.7", "v0.4.0")
	r.broken = "v0.4.0"
	r.u.readyTimeout = time.Minute
	inner := r.u.systemctl
	r.u.systemctl = func(args ...string) (string, error) {
		if args[0] == "show" && strings.Contains(args[2], "NRestarts") {
			return "3", nil
		}
		return inner(args...)
	}
	start := time.Now()
	if err := r.u.run(r.options()); err == nil || time.Since(start) > 30*time.Second {
		t.Fatalf("error %v after %s", err, time.Since(start))
	}
	if r.installed(t) != "v0.3.7" {
		t.Error("not rolled back")
	}
}

func TestUpgradeRefusals(t *testing.T) {
	t.Run("tampered download", func(t *testing.T) {
		r := newUpgradeRig(t, "v0.3.7", "v0.3.8")
		inner := r.u.client.Transport
		r.u.client = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if strings.HasSuffix(req.URL.Path, "checksums.txt") {
				rec := httptest.NewRecorder()
				fmt.Fprintf(rec, "%064d  anubis-%s-%s.tar.gz\n", 0, runtime.GOOS, runtime.GOARCH)
				return rec.Result(), nil
			}
			return inner.RoundTrip(req)
		})}
		if err := r.u.run(r.options()); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
			t.Fatalf("error %v", err)
		}
		if r.installed(t) != "v0.3.7" || !r.running {
			t.Error("a refused upgrade changed the installation")
		}
	})
	t.Run("older version", func(t *testing.T) {
		r := newUpgradeRig(t, "v0.3.10", "v0.3.9")
		opts := r.options()
		opts.Version = "v0.3.9"
		if err := r.u.run(opts); err == nil || !strings.Contains(err.Error(), "older") {
			t.Fatalf("error %v", err)
		}
	})
	t.Run("newer than the latest release", func(t *testing.T) {
		r := newUpgradeRig(t, "v0.3.10", "v0.3.9")
		if err := r.u.run(r.options()); err != nil || r.installed(t) != "v0.3.10" {
			t.Fatalf("error %v, installed %s", err, r.installed(t))
		}
	})
	t.Run("same version", func(t *testing.T) {
		r := newUpgradeRig(t, "v0.3.9", "v0.3.9")
		if err := r.u.run(r.options()); err != nil || !strings.Contains(r.out.String(), "up to date") {
			t.Fatalf("error %v, output %s", err, &r.out)
		}
	})
	t.Run("check only", func(t *testing.T) {
		r := newUpgradeRig(t, "v0.3.7", "v0.3.8")
		opts := r.options()
		opts.Check = true
		if err := r.u.run(opts); err != nil || r.installed(t) != "v0.3.7" {
			t.Fatalf("error %v, installed %s", err, r.installed(t))
		}
	})
	t.Run("wrong data directory", func(t *testing.T) {
		skipOutsideLinux(t)
		r := newUpgradeRig(t, "v0.3.7", "v0.3.8")
		opts := r.options()
		opts.DataDir = t.TempDir()
		if err := r.u.run(opts); err == nil || !strings.Contains(err.Error(), "--data-dir") {
			t.Fatalf("error %v", err)
		}
		if !r.running || r.installed(t) != "v0.3.7" {
			t.Error("the service was touched")
		}
	})
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestUpgradeWithoutServiceReplacesBinaryOnly(t *testing.T) {
	r := newUpgradeRig(t, "v0.3.7", "v0.3.8")
	r.running = false
	if err := r.u.run(r.options()); err != nil {
		t.Fatal(err)
	}
	if r.installed(t) != "v0.3.8" || !strings.Contains(r.out.String(), "Restart AnubisWatch") {
		t.Fatalf("output %s", &r.out)
	}
	if v, err := binaryVersion(previousPath(r.target)); err != nil || v != "v0.3.7" {
		t.Errorf("previous binary: %s, %v", v, err)
	}
}

func TestParseUpgradeOptions(t *testing.T) {
	opts, _, err := parseUpgradeOptions([]string{"--version=0.4.0", "--service", "mon", "--no-backup"})
	if err != nil || opts.Version != "v0.4.0" || opts.Service != "mon" || !opts.NoBackup {
		t.Fatalf("%+v, %v", opts, err)
	}
	for _, args := range [][]string{{"--version"}, {"--nope"}, {"--version", "../x"}, {"--target="}} {
		if _, _, err := parseUpgradeOptions(args); err == nil {
			t.Errorf("%v was accepted", args)
		}
	}
}

// The installer carries the unit inline so that curl | bash needs one file.
func TestInstallerEmbedsServiceUnit(t *testing.T) {
	unit, err := os.ReadFile("../../configs/anubis.service")
	if err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile("../../install.sh")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(script), string(unit)) {
		t.Error("install.sh and configs/anubis.service differ")
	}
}
