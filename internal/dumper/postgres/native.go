// Native-format support for Postgres: --format=native writes each table's
// data using Postgres's own binary COPY wire format instead of INSERT
// statements, the same value proposition as ClickHouse's Native format --
// no per-row text formatting/parsing, close to a raw server-side encode.
//
// Unlike ClickHouse, one connection can drive both metadata and data here
// (no separate HTTP port needed): pgx's PgConn.CopyTo/CopyFrom stream raw
// COPY bytes directly over the same protocol connection used for
// introspection.
//
// Chunking a large table works differently than both ClickHouse's
// quantiles()-pass and the SQL path's cursor pagination: Postgres tables
// have no equivalent of a MergeTree sorting key, so a table's primary key
// (or first usable unique index) is used as the split column instead, and
// range boundaries are read from pg_stats.histogram_bounds -- maintained
// by ANALYZE, so this is a metadata read, not a table scan, cheaper even
// than ClickHouse's single quantiles() pass. If the histogram is empty
// (e.g. the table was never analyzed, or is too small to get one), this
// falls back to percentile_disc(), a single aggregate pass, same shape as
// ClickHouse's own fallback for unsupported quantile types.
//
// One real wrinkle Postgres's binary format has that ClickHouse's Native
// format doesn't: each COPY TO STDOUT response is a complete, self
// contained stream with its own 19-byte header and 2-byte EOF trailer.
// Naively concatenating two ranges' raw output (the way ClickHouse's
// Native blocks can just be appended) produces a stream with a spurious
// mid-file EOF marker that Postgres's COPY FROM rejects outright
// ("received copy data after EOF marker") -- verified live against a real
// server before relying on it. So each range's header/trailer is stripped
// before appending it to the entry, and the entry gets exactly one
// header (written once, up front) and one trailer (written once, at the
// very end, after every range).
package postgres

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/harishiyer89/dbdump/internal/compress"
	"github.com/harishiyer89/dbdump/internal/config"
)

// maxNativeRanges bounds how many chunks a single table is split into,
// regardless of size -- same rationale as ClickHouse's identical constant.
const maxNativeRanges = 256

const defaultFetchBatchSize = 100_000

// pgCopyHeader is the fixed 19-byte preamble every Postgres binary COPY
// stream starts with: an 11-byte signature, a 4-byte flags field (always
// zero -- OIDs-in-data was the only defined flag bit, and OID system
// columns no longer exist), and a 4-byte header extension length (always
// zero -- nothing has ever used this). Verified against a real server
// (see the package doc) rather than assumed from the docs alone.
var pgCopyHeader = []byte("PGCOPY\n\xff\r\n\x00\x00\x00\x00\x00\x00\x00\x00\x00")

// pgCopyTrailer is the 2-byte end-of-data marker (-1 as an int16).
var pgCopyTrailer = []byte{0xff, 0xff}

// DumpNative writes each dumpable table's data into a single zip archive
// at zipPath, as one <database>/<schema>.<table>.native entry per table.
// Views have no storage; materialized views are excluded here too (see
// entity.hasData) since COPY is rejected against them -- Finalize
// repopulates them after restore instead.
func (d *Dumper) DumpNative(ctx context.Context, zipPath string, cfg *config.Config) (written []string, err error) {
	conn, err := d.ensureDB(ctx, cfg.Database)
	if err != nil {
		return nil, err
	}

	entities, err := introspect(ctx, conn)
	if err != nil {
		return nil, fmt.Errorf("postgres: introspect database %q: %w", cfg.Database, err)
	}
	if len(entities) == 0 {
		return nil, nil
	}

	ordered, _ := topoSort(entities)

	f, err := compress.CreatePrivate(zipPath)
	if err != nil {
		return nil, fmt.Errorf("create %q: %w", zipPath, err)
	}
	// On any failure the archive is removed, not left behind: a zip whose
	// central directory was written on the way out looks complete, and
	// `dbdr restore` would load its truncated entries (bug 0001).
	defer func() {
		closeErr := f.Close()
		if err == nil && closeErr != nil {
			err = fmt.Errorf("close %q: %w", zipPath, closeErr)
		}
		if err != nil {
			_ = os.Remove(zipPath)
			written = nil
		}
	}()

	zw := zip.NewWriter(f)
	method := zip.Store
	if cfg.Compression == config.CompressionZip {
		method = zip.Deflate
	}

	for _, e := range ordered {
		if !e.hasData() {
			continue
		}

		entryName := cfg.Database + "/" + e.Schema + "." + e.Name + ".native"
		entryWriter, err := zw.CreateHeader(&zip.FileHeader{
			Name:     entryName,
			Method:   method,
			Modified: time.Now(),
		})
		if err != nil {
			_ = zw.Close()
			return written, fmt.Errorf("create zip entry %q: %w", entryName, err)
		}

		if err := dumpEntityNative(ctx, conn, e, cfg, entryWriter); err != nil {
			_ = zw.Close()
			return written, fmt.Errorf("%s: %w", e.qualifiedName(), err)
		}
		written = append(written, entryName)
	}

	if err := zw.Close(); err != nil {
		return written, fmt.Errorf("finalize %q: %w", zipPath, err)
	}
	return written, nil
}

func dumpEntityNative(ctx context.Context, conn *pgx.Conn, e *entity, cfg *config.Config, dst io.Writer) error {
	if _, err := dst.Write(pgCopyHeader); err != nil {
		return err
	}

	if len(e.PrimaryKey) == 0 {
		if err := fetchRangeNative(ctx, conn, cfg, e, "", dst); err != nil {
			return err
		}
		_, err := dst.Write(pgCopyTrailer)
		return err
	}
	splitColRaw := e.PrimaryKey[0] // multi-column keys: splitting on the leading column still partitions every row into exactly one range
	splitCol := quoteIdent(splitColRaw)

	chunkSize := cfg.FetchBatchSize
	if chunkSize <= 0 {
		chunkSize = defaultFetchBatchSize
	}

	var rowCount int64
	countQuery := fmt.Sprintf("SELECT count(*) FROM %s", e.qualifiedName())
	if err := conn.QueryRow(ctx, countQuery).Scan(&rowCount); err != nil {
		return fmt.Errorf("count rows: %w", err)
	}

	numRanges := int(rowCount / int64(chunkSize))
	if numRanges < 1 {
		numRanges = 1
	}
	if numRanges > maxNativeRanges {
		numRanges = maxNativeRanges
	}
	if numRanges == 1 {
		if err := fetchRangeNative(ctx, conn, cfg, e, "", dst); err != nil {
			return err
		}
		_, err := dst.Write(pgCopyTrailer)
		return err
	}

	fmt.Fprintf(os.Stderr, "\n  %s: computing %d range boundaries on %s...", e.qualifiedName(), numRanges-1, splitCol)
	start := time.Now()
	boundaries, err := computeRangeBoundaries(ctx, conn, e, splitColRaw, splitCol, numRanges)
	if err != nil {
		fmt.Fprintln(os.Stderr)
		return fmt.Errorf("compute range boundaries: %w", err)
	}
	fmt.Fprintf(os.Stderr, " done in %s\n", time.Since(start).Round(time.Millisecond))

	predicates := buildRangePredicates(splitCol, boundaries)
	for i, predicate := range predicates {
		fmt.Fprintf(os.Stderr, "  %s: range %d/%d...", e.qualifiedName(), i+1, len(predicates))
		rangeStart := time.Now()
		if err := fetchRangeNative(ctx, conn, cfg, e, predicate, dst); err != nil {
			fmt.Fprintln(os.Stderr)
			return err
		}
		fmt.Fprintf(os.Stderr, " done in %s\n", time.Since(rangeStart).Round(time.Millisecond))
	}

	_, err = dst.Write(pgCopyTrailer)
	return err
}

// computeRangeBoundaries splits the table into numRanges ranges using
// splitCol's values. It first tries pg_stats.histogram_bounds (already
// maintained by ANALYZE -- a metadata read, not a table scan); if that's
// empty (never analyzed, or too small/uniform a table to get one), it
// falls back to a single percentile_disc() aggregate pass, which is still
// just one query regardless of how many boundaries are requested.
func computeRangeBoundaries(ctx context.Context, conn *pgx.Conn, e *entity, splitColRaw, splitCol string, numRanges int) ([]string, error) {
	levels := make([]string, numRanges-1)
	for i := 1; i < numRanges; i++ {
		levels[i-1] = strconv.FormatFloat(float64(i)/float64(numRanges), 'f', -1, 64)
	}
	levelsList := strings.Join(levels, ",")

	var histText *string
	err := conn.QueryRow(ctx,
		`SELECT histogram_bounds::text FROM pg_stats WHERE schemaname = $1 AND tablename = $2 AND attname = $3`,
		e.Schema, e.Name, splitColRaw,
	).Scan(&histText)
	if err != nil {
		return nil, fmt.Errorf("query pg_stats: %w", err)
	}
	if histText != nil {
		bounds := parsePGArrayLiteral(*histText)
		if usable := pickEvenBoundaries(bounds, numRanges); len(usable) > 0 {
			return usable, nil
		}
	}

	// Fallback: histogram_bounds was empty/unusable -- compute exact
	// percentiles directly, one aggregate pass over the table.
	var raw string
	query := fmt.Sprintf("SELECT (percentile_disc(ARRAY[%s]) WITHIN GROUP (ORDER BY %s))::text FROM %s",
		levelsList, splitCol, e.qualifiedName())
	if err := conn.QueryRow(ctx, query).Scan(&raw); err != nil {
		return nil, fmt.Errorf("percentile_disc: %w", err)
	}
	return dedupeBoundaries(parsePGArrayLiteral(raw)), nil
}

// pickEvenBoundaries picks numRanges-1 boundaries, evenly spaced, out of
// a histogram's bounds (which may have a different bucket count than
// requested -- default_statistics_target controls that independently of
// --fetch-batch-size). Returns nil if bounds has too few distinct usable
// values to be worth chunking on.
func pickEvenBoundaries(bounds []string, numRanges int) []string {
	if len(bounds) < 2 {
		return nil
	}
	want := numRanges - 1
	if want >= len(bounds) {
		return dedupeBoundaries(bounds)
	}
	picked := make([]string, 0, want)
	for i := 1; i <= want; i++ {
		idx := i * (len(bounds) - 1) / (want + 1)
		picked = append(picked, bounds[idx])
	}
	return dedupeBoundaries(picked)
}

func dedupeBoundaries(bounds []string) []string {
	var out []string
	for _, b := range bounds {
		if len(out) > 0 && out[len(out)-1] == b {
			continue
		}
		out = append(out, b)
	}
	return out
}

// buildRangePredicates mirrors ClickHouse's function of the same name:
// turns boundary values into non-overlapping WHERE predicates. Every
// boundary is embedded as a quoted string literal -- Postgres implicitly
// casts a string literal to whatever the comparison needs (numeric, date,
// uuid, ...), verified live, so there's no need to know splitCol's
// concrete type here.
func buildRangePredicates(splitCol string, boundaries []string) []string {
	if len(boundaries) == 0 {
		return []string{""}
	}
	lits := make([]string, len(boundaries))
	for i, b := range boundaries {
		lits[i] = quoteLiteral(b)
	}

	predicates := make([]string, 0, len(lits)+1)
	predicates = append(predicates, fmt.Sprintf("%s <= %s", splitCol, lits[0]))
	for i := 1; i < len(lits); i++ {
		predicates = append(predicates, fmt.Sprintf("%s > %s AND %s <= %s", splitCol, lits[i-1], splitCol, lits[i]))
	}
	predicates = append(predicates, fmt.Sprintf("%s > %s", splitCol, lits[len(lits)-1]))
	return predicates
}

// fetchRangeNative fetches one range's data in binary COPY format and
// appends its row data (header/trailer stripped -- see the package doc)
// to dst. The response is buffered in full before being written to dst,
// so a failed attempt never leaves partial/corrupt bytes in the output --
// a retry re-issues the exact same (static) query.
func fetchRangeNative(ctx context.Context, conn *pgx.Conn, cfg *config.Config, e *entity, predicate string, dst io.Writer) error {
	query := fmt.Sprintf("SELECT * FROM %s", e.qualifiedName())
	if predicate != "" {
		query += " WHERE " + predicate
	}
	copyQuery := fmt.Sprintf("COPY (%s) TO STDOUT (FORMAT binary)", query)

	maxAttempts := cfg.FetchRetries + 1
	if maxAttempts < 1 {
		maxAttempts = 1
	}

	var buf bytes.Buffer
	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		buf.Reset()
		_, err := conn.PgConn().CopyTo(ctx, &buf, copyQuery)
		if err == nil {
			b := buf.Bytes()
			if len(b) < len(pgCopyHeader)+len(pgCopyTrailer) {
				return fmt.Errorf("unexpectedly short COPY response (%d bytes)", len(b))
			}
			body := b[len(pgCopyHeader) : len(b)-len(pgCopyTrailer)]
			_, werr := dst.Write(body)
			return werr
		}
		lastErr = err
		if attempt == maxAttempts {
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

// RestoreNative loads a binary-COPY-format data stream into
// schema.table via COPY FROM STDIN, for `dbdump restore`. open is called
// fresh for each retry attempt, so no seekable stream is required.
func (d *Dumper) RestoreNative(ctx context.Context, cfg *config.Config, database, table string, open func() (io.ReadCloser, error)) error {
	conn, err := d.ensureDB(ctx, database)
	if err != nil {
		return err
	}

	schema, name, ok := strings.Cut(table, ".")
	if !ok {
		schema, name = "public", table
	}
	target := quoteIdent(schema) + "." + quoteIdent(name)
	query := fmt.Sprintf("COPY %s FROM STDIN (FORMAT binary)", target)

	maxAttempts := cfg.FetchRetries + 1
	if maxAttempts < 1 {
		maxAttempts = 1
	}

	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		err := copyFromOpen(ctx, conn, query, open)
		if err == nil {
			return nil
		}
		lastErr = err
		if attempt == maxAttempts {
			return fmt.Errorf("load %s (attempt %d/%d): %w", target, attempt, maxAttempts, err)
		}

		backoff := time.Duration(1<<uint(attempt-1)) * time.Second
		if backoff > 30*time.Second {
			backoff = 30 * time.Second
		}
		time.Sleep(backoff)
	}
	return lastErr
}

func copyFromOpen(ctx context.Context, conn *pgx.Conn, query string, open func() (io.ReadCloser, error)) error {
	r, err := open()
	if err != nil {
		return err
	}
	defer r.Close()

	_, err = conn.PgConn().CopyFrom(ctx, r, query)
	return err
}
