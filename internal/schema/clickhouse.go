package schema

import "strings"

// ParseCHType parses a ClickHouse column type string into the neutral
// IR. ok is false for a type this doesn't recognize (the caller should
// fall back to a safe default, e.g. KindString, and warn).
func ParseCHType(chType string) (t Type, nullable bool, ok bool) {
	s := strings.TrimSpace(chType)

	if inner, ok2 := unwrap(s, "Nullable("); ok2 {
		innerType, _, ok3 := ParseCHType(inner)
		return innerType, true, ok3
	}
	if inner, ok2 := unwrap(s, "LowCardinality("); ok2 {
		return ParseCHType(inner)
	}
	if inner, ok2 := unwrap(s, "Array("); ok2 {
		elem, _, ok3 := ParseCHType(inner)
		if !ok3 {
			return Type{}, false, false
		}
		return Type{Kind: KindArray, Elem: &elem}, false, true
	}
	if strings.HasPrefix(s, "Enum8(") || strings.HasPrefix(s, "Enum16(") {
		// Labels/ordinals folded into plain string -- see the README for
		// why this is a deliberate simplification, not an oversight.
		return Type{Kind: KindString}, false, true
	}
	if strings.HasPrefix(s, "FixedString(") {
		return Type{Kind: KindBytes}, false, true
	}
	if strings.HasPrefix(s, "DateTime64(") {
		return Type{Kind: KindDateTime}, false, true
	}
	if strings.HasPrefix(s, "Decimal(") {
		p, sc, ok2 := parsePrecScale(strings.TrimSuffix(strings.TrimPrefix(s, "Decimal("), ")"))
		if !ok2 {
			return Type{}, false, false
		}
		return Type{Kind: KindDecimal, Precision: p, Scale: sc}, false, true
	}

	switch s {
	case "UInt8":
		return Type{Kind: KindUint, Width: 8}, false, true
	case "UInt16":
		return Type{Kind: KindUint, Width: 16}, false, true
	case "UInt32":
		return Type{Kind: KindUint, Width: 32}, false, true
	case "UInt64", "UInt128", "UInt256":
		// 128/256-bit values get truncated to fit a 64-bit container --
		// no engine here has a native wider unsigned type; out of scope
		// until one does.
		return Type{Kind: KindUint, Width: 64}, false, true
	case "Int8":
		return Type{Kind: KindInt, Width: 8}, false, true
	case "Int16":
		return Type{Kind: KindInt, Width: 16}, false, true
	case "Int32":
		return Type{Kind: KindInt, Width: 32}, false, true
	case "Int64", "Int128", "Int256":
		return Type{Kind: KindInt, Width: 64}, false, true
	case "Float32":
		return Type{Kind: KindFloat, Width: 32}, false, true
	case "Float64":
		return Type{Kind: KindFloat, Width: 64}, false, true
	case "String":
		return Type{Kind: KindString}, false, true
	case "Date", "Date32":
		return Type{Kind: KindDate}, false, true
	case "DateTime":
		return Type{Kind: KindDateTime}, false, true
	case "Bool":
		return Type{Kind: KindBool}, false, true
	case "UUID":
		return Type{Kind: KindUUID}, false, true
	case "IPv4", "IPv6":
		return Type{Kind: KindINet}, false, true
	}

	return Type{}, false, false
}

// RenderCH renders t as a ClickHouse column type string.
func (t Type) RenderCH() string {
	switch t.Kind {
	case KindInt:
		return "Int" + widthStr(t.Width, 32)
	case KindUint:
		return "UInt" + widthStr(t.Width, 32)
	case KindFloat:
		return "Float" + widthStr(t.Width, 64)
	case KindDecimal:
		return "Decimal(" + itoa(t.Precision) + "," + itoa(t.Scale) + ")"
	case KindString, KindBytes, KindJSON, KindINet:
		return "String"
	case KindBool:
		return "Bool"
	case KindDate:
		return "Date"
	case KindDateTime:
		return "DateTime"
	case KindUUID:
		return "UUID"
	case KindArray:
		if t.Elem == nil {
			return "Array(String)"
		}
		return "Array(" + t.Elem.RenderCH() + ")"
	default:
		return "String"
	}
}

func unwrap(s, prefix string) (inner string, ok bool) {
	if !strings.HasPrefix(s, prefix) || !strings.HasSuffix(s, ")") {
		return "", false
	}
	body := s[len(prefix) : len(s)-1]
	depth := 0
	for _, r := range body {
		switch r {
		case '(':
			depth++
		case ')':
			if depth == 0 {
				return "", false // unbalanced -- the outer ")" wasn't actually this wrapper's
			}
			depth--
		}
	}
	if depth != 0 {
		return "", false
	}
	return body, true
}
