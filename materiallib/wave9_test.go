package materiallib

import (
	"testing"

	"m31labs.dev/selena"
	"m31labs.dev/selena/emit/gles"
	"m31labs.dev/selena/emit/wgsl"
	"m31labs.dev/selena/internal/shadertest"
)

// TestWave9HelpersConformAcrossTargets compiles the Wave 9 procedural,
// subsurface, volumetric and projection helpers with dynamic inputs across
// WGSL, GLSL, Metal and GLES, both with and without the optimizer.
func TestWave9HelpersConformAcrossTargets(t *testing.T) {
	colorSource := []byte(`material Wave9 {
param nrm : vec3
param viewDir : vec3
param lightDir : vec3
param albedo : vec3
param specCol : vec3
param scatterCol : vec3
param roughF : float
param poreRoughF : float
param wrapF : float
param thickF : float
param scatterF : float
param p3 : vec3
param footF : float
param densF : float
param stepF : float
param cosF : float
param gF : float
surface(geo) -> color {
    let skin = mlSkinLighting(nrm, viewDir, lightDir, albedo, specCol, scatterCol, roughF, poreRoughF, wrapF, thickF, scatterF)
    let fbm = mlFBm3Fast(p3)
    let fbmF = mlFBm3Filtered(p3, footF)
    let phase = mlPhaseHG(cosF, gF)
    let stepV = mlVolumeStep(densF, stepF, albedo, specCol, phase, 0.9)
    let vol4 = mlVolumetricScatter4(densF, stepF, albedo, specCol, phase, 1.0)
    return rgb(skin.x + fbm + stepV.x + vol4.x, skin.y + fbmF + stepV.y + vol4.y, skin.z + phase + vol4.z + vol4.w)
}
}`)
	for _, opts := range []selena.CompileOptions{{}, {Optimize: true}} {
		res, err := Compile(colorSource, opts, Game, Procedural, Sky)
		if err != nil {
			t.Fatal(err)
		}
		validateArtifacts(t, res)
	}

	surfaceSource := []byte(`material Wave9Surface {
param albedoTex : texture2d
param normalTex : texture2d
param ormTex : texture2d
param scaleF : float = 0.5
param sharpF : float = 4.0
param normStr : float = 1.0
surface(geo) -> Surface {
    let bi = mlBiplanarSet(albedoTex, normalTex, ormTex, geo.worldPos, geo.worldNormal, scaleF, sharpF, normStr)
    let hexCol = mlHexTileGrad(albedoTex, geo.uv, scaleF)
    let hexNrm = mlHexTileNormalGrad(normalTex, geo.uv, scaleF, normStr)
    return withNormal(pbr(bi.baseColor * 0.5 + hexCol.rgb * 0.5, bi.roughness, bi.metallic), normalize(bi.normal + hexNrm))
}
}`)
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
