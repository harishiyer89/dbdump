package schema

import "testing"

func TestEncodeDecodeComment_NoUserComment(t *testing.T) {
	orig := Type{Kind: KindUint, Width: 64}
	encoded := EncodeComment(orig, "")

	userComment, got, ok := DecodeComment(encoded)
	if !ok {
		t.Fatalf("DecodeComment(%q): ok=false", encoded)
	}
	if userComment != "" {
		t.Errorf("userComment = %q, want empty", userComment)
	}
	if got == nil || *got != orig {
		t.Errorf("decoded Type = %+v, want %+v", got, orig)
	}
}

func TestEncodeDecodeComment_WithUserComment(t *testing.T) {
	orig := Type{Kind: KindDecimal, Precision: 20, Scale: 0}
	encoded := EncodeComment(orig, "customer-facing balance, do not truncate")

	userComment, got, ok := DecodeComment(encoded)
	if !ok {
		t.Fatalf("DecodeComment(%q): ok=false", encoded)
	}
	if userComment != "customer-facing balance, do not truncate" {
		t.Errorf("userComment = %q, want the original user comment preserved", userComment)
	}
	if got == nil || *got != orig {
		t.Errorf("decoded Type = %+v, want %+v", got, orig)
	}
}

func TestDecodeComment_NoMarker(t *testing.T) {
	userComment, got, ok := DecodeComment("just a plain comment, never written by dbdr")
	if ok {
		t.Error("expected ok=false for a comment with no dbdr marker")
	}
	if got != nil {
		t.Errorf("expected a nil Type, got %+v", got)
	}
	if userComment != "just a plain comment, never written by dbdr" {
		t.Errorf("userComment = %q, want the whole raw string preserved as a fallback", userComment)
	}
}

func TestDecodeComment_MalformedMarker(t *testing.T) {
	// A marker present but not valid JSON (e.g. hand-edited) should fail
	// open: treat it as an ordinary comment rather than erroring.
	raw := "some comment\n" + originCommentPrefix + "{not valid json"
	userComment, got, ok := DecodeComment(raw)
	if ok {
		t.Error("expected ok=false for a malformed marker")
	}
	if got != nil {
		t.Errorf("expected a nil Type, got %+v", got)
	}
	if userComment != raw {
		t.Errorf("userComment = %q, want the whole raw string preserved as a fallback", userComment)
	}
}
