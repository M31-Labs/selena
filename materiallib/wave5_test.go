package materiallib

import (
	"math"
	"testing"

	"m31labs.dev/selena"
)

func TestWave5ProceduralAndLightingHelpers(t *testing.T) {
	src := []byte(`material Wave5Probe {
param p : vec2 = vec2f(1.3, 2.7)
surface(geo) -> color {
	let w = mlWorley2(p)
	let c = mlCurl2Analytic(p)
	let dw = mlDomainWarp2Analytic(p, 0.35)
	return rgb(w.x + w.y, c.x + dw.x, c.y + dw.y)
}}`)
	res, err := Compile(src, selena.CompileOptions{Targets: []selena.Target{}}, Procedural)
	if err != nil {
		t.Fatal(err)
	}
	got, err := machine{env: map[string]val{"p": {f32(1.3), f32(2.7)}}}.run(res.Module.Fragment)
	if err != nil {
		t.Fatal(err)
	}
	for i, v := range got {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			t.Fatalf("non-finite component %d = %v", i, v)
		}
	}
}

func TestLightSpecularOpposingVectorsZeroHalfSafe(t *testing.T) {
	src := []byte("material SpecSafe {\n" + moduleContext[Lighting] + `
param nrm : vec3
param viewDir : vec3
param worldPos : vec3
surface(geo) -> color {
	return mlLightSpecular(0i, worldPos, nrm, viewDir, 32.0)
}}`)
	res, err := Compile(src, selena.CompileOptions{Targets: []selena.Target{}}, Lighting)
	if err != nil {
		t.Fatal(err)
	}
	// Point light at (0, 1, 0) vs worldPos (0, 0, 0) gives L = (0, 1, 0); viewDir = (0, -1, 0) gives L + V = 0.
	lights := make([]val, 32)
	for i := range lights {
		lights[i] = val{0, 0, 0, 0}
	}
	lights[0] = val{0, 1, 0, 2}
	lights[1] = val{0, -1, 0, 10}
	lights[2] = val{1, 1, 1, 1}
	env := map[string]val{
		"nrm":        {0, 1, 0},
		"viewDir":    {0, -1, 0},
		"worldPos":   {0, 0, 0},
		"lightCount": {1},
	}
	got, err := machine{env: env, arrays: map[string][]val{"lights": lights}}.run(res.Module.Fragment)
	if err != nil {
		t.Fatal(err)
	}
	for i, v := range got {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			t.Fatalf("opposing vector produced non-finite component %d = %v", i, v)
		}
	}
}

func TestLightingPBRHelpersCompileAcrossTargets(t *testing.T) {
	src := []byte("material PBRProbe {\n" + moduleContext[LightingPBR] + `
param nrm : vec3
param viewDir : vec3
param baseCol : color = rgb(0.7, 0.2, 0.1)
surface(geo) -> color {
	let d = mlLightPBR(0i, geo.worldPos, nrm, viewDir, baseCol, 0.35, 0.8, 1.0)
	let c = mlLightPBRClearCoat(0i, geo.worldPos, nrm, viewDir, baseCol, 0.35, 0.2, 1.0, 0.15, 0.8)
	return d + c
}}`)
	res, err := Compile(src, selena.CompileOptions{}, LightingPBR)
	if err != nil {
		t.Fatal(err)
	}
	validateArtifacts(t, res)
}
