package validate

import (
	"testing"

	"m31labs.dev/selena"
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
