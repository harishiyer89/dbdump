package clickhouse

import (
	"context"
	"fmt"
	"io"
	"reflect"
	"strings"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"

	"github.com/littlebitlabs/dbdump/internal/config"
)

// writeData streams all rows of e and writes them as INSERT statements.
func writeData(ctx context.Context, conn driver.Conn, w io.Writer, e *entity, cfg *config.Config) error {
	query := fmt.Sprintf("SELECT * FROM %s.%s", quoteIdent(e.Database), quoteIdent(e.Name))
	rows, err := conn.Query(ctx, query)
	if err != nil {
		return fmt.Errorf("select data: %w", err)
	}
	defer rows.Close()

	columnTypes := rows.ColumnTypes()
	columns := rows.Columns()
	if len(columns) == 0 {
		return nil
	}

	scanTypes := make([]reflect.Type, len(columnTypes))
	for i, ct := range columnTypes {
		scanTypes[i] = ct.ScanType()
	}

	insertPrefix := fmt.Sprintf("INSERT INTO %s.%s (%s)", quoteIdent(e.Database), quoteIdent(e.Name), strings.Join(quoteIdents(columns), ", "))

	batchSize := 1
	if cfg.SplitInsert {
		batchSize = cfg.SplitInsertSize
	}

	batch := make([]string, 0, batchSize)
	rowCount := 0

	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		writeInsert(w, insertPrefix, batch, cfg.DataCompact)
		batch = batch[:0]
		return nil
	}

	for rows.Next() {
		dest := make([]any, len(scanTypes))
		for i, t := range scanTypes {
			dest[i] = reflect.New(t).Interface()
		}
		if err := rows.Scan(dest...); err != nil {
			return fmt.Errorf("scan row %d: %w", rowCount+1, err)
		}

		vals := make([]string, len(dest))
		for i, d := range dest {
			vals[i] = formatValue(reflect.ValueOf(d).Elem().Interface())
		}
		batch = append(batch, "("+strings.Join(vals, ",")+")")
		rowCount++

		if len(batch) >= batchSize {
			if err := flush(); err != nil {
				return err
			}
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate rows: %w", err)
	}
	if err := flush(); err != nil {
		return err
	}

	if rowCount > 0 {
		fmt.Fprintln(w)
	}
	return nil
}

func writeInsert(w io.Writer, prefix string, rowTuples []string, compact bool) {
	if compact {
		fmt.Fprintf(w, "%s VALUES %s;\n", prefix, strings.Join(rowTuples, ","))
		return
	}
	fmt.Fprintf(w, "%s\nVALUES\n", prefix)
	for i, t := range rowTuples {
		sep := ","
		if i == len(rowTuples)-1 {
			sep = ";"
		}
		fmt.Fprintf(w, "    %s%s\n", t, sep)
	}
}

func quoteIdents(names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = quoteIdent(n)
	}
	return out
}
