package lsp

import (
	"strings"
	"testing"
)

// srgb8 is documented in builtinDocs, which is what completion and hover
// render, so its presence there is what teaches the editor the builtin.
func TestSrgb8Documented(t *testing.T) {
	doc, ok := builtinDocs["srgb8"]
	if !ok {
		t.Fatal("builtinDocs has no srgb8 entry; completion/hover cannot teach it")
	}
	for _, want := range []string{"srgb8(r, g, b) -> color", "srgb8(r, g, b, a) -> vec4"} {
		if !strings.Contains(doc.Signature, want) {
			t.Errorf("srgb8 signature %q does not show %q", doc.Signature, want)
		}
	}
	for _, want := range []string{"0-255", "literal", "linear RGB", "straight linear alpha", "divided by 255", "Dynamic"} {
		if !strings.Contains(doc.Doc, want) {
			t.Errorf("srgb8 doc %q does not mention %q", doc.Doc, want)
		}
	}
}

func TestSrgb8AndSplatTypeDocs(t *testing.T) {
	if got := typeDocs["color"]; !strings.Contains(got, "srgb8") {
		t.Errorf("color type doc should point at srgb8 swatches, got %q", got)
	}
	for _, typ := range []string{"vec2", "vec3", "vec4"} {
		got := typeDocs[typ]
		B := typ + "f"
		if !strings.Contains(got, typ+"(") || !strings.Contains(got, B+"(") || !strings.Contains(got, "splat") {
			t.Errorf("%s type doc should teach %s/%s splats, got %q", typ, typ, B, got)
		}
	}
}
