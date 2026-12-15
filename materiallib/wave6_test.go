package materiallib

import (
	"strings"
	"testing"

	"m31labs.dev/selena"
	"m31labs.dev/selena/emit/gles"
	"m31labs.dev/selena/emit/wgsl"
	"m31labs.dev/selena/internal/shadertest"
)

// TestWave6HelpersConformAcrossTargets compiles the Wave 6 helpers with
// dynamic inputs so no helper can hide behind constant folding. The color
// material covers the 15 non-surface helpers across WGSL, GLSL, Metal and
// GLES; the surface-kind material covers the four projection and specular-AA
// helpers through the WGSL/GLES surface harnesses. Both run with and without
// the optimizer.
func TestWave6HelpersConformAcrossTargets(t *testing.T) {
	colorSource := []byte("material Wave6 {\n" + moduleContext[LightingPBR] + `
param uv2 : vec2
param p3 : vec3
param nrm : vec3
param viewDir : vec3
param baseCol : color
param f0 : vec3
param absCol : vec3
param r : float
param m : float
param timeF : float
surface(geo) -> color {
    let cc = mlLightPBRClearCoat(0i, geo.worldPos, nrm, viewDir, baseCol, r, m, 1.0, 0.15, 0.8)
    let env = mlEnvBRDFApprox(r, m)
    let msc = mlMultiScatterGGXCompensation(f0, r, m)
    let burley = mlDiffuseBurley(m, r, 0.5, r)
    let dual = mlDualGGX(m, r, 0.5, 0.5, 0.2, 0.4, 0.3, f0, 1.0)
    let irid = mlIridescenceFresnel(m, 1.35, 400.0, f0)
    let h21 = mlHash21Fast(uv2)
    let h31 = mlHash31Fast(p3)
    let rid = mlRidgedFBm2(uv2)
    let tm = mlTonemapPBRNeutral(p3)
    let wave = mlGerstnerWave(p3, uv2, m, 4.0, timeF)
    let refr = mlSnellRefract(viewDir, nrm, 1.33)
    let trans = mlBeerLambertRGB(absCol, timeF)
    let hfog = mlHeightFog(viewDir, p3, 0.02, 0.1)
    let phase = mlHenyeyGreensteinDual(m, 0.7, -0.3, 0.6)
    return rgb(cc.x + env.x + msc.x + burley + dual.x + irid.x + h21 + h31 + rid + tm.x + wave.x + refr.x + trans.x + hfog + phase, cc.y + env.y + msc.y + dual.y + irid.y + tm.y + wave.y + refr.y + trans.y, cc.z + msc.z + dual.z + irid.z + tm.z + wave.z + refr.z + trans.z)
}
}`)
	for _, opts := range []selena.CompileOptions{{}, {Optimize: true}} {
		res, err := Compile(colorSource, opts, BRDF, LightingPBR, Procedural, Cinema, Game, Sky)
		if err != nil {
			t.Fatal(err)
		}
		validateArtifacts(t, res)
	}

	surfaceSource := []byte(`material Wave6Surface {
param tex : texture2d
param scaleF : float = 0.5
param sharpF : float = 4.0
param roughF : float = 0.3
surface(geo) -> Surface {
    let tri = mlTriplanarGrad(tex, geo.worldPos, geo.worldNormal, scaleF, sharpF)
    let bi = mlBiplanarGrad(tex, geo.worldPos, geo.worldNormal, scaleF, sharpF)
    let sto = mlSampleStochasticGrad(tex, geo.uv)
    let aa = mlSpecularAA(geo.worldNormal, roughF, 0.25, 0.18)
    return pbr(tri.rgb * 0.4 + bi.rgb * 0.3 + sto.rgb * 0.3, aa, sto.a)
}}`)
	for _, opts := range []selena.CompileOptions{{}, {Optimize: true}} {
		res, err := Compile(surfaceSource, opts, Surface)
		if err != nil {
			t.Fatal(err)
		}
		w, ok := res.Artifact(selena.TargetWGSL)
		g, ok2 := res.Artifact(selena.TargetGLES)
		if !ok || !ok2 || len(res.Artifacts) != 2 {
			t.Fatalf("surface artifacts: %d", len(res.Artifacts))
		}
		shadertest.Shader(t, "naga", wgsl.SurfaceHarness(w.Source, len(res.Layout.Textures)), ".wgsl", nil)
		shadertest.Shader(t, "glslangValidator", gles.SurfaceHarness(g.Fragment, len(res.Layout.Textures)), ".frag", nil)
	}
}

// TestWave6BiplanarSamplesAndClearCoatLightEval pins the projection sample
// counts (two gradient samples for biplanar, three for triplanar) and verifies
// that the clearcoat light helper evaluates mlLightRadiance once: its single
// smoothstep must not be duplicated by expression substitution.
func TestWave6BiplanarSamplesAndClearCoatLightEval(t *testing.T) {
	biSource := []byte(`material Wave6Biplanar {
param tex : texture2d
param scaleF : float = 0.5
param sharpF : float = 4.0
surface(geo) -> Surface {
    let c = mlBiplanarGrad(tex, geo.worldPos, geo.worldNormal, scaleF, sharpF)
    return pbr(c.rgb, 0.5, 0.0)
}}`)
	bi, err := Compile(biSource, selena.CompileOptions{}, Surface)
	if err != nil {
		t.Fatal(err)
	}
	biWGSL, ok := bi.Artifact(selena.TargetWGSL)
	if !ok {
		t.Fatal("biplanar material has no WGSL artifact")
	}
	if got := strings.Count(biWGSL.Source, "textureSampleGrad"); got != 2 {
		t.Fatalf("biplanar WGSL textureSampleGrad count = %d, want 2", got)
	}

	triSource := []byte(`material Wave6Triplanar {
param tex : texture2d
param scaleF : float = 0.5
param sharpF : float = 4.0
surface(geo) -> Surface {
    let c = mlTriplanarGrad(tex, geo.worldPos, geo.worldNormal, scaleF, sharpF)
    return pbr(c.rgb, 0.5, 0.0)
}}`)
	tri, err := Compile(triSource, selena.CompileOptions{}, Surface)
	if err != nil {
		t.Fatal(err)
	}
	triWGSL, ok := tri.Artifact(selena.TargetWGSL)
	if !ok {
		t.Fatal("triplanar material has no WGSL artifact")
	}
	if got := strings.Count(triWGSL.Source, "textureSampleGrad"); got != 3 {
		t.Fatalf("triplanar WGSL textureSampleGrad count = %d, want 3", got)
	}

	ccSource := []byte("material Wave6ClearCoat {\n" + moduleContext[LightingPBR] + `
param nrm : vec3 = vec3f(0.2, 0.3, 0.9)
param viewDir : vec3 = vec3f(0.1, 0.2, 0.97)
param baseCol : color = rgb(0.5, 0.25, 0.15)
surface(geo) -> color {
    return mlLightPBRClearCoat(0i, geo.worldPos, nrm, viewDir, baseCol, 0.35, 0.2, 1.0, 0.15, 0.8)
}}`)
	cc, err := Compile(ccSource, selena.CompileOptions{}, LightingPBR)
	if err != nil {
		t.Fatal(err)
	}
	ccWGSL, ok := cc.Artifact(selena.TargetWGSL)
	if !ok {
		t.Fatal("clearcoat material has no WGSL artifact")
	}
	if got := strings.Count(ccWGSL.Source, "smoothstep("); got != 1 {
		t.Fatalf("clearcoat WGSL smoothstep count = %d, want 1 (single mlLightRadiance evaluation)", got)
	}
}
