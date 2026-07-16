package config

import (
	"errors"
	"flag"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
)

// captureUsage runs Parse(args) (expected to fail with flag.ErrHelp) and
// returns whatever it wrote to stderr.
func captureUsage(t *testing.T, args []string) string {
	t.Helper()

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	origStderr := os.Stderr
	os.Stderr = w
	defer func() { os.Stderr = origStderr }()

	_, parseErr := Parse(args)

	w.Close()
	out, _ := io.ReadAll(r)

	if !errors.Is(parseErr, flag.ErrHelp) {
		t.Fatalf("Parse(%v) error = %v, want flag.ErrHelp", args, parseErr)
	}
	return string(out)
}

// TestParse_NoArgsPrintsFullUsage guards against a bug where invoking
// Parse with zero args short-circuited to fs.Usage() before any flags had
// been registered via fs.StringVar/fs.BoolVar, so fs.PrintDefaults (called
// at the end of printUsage) silently printed nothing -- a bare `dbdump`
// invocation showed the handwritten usage text but was missing the
// alphabetical per-flag defaults section that `dbdump -h` still showed.
func TestParse_NoArgsPrintsFullUsage(t *testing.T) {
	noArgsOutput := captureUsage(t, nil)
	helpOutput := captureUsage(t, []string{"-h"})

	if noArgsOutput != helpOutput {
		t.Errorf("no-args usage output differs from -h usage output:\n--- no-args ---\n%s\n--- -h ---\n%s", noArgsOutput, helpOutput)
	}

	groupedIdx := strings.Index(noArgsOutput, "Connection:")
	rawListIdx := strings.Index(noArgsOutput, "All flags:")
	examplesIdx := strings.Index(noArgsOutput, "Examples:")

	if groupedIdx == -1 || rawListIdx == -1 || examplesIdx == -1 {
		t.Fatalf("usage output is missing a section (grouped options / raw flag list / examples):\n%s", noArgsOutput)
	}
	if !(groupedIdx < rawListIdx && rawListIdx < examplesIdx) {
		t.Errorf("usage sections out of order: want grouped options, then raw flag list, then examples; got indices %d, %d, %d", groupedIdx, rawListIdx, examplesIdx)
	}

	if !strings.Contains(noArgsOutput, "-split-dump-per-database") {
		t.Errorf("usage output is missing the fs.PrintDefaults() flag list:\n%s", noArgsOutput)
	}
}

func TestParse_CommaSeparatedDatabases(t *testing.T) {
	cfg, err := Parse([]string{"-db=a, b ,c", "-un=default"})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	want := []string{"a", "b", "c"}
	if !reflect.DeepEqual(cfg.Databases, want) {
		t.Errorf("Databases = %v, want %v (whitespace around commas should be trimmed)", cfg.Databases, want)
	}
	if cfg.Database != "a" {
		t.Errorf("Database = %q, want %q (first entry, used as the initial connect target)", cfg.Database, "a")
	}
}

func TestParse_SingleDatabaseBackwardCompatible(t *testing.T) {
	cfg, err := Parse([]string{"-db=analytics", "-un=default"})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !reflect.DeepEqual(cfg.Databases, []string{"analytics"}) {
		t.Errorf("Databases = %v, want [analytics]", cfg.Databases)
	}
	if cfg.Database != "analytics" {
		t.Errorf("Database = %q, want analytics", cfg.Database)
	}
}

func TestParse_DatabaseRequired(t *testing.T) {
	_, err := Parse([]string{"-un=default"})
	if err == nil {
		t.Fatal("expected an error when -db is missing")
	}
}

func TestParse_SplitInsertSizeUnsetMeansSingleRowInserts(t *testing.T) {
	cfg, err := Parse([]string{"-db=analytics", "-un=default"})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if cfg.SplitInsert {
		t.Error("expected SplitInsert to be false when -sis is not passed")
	}
}

func TestParse_SplitInsertSizeEnablesBatching(t *testing.T) {
	cfg, err := Parse([]string{"-db=analytics", "-un=default", "-sis=200"})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !cfg.SplitInsert {
		t.Error("expected SplitInsert to be true when -sis is passed")
	}
	if cfg.SplitInsertSize != 200 {
		t.Errorf("SplitInsertSize = %d, want 200", cfg.SplitInsertSize)
	}
}

func TestParse_SchemaOnlyAndDataOnlyMutuallyExclusive(t *testing.T) {
	_, err := Parse([]string{"-db=analytics", "-un=default", "-so", "-do"})
	if err == nil {
		t.Fatal("expected an error when both -so and -do are set")
	}
}

func TestParse_DataOnlyAlone(t *testing.T) {
	cfg, err := Parse([]string{"-db=analytics", "-un=default", "-do"})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !cfg.DataOnly {
		t.Error("expected DataOnly to be true")
	}
	if cfg.SchemaOnly {
		t.Error("expected SchemaOnly to remain false")
	}
}

func TestParse_FormatNativeRequiresDataOnly(t *testing.T) {
	_, err := Parse([]string{"-db=analytics", "-un=default", "-fmt=native"})
	if err == nil {
		t.Fatal("expected an error when --format=native is set without --data-only")
	}
}

func TestParse_FormatNativeWithDataOnly(t *testing.T) {
	cfg, err := Parse([]string{"-db=analytics", "-un=default", "-do", "-fmt=native"})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if cfg.Format != FormatNative {
		t.Errorf("Format = %q, want %q", cfg.Format, FormatNative)
	}
	if cfg.HTTPPort != 8123 {
		t.Errorf("HTTPPort = %d, want default 8123", cfg.HTTPPort)
	}
	if !strings.HasPrefix(cfg.Output, "dbdump_native_") {
		t.Errorf("expected default native output to be a directory named dbdump_native_..., got %q", cfg.Output)
	}
}

func TestParse_FormatDefaultsToSQL(t *testing.T) {
	cfg, err := Parse([]string{"-db=analytics", "-un=default"})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if cfg.Format != FormatSQL {
		t.Errorf("Format = %q, want %q", cfg.Format, FormatSQL)
	}
}

func TestParse_InvalidFormat(t *testing.T) {
	_, err := Parse([]string{"-db=analytics", "-un=default", "-do", "-fmt=parquet"})
	if err == nil {
		t.Fatal("expected an error for an unsupported --format value")
	}
}

func TestParse_CustomHTTPPort(t *testing.T) {
	cfg, err := Parse([]string{"-db=analytics", "-un=default", "-do", "-fmt=native", "-hport=8124"})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if cfg.HTTPPort != 8124 {
		t.Errorf("HTTPPort = %d, want 8124", cfg.HTTPPort)
	}
}

func TestParse_DatabaseAll(t *testing.T) {
	cases := []string{"all", "ALL", "All", " all "}
	for _, raw := range cases {
		t.Run(raw, func(t *testing.T) {
			cfg, err := Parse([]string{"-db=" + raw, "-un=default"})
			if err != nil {
				t.Fatalf("Parse(-db=%q): %v", raw, err)
			}
			if !cfg.AllDatabases {
				t.Errorf("expected AllDatabases to be true for -db=%q", raw)
			}
			if len(cfg.Databases) != 0 {
				t.Errorf("expected Databases to be empty (resolved later), got %v", cfg.Databases)
			}
			if cfg.Output == "" {
				t.Error("expected a non-empty default output path")
			}
		})
	}
}

func TestParse_DatabaseAllCombinedWithOthersIsAnError(t *testing.T) {
	_, err := Parse([]string{"-db=all,analytics", "-un=default"})
	if err == nil {
		t.Fatal("expected an error when -db=all is combined with other database names")
	}
}

func TestParse_SplitDumpPerDatabaseDefaultsTrue(t *testing.T) {
	cfg, err := Parse([]string{"-db=a,b", "-un=default"})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !cfg.SplitDumpPerDatabase {
		t.Error("expected SplitDumpPerDatabase to default to true")
	}
}

func TestParse_SplitDumpPerDatabaseExplicitFalseSticks(t *testing.T) {
	cfg, err := Parse([]string{"-db=a,b", "-un=default", "-sdpd=false"})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if cfg.SplitDumpPerDatabase {
		t.Error("expected an explicit -sdpd=false to stick, not get overridden back to the long-form flag's default true")
	}
}

func TestParse_SplitDumpPerDatabaseLongFormExplicitFalse(t *testing.T) {
	cfg, err := Parse([]string{"-db=a,b", "-un=default", "-split-dump-per-database=false"})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if cfg.SplitDumpPerDatabase {
		t.Error("expected an explicit --split-dump-per-database=false to stick")
	}
}

func TestParse_DefaultOutputNaming(t *testing.T) {
	cases := []struct {
		name       string
		args       []string
		wantSuffix string
	}{
		{"single database", []string{"-db=analytics", "-un=default"}, ""},
		{"multi database split (default)", []string{"-db=a,b", "-un=default"}, ""},
		{"multi database combined", []string{"-db=a,b", "-un=default", "-sdpd=false"}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := Parse(tc.args)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if cfg.Output == "" {
				t.Error("expected a non-empty default output path")
			}
		})
	}
}

func TestSplitDatabases(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"a", []string{"a"}},
		{"a,b,c", []string{"a", "b", "c"}},
		{" a , b ,, c ", []string{"a", "b", "c"}},
	}
	for _, tc := range cases {
		got := splitDatabases(tc.in)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("splitDatabases(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}
