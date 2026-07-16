package portable

import (
	"fmt"
	"math/big"
	"net"
	"reflect"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/shopspring/decimal"
)

// indirect unwraps a driver-returned pointer (e.g. ClickHouse's Nullable(T)
// columns scan as *T, not T) into its pointee, or nil if the pointer itself
// is nil -- the one case a plain `v == nil` interface check misses, since a
// typed nil pointer boxed in an any is itself a non-nil interface value.
func indirect(v any) any {
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Ptr {
		return v
	}
	if rv.IsNil() {
		return nil
	}
	return rv.Elem().Interface()
}

// toInt64 normalizes any driver's scanned integer value (both ClickHouse
// and Postgres drivers return a variety of concrete int/uint widths) into
// the one canonical wire representation.
func toInt64(v any) (int64, error) {
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return rv.Int(), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return int64(rv.Uint()), nil
	}
	if n, ok := v.(pgtype.Numeric); ok {
		i, err := n.Int64Value()
		if err != nil {
			return 0, err
		}
		return i.Int64, nil
	}
	return 0, fmt.Errorf("expected an integer, got %T", v)
}

func toFloat64(v any) (float64, error) {
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Float32, reflect.Float64:
		return rv.Float(), nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return float64(rv.Int()), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return float64(rv.Uint()), nil
	}
	return 0, fmt.Errorf("expected a float, got %T", v)
}

func toUnixNano(v any) (int64, error) {
	if t, ok := v.(time.Time); ok {
		return t.UnixNano(), nil
	}
	return 0, fmt.Errorf("expected time.Time, got %T", v)
}

func unixNanoToTime(nanos int64) time.Time {
	return time.Unix(0, nanos).UTC()
}

// toStringValue normalizes any driver's scanned "stringy" value --
// including types with no plain-string Go representation, like a
// Postgres numeric column's pgtype.Numeric or a decimal.Decimal -- into
// a canonical string, for KindString/Bytes/UUID/INet/JSON/Decimal.
func toStringValue(v any) (string, error) {
	switch val := v.(type) {
	case string:
		return val, nil
	case []byte:
		return string(val), nil
	case decimal.Decimal:
		return val.String(), nil
	case pgtype.Numeric:
		return formatNumeric(val), nil
	case uuid.UUID:
		return val.String(), nil
	case [16]byte: // pgx's raw uuid representation
		u, err := uuid.FromBytes(val[:])
		if err != nil {
			return "", err
		}
		return u.String(), nil
	case net.IP:
		return val.String(), nil
	case fmt.Stringer:
		// Covers netip.Prefix/netip.Addr (pgx's inet/cidr Go
		// representation) without importing net/netip just for this.
		return val.String(), nil
	}
	return "", fmt.Errorf("expected a string-like value, got %T", v)
}

// toAnySlice normalizes any driver's scanned array/slice value into a
// plain []any of its elements, ready for recursive encodeValue calls.
func toAnySlice(v any) ([]any, error) {
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return nil, fmt.Errorf("expected a slice/array, got %T", v)
	}
	out := make([]any, rv.Len())
	for i := range out {
		out[i] = rv.Index(i).Interface()
	}
	return out, nil
}

// formatNumeric renders a pgx pgtype.Numeric (used for Postgres numeric
// columns, notably the numeric(20,0) this tool maps ClickHouse UInt64
// to) as a plain integer/decimal string.
func formatNumeric(n pgtype.Numeric) string {
	if !n.Valid {
		return ""
	}
	if n.NaN {
		return "NaN"
	}
	if n.Int == nil {
		return "0"
	}
	if n.Exp == 0 {
		return n.Int.String()
	}
	f := new(big.Float).SetInt(n.Int)
	scale := new(big.Float).SetFloat64(1)
	ten := big.NewFloat(10)
	exp := n.Exp
	if exp > 0 {
		for i := int32(0); i < exp; i++ {
			scale.Mul(scale, ten)
		}
		f.Mul(f, scale)
	} else {
		for i := int32(0); i < -exp; i++ {
			scale.Mul(scale, ten)
		}
		f.Quo(f, scale)
	}
	return f.Text('f', -1)
}
