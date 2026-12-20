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

func TestCloudsModule(t *testing.T) {
	targets := []selena.Target{selena.TargetWGSL, selena.TargetGLES, selena.TargetMetal}
	source := `material CloudsProbe {
    param worldPos : vec3
    param viewDirection : vec3
    param sunDirection : vec3
    param sunColor : vec3
    param aerialColor : vec3
    param coverage : float
    param baseScale : float
    param detailScale : float
    param extinction : float
    param gForward : float
    param gBack : float
    param forwardWeight : float
    param viewTransmittance : float
    surface(geo) -> color {
        let density = mlCloudDensity(worldPos, coverage, baseScale, detailScale)
        let sunT = mlCloudSunTransmittance(worldPos, sunDirection, 0.25, coverage, baseScale, detailScale, extinction)
        let cosine = dot(normalize(viewDirection), normalize(sunDirection))
        let scatter = mlCloudBeerPowder(density, cosine, extinction, gForward, gBack, forwardWeight)
        return mlCloudAerialPerspectiveBlend(sunColor * (scatter * sunT), aerialColor, viewTransmittance)
    }
}`

	program, err := parse.Program([]byte(source))
	if err != nil {
		t.Fatalf("parse material: %v", err)
	}
	linked, err := Link(program, Module("clouds"))
	if err != nil {
		t.Fatalf("link clouds module: %v", err)
	}
	if len(linked.Funcs) <= len(program.Funcs) {
		t.Fatalf("link added no module functions: got %d, source has %d", len(linked.Funcs), len(program.Funcs))
	}

	result, err := Compile([]byte(source), selena.CompileOptions{Targets: targets}, Module("clouds"))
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
			shadertest.Shader(t, "glslangValidator", artifact.Fragment, ".frag", nil)
		case selena.TargetMetal:
			if _, err := mslcheck.Compile(artifact.Source); err != nil {
				t.Errorf("Metal validation: %v", err)
			}
		}
	}
}
