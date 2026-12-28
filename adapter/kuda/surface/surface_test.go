package surface_test

import (
	"strings"
	"testing"

	"m31labs.dev/selena"
	"m31labs.dev/selena/adapter/kuda/surface"
	"m31labs.dev/selena/artifact"
	"m31labs.dev/selena/bindings"
	"m31labs.dev/selena/internal/shadertest"
	"m31labs.dev/selena/wgslcheck"
)

const wetRock = `material WetRock {
    param albedo : texture2d
    param wet : float = 0.0
    surface(geo) -> Surface {
        let s = pbr(sample(albedo, geo.uv).rgb, 0.85, 0.0)
        return withRoughness(s, mix(s.roughness, 0.2, wet))
    }
}`

func compile(t *testing.T, source string) (bindings.Layout, selena.Artifact) {
	t.Helper()
	res, err := selena.Compile([]byte(source), selena.CompileOptions{Targets: []selena.Target{selena.TargetWGSL}})
	if err != nil {
		t.Fatal(err)
	}
	// Exercise the same interface available to a host without the compiler.
	r := artifact.FromResult(res).Result()
	shader, ok := r.Artifact(selena.TargetWGSL)
	if !ok {
		t.Fatal("missing WGSL artifact")
	}
	return r.Layout, shader
}

func TestSurfaceHost(t *testing.T) {
	const simple = `material Plain {
		surface(geo) -> Surface { return pbr(rgb(0.5,0.2,0.1), 0.3, 0.0) }
	}`
	const displaced = `material Wind {
		param amplitude : float = 0.25
		vertex(geo) -> vec3 { return geo.position + geo.normal * (amplitude * sin(geo.time)) }
		surface(geo) -> Surface { return pbr(geo.color.rgb, 0.5, 0.0) }
	}`
	const film = `material Film {
		vertex(geo) -> Displace { return displace(geo.position, geo.normal) }
		surface(geo) -> Surface {
			let s = withAnisotropy(pbr(rgb(0.8,0.2,0.3), 0.35, 0.1), 0.4, 1.0)
			let coat = withIridescence(withClearcoat(s, 0.7, 0.2), 0.8, 1.3, 400.0)
			return withDispersion(withTransmission(coat, 0.5), 0.3)
		}
	}`
	for _, tc := range []struct {
		name, source       string
		want               []string
		uniforms, textures int
	}{
		{"plain", simple, []string{"s.baseColor * kudaFrame.color.rgb"}, 1, 0},
		{"wet", wetRock, []string{"@group(1) @binding(1) var selenaSurfaceTex0", "@group(1) @binding(2) var selenaSurfaceTex0Sampler", "@group(2) @binding(0) var<uniform> selenaParams"}, 2, 1},
		{"wind", displaced, []string{"pos = selenaDisplace(", "let albedo = max(s.baseColor,"}, 2, 0},
		{"film", film, []string{"s.iridescenceThickness", "s.dispersion", "norm = displaced.normal"}, 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			layout, shader := compile(t, tc.source)
			module, err := surface.ComposeWithVertex(layout, shader.Source, shader.Vertex)
			if err != nil {
				t.Fatal(err)
			}
			if shader.Vertex == "" {
				if got, err := surface.Compose(layout, shader.Source); err != nil || got != module {
					t.Errorf("nondeterministic fragment composition: %v", err)
				}
			}
			for _, part := range tc.want {
				if !strings.Contains(module, part) {
					t.Errorf("missing %q", part)
				}
			}
			stats := wgslcheck.Validate(module).Stats
			if len(stats.EntryPoints) != 2 || stats.UniformBuffers != tc.uniforms || stats.SampledTextures != tc.textures || stats.Samplers != tc.textures {
				t.Errorf("unexpected shader resource counts: %+v", stats)
			}
			shadertest.Shader(t, "naga", module, ".wgsl", nil)
		})
	}
}

func TestSurfaceContract(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*bindings.Layout, *selena.Artifact)
	}{
		{"kind", func(l *bindings.Layout, _ *selena.Artifact) { l.Kind = bindings.SurfaceKindMesh }},
		{"ABI", func(l *bindings.Layout, _ *selena.Artifact) { l.Surface.ABI = "unknown" }},
		{"texture", func(l *bindings.Layout, _ *selena.Artifact) { l.Surface.TextureNames[0] = "other" }},
		{"dimensions", func(l *bindings.Layout, _ *selena.Artifact) { l.Textures[0].Dimension = "cube" }},
		{"uniform slot", func(l *bindings.Layout, _ *selena.Artifact) { l.WGSL.Group = 1 }},
		{"uniform size", func(l *bindings.Layout, _ *selena.Artifact) { l.UniformBlock.Size = 0 }},
		{"empty hook", func(_ *bindings.Layout, a *selena.Artifact) { a.Source = "" }},
		{"malformed hook", func(_ *bindings.Layout, a *selena.Artifact) { a.Source += "{" }},
		{"unexpected vertex", func(_ *bindings.Layout, a *selena.Artifact) { a.Vertex = "invalid" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l, a := compile(t, wetRock)
			tc.mutate(&l, &a)
			if module, err := surface.ComposeWithVertex(l, a.Source, a.Vertex); err == nil || module != "" {
				t.Fatal("expected error and no module")
			}
		})
	}
}

func TestMissingDisplacement(t *testing.T) {
	layout, shader := compile(t, `material M {
		vertex(geo) -> vec3 { return geo.position }
		surface(geo) -> Surface { return pbr(rgb(0.1,0.2,0.3), 0.8, 0.0) }
	}`)
	if _, err := surface.Compose(layout, shader.Source); err == nil {
		t.Fatal("accepted a missing vertex hook")
	}
}
