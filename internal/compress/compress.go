// Package compress wraps an output file with a streaming gzip/zip
// compressor, shared by the SQL output path (cmd/dbdump) and the
// ClickHouse Native-format output path (internal/dumper/clickhouse),
// both of which need the same "compress as written, not as a separate
// pass afterward" behavior.
package compress

import (
	"archive/zip"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/harishiyer89/dbdump/internal/config"
)

// Open creates the output file at path and, if compression is requested,
// wraps it with a streaming compressor so data is compressed
// incrementally as the caller writes it -- not buffered in full and
// compressed as a separate pass afterward. It returns the writer to
// write to and the actual on-disk path (which may differ from path if a
// compression extension had to be appended).
func Open(path string, compression config.Compression) (io.WriteCloser, string, error) {
	switch compression {
	case config.CompressionGzip:
		path = EnsureExt(path, ".gz")
		f, err := CreatePrivate(path)
		if err != nil {
			return nil, "", err
		}
		return &gzipWriteCloser{gz: gzip.NewWriter(f), f: f}, path, nil

	case config.CompressionZip:
		path = EnsureExt(path, ".zip")
		f, err := CreatePrivate(path)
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
		f, err := CreatePrivate(path)
		if err != nil {
			return nil, "", err
		}
		return f, path, nil
	}
}

// EnsureExt appends ext to path if it doesn't already end with it.
func EnsureExt(path, ext string) string {
	if strings.HasSuffix(path, ext) {
		return path
	}
	return path + ext
}

// InsertSuffix inserts "_<suffix>" before base's extension, so a name
// derived from base (a per-database output file, a per-table split-out
// file, ...) stays distinct and self-describing rather than colliding
// with or shadowing the original.
func InsertSuffix(base, suffix string) string {
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	return fmt.Sprintf("%s_%s%s", stem, suffix, ext)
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
