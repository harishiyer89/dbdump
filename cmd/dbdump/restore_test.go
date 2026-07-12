package main

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

func TestReadSQLStatements(t *testing.T) {
	content := `-- dbdump: ClickHouse dump of database "shop"
-- generated: 2026-07-12T00:00:00Z

CREATE DATABASE IF NOT EXISTS shop;

-- ----------------------------
-- Table: shop.customers (MergeTree)
-- ----------------------------
CREATE TABLE shop.customers (id UInt32) ENGINE = MergeTree ORDER BY id;
`
	dir := t.TempDir()
	path := filepath.Join(dir, "schema.sql")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	stmts, err := readSQLStatements(path)
	if err != nil {
		t.Fatalf("readSQLStatements: %v", err)
	}
	want := []string{
		"CREATE DATABASE IF NOT EXISTS shop",
		"CREATE TABLE shop.customers (id UInt32) ENGINE = MergeTree ORDER BY id",
	}
	if !reflect.DeepEqual(stmts, want) {
		t.Errorf("got %#v, want %#v", stmts, want)
	}
}

func TestFindNativeFiles(t *testing.T) {
	dir := t.TempDir()
	mustMkdir(t, filepath.Join(dir, "shop"))
	mustMkdir(t, filepath.Join(dir, "billing"))
	mustWriteFile(t, filepath.Join(dir, "shop", "customers.native"), "x")
	mustWriteFile(t, filepath.Join(dir, "shop", "orders.native"), "x")
	mustWriteFile(t, filepath.Join(dir, "billing", "invoices.native"), "x")
	mustWriteFile(t, filepath.Join(dir, "shop", "notes.txt"), "not a native file")

	files, err := findNativeFiles(dir)
	if err != nil {
		t.Fatalf("findNativeFiles: %v", err)
	}

	type pair struct{ db, table string }
	var got []pair
	for _, f := range files {
		got = append(got, pair{f.Database, f.Table})
	}
	sort.Slice(got, func(i, j int) bool {
		if got[i].db != got[j].db {
			return got[i].db < got[j].db
		}
		return got[i].table < got[j].table
	})

	want := []pair{
		{"billing", "invoices"},
		{"shop", "customers"},
		{"shop", "orders"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v, want %#v", got, want)
	}
}

func mustMkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func mustWriteFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
