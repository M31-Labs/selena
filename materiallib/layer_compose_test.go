package materiallib

import (
	"strings"
	"testing"

	"m31labs.dev/selena"
	"m31labs.dev/selena/internal/shadertest"
	"m31labs.dev/selena/mslcheck"
	"m31labs.dev/selena/parse"
	"m31labs.dev/selena/wgslcheck"
)

func TestLayerV2ModuleParsesAndCompilesAllTargets(t *testing.T) {
	moduleSource, err := LayerV2Source()
	if err != nil {
		t.Fatalf("load layers_v2 module: %v", err)
	}
	moduleProgram, err := parse.Program(moduleSource)
	if err != nil {
		t.Fatalf("parse layers_v2 module: %v", err)
	}
	if len(moduleProgram.Funcs) < 6 {
		t.Fatalf("parsed %d helper functions, want at least 6", len(moduleProgram.Funcs))
	}

	probe := `material LayerV2Probe {
    param baseColor : color
    param wetness : float
    param noise : float
    param curvature : float
    surface(geo) -> Surface {
        let base = pbr(baseColor, 0.5, 0.0)
        let heightMask = mlLayerV2HeightMask(0.2, 0.7, 0.6, 0.1)
        let wearMask = mlLayerV2EdgeWear(geo.worldNormal, vec3f(0.0, 1.0, 0.0), curvature, 0.8, 0.2)
        let accumulationMask = mlLayerV2Accumulation(geo.worldNormal, vec3f(0.0, 1.0, 0.0), geo.worldPos.y, 0.0, 1.0, 0.2, noise, 0.7, 0.2)
        let wet = mlLayerV2WetPuddle(baseColor, 0.5, 0.0, wetness)
        let coated = mlLayerV2Clearcoat(base, 0.3, 0.1)
        return mlLayerV2Compose4(coated, base, base, wet, heightMask * wearMask, accumulationMask, wetness, 0.2, 0.04)
    }
}`
	assertLayerV2Targets(t, probe)
}

func TestComposeLayerStackSELCompilesAllTargetsAndIsDeterministic(t *testing.T) {
	spec := completeLayerStackSpec()
	first, err := ComposeLayerStackSEL(spec)
	if err != nil {
		t.Fatalf("compose stack: %v", err)
	}
	second, err := ComposeLayerStackSEL(spec)
	if err != nil {
		t.Fatalf("compose stack a second time: %v", err)
	}
	if first != second {
		t.Fatal("ComposeLayerStackSEL is not deterministic")
	}
	if !strings.Contains(first, "mlLayerV2Compose4") || !strings.Contains(first, "mlLayerV2Accumulation") {
		t.Fatalf("generated source does not target layers_v2 helpers:\n%s", first)
	}
	assertLayerV2Targets(t, first)
}

func TestLayerStackValidation(t *testing.T) {
	t.Run("empty stack", func(t *testing.T) {
		if err := (LayerStackSpec{}).Validate(); err == nil {
			t.Fatal("empty stack unexpectedly validated")
		}
	})

	cases := []struct {
		name string
		spec LayerStackSpec
	}{
		{
			name: "roughness below range",
			spec: LayerStackSpec{Base: MaterialLayerSpec{Name: "base", Roughness: -0.1}},
		},
		{
			name: "roughness above range",
			spec: LayerStackSpec{Base: MaterialLayerSpec{Name: "base", Roughness: 1.1}},
		},
		{
			name: "metallic outside range",
			spec: LayerStackSpec{Base: MaterialLayerSpec{Name: "base", Metallic: -0.1}},
		},
		{
			name: "softness outside range",
			spec: LayerStackSpec{Base: MaterialLayerSpec{Name: "base"}, Softness: 1.1},
		},
		{
			name: "layer softness outside range",
			spec: LayerStackSpec{Base: MaterialLayerSpec{Name: "base"}, Layers: []MaterialLayerSpec{{Name: "wear", Softness: -0.1}}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.spec.Validate(); err == nil {
				t.Fatal("invalid stack unexpectedly validated")
			}
		})
	}
}

func TestLayerV2SourceAndCompositionModuleLookup(t *testing.T) {
	if LayerV2 != Module("layers_v2") {
		t.Fatalf("LayerV2 module = %q", LayerV2)
	}
	if _, err := Source(LayerV2); err != nil {
		t.Fatalf("source lookup: %v", err)
	}
	if _, err := LayerV2Source(); err != nil {
		t.Fatalf("helper source lookup: %v", err)
	}
}

func completeLayerStackSpec() LayerStackSpec {
	return LayerStackSpec{
		Name: "LayerV2Stack",
		Base: MaterialLayerSpec{Name: "base", Color: "baseColor", Roughness: 0.6, Metallic: 0.1},
		Layers: []MaterialLayerSpec{
			{Name: "wear", Color: "wearColor", BlendMode: LayerBlendEdgeWear, Height: 0.7, Weight: 0.8, Roughness: 0.3, Metallic: 0.0, Softness: 0.2},
			{Name: "moss", Color: "mossColor", BlendMode: LayerBlendAccumulation, Height: 0.4, Weight: 0.6, Roughness: 0.8, Metallic: 0.0, Softness: 0.3},
			{Name: "puddle", Color: "puddleColor", BlendMode: LayerBlendWetness, Height: 0.5, Weight: 0.5, Roughness: 0.1, Metallic: 0.0, Softness: 0.2},
		},
		Softness:           0.2,
		Clearcoat:          0.25,
		ClearcoatRoughness: 0.04,
	}
}

func assertLayerV2Targets(t *testing.T, source string) {
	t.Helper()
	targets := []selena.Target{selena.TargetWGSL, selena.TargetGLES, selena.TargetMetal}
	result, err := Compile([]byte(source), selena.CompileOptions{Targets: targets}, LayerV2)
	if err != nil {
		t.Fatalf("compile for WGSL, GLES, and Metal: %v", err)
	}
	if len(result.Artifacts) != len(targets) {
		t.Fatalf("got %d artifacts, want %d", len(result.Artifacts), len(targets))
	}
	for i, target := range targets {
		artifact := result.Artifacts[i]
		if artifact.Target != target {
			t.Errorf("artifact[%d] target = %q, want %q", i, artifact.Target, target)
		}
		if strings.TrimSpace(artifactText(artifact)) == "" {
			t.Errorf("target %s emitted an empty shader", target)
			continue
		}
		switch target {
		case selena.TargetWGSL:
			if verdict := wgslcheck.Validate(artifact.Source); !verdict.OK() {
				t.Errorf("WGSL validation: %v", verdict.Err())
			}
		case selena.TargetGLES:
			glesFragment := "precision highp float;\n" + artifact.Fragment
			shadertest.Shader(t, "glslangValidator", glesFragment, ".frag", nil)
		case selena.TargetMetal:
			if _, err := mslcheck.Compile(artifact.Source); err != nil {
				t.Errorf("Metal validation: %v", err)
			}
		}
	}
}
