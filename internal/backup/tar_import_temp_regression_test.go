package backup

import (
	"archive/tar"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

type tarTestRestoreStorage struct {
	mockStorage
}

func (s *tarTestRestoreStorage) SaveSoul(context.Context, *core.Soul) error             { return nil }
func (s *tarTestRestoreStorage) SaveWorkspace(context.Context, *core.Workspace) error   { return nil }
func (s *tarTestRestoreStorage) SaveAlertChannel(*core.AlertChannel) error              { return nil }
func (s *tarTestRestoreStorage) SaveAlertRule(*core.AlertRule) error                    { return nil }
func (s *tarTestRestoreStorage) SaveStatusPage(*core.StatusPage) error                  { return nil }
func (s *tarTestRestoreStorage) SaveJourney(context.Context, *core.JourneyConfig) error { return nil }
func (s *tarTestRestoreStorage) SaveSystemConfig(context.Context, string, []byte) error { return nil }

func buildBackupTar(t *testing.T, data []byte) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	if err := tw.WriteHeader(&tar.Header{
		Name:    "anubis_backup_20260101_000000.json",
		Size:    int64(len(data)),
		Mode:    0600,
		ModTime: time.Now(),
	}); err != nil {
		t.Fatalf("WriteHeader: %v", err)
	}
	if _, err := tw.Write(data); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	return &buf
}

func TestImportFromTarDoesNotFollowSymlinkOrClobberFixedTempFile(t *testing.T) {
	dir := t.TempDir()
	store := &tarTestRestoreStorage{}
	m := NewManager(store, dir, newTestLogger())
	if err := m.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	_, path, err := m.Create(context.Background(), Options{Compress: false})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}

	victim := filepath.Join(dir, "victim.txt")
	const victimOrig = "not ours"
	if err := os.WriteFile(victim, []byte(victimOrig), 0644); err != nil {
		t.Fatalf("write victim: %v", err)
	}
	planted := filepath.Join(m.backupsDir, "temp_restore.json")
	if err := os.Symlink(victim, planted); err != nil {
		t.Skipf("symlinks unsupported here: %v", err)
	}

	if err := m.ImportFromTar(store, buildBackupTar(t, raw), DefaultRestoreOptions()); err != nil {
		t.Fatalf("ImportFromTar: %v", err)
	}

	got, err := os.ReadFile(victim)
	if err != nil {
		t.Fatalf("read victim: %v", err)
	}
	if string(got) != victimOrig {
		t.Fatalf("symlink target was overwritten: %q", got)
	}
	if info, err := os.Lstat(planted); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("planted symlink was altered or removed: %v, %v", info, err)
	}

	// Concurrent imports must not collide or leave temporary files behind.
	var wg sync.WaitGroup
	errCh := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errCh <- m.ImportFromTar(&tarTestRestoreStorage{}, buildBackupTar(t, raw), DefaultRestoreOptions())
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			t.Fatalf("concurrent ImportFromTar failed: %v", err)
		}
	}

	entries, err := os.ReadDir(m.backupsDir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "temp_restore-") {
			t.Fatalf("leftover temporary restore file: %s", e.Name())
		}
	}
}
