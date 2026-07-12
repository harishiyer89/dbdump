package clickhouse

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"

	"github.com/littlebitlabs/dbdump/internal/compress"
	"github.com/littlebitlabs/dbdump/internal/config"
)

// maxNativeRanges bounds how many chunks a single table is split into,
// regardless of how large it is relative to --fetch-batch-size. Without
// this, a huge table with the default batch size could ask for thousands
// of quantile levels and thousands of sequential HTTP round trips; capping
// it just means each range is bigger, not that chunking stops working.
const maxNativeRanges = 256

// DumpNative writes each dumpable entity's data as a ClickHouse
// Native-format file into outputDir/<database>/<table>.native (with a
// compression extension appended if cfg.Compression is set).
//
// Native format is the columnar block format ClickHouse's own wire
// protocol already uses, so extracting it is close to a pure byte copy:
// no per-row scanning, reflection, or text formatting on our end. That
// speed comes at a cost -- because we never decode the bytes, we can't
// read "the last row's key" out of them the way the SQL data path does
// for its cursor-based pagination. So large tables are split differently
// here: into a fixed set of non-overlapping ranges on the table's leading
// sorting-key column, computed once up front via a single quantiles()
// aggregate pass (not dependent on any previous chunk's result), each
// fetched as its own query and appended to the file. Since the ranges
// don't depend on each other, a failed range is trivially safe to retry
// (same bounds, same query) and could in principle be fetched concurrently
// (not done yet).
func (d *Dumper) DumpNative(ctx context.Context, outputDir string, cfg *config.Config) ([]string, error) {
	if d.conn == nil {
		return nil, fmt.Errorf("clickhouse: not connected")
	}

	entities, err := introspect(ctx, d.conn, cfg.Database)
	if err != nil {
		return nil, fmt.Errorf("clickhouse: introspect database %q: %w", cfg.Database, err)
	}
	if len(entities) == 0 {
		return nil, nil
	}

	ordered, _ := topoSort(entities)
	mvTargets := mvTargetSet(ordered)

	dbDir := filepath.Join(outputDir, cfg.Database)
	if err := os.MkdirAll(dbDir, 0o755); err != nil {
		return nil, fmt.Errorf("create output directory %q: %w", dbDir, err)
	}

	client := &http.Client{}

	var written []string
	for _, e := range ordered {
		if !shouldDumpData(e, cfg.DumpMVData, mvTargets) {
			continue
		}
		basePath := filepath.Join(dbDir, e.Name+".native")
		wc, actualPath, err := compress.Open(basePath, cfg.Compression)
		if err != nil {
			return written, fmt.Errorf("create %q: %w", basePath, err)
		}
		err = dumpEntityNative(ctx, d, client, e, cfg, wc)
		closeErr := wc.Close()
		if err != nil {
			return written, fmt.Errorf("%s.%s: %w", e.Database, e.Name, err)
		}
		if closeErr != nil {
			return written, fmt.Errorf("%s.%s: finalize %q: %w", e.Database, e.Name, actualPath, closeErr)
		}
		written = append(written, actualPath)
	}

	return written, nil
}

func dumpEntityNative(ctx context.Context, d *Dumper, client *http.Client, e *entity, cfg *config.Config, dst io.Writer) error {
	keyExprs := splitTopLevelExpressions(e.SortingKey)
	if len(keyExprs) == 0 {
		return fetchRangeNative(ctx, client, cfg, e, "", dst)
	}
	splitExpr := keyExprs[0] // quantile aggregates take one expression; splitting on the leading key column is enough to partition every row into exactly one range

	chunkSize := cfg.FetchBatchSize
	if chunkSize <= 0 {
		chunkSize = defaultFetchBatchSize
	}

	var rowCount uint64
	countQuery := fmt.Sprintf("SELECT count() FROM %s.%s", quoteIdent(e.Database), quoteIdent(e.Name))
	if err := d.conn.QueryRow(ctx, countQuery).Scan(&rowCount); err != nil {
		return fmt.Errorf("count rows: %w", err)
	}

	numRanges := int(rowCount / uint64(chunkSize))
	if numRanges < 1 {
		numRanges = 1
	}
	if numRanges > maxNativeRanges {
		numRanges = maxNativeRanges
	}
	if numRanges == 1 {
		return fetchRangeNative(ctx, client, cfg, e, "", dst)
	}

	fmt.Fprintf(os.Stderr, "\n  %s.%s: computing %d range boundaries on %s...", e.Database, e.Name, numRanges-1, splitExpr)
	start := time.Now()
	boundaries, err := computeRangeBoundaries(ctx, d.conn, e, splitExpr, numRanges)
	if err != nil {
		if isUnsupportedQuantileType(err) {
			// quantiles() doesn't support this column's type (e.g. String
			// -- ILLEGAL_TYPE_OF_ARGUMENT). Falling back to a single
			// unchunked fetch is always correct, just not chunked; the
			// alternative (offset-sampling a huge table one row position
			// at a time) is what caused the regression this replaced.
			fmt.Fprintf(os.Stderr, " unsupported key type, falling back to a single unchunked fetch\n")
			return fetchRangeNative(ctx, client, cfg, e, "", dst)
		}
		fmt.Fprintln(os.Stderr)
		return fmt.Errorf("compute range boundaries: %w", err)
	}
	fmt.Fprintf(os.Stderr, " done in %s\n", time.Since(start).Round(time.Millisecond))

	predicates := buildRangePredicates(splitExpr, boundaries)
	for i, predicate := range predicates {
		fmt.Fprintf(os.Stderr, "  %s.%s: range %d/%d...", e.Database, e.Name, i+1, len(predicates))
		rangeStart := time.Now()
		if err := fetchRangeNative(ctx, client, cfg, e, predicate, dst); err != nil {
			fmt.Fprintln(os.Stderr)
			return err
		}
		fmt.Fprintf(os.Stderr, " done in %s\n", time.Since(rangeStart).Round(time.Millisecond))
	}
	return nil
}

// isUnsupportedQuantileType reports whether err looks like ClickHouse
// rejecting quantiles()'s argument type (e.g. String), as opposed to a
// transient/connection error that should propagate normally.
func isUnsupportedQuantileType(err error) bool {
	return strings.Contains(err.Error(), "ILLEGAL_TYPE_OF_ARGUMENT") ||
		strings.Contains(err.Error(), "Illegal type")
}

// computeRangeBoundaries splits the table into numRanges ranges by
// computing numRanges-1 approximate quantiles of splitExpr in a single
// aggregate query -- one pass over the table, not one query per boundary.
// (An earlier version sampled each boundary individually via `ORDER BY
// splitExpr LIMIT 1 OFFSET n`; since MergeTree's primary index accelerates
// range filtering, not row-position seeking, OFFSET still had to stream
// and discard roughly n rows each time. With hundreds or thousands of
// boundaries on a table with hundreds of millions of rows, that's
// quadratic-ish and can run for tens of minutes without producing a
// single byte of output -- exactly what quantiles() avoids by computing
// every boundary from one scan.)
func computeRangeBoundaries(ctx context.Context, conn driver.Conn, e *entity, splitExpr string, numRanges int) ([]string, error) {
	levels := make([]string, numRanges-1)
	for i := 1; i < numRanges; i++ {
		levels[i-1] = strconv.FormatFloat(float64(i)/float64(numRanges), 'f', -1, 64)
	}
	query := fmt.Sprintf("SELECT quantiles(%s)(%s) FROM %s.%s",
		strings.Join(levels, ", "), splitExpr, quoteIdent(e.Database), quoteIdent(e.Name))

	rows, err := conn.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	columnTypes := rows.ColumnTypes()
	if len(columnTypes) != 1 {
		return nil, fmt.Errorf("unexpected column count %d from quantiles()", len(columnTypes))
	}

	if !rows.Next() {
		return nil, rows.Err()
	}
	dest := reflect.New(columnTypes[0].ScanType())
	if err := rows.Scan(dest.Interface()); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	arr := dest.Elem()
	if arr.Kind() != reflect.Slice && arr.Kind() != reflect.Array {
		return nil, fmt.Errorf("expected an array result from quantiles(), got %s", arr.Kind())
	}

	var boundaries []string
	for i := 0; i < arr.Len(); i++ {
		literal := formatValue(arr.Index(i).Interface())
		if len(boundaries) > 0 && boundaries[len(boundaries)-1] == literal {
			continue // duplicate boundary (heavy skew in the key's distribution); collapses into the previous range
		}
		boundaries = append(boundaries, literal)
	}
	return boundaries, nil
}

// buildRangePredicates turns a sequence of boundary values for splitExpr
// into the WHERE predicates for the ranges between (and around) them: <=
// first, > prev AND <= next for each middle range, > last for the tail.
// A single unbounded range (empty predicate) is returned if there are no
// boundaries at all.
func buildRangePredicates(splitExpr string, boundaries []string) []string {
	if len(boundaries) == 0 {
		return []string{""}
	}

	predicates := make([]string, 0, len(boundaries)+1)
	predicates = append(predicates, fmt.Sprintf("%s <= %s", splitExpr, boundaries[0]))
	for i := 1; i < len(boundaries); i++ {
		predicates = append(predicates, fmt.Sprintf("%s > %s AND %s <= %s", splitExpr, boundaries[i-1], splitExpr, boundaries[i]))
	}
	predicates = append(predicates, fmt.Sprintf("%s > %s", splitExpr, boundaries[len(boundaries)-1]))
	return predicates
}

// fetchRangeNative fetches one range's data in Native format over HTTP and
// appends it to dst. The response is buffered in full before being
// written to dst, so a failed attempt never leaves partial/corrupt bytes
// in the output -- a retry re-issues the exact same (static) query.
func fetchRangeNative(ctx context.Context, client *http.Client, cfg *config.Config, e *entity, predicate string, dst io.Writer) error {
	query := fmt.Sprintf("SELECT * FROM %s.%s", quoteIdent(e.Database), quoteIdent(e.Name))
	if predicate != "" {
		query += " WHERE " + predicate
	}
	query += " FORMAT Native"

	maxAttempts := cfg.FetchRetries + 1
	if maxAttempts < 1 {
		maxAttempts = 1
	}

	var buf bytes.Buffer
	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		buf.Reset()
		err := httpFetchNative(ctx, client, cfg, e.Database, query, &buf)
		if err == nil {
			_, werr := dst.Write(buf.Bytes())
			return werr
		}
		lastErr = err
		if attempt == maxAttempts || !isRetryableErr(err) {
			return fmt.Errorf("fetch range (attempt %d/%d): %w", attempt, maxAttempts, err)
		}

		backoff := time.Duration(1<<uint(attempt-1)) * time.Second
		if backoff > 30*time.Second {
			backoff = 30 * time.Second
		}
		time.Sleep(backoff)
	}
	return lastErr
}

// RestoreNative loads a Native-format file at path into database.table via
// an HTTP INSERT, for `dbdump restore`. The file is streamed as the
// request body rather than read into memory first.
func (d *Dumper) RestoreNative(ctx context.Context, cfg *config.Config, database, table, path string) error {
	client := &http.Client{}
	query := fmt.Sprintf("INSERT INTO %s.%s FORMAT Native", quoteIdent(database), quoteIdent(table))

	maxAttempts := cfg.FetchRetries + 1
	if maxAttempts < 1 {
		maxAttempts = 1
	}

	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		err := httpInsertNative(ctx, client, cfg, database, query, path)
		if err == nil {
			return nil
		}
		lastErr = err
		if attempt == maxAttempts || !isRetryableErr(err) {
			return fmt.Errorf("load %s (attempt %d/%d): %w", path, attempt, maxAttempts, err)
		}

		backoff := time.Duration(1<<uint(attempt-1)) * time.Second
		if backoff > 30*time.Second {
			backoff = 30 * time.Second
		}
		time.Sleep(backoff)
	}
	return lastErr
}

func httpInsertNative(ctx context.Context, client *http.Client, cfg *config.Config, database, query, path string) error {
	r, err := openNativeSource(path)
	if err != nil {
		return err
	}
	defer r.Close()

	u := fmt.Sprintf("http://%s:%d/?database=%s&query=%s", cfg.Hostname, cfg.HTTPPort, url.QueryEscape(database), url.QueryEscape(query))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, r)
	if err != nil {
		return err
	}
	if cfg.Username != "" {
		req.SetBasicAuth(cfg.Username, cfg.Password)
	}

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("clickhouse http %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	_, err = io.Copy(io.Discard, resp.Body)
	return err
}

// openNativeSource opens path for RestoreNative, transparently decompressing
// if it's a .gz or .zip file (as DumpNative produces when --compress is
// set) so the bytes streamed to ClickHouse are always raw Native format --
// ClickHouse's HTTP interface has no notion of "this INSERT body is a zip
// archive," and relying on server-side Content-Encoding handling for gzip
// would work but not generalize to zip, so both are decompressed the same
// way here instead.
func openNativeSource(path string) (io.ReadCloser, error) {
	switch {
	case strings.HasSuffix(path, ".gz"):
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		gz, err := gzip.NewReader(f)
		if err != nil {
			f.Close()
			return nil, fmt.Errorf("open gzip %q: %w", path, err)
		}
		return &gzipReadCloser{gz: gz, f: f}, nil

	case strings.HasSuffix(path, ".zip"):
		zr, err := zip.OpenReader(path)
		if err != nil {
			return nil, fmt.Errorf("open zip %q: %w", path, err)
		}
		if len(zr.File) != 1 {
			zr.Close()
			return nil, fmt.Errorf("zip %q: expected exactly one entry, found %d", path, len(zr.File))
		}
		entry, err := zr.File[0].Open()
		if err != nil {
			zr.Close()
			return nil, fmt.Errorf("open zip entry in %q: %w", path, err)
		}
		return &zipReadCloser{entry: entry, zr: zr}, nil

	default:
		return os.Open(path)
	}
}

type gzipReadCloser struct {
	gz *gzip.Reader
	f  *os.File
}

func (g *gzipReadCloser) Read(p []byte) (int, error) { return g.gz.Read(p) }

func (g *gzipReadCloser) Close() error {
	gzErr := g.gz.Close()
	fErr := g.f.Close()
	if gzErr != nil {
		return gzErr
	}
	return fErr
}

type zipReadCloser struct {
	entry io.ReadCloser
	zr    *zip.ReadCloser
}

func (z *zipReadCloser) Read(p []byte) (int, error) { return z.entry.Read(p) }

func (z *zipReadCloser) Close() error {
	entryErr := z.entry.Close()
	zrErr := z.zr.Close()
	if entryErr != nil {
		return entryErr
	}
	return zrErr
}

func httpFetchNative(ctx context.Context, client *http.Client, cfg *config.Config, database, query string, dst io.Writer) error {
	u := fmt.Sprintf("http://%s:%d/?database=%s", cfg.Hostname, cfg.HTTPPort, url.QueryEscape(database))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, strings.NewReader(query))
	if err != nil {
		return err
	}
	if cfg.Username != "" {
		req.SetBasicAuth(cfg.Username, cfg.Password)
	}

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("clickhouse http %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	_, err = io.Copy(dst, resp.Body)
	return err
}
