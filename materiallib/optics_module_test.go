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

func TestOpticsModule(t *testing.T) {
	targets := []selena.Target{selena.TargetWGSL, selena.TargetGLES, selena.TargetMetal}
	source := `material OpticsProbe {
    param scene : vec3
    param f0 : vec3
    param roughness : float
    surface(geo) -> color {
        let scatter = mlMultiScatterGGX(0.55, 0.7, 0.8, 0.6, roughness, f0)
        let film = mlThinFilmIridescence(0.7, 1.4, 350.0, f0)
        let agx = mlOpticsToneMapAgX(scene)
        let neutral = mlToneMapPBRNeutral(scene)
        let kawase = mlDualKawaseTap(scene, f0, scene, f0, scene)
        let tapWeight = mlDualKawaseTapWeight(2.0)
        return agx + neutral + scatter + film + kawase * tapWeight
    }
}`

	program, err := parse.Program([]byte(source))
	if err != nil {
		t.Fatalf("parse material: %v", err)
	}
	linked, err := Link(program, Module("optics"))
	if err != nil {
		t.Fatalf("link optics module: %v", err)
	}
	if len(linked.Funcs) <= len(program.Funcs) {
		t.Fatalf("link added no module functions: got %d, source has %d", len(linked.Funcs), len(program.Funcs))
	}

	result, err := Compile([]byte(source), selena.CompileOptions{Targets: targets}, Module("optics"))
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
			// GLES requires a default float precision, but #version must remain
			// the first directive when the emitter includes one.
			glesFragment := artifact.Fragment
			trimmed := strings.TrimSpace(glesFragment)
			if strings.HasPrefix(trimmed, "#version") {
				lineEnd := strings.Index(glesFragment, "\n")
				if lineEnd >= 0 {
					glesFragment = glesFragment[:lineEnd+1] + "precision highp float;\n" + glesFragment[lineEnd+1:]
				} else {
					glesFragment += "\nprecision highp float;\n"
				}
			} else {
				glesFragment = "precision highp float;\n" + glesFragment
			}
			shadertest.Shader(t, "glslangValidator", glesFragment, ".frag", nil)
		case selena.TargetMetal:
			if _, err := mslcheck.Compile(artifact.Source); err != nil {
				t.Errorf("Metal validation: %v", err)
			}
		}
	}
}
