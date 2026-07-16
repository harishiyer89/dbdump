package schema

import (
	"strconv"
	"strings"
)

func itoa(n int) string { return strconv.Itoa(n) }

// widthStr returns n as a string, or def if n is 0 (unset).
func widthStr(n, def int) string {
	if n == 0 {
		n = def
	}
	return strconv.Itoa(n)
}

// parsePrecScale parses "precision,scale" (as found inside a Decimal(...)
// or numeric(...) type string) into its two integers.
func parsePrecScale(s string) (precision, scale int, ok bool) {
	parts := strings.Split(s, ",")
	if len(parts) != 2 {
		return 0, 0, false
	}
	p, err := strconv.Atoi(strings.TrimSpace(parts[0]))
	if err != nil {
		return 0, 0, false
	}
	sc, err := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err != nil {
		return 0, 0, false
	}
	return p, sc, true
}
