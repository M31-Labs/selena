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

func TestLayersModule(t *testing.T) {
	targets := []selena.Target{selena.TargetWGSL, selena.TargetGLES, selena.TargetMetal}
	source := `material LayersProbe {
    param baseColor : color
    param roughness : float
    param metallic : float
    param dirt : float
    param baseHeight : float
    param middleHeight : float
    param topHeight : float
    surface(geo) -> Surface {
        let coat = mlLayerCoat(baseColor, roughness, metallic, 0.6, 0.2)
        let wet = mlLayerWetness(baseColor, roughness, metallic, 0.4)
        let dirtMask = mlLayerDirtMask(geo.worldNormal, vec3f(0.0, 1.0, 0.0), geo.worldPos.y, -1.0, 2.0, dirt, 0.8)
        let middleWeight = mlLayerHeightBlend(baseHeight, middleHeight, dirtMask, 0.2)
        let topWeight = mlLayerHeightBlend(middleHeight, topHeight, 0.5, 0.2)
        return mlLayerStack3(coat, wet, coat, baseHeight, middleHeight, topHeight, middleWeight, topWeight, 0.2)
    }
}`

	program, err := parse.Program([]byte(source))
	if err != nil {
		t.Fatalf("parse material: %v", err)
	}
	linked, err := Link(program, Module("layers"))
	if err != nil {
		t.Fatalf("link layers module: %v", err)
	}
	if len(linked.Funcs) <= len(program.Funcs) {
		t.Fatalf("link added no module functions: got %d, source has %d", len(linked.Funcs), len(program.Funcs))
	}

	result, err := Compile([]byte(source), selena.CompileOptions{Targets: targets}, Module("layers"))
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
			// The emitted fragment body is supplied without an engine preamble;
			// GLES requires a default float precision before its first declaration.
			glesFragment := "precision highp float;\n" + artifact.Fragment
			shadertest.Shader(t, "glslangValidator", glesFragment, ".frag", nil)
		case selena.TargetMetal:
			if _, err := mslcheck.Compile(artifact.Source); err != nil {
				t.Errorf("Metal validation: %v", err)
			}
		}
	}
}
