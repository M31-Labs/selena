package selena

import (
	"reflect"
	"strings"
	"testing"
)

// splatSrc is a material that scalar-splats a constant into vec2f/vec4f and a
// nonconstant float (geo.uv.x) into vec3f, then combines the results.
const splatSrc = `material Splat {
    surface(geo) -> color {
        let a = vec2f(0.5)
        let b = vec3f(geo.uv.x)
        let c = vec4f(0.25)
        return b + vec3f(a.x) + vec3f(c.y)
    }
}`

// expandedSrc is splatSrc with each splat spelled out component by component;
// it must lower to the same host bindings as the splat form.
const expandedSrc = `material Splat {
    surface(geo) -> color {
        let a = vec2f(0.5, 0.5)
        let b = vec3f(geo.uv.x, geo.uv.x, geo.uv.x)
        let c = vec4f(0.25, 0.25, 0.25, 0.25)
        return b + vec3f(a.x, a.x, a.x) + vec3f(c.y, c.y, c.y)
    }
}`

func artifactText(t *testing.T, res Result, target Target) string {
	t.Helper()
	art, ok := res.Artifact(target)
	if !ok {
		t.Fatalf("missing %s artifact", target)
	}
	if target == TargetGLSL || target == TargetGLES {
		return art.Vertex + "\n" + art.Fragment
	}
	return art.Source
}

func TestVectorScalarSplatEmitsNativeConstructors(t *testing.T) {
	res, err := Compile([]byte(splatSrc), CompileOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// Native single-argument splat spellings per backend.
	want := map[Target][]string{
		TargetWGSL:  {"vec2<f32>(0.5)", "vec4<f32>(0.25)"},
		TargetGLSL:  {"vec2(0.5)", "vec4(0.25)"},
		TargetGLES:  {"vec2(0.5)", "vec4(0.25)"},
		TargetMetal: {"float2(0.5)", "float4(0.25)"},
	}
	for target, subs := range want {
		text := artifactText(t, res, target)
		for _, sub := range subs {
			if !strings.Contains(text, sub) {
				t.Errorf("%s output missing splat %q:\n%s", target, sub, text)
			}
		}
		// The nonconstant splat: vec3 constructor applied once to geo.uv.x
		// (emitted as vUv.x on every backend), never duplicated per component.
		if n := strings.Count(text, "vUv.x"); n != 1 {
			t.Errorf("%s output has %d occurrences of vUv.x, want exactly 1 (no duplication):\n%s", target, n, text)
		}
	}
}

func TestVectorScalarSplatKeepsBindings(t *testing.T) {
	splat, err := Compile([]byte(splatSrc), CompileOptions{Targets: []Target{}})
	if err != nil {
		t.Fatal(err)
	}
	expanded, err := Compile([]byte(expandedSrc), CompileOptions{Targets: []Target{}})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(splat.Layout, expanded.Layout) {
		t.Fatalf("splat changed bindings:\nsplat    %+v\nexpanded %+v", splat.Layout, expanded.Layout)
	}
	if !reflect.DeepEqual(splat.Module.Uniforms, expanded.Module.Uniforms) ||
		!reflect.DeepEqual(splat.Module.Textures, expanded.Module.Textures) ||
		!reflect.DeepEqual(splat.Module.Attributes, expanded.Module.Attributes) {
		t.Fatal("splat changed module interface vs expanded form")
	}
}

func TestVectorScalarSplatRejectsBadArgs(t *testing.T) {
	cases := map[string]string{
		"zero args vec2f":   "vec2f()",
		"zero args vec3f":   "vec3f()",
		"zero args vec4f":   "vec4f()",
		"too many vec2f":    "vec2f(0.1, 0.2, 0.3)",
		"too many vec3f":    "vec3f(0.1, 0.2, 0.3, 0.4)",
		"too many vec4f":    "vec4f(0.1, 0.2, 0.3, 0.4, 0.5)",
		"wrong width vec2f": "vec2f(0.1, 0.2, 0.3, 0.4)",
		"wrong width vec3f": "vec3f(vec3f(0.1, 0.2, 0.3), 0.4)",
		"bool splat vec2f":  "vec2f(true)",
		"bool splat vec3f":  "vec3f(true)",
		"bool splat vec4f":  "vec4f(false)",
		"bool component":    "vec3f(0.1, true, 0.3)",
	}
	for name, expr := range cases {
		src := "material Bad {\n    surface(geo) -> color {\n        let v = " + expr + "\n        return vec3f(v.x, v.y, v.z)\n    }\n}"
		if _, err := Compile([]byte(src), CompileOptions{Targets: []Target{}}); err == nil {
			t.Errorf("%s: Compile(%s) succeeded, want error", name, expr)
		}
	}
}

func TestVectorMixedWidthConstructorsStillValid(t *testing.T) {
	src := `material Mixed {
    surface(geo) -> color {
        let a = vec3f(vec2f(0.1, 0.2), 0.3)
        let b = vec4f(vec3f(0.4, 0.5, 0.6), 0.7)
        let c = vec4f(vec2f(0.8, 0.9), 0.15, 0.16)
        return a + b.rgb + c.rgb
    }
}`
	if _, err := Compile([]byte(src), CompileOptions{}); err != nil {
		t.Fatalf("mixed-width constructors rejected: %v", err)
	}
}

// vecAliasF and vecAliasPlain are identical except vecNf vs vecN spellings,
// covering scalar splats and composite/mixed-width constructors. They must
// compile to identical artifacts on every target.
const vecAliasF = `material VecAlias {
    surface(geo) -> color {
        let a = vec2f(0.5)
        let b = vec3f(geo.uv.x)
        let c = vec4f(0.25)
        let d = vec2f(0.1, 0.2)
        let e = vec3f(vec2f(0.3, 0.4), 0.5)
        let f = vec4f(vec3f(0.6, 0.7, 0.8), 0.9)
        let g = vec4f(vec2f(0.15, 0.16), 0.17, 0.18)
        return b + vec3f(a.x) + vec3f(c.y) + vec3f(d.x, d.y, e.z) + f.rgb + g.rgb
    }
}`

const vecAliasPlain = `material VecAlias {
    surface(geo) -> color {
        let a = vec2(0.5)
        let b = vec3(geo.uv.x)
        let c = vec4(0.25)
        let d = vec2(0.1, 0.2)
        let e = vec3(vec2(0.3, 0.4), 0.5)
        let f = vec4(vec3(0.6, 0.7, 0.8), 0.9)
        let g = vec4(vec2(0.15, 0.16), 0.17, 0.18)
        return b + vec3(a.x) + vec3(c.y) + vec3(d.x, d.y, e.z) + f.rgb + g.rgb
    }
}`

func TestVectorPlainAliasesMatchVecFAllTargets(t *testing.T) {
	withF, err := Compile([]byte(vecAliasF), CompileOptions{})
	if err != nil {
		t.Fatalf("vecNf compile: %v", err)
	}
	withPlain, err := Compile([]byte(vecAliasPlain), CompileOptions{})
	if err != nil {
		t.Fatalf("vecN compile: %v", err)
	}
	if !reflect.DeepEqual(withPlain.Layout, withF.Layout) {
		t.Fatalf("vecN layout differs from vecNf")
	}
	if !reflect.DeepEqual(withPlain.Module.Uniforms, withF.Module.Uniforms) ||
		!reflect.DeepEqual(withPlain.Module.Textures, withF.Module.Textures) ||
		!reflect.DeepEqual(withPlain.Module.Attributes, withF.Module.Attributes) {
		t.Fatal("vecN module interface differs from vecNf")
	}
	// Require all four artifacts on both sides, compared per target.
	if len(withF.Artifacts) != len(AllTargets()) || len(withPlain.Artifacts) != len(AllTargets()) {
		t.Fatalf("artifact counts: vecNf=%d vecN=%d want %d each", len(withF.Artifacts), len(withPlain.Artifacts), len(AllTargets()))
	}
	for _, target := range AllTargets() {
		want, ok := withF.Artifact(target)
		if !ok {
			t.Fatalf("vecNf missing %s artifact", target)
		}
		got, ok := withPlain.Artifact(target)
		if !ok {
			t.Fatalf("vecN missing %s artifact", target)
		}
		if got.Target != want.Target || got.Source != want.Source || got.Vertex != want.Vertex || got.Fragment != want.Fragment {
			// Concise mismatch report only: no full shader dumps.
			t.Errorf("%s artifact differs (src %d vs %d bytes, vert %d vs %d, frag %d vs %d)",
				target, len(got.Source), len(want.Source), len(got.Vertex), len(want.Vertex), len(got.Fragment), len(want.Fragment))
		}
	}
}
