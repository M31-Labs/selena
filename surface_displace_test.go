package selena_test

import (
	"strings"
	"testing"

	"m31labs.dev/selena"
	"m31labs.dev/selena/bindings"
	"m31labs.dev/selena/emit/gles"
	"m31labs.dev/selena/emit/wgsl"
	"m31labs.dev/selena/internal/shadertest"
	"m31labs.dev/selena/materiallib"
	"m31labs.dev/selena/wgslcheck"
)

func TestSurfaceVertexDisplaceVec3(t *testing.T) {
	const source = `material M {
		param amp : float = 0.25
		vertex(geo) -> vec3 { return geo.position + geo.normal * (amp * sin(geo.time)) }
		surface(geo) -> Surface { return pbr(rgb(0.4, 0.5, 0.6), 0.3, 0.0) }
	}`
	res, err := selena.Compile([]byte(source), selena.CompileOptions{Targets: []selena.Target{selena.TargetWGSL, selena.TargetGLES}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Layout.Surface == nil || res.Layout.Surface.ABI != "selena.surface.v2" {
		t.Fatalf("surface = %+v, want selena.surface.v2", res.Layout.Surface)
	}
	if len(res.Layout.Surface.Outputs) != 0 {
		t.Fatalf("outputs = %v, want none extra for plain pbr", res.Layout.Surface.Outputs)
	}
	if res.Layout.EntryPoints.Vertex != "selenaDisplace" {
		t.Fatalf("vertex entry = %q", res.Layout.EntryPoints.Vertex)
	}
	w, ok := res.Artifact(selena.TargetWGSL)
	if !ok || !strings.Contains(w.Vertex, "selenaDisplace") {
		t.Fatalf("wgsl vertex missing selenaDisplace: %q", w.Vertex)
	}
	g, ok := res.Artifact(selena.TargetGLES)
	if !ok || !strings.Contains(g.Vertex, "selenaDisplace") {
		t.Fatalf("gles vertex missing selenaDisplace: %q", g.Vertex)
	}
	if verdict := wgslcheck.Validate(wgsl.SurfaceVertexHarness(w.Source, w.Vertex, 0)); !verdict.OK() {
		t.Fatal(verdict.Err())
	}
	// shadertest.Shader skips (or fails under SELENA_REQUIRE_VALIDATORS=1) if glslangValidator is absent.
	shadertest.Shader(t, "glslangValidator", gles.SurfaceVertexHarness(g.Fragment, g.Vertex), ".vert", nil)
}

func TestSurfaceVertexDisplaceNormalAndArrayWithMaterialLib(t *testing.T) {
	const body = `material M {
		param weights : array<float, 4>
		param steps : int
		param amp : float = 0.25
		vertex(geo) -> Displace {
			return displace(mlWaveDisplace(geo.position, geo.normal, vec3f(1.0, 0.0, 0.0), weights[0i], amp, geo.time), mlWaveDisplaceNormal(geo.position, geo.normal, vec3f(1.0, 0.0, 0.0), weights[0i], amp, geo.time))
		}
		surface(geo) -> Surface { return mlIridescentCoat(rgb(0.4, 0.5, 0.6), 0.2, 0.1, 1.0, 0.05, 0.8, 420.0) }
	}`
	res, err := materiallib.Compile([]byte(body), selena.CompileOptions{Targets: []selena.Target{selena.TargetWGSL, selena.TargetGLES}}, materiallib.Surface)
	if err != nil {
		t.Fatal(err)
	}
	w, ok := res.Artifact(selena.TargetWGSL)
	if !ok || !strings.Contains(w.Vertex, "SelenaDisplaceOut") {
		t.Fatalf("wgsl vertex missing SelenaDisplaceOut: %q", w.Vertex)
	}
	if g, ok := res.Artifact(selena.TargetGLES); !ok || !strings.Contains(g.Vertex, "SelenaDisplaceOut") {
		t.Fatalf("gles vertex missing SelenaDisplaceOut: %q", g.Vertex)
	}
	for _, want := range []string{"iridescence", "clearcoatRoughness"} {
		found := false
		for _, o := range res.Layout.Surface.Outputs {
			if o == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("surface outputs %v missing %s", res.Layout.Surface.Outputs, want)
		}
	}
	if _, err := bindings.PackUniformsWithDefaults(res.Layout, map[string]any{"weights": []float32{1, 2, 3, 4}, "steps": 3}); err != nil {
		t.Fatal(err)
	}
	if v := wgslcheck.Validate(wgsl.SurfaceVertexHarness(w.Source, w.Vertex, 0)); !v.OK() {
		t.Fatal(v.Err())
	}
}

func TestPostDataTextureFormatsAndBindings(t *testing.T) {
	const source = `material P kind post {
		param lut : texture2d format rgba16float
		param field : texture2d format r32float
		surface(post) -> vec4 {
			let f = load(field, 0i, 0i).r
			return sample(lut, post.uv) + vec4f(f, f, f, 1.0)
		}
	}`
	res, err := selena.Compile([]byte(source), selena.CompileOptions{Targets: []selena.Target{selena.TargetWGSL}})
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]bindings.Texture{}
	for _, tx := range res.Layout.Textures {
		byName[tx.Name] = tx
	}
	lut, ok1 := byName["lut"]
	field, ok2 := byName["field"]
	if !ok1 || !ok2 || len(res.Layout.Textures) != 2 {
		t.Fatalf("textures = %+v", res.Layout.Textures)
	}
	if lut.Format != "rgba16float" || field.Format != "r32float" {
		t.Fatalf("formats lut=%q field=%q", lut.Format, field.Format)
	}
	if field.SampleMode != "load" {
		t.Fatalf("field sample mode = %q, want load", field.SampleMode)
	}
	w, _ := res.Artifact(selena.TargetWGSL)
	for _, want := range []string{"@binding(5)", "@binding(6)", "@binding(7)", "@binding(8)", "textureLoad"} {
		if !strings.Contains(w.Source, want) {
			t.Fatalf("wgsl missing %q:\n%s", want, w.Source)
		}
	}
	if v := wgslcheck.Validate(w.Source); !v.OK() {
		t.Fatal(v.Err())
	}
}

func TestSurfaceVertexDisplaceDiagnostics(t *testing.T) {
	cases := []struct {
		name, src, want string
	}{
		{"vec4 return", `material M {
			vertex(geo) -> vec4 { return vec4f(geo.position, 1.0) }
			surface(geo) -> Surface { return pbr(rgb(1,1,1), 0.5, 0.0) }
		}`, "vertex() is not supported"},
		{"texture in vertex", `material M {
			param albedo : texture2d
			vertex(geo) -> vec3 { return geo.position + sample(albedo, geo.uv).xyz }
			surface(geo) -> Surface { return pbr(rgb(1,1,1), 0.5, 0.0) }
		}`, ""},
		{"worldPos in vertex", `material M {
			vertex(geo) -> vec3 { return geo.position + geo.worldPos }
			surface(geo) -> Surface { return pbr(rgb(1,1,1), 0.5, 0.0) }
		}`, "worldPos"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := selena.Compile([]byte(tc.src), selena.CompileOptions{})
			if err == nil {
				t.Fatalf("expected error")
			}
			if tc.want != "" && !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err=%v want %q", err, tc.want)
			}
		})
	}
}
