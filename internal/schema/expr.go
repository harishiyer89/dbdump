package schema

import "strings"

// portableExprs maps a source-dialect DEFAULT expression this package
// recognizes as valid on every supported destination dialect too, to
// what to emit there (usually itself). Anything not in this small,
// deliberately bounded table has no neutral representation -- there's no
// lossless way to encode arbitrary SQL short of a full multi-dialect
// parser -- so RenderDefault reports ok=false and the caller drops it
// with a warning rather than guessing.
var portableExprs = map[string]string{
	"now()":             "now()",
	"current_timestamp": "now()",
	"true":              "true",
	"false":             "false",
	"1":                 "1",
	"0":                 "0",
}

// RenderDefault returns the DEFAULT clause text to emit for e on the
// destination, if e is one of the handful of expressions recognized as
// portable across dialects. ok is false otherwise -- the caller should
// drop the default (and warn) rather than emit something that looks
// plausible but may not mean the same thing, or parse at all, elsewhere.
func RenderDefault(e *Expr) (text string, ok bool) {
	if e == nil {
		return "", false
	}
	rendered, ok := portableExprs[strings.ToLower(strings.TrimSpace(e.Text))]
	return rendered, ok
}
