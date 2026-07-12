package clickhouse

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"

	"github.com/littlebitlabs/dbdump/internal/config"
)

// DumpNative writes each dumpable entity's data as a ClickHouse
// Native-format file into outputDir/<database>/<table>.native.
//
// Native format is the columnar block format ClickHouse's own wire
// protocol already uses, so extracting it is close to a pure byte copy:
// no per-row scanning, reflection, or text formatting on our end. That
// speed comes at a cost -- because we never decode the bytes, we can't
// read "the last row's key" out of them the way the SQL data path does
// for its cursor-based pagination. So large tables are split differently
// here: into a fixed set of non-overlapping key ranges computed once
// up front (via ORDER-BY-and-OFFSET sampling of the sorting key, not
// dependent on any previous chunk's result), each fetched as its own
// query and appended to the file. Since the ranges don't depend on each
// other, a failed range is trivially safe to retry (same bounds, same
// query) and could in principle be fetched concurrently (not done yet).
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
		path := filepath.Join(dbDir, e.Name+".native")
		if err := dumpEntityNative(ctx, d, client, e, cfg, path); err != nil {
			return written, fmt.Errorf("%s.%s: %w", e.Database, e.Name, err)
		}
		written = append(written, path)
	}

	return written, nil
}

func dumpEntityNative(ctx context.Context, d *Dumper, client *http.Client, e *entity, cfg *config.Config, path string) error {
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("create %q: %w", path, err)
	}
	defer f.Close()

	keyExprs := splitTopLevelExpressions(e.SortingKey)
	if len(keyExprs) == 0 {
		return fetchRangeNative(ctx, client, cfg, e, "", f)
	}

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
	if numRanges == 1 {
		return fetchRangeNative(ctx, client, cfg, e, "", f)
	}

	boundaries, err := computeRangeBoundaries(ctx, d.conn, e, keyExprs, rowCount, numRanges)
	if err != nil {
		return fmt.Errorf("compute range boundaries: %w", err)
	}

	keyList := strings.Join(keyExprs, ", ")
	for _, predicate := range buildRangePredicates(keyList, boundaries) {
		if err := fetchRangeNative(ctx, client, cfg, e, predicate, f); err != nil {
			return err
		}
	}
	return nil
}

// computeRangeBoundaries samples the table's sorting key at numRanges-1
// evenly-spaced offsets (via ORDER BY ... LIMIT 1 OFFSET n) to split it
// into numRanges non-overlapping ranges without needing to decode any
// data. Each boundary is a tuple of already-SQL-literal-formatted values
// (one per key expression), ready to embed directly into a WHERE clause.
// A long run of duplicate key values spanning a sampled offset collapses
// into a single boundary rather than a zero-width range.
func computeRangeBoundaries(ctx context.Context, conn driver.Conn, e *entity, keyExprs []string, rowCount uint64, numRanges int) ([][]string, error) {
	keyList := strings.Join(keyExprs, ", ")

	var boundaries [][]string
	for i := 1; i < numRanges; i++ {
		offset := rowCount * uint64(i) / uint64(numRanges)
		query := fmt.Sprintf("SELECT %s FROM %s.%s ORDER BY %s LIMIT 1 OFFSET %d",
			keyList, quoteIdent(e.Database), quoteIdent(e.Name), keyList, offset)

		literals, err := sampleBoundary(ctx, conn, query)
		if err != nil {
			return nil, fmt.Errorf("sample boundary %d/%d: %w", i, numRanges, err)
		}
		if literals == nil {
			break // fewer physical rows than expected at this offset; stop early
		}
		if len(boundaries) == 0 || !equalLiterals(boundaries[len(boundaries)-1], literals) {
			boundaries = append(boundaries, literals)
		}
	}

	return boundaries, nil
}

func sampleBoundary(ctx context.Context, conn driver.Conn, query string) ([]string, error) {
	rows, err := conn.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	columnTypes := rows.ColumnTypes()
	scanTypes := make([]reflect.Type, len(columnTypes))
	for i, ct := range columnTypes {
		scanTypes[i] = ct.ScanType()
	}

	if !rows.Next() {
		return nil, rows.Err()
	}

	dest := make([]any, len(scanTypes))
	for i, t := range scanTypes {
		dest[i] = reflect.New(t).Interface()
	}
	if err := rows.Scan(dest...); err != nil {
		return nil, err
	}

	literals := make([]string, len(dest))
	for i, d := range dest {
		literals[i] = formatValue(reflect.ValueOf(d).Elem().Interface())
	}
	return literals, rows.Err()
}

func equalLiterals(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// buildRangePredicates turns a sequence of boundary tuples into the WHERE
// predicates for the ranges between (and around) them: <= first, > prev
// AND <= next for each middle range, > last for the tail. A single
// unbounded range (empty predicate) is returned if there are no
// boundaries at all.
func buildRangePredicates(keyList string, boundaries [][]string) []string {
	if len(boundaries) == 0 {
		return []string{""}
	}

	predicates := make([]string, 0, len(boundaries)+1)
	predicates = append(predicates, fmt.Sprintf("(%s) <= (%s)", keyList, strings.Join(boundaries[0], ", ")))
	for i := 1; i < len(boundaries); i++ {
		predicates = append(predicates, fmt.Sprintf("(%s) > (%s) AND (%s) <= (%s)",
			keyList, strings.Join(boundaries[i-1], ", "), keyList, strings.Join(boundaries[i], ", ")))
	}
	predicates = append(predicates, fmt.Sprintf("(%s) > (%s)", keyList, strings.Join(boundaries[len(boundaries)-1], ", ")))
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
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	u := fmt.Sprintf("http://%s:%d/?database=%s&query=%s", cfg.Hostname, cfg.HTTPPort, url.QueryEscape(database), url.QueryEscape(query))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, f)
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
