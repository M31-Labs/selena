package selena

import (
	"encoding/binary"
	"errors"
	"math"
	"strings"
	"testing"

	"m31labs.dev/selena/bindings"
)

// srgb8Linear is the reference sRGB electro-optical transfer function the
// srgb8 builtin must fold to at compile time: a straight segment near black
// (10/255 <= 0.04045 < 11/255) and the 2.4-power segment above it.
func srgb8Linear(v float64) float32 {
	c := v / 255.0
	if c <= 0.04045 {
		return float32(c / 12.92)
	}
	return float32(math.Pow((c+0.055)/1.055, 2.4))
}

func almostEqualSRGB8(t *testing.T, what string, got, want float32) {
	t.Helper()
	if math.Abs(float64(got-want)) > 1e-6 {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

// The descriptor defaults for param defaults authored with srgb8 must hold
// linear RGB (and straight alpha), and packing with defaults must land those
// same linear values in the uniform block.
func TestCompileSRGB8DescriptorAndPackedDefaults(t *testing.T) {
	src := []byte(`material SRGB8Defaults {
    param solid : color = srgb8(255i, 128u, 10)
    param tint : vec4 = srgb8(0, 11, 255u, 128i)

    surface(geo) -> color {
        return tint.rgb * solid
    }
}`)
	res, err := Compile(src, CompileOptions{Targets: []Target{}})
	if err != nil {
		t.Fatal(err)
	}

	want := map[string]struct {
		typ    string
		values []float32
	}{
		"solid": {"vec3", []float32{srgb8Linear(255), srgb8Linear(128), srgb8Linear(10)}},
		"tint":  {"vec4", []float32{srgb8Linear(0), srgb8Linear(11), srgb8Linear(255), 128.0 / 255.0}},
	}
	defaults := map[string]bindings.DefaultValue{}
	for _, d := range res.Layout.UniformBlock.Defaults {
		defaults[d.Name] = d
	}
	for name, w := range want {
		d, ok := defaults[name]
		if !ok {
			t.Fatalf("descriptor defaults = %+v, missing %q", res.Layout.UniformBlock.Defaults, name)
		}
		if d.Type != w.typ || len(d.Values) != len(w.values) {
			t.Fatalf("%s default = %+v, want type %s with %d values", name, d, w.typ, len(w.values))
		}
		for i, v := range w.values {
			almostEqualSRGB8(t, name+" default component", d.Values[i], v)
		}
	}

	// Pack only the authored fields (engine uniforms aside) from the
	// descriptor defaults and check the bytes.
	offsets := map[string]int{}
	for _, f := range res.Layout.UniformBlock.Fields {
		if _, ok := want[f.Name]; !ok {
			continue
		}
		offsets[f.Name] = f.Offset
	}
	// Build the block from the descriptor fields directly so offsets in the
	// packed buffer match the layout a host would use.
	block := res.Layout.UniformBlock
	var kept []bindings.Field
	for _, f := range block.Fields {
		if _, ok := want[f.Name]; ok {
			kept = append(kept, f)
		}
	}
	block.Fields = kept
	buf, err := bindings.PackUniformBlockWithDefaults(block, map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	read := func(off int) float32 {
		return math.Float32frombits(binary.LittleEndian.Uint32(buf[off : off+4]))
	}
	for name, w := range want {
		off, ok := offsets[name]
		if !ok {
			t.Fatalf("no packed offset for %q", name)
		}
		for i, v := range w.values {
			almostEqualSRGB8(t, name+" packed component", read(off+i*4), v)
		}
	}
}

// A surface-local srgb8 must compile on every backend as folded constants:
// no pow and no srgb8 call may survive into any emitted shader.
func TestCompileSRGB8AllBackendsFoldToConstants(t *testing.T) {
	src := []byte(`material SRGB8Everywhere {
    surface(geo) -> color {
        return srgb8(255, 128, 10)
    }
}`)
	res, err := Compile(src, CompileOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Artifacts) != len(AllTargets()) {
		t.Fatalf("artifacts = %d, want %d (all backends)", len(res.Artifacts), len(AllTargets()))
	}
	for _, a := range res.Artifacts {
		for _, banned := range []string{"pow", "srgb8"} {
			if strings.Contains(a.Source+a.Vertex+a.Fragment, banned) {
				t.Errorf("%s artifact contains %q; srgb8 must fold to constants:\n%s%s%s", a.Target, banned, a.Source, a.Vertex, a.Fragment)
			}
		}
	}
}

// Surface-hook materials compile to exactly the WGSL and GLES hooks by
// default; srgb8 (including a straight alpha channel) must fold there too.
func TestCompileSRGB8SurfaceHookWGSLAndGLES(t *testing.T) {
	src := []byte(`material SRGB8Surface kind surface {
    surface(geo) -> Surface {
        let c = srgb8(255, 128, 10, 128)
        let s = pbr(c.rgb, 0.5, 0.0)
        return withAlpha(s, c.a)
    }
}`)
	res, err := Compile(src, CompileOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Artifacts) != 2 {
		t.Fatalf("artifacts = %d, want exactly WGSL+GLES surface hooks: %+v", len(res.Artifacts), res.Artifacts)
	}
	for _, target := range []Target{TargetWGSL, TargetGLES} {
		a, ok := res.Artifact(target)
		if !ok {
			t.Fatalf("missing surface hook artifact for %s", target)
		}
		text := a.Source + a.Vertex + a.Fragment
		for _, banned := range []string{"pow", "srgb8"} {
			if strings.Contains(text, banned) {
				t.Errorf("%s surface hook contains %q:\n%s", target, banned, text)
			}
		}
		// Loose numeric probes (independent of each backend's exact float
		// spelling/padding): the linearized 128 and 10 channels must appear.
		for _, probe := range []string{"0.21586", "0.00303"} {
			if !strings.Contains(text, probe) {
				t.Errorf("%s surface hook missing linearized value near %s:\n%s", target, probe, text)
			}
		}
	}
}

// srgb8 arguments must be whole constant literals in 0...255. Each rejection
// must be a structured diagnostic anchored at the offending argument (or the
// call, for arity).
func TestCompileSRGB8RejectsInvalidArguments(t *testing.T) {
	cases := []struct {
		name   string
		src    string
		needle string // substring whose start the diagnostic span must anchor
		want   string // substring the diagnostic message must name
		after  string // if set, needle is located at/after this anchor (e.g. the srgb8 call, not an earlier param declaration of the same name)
	}{
		{
			name: "fractional channel",
			src: `material Bad {
    surface(geo) -> color { return srgb8(255, 12.5, 10) }
}`,
			needle: "12.5", want: "srgb8",
		},
		{
			name: "out of range channel",
			src: `material Bad {
    surface(geo) -> color { return srgb8(255, 256, 10) }
}`,
			needle: "256", want: "srgb8",
		},
		{
			name: "negative channel",
			src: `material Bad {
    surface(geo) -> color { return srgb8(255, -1, 10) }
}`,
			needle: "-1", want: "srgb8",
		},
		{
			name: "non-constant channel",
			src: `material Bad {
    param gain : float = 0.5
    surface(geo) -> color { return srgb8(255, gain, 10) }
}`,
			needle: "gain", after: "srgb8(255, ", want: "srgb8",
		},
		{
			name: "too few arguments",
			src: `material Bad {
    surface(geo) -> color { return srgb8(255, 128) }
}`,
			needle: "srgb8(", want: "srgb8",
		},
		{
			name: "too many arguments",
			src: `material Bad {
    surface(geo) -> color { return srgb8(255, 128, 10, 128, 9) }
}`,
			needle: "srgb8(", want: "srgb8",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Compile([]byte(tc.src), CompileOptions{Targets: []Target{}})
			if err == nil {
				t.Fatal("Compile succeeded, want a srgb8 diagnostic")
			}
			var ce *CompileError
			if !errors.As(err, &ce) {
				t.Fatalf("error type = %T, want *CompileError: %v", err, err)
			}
			if len(ce.Diagnostics) == 0 {
				t.Fatalf("no diagnostics in %v", err)
			}
			d := ce.Diagnostics[0]
			if !strings.Contains(strings.ToLower(d.Message), tc.want) {
				t.Fatalf("diagnostic message = %q, want it to name %q", d.Message, tc.want)
			}
			searchFrom := 0
			if tc.after != "" {
				anchorIdx := strings.Index(tc.src, tc.after)
				if anchorIdx < 0 {
					t.Fatalf("test anchor %q not in source", tc.after)
				}
				// Start at the anchor so the span is computed from the
				// reference inside the srgb8(...) call, not an earlier
				// occurrence (e.g. the gain param declaration).
				searchFrom = anchorIdx
			}
			relIdx := strings.Index(tc.src[searchFrom:], tc.needle)
			if relIdx < 0 {
				t.Fatalf("test needle %q not in source", tc.needle)
			}
			idx := searchFrom + relIdx
			line := strings.Count(tc.src[:idx], "\n") + 1
			lineStart := strings.LastIndex(tc.src[:idx], "\n") + 1
			col := idx - lineStart + 1
			if d.Range.Start.Line != line || d.Range.Start.Column != col {
				t.Fatalf("diagnostic span = %d:%d, want %d:%d (at %q)", d.Range.Start.Line, d.Range.Start.Column, line, col, tc.needle)
			}
		})
	}
}
