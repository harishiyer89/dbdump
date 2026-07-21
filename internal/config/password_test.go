package config

import (
	"os"
	"testing"
	"time"
)

// TestResolvePassword_EnvVarTakesPrecedence checks the first (and most
// common, e.g. CI) resolution path: DBDR_PASSWORD is read before stdin
// is ever touched, so this doesn't need to fake a terminal or a pipe.
func TestResolvePassword_EnvVarTakesPrecedence(t *testing.T) {
	t.Setenv(passwordEnvVar, "secret-from-env")

	got, err := ResolvePassword()
	if err != nil {
		t.Fatalf("ResolvePassword: %v", err)
	}
	if got != "secret-from-env" {
		t.Errorf("ResolvePassword() = %q, want %q", got, "secret-from-env")
	}
}

// TestResolvePassword_StdinPipeFallback checks the non-terminal stdin
// path: with no env var set, a piped (non-tty) stdin is read as a single
// line, trimmed of its trailing newline -- the shape `echo "$SECRET" |
// dbdr ...` relies on.
func TestResolvePassword_StdinPipeFallback(t *testing.T) {
	t.Setenv(passwordEnvVar, "")

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	origStdin := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = origStdin }()

	if _, err := w.WriteString("secret-from-stdin\n"); err != nil {
		t.Fatalf("write to pipe: %v", err)
	}
	w.Close()

	done := make(chan struct{})
	var got string
	var resolveErr error
	go func() {
		got, resolveErr = ResolvePassword()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("ResolvePassword did not return -- likely blocked on a terminal prompt instead of reading the piped stdin")
	}

	if resolveErr != nil {
		t.Fatalf("ResolvePassword: %v", resolveErr)
	}
	if got != "secret-from-stdin" {
		t.Errorf("ResolvePassword() = %q, want %q", got, "secret-from-stdin")
	}
}
