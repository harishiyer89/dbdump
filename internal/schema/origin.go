package schema

import (
	"encoding/json"
	"strings"
)

// originCommentPrefix marks a column comment (or the tail of one) as
// carrying dbdr's own record of a column's original engine-neutral type,
// for the case where the destination engine has no type that round-trips
// it losslessly on its own -- e.g. ClickHouse's UInt64 has no matching
// Postgres integer type (its range exceeds bigint's signed max) and maps
// to numeric(20,0); with no marker, a later dump of that numeric(20,0)
// column has no way to know it was ever anything but a plain decimal, so
// it comes back as ClickHouse Decimal(20,0) instead of UInt64 -- still
// numerically correct, but a different (and, for a 64-bit hash/ID
// column, meaningfully heavier) type. A later dump checks for this
// prefix before falling back to inferring the type from the
// destination's own native type string.
const originCommentPrefix = "dbdr:origin="

// EncodeComment builds the comment to write for a column on the
// destination, embedding t as a recovery marker after userComment (if
// any) so a later dump can reconstruct the exact original type instead
// of inferring a possibly lossy one from the destination's native type.
// userComment is preserved unmodified -- the marker is always appended,
// never overwrites it. Returns "" (write no comment at all) if there's
// nothing to say.
func EncodeComment(t Type, userComment string) string {
	blob, err := json.Marshal(t)
	if err != nil {
		return userComment // Type is plain data and this never actually fails; fail open rather than lose a real comment
	}
	marker := originCommentPrefix + string(blob)
	if userComment == "" {
		return marker
	}
	return userComment + "\n" + marker
}

// DecodeComment splits raw (as read back from a destination's own
// catalog) into the original user comment and, if present, the
// recovered origin Type. ok is false for a comment dbdr never wrote
// (no marker present, or one that doesn't parse -- e.g. hand-edited) --
// callers should fall back to inferring the type from the destination's
// native type string in that case, and treat all of raw as the comment.
func DecodeComment(raw string) (userComment string, origin *Type, ok bool) {
	idx := strings.LastIndex(raw, originCommentPrefix)
	if idx == -1 {
		return raw, nil, false
	}
	blob := raw[idx+len(originCommentPrefix):]
	var t Type
	if err := json.Unmarshal([]byte(blob), &t); err != nil {
		return raw, nil, false
	}
	return strings.TrimSuffix(raw[:idx], "\n"), &t, true
}
