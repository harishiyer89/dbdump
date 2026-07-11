package main

import (
	"archive/zip"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/littlebitlabs/dbdump/internal/config"
)

// openOutput creates the dump's output file at path and, if compression is
// requested, wraps it with a streaming compressor so SQL text is
// compressed incrementally as dbdump writes it -- not buffered in full and
// compressed as a separate pass afterward. It returns the writer to pass
// to Dumper.Dump and the actual on-disk path (which may differ from path
// if a compression extension had to be appended).
func openOutput(path string, compression config.Compression) (io.WriteCloser, string, error) {
	switch compression {
	case config.CompressionGzip:
		path = ensureExt(path, ".gz")
		f, err := os.Create(path)
		if err != nil {
			return nil, "", err
		}
		return &gzipWriteCloser{gz: gzip.NewWriter(f), f: f}, path, nil

	case config.CompressionZip:
		path = ensureExt(path, ".zip")
		f, err := os.Create(path)
		if err != nil {
			return nil, "", err
		}
		entryName := strings.TrimSuffix(filepath.Base(path), ".zip")
		zw := zip.NewWriter(f)
		// A streamed entry (Method set, no pre-known size/CRC) makes
		// zip.Writer emit a data descriptor after the entry instead of
		// requiring the size up front -- compression still happens
		// incrementally as Write is called, only the small central
		// directory index is deferred to Close.
		entryWriter, err := zw.CreateHeader(&zip.FileHeader{
			Name:     entryName,
			Method:   zip.Deflate,
			Modified: time.Now(),
		})
		if err != nil {
			_ = zw.Close()
			_ = f.Close()
			return nil, "", err
		}
		return &zipWriteCloser{zw: zw, f: f, entry: entryWriter}, path, nil

	default:
		f, err := os.Create(path)
		if err != nil {
			return nil, "", err
		}
		return f, path, nil
	}
}

// ensureExt appends ext to path if it doesn't already end with it.
func ensureExt(path, ext string) string {
	if strings.HasSuffix(path, ext) {
		return path
	}
	return path + ext
}

// perDatabasePath inserts "_<database>" before base's extension, so
// per-database output files derived from either a user-supplied --output
// or the computed default both get a distinct, self-describing name.
func perDatabasePath(base, database string) string {
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	return fmt.Sprintf("%s_%s%s", stem, database, ext)
}

type gzipWriteCloser struct {
	gz *gzip.Writer
	f  *os.File
}

func (g *gzipWriteCloser) Write(p []byte) (int, error) { return g.gz.Write(p) }

func (g *gzipWriteCloser) Close() error {
	if err := g.gz.Close(); err != nil {
		_ = g.f.Close()
		return fmt.Errorf("finalize gzip stream: %w", err)
	}
	return g.f.Close()
}

type zipWriteCloser struct {
	zw    *zip.Writer
	f     *os.File
	entry io.Writer
}

func (z *zipWriteCloser) Write(p []byte) (int, error) { return z.entry.Write(p) }

func (z *zipWriteCloser) Close() error {
	if err := z.zw.Close(); err != nil {
		_ = z.f.Close()
		return fmt.Errorf("finalize zip archive: %w", err)
	}
	return z.f.Close()
}
