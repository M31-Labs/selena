package validate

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

func TestCinemaPostAndMeshValidateAcrossTargets(t *testing.T) {
	postSrc := []byte(`material CinemaGrade kind post {
    param exposure : float = 1.15
    param bloomStrength : float = 0.28
    param vignetteStrength : float = 0.22

    surface(geo) -> color {
        let raw = sceneColor(geo.uv).rgb * exposure
        let bloom = mlWarmHalation(mlSoftThreshold(raw, 1.0, 0.5), 0.35)
        let graded = mlToneMapAgXPunchy(raw + bloom * bloomStrength) * mlVignette(geo.uv, vignetteStrength, 0.55)
        let pix = geo.uv * sceneSize()
        let dithered = mlDither8(mlLinearToSRGB(graded), pix)
        return rgb(dithered.x, dithered.y, dithered.z, 1.0)
    }
}`)
	r, err := materiallib.Compile(postSrc, selena.CompileOptions{}, materiallib.Cinema)
	if err != nil {
		t.Fatal(err)
	}
	w, _ := r.Artifact(selena.TargetWGSL)
	if wres := wgslcheck.Validate(w.Source); !wres.OK() {
		t.Fatalf("wgslcheck failed on CinemaGrade:\n%v\n%s", wres.Err(), w.Source)
	}
	t.Run("post-wgsl-naga", func(t *testing.T) { shadertest.Shader(t, "naga", w.Source, ".wgsl", nil) })
	e, _ := r.Artifact(selena.TargetGLES)
	t.Run("post-gles-vert", func(t *testing.T) { shadertest.Shader(t, "glslangValidator", e.Vertex, ".vert", nil) })
	t.Run("post-gles-frag", func(t *testing.T) { shadertest.Shader(t, "glslangValidator", e.Fragment, ".frag", nil) })
	g, _ := r.Artifact(selena.TargetGLSL)
	t.Run("post-glsl-frag", func(t *testing.T) { shadertest.Shader(t, "glslangValidator", essl100(g.Fragment), ".frag", nil) })

	meshSrc := []byte(`material StudioProbe {
    param baseColor : color = rgb(0.75, 0.14, 0.22)
    param keyDir : vec3
    param rimDir : vec3
    context { cameraPos : vec3 }

    surface(geo) -> color {
        let n = normalize(geo.worldNormal)
        let v = normalize(cameraPos - geo.worldPos)
        let refl = reflect(-v, n)
        let ibl = mlStudioIBL(refl, keyDir, rimDir)
        let f = mlFresnelDielectric(max(dot(n, v), 0.0), 1.48)
        let absorb = mlBeerLambert(vec3f(0.25, 0.6, 0.9), 0.4)
        let col = mlToneMapAgX(baseColor * absorb + ibl * f)
        return rgb(col.x, col.y, col.z)
    }
}`)
	mr, err := materiallib.Compile(meshSrc, selena.CompileOptions{}, materiallib.Cinema)
	if err != nil {
		t.Fatal(err)
	}
	mw, _ := mr.Artifact(selena.TargetWGSL)
	if wres := wgslcheck.Validate(mw.Source); !wres.OK() {
		t.Fatalf("wgslcheck failed on StudioProbe:\n%v\n%s", wres.Err(), mw.Source)
	}
	t.Run("mesh-wgsl-naga", func(t *testing.T) { shadertest.Shader(t, "naga", mw.Source, ".wgsl", nil) })
	me, _ := mr.Artifact(selena.TargetGLES)
	t.Run("mesh-gles-frag", func(t *testing.T) { shadertest.Shader(t, "glslangValidator", me.Fragment, ".frag", nil) })
	mg, _ := mr.Artifact(selena.TargetGLSL)
	t.Run("mesh-glsl-frag", func(t *testing.T) { shadertest.Shader(t, "glslangValidator", essl100(mg.Fragment), ".frag", nil) })
}

func TestCinemaCoutureSurfaceV2NativeValidate(t *testing.T) {
	src := []byte(`material CoutureSilkVelvet {
    param baseTint : color = rgb(0.55, 0.08, 0.14)
    param sheenTint : color = rgb(1.0, 0.72, 0.76)
    param weaveFreq : float = 48.0

    surface(geo) -> Surface {
        let weave = mlWeaveAA(geo.uv, weaveFreq)
        let twill = mlTwillAA(geo.uv, weaveFreq * 0.75)
        let herr = mlHerringboneAA(geo.uv, weaveFreq * 0.5)
        let brush = mlBrushedGrainAA(geo.uv, 64.0, 8.0)
        let nap = mlVelvetNap(geo.uv, 18.0)
        let n = normalize(geo.worldNormal + geo.tangent * (nap.x * 0.08) + geo.bitangent * (nap.y * 0.08))
        let col = baseTint * (0.85 + 0.15 * weave * twill + 0.05 * herr + 0.05 * brush)
        let s0 = withNormal(pbr(col, 0.42 + 0.18 * weave, 0.05), n)
        let s1 = withSheenRoughness(withSheenColor(withSheen(s0, 0.85), sheenTint), 0.32)
        let s2 = withAnisotropy(withClearcoat(s1, 0.25, 0.12), 0.65, 0.4)
        return withDispersion(withIridescence(s2, 0.4, 1.38, 340.0), 0.15)
    }
}`)
	r, err := materiallib.Compile(src, selena.CompileOptions{}, materiallib.Cinema)
	if err != nil {
		t.Fatal(err)
	}
	if r.Layout.Surface == nil || r.Layout.Surface.ABI != bindings.SurfaceABIv2 || r.Layout.Surface.Version != bindings.SurfaceV2Version {
		t.Fatalf("expected native Surface ABI v2 descriptor, got %+v", r.Layout.Surface)
	}
	for _, want := range []string{"clearcoatRoughness", "sheenColor", "sheenRoughness", "iridescence", "iridescenceIOR", "iridescenceThickness", "anisotropy", "anisotropyRotation", "dispersion"} {
		found := false
		for _, got := range r.Layout.Surface.Outputs {
			if got == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("Surface.Outputs missing %q: %v", want, r.Layout.Surface.Outputs)
		}
	}
	w, _ := r.Artifact(selena.TargetWGSL)
	if !strings.Contains(w.Source, "sheenColor : vec3<f32>") || !strings.Contains(w.Source, "dispersion : f32") {
		t.Fatalf("WGSL v2 hook missing v2 fields:\n%s", w.Source)
	}
	wHarness := wgsl.SurfaceHarness(w.Source, len(r.Layout.Textures))
	if wres := wgslcheck.Validate(wHarness); !wres.OK() {
		t.Fatalf("wgslcheck failed on Surface v2 hook:\n%v\n%s", wres.Err(), wHarness)
	}
	t.Run("surface-v2-wgsl-naga", func(t *testing.T) {
		shadertest.Shader(t, "naga", wHarness, ".wgsl", nil)
	})
	g, _ := r.Artifact(selena.TargetGLES)
	if !strings.Contains(g.Fragment, "vec3 sheenColor;") || !strings.Contains(g.Fragment, "float dispersion;") {
		t.Fatalf("GLES v2 hook missing v2 fields:\n%s", g.Fragment)
	}
	t.Run("surface-v2-gles", func(t *testing.T) {
		shadertest.Shader(t, "glslangValidator", gles.SurfaceHarness(g.Fragment, len(r.Layout.Textures)), ".frag", nil)
	})
}
