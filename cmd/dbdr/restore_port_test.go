package main

import "testing"

// Bug 0004: restore must pick its default port by engine, like the dump
// command and list-databases do.
func TestParseRestoreArgs_DefaultPortByEngine(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want int
	}{
		{"clickhouse default (TLS)", []string{"-un=u", "-s=x.sql"}, 9440},
		{"clickhouse --tls=disable", []string{"-un=u", "--tls=disable", "-s=x.sql"}, 9000},
		{"postgres default", []string{"-un=u", "-e=postgres", "-s=x.sql"}, 5432},
		{"postgres long engine flag", []string{"-un=u", "--engine=postgres", "-s=x.sql"}, 5432},
		{"mysql default", []string{"-un=u", "-e=mysql", "-s=x.sql"}, 3306},
		{"explicit -pn wins", []string{"-un=u", "-e=postgres", "-pn=6543", "-s=x.sql"}, 6543},
		{"explicit --port-number wins", []string{"-un=u", "--port-number=7000", "-s=x.sql"}, 7000},
	}
	for _, c := range cases {
		ra, err := parseRestoreArgs(c.args)
		if err != nil {
			t.Fatalf("%s: parseRestoreArgs: %v", c.name, err)
		}
		if ra.Port != c.want {
			t.Errorf("%s: Port = %d, want %d", c.name, ra.Port, c.want)
		}
	}
}

func TestParseRestoreArgs_HTTPPortFollowsTLS(t *testing.T) {
	ra, _ := parseRestoreArgs([]string{"-un=u", "-s=x.sql"})
	if ra.HTTPPort != 8443 {
		t.Errorf("HTTPPort = %d, want 8443 (TLS on by default)", ra.HTTPPort)
	}
	ra, _ = parseRestoreArgs([]string{"-un=u", "--tls=disable", "-s=x.sql"})
	if ra.HTTPPort != 8123 {
		t.Errorf("HTTPPort = %d, want 8123 with --tls=disable", ra.HTTPPort)
	}
	if ra.TLS.Mode != "disable" {
		t.Errorf("TLS.Mode = %q, want disable", ra.TLS.Mode)
	}
}

func TestParseListDatabasesArgs_DefaultPortByEngine(t *testing.T) {
	la, err := parseListDatabasesArgs([]string{"-un=u", "-e=postgres"})
	if err != nil {
		t.Fatal(err)
	}
	if la.Port != 5432 {
		t.Errorf("Port = %d, want 5432", la.Port)
	}
	la, _ = parseListDatabasesArgs([]string{"-un=u"})
	if la.Port != 9440 || la.TLS.Mode != "verify-full" {
		t.Errorf("clickhouse: Port = %d TLS = %q, want 9440 verify-full", la.Port, la.TLS.Mode)
	}
}
