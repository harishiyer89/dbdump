package compress

import (
	"os"
	"path/filepath"
	"testing"
)

// Bug 0001: a failed dump must be able to remove every file it created.

func TestCreated_RemoveAll(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.dbdata")
	b := filepath.Join(dir, "a_orders.dbdata")
	keep := filepath.Join(dir, "unrelated.txt")
	for _, p := range []string{a, b, keep} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	var c Created
	c.Add(a)
	c.Add(b)
	if err := c.RemoveAll(); err != nil {
		t.Fatalf("RemoveAll: %v", err)
	}
	for _, p := range []string{a, b} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s still exists after RemoveAll", p)
		}
	}
	if _, err := os.Stat(keep); err != nil {
		t.Errorf("unrelated file was touched: %v", err)
	}
}

func TestCreated_RemoveAllIgnoresMissing(t *testing.T) {
	var c Created
	c.Add(filepath.Join(t.TempDir(), "never-created.zip"))
	if err := c.RemoveAll(); err != nil {
		t.Errorf("RemoveAll on a missing file: %v", err)
	}
}

func TestCreated_ZeroValueIsEmpty(t *testing.T) {
	var c Created
	if err := c.RemoveAll(); err != nil {
		t.Errorf("RemoveAll on empty Created: %v", err)
	}
	if len(c.Paths()) != 0 {
		t.Errorf("Paths() = %v, want empty", c.Paths())
	}
}
