package main

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/littlebitlabs/dbdump/internal/compress"
	"github.com/littlebitlabs/dbdump/internal/config"
)

// openOutput creates the dump's output file at path, streaming through a
// compressor per cfg.Compression. See internal/compress for details.
func openOutput(path string, compression config.Compression) (io.WriteCloser, string, error) {
	return compress.Open(path, compression)
}

// ensureExt appends ext to path if it doesn't already end with it.
func ensureExt(path, ext string) string {
	return compress.EnsureExt(path, ext)
}

// perDatabasePath inserts "_<database>" before base's extension, so
// per-database output files derived from either a user-supplied --output
// or the computed default both get a distinct, self-describing name.
func perDatabasePath(base, database string) string {
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	return fmt.Sprintf("%s_%s%s", stem, database, ext)
}
