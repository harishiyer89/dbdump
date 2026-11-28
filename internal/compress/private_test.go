//go:build unix

package compress

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/harishiyer89/dbdump/internal/config"
)

// Bug 0008: every artifact is owner-only, whatever the umask.

func withUmask(t *testing.T, mask int) {
	t.Helper()
	old := syscall.Umask(mask)
	t.Cleanup(func() { syscall.Umask(old) })
}

func modeOf(t *testing.T, p string) os.FileMode {
	t.Helper()
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Mode().Perm()
}

func TestCreatePrivateIsOwnerOnly(t *testing.T) {
	withUmask(t, 0o022)
	p := filepath.Join(t.TempDir(), "dump.sql")
	f, err := CreatePrivate(p)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if m := modeOf(t, p); m != 0o600 {
		t.Errorf("mode = %o, want 600", m)
	}
}

func TestCreatePrivateTightensExistingFile(t *testing.T) {
	withUmask(t, 0o022)
	p := filepath.Join(t.TempDir(), "old.sql")
	if err := os.WriteFile(p, []byte("old contents that must go"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := CreatePrivate(p)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if m := modeOf(t, p); m != 0o600 {
		t.Errorf("existing file mode = %o, want 600", m)
	}
	if b, _ := os.ReadFile(p); len(b) != 0 {
		t.Errorf("existing file not truncated: %q", b)
	}
}

func TestCreatePrivateMissingDirectory(t *testing.T) {
	if _, err := CreatePrivate(filepath.Join(t.TempDir(), "no", "such", "dir", "x.sql")); err == nil {
		t.Error("want an error for a missing directory")
	}
}

func TestOpenIsOwnerOnlyForEveryCompression(t *testing.T) {
	withUmask(t, 0o022)
	for _, c := range []config.Compression{config.CompressionNone, config.CompressionGzip, config.CompressionZip} {
		wc, path, err := Open(filepath.Join(t.TempDir(), "dump.sql"), c)
		if err != nil {
			t.Fatalf("%s: %v", c, err)
		}
		_, _ = wc.Write([]byte("x"))
		if err := wc.Close(); err != nil {
			t.Fatal(err)
		}
		if m := modeOf(t, path); m != 0o600 {
			t.Errorf("%s: mode = %o, want 600", c, m)
		}
	}
}
