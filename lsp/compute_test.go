package lsp

import (
	"slices"
	"strings"
	"testing"
)

const computeExample = `@group(0) @binding(1) storage read_write samples: []f32;
@workgroup(32) kernel update(gid: global_invocation_id) {
    samples[gid.x] = 2.0;
}
`

func TestLSPComputeDocuments(t *testing.T) {
	s := NewSession(Options{})
	for _, tc := range []struct{ uri, src string }{
		{"file:///model.elio", computeExample},
		{"file:///model.sel", "compute {\n" + computeExample + "}"},
		{"file:///mixed.sel", sample + "\ncompute {\n" + computeExample + "}"},
	} {
		if !IsSelena(tc.uri) {
			t.Fatalf("unsupported URI %q", tc.uri)
		}
		if diags := s.Update(tc.uri, tc.src); len(diags) != 0 {
			t.Fatalf("%s: %v", tc.uri, diags)
		}
		pos := at(t, tc.src, "samples[", 0, 3)
		h := s.Hover(tc.uri, pos)
		if h == nil || !strings.Contains(h.Contents.Value, "@binding(1) storage read_write samples: []f32") {
			t.Fatalf("binding hover: %+v", h)
		}
		got := s.Definition(tc.uri, pos)
		if len(got) != 1 || got[0].URI != tc.uri || got[0].Range.Start != at(t, tc.src, "samples:", 0, 0) {
			t.Fatalf("binding definition: %v", got)
		}
		items := labels(s.Completion(tc.uri, pos))
		if !slices.Contains(items, "samples") {
			t.Fatalf("binding completion: %v", items)
		}
		items = labels(s.Completion(tc.uri, at(t, tc.src, "samples[", 0, 0)))
		if !slices.Contains(items, "kernel") || slices.Contains(items, "material") {
			t.Fatalf("compute completion: %v", items)
		}
		if strings.Contains(tc.src, "material") {
			h := s.Hover(tc.uri, at(t, tc.src, "baseColor *", 0, 1))
			if h == nil || !strings.Contains(h.Contents.Value, "(param) baseColor") {
				t.Fatalf("material hover: %+v", h)
			}
		}
	}
	if got := s.Update("file:///raw.sel", computeExample); len(got) == 0 {
		t.Fatal("standalone .elio cache entry reused for .sel")
	}
}

func TestLSPComputeDiagnosticLocation(t *testing.T) {
	const uri = "file:///mixed.sel"
	src := "compute {\n" + strings.Replace(computeExample, "samples[gid.x]", "/* ⛅ */ missing[gid.x]", 1) + "}\n" + sample
	s := NewSession(Options{})
	diags := s.Update(uri, src)
	want := at(t, src, "missing", 0, 0)
	if len(diags) == 0 || diags[0].Range.Start != want || !strings.Contains(diags[0].Message, "missing") {
		t.Fatalf("got %v, want a compute error at %v", diags, want)
	}
	if h := s.Hover(uri, at(t, src, "baseColor *", 0, 1)); h == nil || !strings.Contains(h.Contents.Value, "(param) baseColor") {
		t.Fatalf("kernel error hid material: %+v", h)
	}
}
