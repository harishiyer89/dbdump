package main

import "testing"

func TestPerDatabasePath(t *testing.T) {
	cases := []struct {
		base, database, want string
	}{
		{"dump.sql", "analytics", "dump_analytics.sql"},
		{"dbdump_20260711_193000.sql", "billing", "dbdump_20260711_193000_billing.sql"},
		{"dump", "analytics", "dump_analytics"}, // no extension
	}
	for _, tc := range cases {
		if got := perDatabasePath(tc.base, tc.database); got != tc.want {
			t.Errorf("perDatabasePath(%q, %q) = %q, want %q", tc.base, tc.database, got, tc.want)
		}
	}
}

func TestEnsureExt(t *testing.T) {
	cases := []struct {
		path, ext, want string
	}{
		{"dump.sql", ".gz", "dump.sql.gz"},
		{"dump.sql.gz", ".gz", "dump.sql.gz"},
		{"dump.sql", ".zip", "dump.sql.zip"},
	}
	for _, tc := range cases {
		if got := ensureExt(tc.path, tc.ext); got != tc.want {
			t.Errorf("ensureExt(%q, %q) = %q, want %q", tc.path, tc.ext, got, tc.want)
		}
	}
}
