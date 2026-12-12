package selena

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func saturateSource(floatExpr, vec2Expr, vec3Expr, vec4Expr string) string {
	return fmt.Sprintf(`
material SaturateProbe {
    param albedo : texture2d
    param gain    : float = 1.25
    param uvScale : vec2 = vec2(1.5, 0.75)
    param tint    : vec4 = vec4(1.0, 0.5, 0.25, 2.0)
    param basis   : mat3 = mat3(1, 0, 0, 0, 1, 0, 0, 0, 1)

    surface(geo) -> color {
        let tex = sample(albedo, geo.uv * uvScale)
        let f = %s
        let v2 = %s
        let v3 = %s
        let v4 = %s
        return rgb(f + v2.y + v3.z, v3.y * v4.z, v4.w + v2.x)
    }
}
`, floatExpr, vec2Expr, vec3Expr, vec4Expr)
}

func TestSaturateMatchesClampAllTargets(t *testing.T) {
	// Nontrivial typed expressions (texture sample, swizzles, arithmetic, matrix-free params).
	sat := saturateSource(
		"saturate(sample(albedo, geo.uv * uvScale).a * gain - 0.125)",
		"saturate(geo.uv * uvScale + vec2(gain, tex.g))",
		"saturate(tex.rgb * gain + vec3(geo.uv.y, 0.125, tex.b))",
		"saturate(tex * tint + vec4(0.1, geo.uv.x, gain, 0.0))",
	)
	clamped := saturateSource(
		"clamp(sample(albedo, geo.uv * uvScale).a * gain - 0.125, 0.0, 1.0)",
		"clamp(geo.uv * uvScale + vec2(gain, tex.g), 0.0, 1.0)",
		"clamp(tex.rgb * gain + vec3(geo.uv.y, 0.125, tex.b), 0.0, 1.0)",
		"clamp(tex * tint + vec4(0.1, geo.uv.x, gain, 0.0), 0.0, 1.0)",
	)

	got, err := Compile([]byte(sat), CompileOptions{})
	if err != nil {
		t.Fatalf("saturate compile: %v", err)
	}
	want, err := Compile([]byte(clamped), CompileOptions{})
	if err != nil {
		t.Fatalf("clamp compile: %v", err)
	}
	if !reflect.DeepEqual(got.Layout, want.Layout) {
		t.Fatalf("layout differs:\n got %+v\nwant %+v", got.Layout, want.Layout)
	}
	// Require all four artifacts on both sides, compared per target.
	if len(got.Artifacts) != len(AllTargets()) || len(want.Artifacts) != len(AllTargets()) {
		t.Fatalf("artifact counts: saturate=%d clamp=%d want %d each", len(got.Artifacts), len(want.Artifacts), len(AllTargets()))
	}
	for _, target := range AllTargets() {
		g, ok := got.Artifact(target)
		if !ok {
			t.Fatalf("saturate missing %s artifact", target)
		}
		w, ok := want.Artifact(target)
		if !ok {
			t.Fatalf("clamp missing %s artifact", target)
		}
		if g.Target != w.Target || g.Source != w.Source || g.Vertex != w.Vertex || g.Fragment != w.Fragment {
			// Concise mismatch report only: no full shader dumps.
			t.Errorf("target %s differs (src %d vs %d bytes, vert %d vs %d, frag %d vs %d)",
				target, len(g.Source), len(w.Source), len(g.Vertex), len(w.Vertex), len(g.Fragment), len(w.Fragment))
		}
		if strings.Contains(g.Source+g.Vertex+g.Fragment, "saturate") {
			t.Errorf("target %s still contains saturate", target)
		}
	}
}

func TestSaturateRejectsBadArityAndTypes(t *testing.T) {
	cases := map[string]string{
		"zero args":  "saturate()",
		"two args":   "saturate(0.5, 1.0)",
		"three args": "saturate(0.5, 0.0, 1.0)",
		// Bare 1 is a float in Selena; the integer literal needs the 1i suffix.
		"int":       "saturate(1i)",
		"uint":      "saturate(1u)",
		"bool":      "saturate(true)",
		"bool expr": "saturate(geo.uv.x > 0.5)",
		"matrix":    "saturate(basis)",
		"texture":   "saturate(albedo)",
	}
	for name, expr := range cases {
		// Use vecNf placeholders (known-valid) for v2/v3/v4 so the only
		// invalid construct in the source is the saturate call under test;
		// any compile error must therefore come from saturate itself,
		// not from an invalid placeholder constructor elsewhere.
		src := saturateSource(expr, "vec2f(0.0)", "vec3f(0.0)", "vec4f(0.0)")
		// saturateSource assigns f as float; for non-float returns the
		// type-counterpart error still surfaces at saturate validation.
		_, err := Compile([]byte(src), CompileOptions{Targets: []Target{TargetWGSL}})
		if err == nil {
			t.Errorf("%s: saturate(%s) compiled, want error", name, expr)
		} else if name == "texture" {
			// Bare `albedo` is rejected for its texture2d record type before
			// saturate validation; require that precise SEL2002 diagnostic,
			// anchored at the `albedo` argument (line 11, column 26).
			msg := err.Error()
			if !strings.Contains(msg, "SEL2002 at 11:26:") ||
				!strings.Contains(msg, `"albedo" has record type "texture2d" and must be accessed by field`) {
				t.Errorf("%s: rejected, but not with the precise texture2d record diagnostic: %v", name, err)
			}
		} else if !strings.Contains(strings.ToLower(err.Error()), "saturate") {
			t.Errorf("%s: rejected, but not by saturate: %v", name, err)
		}
	}
}

func TestUserDefinedSaturateHelperStillWorks(t *testing.T) {
	src := `
fn saturate(x: float) -> float {
    return x * 0.5 + 0.25
}

material HelperProbe {
    param gain : float = 1.0

    surface(geo) -> color {
        let v = saturate(geo.uv.x * gain)
        return rgb(v, v * 0.5, 0.25)
    }
}
`
	res, err := Compile([]byte(src), CompileOptions{Targets: []Target{TargetWGSL}})
	if err != nil {
		t.Fatalf("user saturate helper compile: %v", err)
	}
	art, ok := res.Artifact(TargetWGSL)
	if !ok {
		t.Fatal("missing WGSL artifact")
	}
	if strings.Contains(art.Source, "clamp(") {
		t.Fatalf("user helper was rewritten to clamp:\n%s", art.Source)
	}
	if !strings.Contains(art.Source, "0.5") || !strings.Contains(art.Source, "0.25") {
		t.Fatalf("user helper body not reflected in WGSL:\n%s", art.Source)
	}
}
