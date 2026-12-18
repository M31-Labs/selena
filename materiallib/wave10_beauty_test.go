package materiallib

import (
	"testing"

	"m31labs.dev/selena"
	"m31labs.dev/selena/emit/gles"
	"m31labs.dev/selena/emit/wgsl"
	"m31labs.dev/selena/internal/shadertest"
)

// TestWave10BeautyHelpersConformAcrossTargets compiles every Wave 10 BRDF,
// cinema optics, sky/aurora/starfield, procedural curl/domain-warp, and
// surface weather/patina helper across WGSL, GLSL, Metal, and GLES.
func TestWave10BeautyHelpersConformAcrossTargets(t *testing.T) {
	colorSource := []byte(`material Wave10Beauty {
param nrm : vec3
param viewDir : vec3
param lightDir : vec3
param tang : vec3
param rad : vec3
param baseCol : vec3
param scatterCol : vec3
param roughF : float
param thickF : float
param timeF : float
surface(geo) -> color {
    let dir = normalize(nrm)
    let v = normalize(viewDir)
    let l = normalize(lightDir)
    let t = normalize(tang)

    // BRDF & subsurface / hair / dispersion / LTC helpers
    let burley = mlSubsurfaceBurley(thickF + 0.1, scatterCol + vec3f(0.05, 0.05, 0.05))
    let skinWrap = mlPreIntegratedSkin(dot(dir, l), 0.35, scatterCol)
    let hair = mlMarschnerHairLobe(t, v, l, -0.05, clamp(roughF, 0.08, 0.8), baseCol)
    let disp = mlCauchyDispersionIOR(1.52, 42.0)
    let ltcEdge = mlLTCEdgeIntegrate(dir, v)
    let ltcQuad = mlLTCPolygonFactor(
        vec3f(-1.0, -1.0, 2.0),
        vec3f(1.0, -1.0, 2.0),
        vec3f(1.0, 1.0, 2.0),
        vec3f(-1.0, 1.0, 2.0)
    )
    let sss = mlEvaluatePBRSubsurface(dir, v, l, rad, baseCol, clamp(roughF, 0.08, 0.9), scatterCol, thickF)

    // Procedural curl + domain-warped FBM
    let curl = mlCurlNoise2(geo.uv * 4.0, 0.02)
    let warp = mlDomainWarpFBm2(geo.uv * 3.0 + curl * 0.25, 0.4)

    // Sky, stars, Milky Way, aurora, and multi-scatter clouds
    let atm = mlAtmosphereOzone(dir, l, 2.2)
    let stars = mlStarfield(dir, 0.65, timeF)
    let milky = mlMilkyWayBand(dir, 0.5)
    let aurora = mlAuroraCurtain(dir, timeF, 0.8)
    let cloud = mlCloudMultiScatter(0.65, 0.4, dot(v, l), rad, atm)

    // Surface weather & procedural masks
    let rain = mlRainRipples(geo.uv * 8.0, timeF, 0.7)
    let caust = mlWaterCaustics(geo.uv * 6.0, timeF, 1.5)
    let sparkle = mlSnowSparkle(geo.worldPos, v, dir, 0.8)
    let wear = mlEdgeWearMask(0.4, warp, 0.6)
    let paint = mlPainterlyPigment(baseCol, geo.uv, 12.0, 0.25)

    // Cinema filmic optics & grading
    let k = (caust + sparkle + wear + ltcQuad + disp.x + ltcEdge.y) * 0.01
    let hdr = sss + hair + burley * 0.1 + skinWrap * 0.1 + atm * 0.2 + stars + milky + aurora + cloud + paint * 0.2 + rain * 0.02 + vec3f(k, k, k)
    let kw = mlKarisWeight(hdr)
    let streak = mlAnamorphicStreak(geo.uv, vec2f(0.5, 0.5), 0.35, 18.0)
    let halo = mlFilmicHalation(hdr * kw, 0.25, 0.7)
    let wb = mlWhiteBalance(hdr + halo + vec3f(streak * 0.05, streak * 0.05, streak * 0.05), 0.1, -0.05)
    let graded = mlLiftGammaGain(wb, vec3f(0.01, 0.01, 0.01), vec3f(1.0, 1.0, 1.0), vec3f(1.05, 1.02, 0.98))
    return mlToneMapACESFitted(graded)
}
}`)
	for _, opts := range []selena.CompileOptions{{}, {Optimize: true}} {
		res, err := Compile(colorSource, opts, BRDF, LightingPBR, Procedural, Sky, Surface, Cinema)
		if err != nil {
			t.Fatal(err)
		}
		validateArtifacts(t, res)
	}

	surfaceSource := []byte(`material Wave10PatinaSurface {
param baseCol : vec3 = vec3(0.55, 0.42, 0.28)
param patinaCol : vec3 = vec3(0.24, 0.58, 0.52)
param timeF : float = 1.5
surface(geo) -> Surface {
    let rainN = mlRainRipples(geo.worldPos.xz, timeF, 0.8)
    let caust = mlWaterCaustics(geo.worldPos.xz, timeF, 1.2)
    let wear = mlEdgeWearMask(0.35, mlDomainWarpFBm2(geo.uv * 4.0, 0.3), 0.7)
    let s = mlOxidizedPatina(mlPainterlyPigment(baseCol, geo.uv, 10.0, 0.15), 0.28, 0.9, wear, patinaCol)
    return withNormal(
        withEmissive(pbr(s.baseColor, s.roughness, s.metallic), s.baseColor * caust * 0.05),
        normalize(geo.worldNormal + rainN * 0.25)
    )
}
}`)
	for _, opts := range []selena.CompileOptions{{}, {Optimize: true}} {
		res, err := Compile(surfaceSource, opts, Procedural, Surface)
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
