package lsp

import (
	"slices"
	"strings"
	"testing"

	"m31labs.dev/selena/hir"
	"m31labs.dev/selena/ir"
	"m31labs.dev/selena/lower"
)

const surfaceSample = `material Surf kind surface {
    surface(geo) -> Surface {
        let base = pbr(rgb(0.8, 0.4, 0.2), 0.7, 0.0)
        let lit = withSheenColor(base, rgb(1.0, 0.9, 0.8))
        return withAnisotropy(lit, geo.uv.x, 0.25)
    }
}
`

const inferredSurfaceSample = `material Surf {
    surface(geo) -> Surface {
        let s = pbr(rgb(0.8, 0.4, 0.2), 0.7, 0.0)
        return withSheenColor(s, rgb(1.0, 0.9, 0.8))
    }
}
`

const colorSample = `material Plain {
    surface(geo) -> color {
        return rgb(geo.worldPos.x, 0.0, 0.0)
    }
}
`

func completionLabels(t *testing.T, src, needle string, n int) []string {
	t.Helper()
	a := analyze([]byte(src), Options{})
	return labels(a.completion(at(t, src, needle, n, len(needle))))
}

func TestSurfaceGeometryFieldsExact(t *testing.T) {
	got := lower.GeometryFields(hir.KindSurface, false)
	var names []string
	for name := range got {
		names = append(names, name)
	}
	slices.Sort(names)
	var want []string
	for _, f := range ir.SurfaceGeoFields {
		want = append(want, f.Name)
		if got[f.Name] != f.Type {
			t.Errorf("GeometryFields(Surface)[%q] = %v, want %v", f.Name, got[f.Name], f.Type)
		}
	}
	slices.Sort(want)
	if !slices.Equal(names, want) {
		t.Fatalf("surface geometry fields = %v, want %v", names, want)
	}
	// The explicit sample must be syntactically valid Selena as written
	// (`material Surf kind surface { ... }`), so completions below run
	// against a parsed program rather than a repaired/invalid one.
	if _, diags := open(t, surfaceSample); len(diags) != 0 {
		t.Fatalf("explicit surface sample has diagnostics: %v", diags)
	}
	// Probe immediately after "geo." in the valid "geo.uv.x" text: the
	// cursor sits before "uv", prefix is empty, and the full surface
	// record is offered.
	gotLabels := completionLabels(t, surfaceSample, "geo.", 0)
	for _, w := range []string{"worldPos", "worldNormal", "uv", "tangent", "bitangent", "viewDir", "color"} {
		if !slices.Contains(gotLabels, w) {
			t.Errorf("surface geo. completion lacks %q: %v", w, gotLabels)
		}
	}
	if slices.Contains(gotLabels, "position") {
		t.Errorf("surface geo. completion offers mesh-only position: %v", gotLabels)
	}
	// Partial probe: cursor after "geo.uv" (prefix "uv") in the same valid
	// text filters to fields starting with that prefix.
	partial := completionLabels(t, surfaceSample, "geo.uv", 0)
	if !slices.Contains(partial, "uv") {
		t.Errorf("partial geo.uv completion lacks uv: %v", partial)
	}
	if slices.Contains(partial, "worldPos") {
		t.Errorf("partial geo.uv completion offers non-matching worldPos: %v", partial)
	}
}

func TestSurfaceDocsMatchRegistryArities(t *testing.T) {
	reg := lower.SurfaceBuiltins()
	var names []string
	for name := range reg {
		names = append(names, name)
	}
	slices.Sort(names)
	if got := sortedKeys(surfaceDocs); !slices.Equal(got, names) {
		t.Fatalf("surfaceDocs = %v, registry = %v", got, names)
	}
	for name, arity := range reg {
		sig := surfaceDocs[name].Signature
		open := strings.Index(sig, "(")
		closeIdx := strings.Index(sig, ")")
		if open < 0 || closeIdx < 0 {
			t.Fatalf("%s signature %q lacks parens", name, sig)
		}
		inner := sig[open+1 : closeIdx]
		n := 0
		if strings.TrimSpace(inner) != "" {
			n = len(strings.Split(inner, ","))
		}
		if n != arity {
			t.Errorf("%s signature arity %d, registry %d: %q", name, n, arity, sig)
		}
		if !lower.IsSurfaceBuiltin(name) {
			t.Errorf("lower.IsSurfaceBuiltin(%q) = false", name)
		}
	}
}

func TestSurfaceCompletionExplicitAndInferred(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		probes    []string
	}{
		// withAnisotropy appears only in the explicit sample; probe each
		// label at text that exists in that sample.
		{"explicit kind", surfaceSample, []string{"withSheenC", "withAnisotropy", "pbr"}},
		// The inferred sample has no withAnisotropy call, so probe only
		// the builtins it actually references (at their existing cursors).
		{"inferred return", inferredSurfaceSample, []string{"withSheenC", "pbr"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wantLabel := map[string]string{
				"withSheenC":     "withSheenColor",
				"withAnisotropy": "withAnisotropy",
				"pbr":            "pbr",
			}
			for _, probe := range tc.probes {
				got := completionLabels(t, tc.src, probe, 0)
				if !slices.Contains(got, wantLabel[probe]) {
					t.Fatalf("completion for %q lacks %s: %v", probe, wantLabel[probe], got)
				}
			}
		})
	}
}

func TestSurfaceCompletionIsolatedFromOrdinaryColorMaterial(t *testing.T) {
	src := strings.Replace(colorSample, "return rgb", "let a = withSheenC\n        let b = pbr\n        return rgb", 1)
	for _, probe := range []string{"withSheenC", "pbr"} {
		got := completionLabels(t, src, probe, 0)
		if slices.Contains(got, "withSheenColor") || slices.Contains(got, "pbr") {
			t.Fatalf("ordinary color material offers surface builtins for %q: %v", probe, got)
		}
	}
	// Hover on a surface builtin name inside a color material resolves to nil.
	b := analyze([]byte(src), Options{})
	if h := b.hover(at(t, src, "withSheenC", 0, 2)); h != nil {
		t.Fatalf("hover in color material = %+v, want nil", h)
	}
}

func TestSurfaceCommentReturnDoesNotAuthorSurface(t *testing.T) {
	// Regression: a comment mentioning `return pbr(...)` in an ordinary
	// color material must not make it author a Surface. The old substring
	// scan over the function body returned true on comments.
	src := strings.Replace(colorSample, "return rgb", "// return pbr(rgb(1.0, 0.0, 0.0), 0.5, 0.0)\n        let a = withSheenC\n        let b = pbr\n        return rgb", 1)
	for _, probe := range []string{"withSheenC", "pbr"} {
		got := completionLabels(t, src, probe, 0)
		if slices.Contains(got, "withSheenColor") || slices.Contains(got, "pbr") {
			t.Fatalf("color material with pbr comment offers surface builtins for %q: %v", probe, got)
		}
	}
	b := analyze([]byte(src), Options{})
	if h := b.hover(at(t, src, "pbr", 1, 2)); h != nil {
		t.Fatalf("hover on pbr in color material with comment = %+v, want nil", h)
	}
}

func TestSurfaceHover(t *testing.T) {
	a := analyze([]byte(surfaceSample), Options{})
	h := a.hover(at(t, surfaceSample, "withSheenColor", 0, 2))
	if h == nil {
		t.Fatal("hover on withSheenColor in surface material = nil")
	}
	if !strings.Contains(h.Contents.Value, "withSheenColor(s: Surface, color: color) -> Surface") {
		t.Fatalf("hover = %q", h.Contents.Value)
	}
	h = a.hover(at(t, surfaceSample, "geo.uv", 0, 4))
	if h == nil || !strings.Contains(h.Contents.Value, "vec2") {
		t.Fatalf("hover on geo.uv = %+v", h)
	}
}
