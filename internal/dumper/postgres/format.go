package postgres

import "strings"

// parsePGArrayLiteral parses a Postgres array literal's text representation
// (e.g. `{1,2,3}`, `{"a,b","c\"d",plain,NULL}`) into its individual element
// strings, unquoted and unescaped. Used to read pg_stats.histogram_bounds
// and percentile_disc()'s array result generically -- both come back as
// text here (cast explicitly in the query) since their element type varies
// per column (numeric, timestamp, uuid, text, ...) and every one of those
// works fine as a quoted string literal back in a WHERE clause via
// Postgres's implicit cast, so there's no need to know the concrete type.
// An unquoted "NULL" element (Postgres's array-literal NULL marker) is
// dropped -- a boundary can't usefully be NULL.
func parsePGArrayLiteral(s string) []string {
	s = strings.TrimSpace(s)
	if len(s) < 2 || s[0] != '{' || s[len(s)-1] != '}' {
		return nil
	}
	s = s[1 : len(s)-1]
	if s == "" {
		return nil
	}

	var elems []string
	var cur strings.Builder
	inQuotes := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case inQuotes && c == '\\' && i+1 < len(s):
			i++
			cur.WriteByte(s[i])
		case c == '"':
			inQuotes = !inQuotes
		case c == ',' && !inQuotes:
			elems = append(elems, cur.String())
			cur.Reset()
		default:
			cur.WriteByte(c)
		}
	}
	elems = append(elems, cur.String())

	out := elems[:0]
	for _, e := range elems {
		if e == "NULL" {
			continue
		}
		out = append(out, e)
	}
	return out
}
