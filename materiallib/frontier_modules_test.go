package materiallib

import (
	"strings"
	"testing"

	"m31labs.dev/selena"
	"m31labs.dev/selena/parse"
)

func TestFrontierModules(t *testing.T) {
	// Loading every embedded module also guards the pre-existing packs against
	// accidental embed or parser regressions when frontier modules are added.
	for _, module := range Modules() {
		if _, err := Functions(module); err != nil {
			t.Errorf("module %q does not load: %v", module, err)
		}
	}

	cases := []struct {
		name   Module
		source string
	}{
		{
			name: "hdr",
			source: `material FrontierHDR {
    param color : vec3
    surface(geo) -> color {
        let p3 = mlLinearSRGBToDisplayP3(color)
        let linear = mlDisplayP3ToLinearSRGB(p3)
        let edr = mlEDRShoulder(linear, 0.0, 4.0)
        let pq = mlPQEncodeNits(mlPQDecodeNits(0.5))
        return edr * pq
    }
}`,
		},
		{
			name: "volumetrics",
			source: `material FrontierVolume {
    param density : vec3
    surface(geo) -> color {
        let phase = mlPhaseHenyeyGreenstein(0.5, 0.2) + mlPhaseSchlick(0.5, 0.2)
        let transmittance = mlBeerLambertTransmittance(density, 2.0)
        let scatter = mlFroxelScatter(vec3f(0.5, 0.4, 0.3), density, 2.0)
        let accumulated = mlFroxelAccumulate(vec3f(0.0, 0.0, 0.0), transmittance, scatter)
        return accumulated * phase
    }
}`,
		},
		{
			name: "splats",
			source: `material FrontierSplats {
    param offset : vec2
    surface(geo) -> color {
        let covariance = mlSplatProjectCovariance(vec3f(1.0, 0.0, 0.0), vec3f(1.0, 0.0, 1.0), vec3f(1.0, 0.0, 0.0), vec3f(0.0, 1.0, 0.0))
        let filtered = mlSplatFilterCovariance(covariance, 0.3)
        let alpha = mlSplatGaussian(offset, filtered)
        let first = mlSplatSH1(vec3f(0.5, 0.5, 0.5), vec3f(0.1, 0.1, 0.1), vec3f(0.1, 0.1, 0.1), vec3f(0.1, 0.1, 0.1), vec3f(0.0, 0.0, 1.0))
        let color = mlSplatSH2(first, vec3f(0.0, 0.0, 0.0), vec3f(0.0, 0.0, 0.0), vec3f(0.0, 0.0, 0.0), vec3f(0.0, 0.0, 0.0), vec3f(0.0, 0.0, 0.0), vec3f(0.0, 0.0, 1.0))
        return color * alpha
    }
}`,
		},
		{
			name: "hair",
			source: `material FrontierHair {
    surface(geo) -> color {
        let terms = mlHairKajiyaKay(vec3f(0.0, 1.0, 0.0), vec3f(0.0, 0.0, 1.0), vec3f(0.0, 0.0, 1.0), 24.0)
        let marschner = mlHairMarschner(0.1, 0.2, 0.2, 0.3, 0.4, 0.0)
        return vec3f(terms.x, terms.y, marschner)
    }
}`,
		},
	}
	targets := []selena.Target{selena.TargetWGSL, selena.TargetGLES, selena.TargetMetal}
	for _, tc := range cases {
		t.Run(string(tc.name), func(t *testing.T) {
			program, err := parse.Program([]byte(tc.source))
			if err != nil {
				t.Fatalf("parse material: %v", err)
			}
			linked, err := Link(program, tc.name)
			if err != nil {
				t.Fatalf("link module: %v", err)
			}
			if len(linked.Funcs) <= len(program.Funcs) {
				t.Fatalf("link added no module functions: got %d, source has %d", len(linked.Funcs), len(program.Funcs))
			}

			result, err := Compile([]byte(tc.source), selena.CompileOptions{Targets: targets}, tc.name)
			if err != nil {
				t.Fatalf("compile for all targets: %v", err)
			}
			if len(result.Artifacts) != len(targets) {
				t.Fatalf("got %d artifacts, want %d", len(result.Artifacts), len(targets))
			}
			for i, target := range targets {
				artifact := result.Artifacts[i]
				if artifact.Target != target {
					t.Errorf("artifact[%d] target = %q, want %q", i, artifact.Target, target)
				}
				text := artifactText(artifact)
				if strings.TrimSpace(text) == "" {
					t.Errorf("target %s emitted an empty shader", target)
				}
				switch target {
				case selena.TargetWGSL, selena.TargetMetal:
					if !strings.Contains(text, "fragmentMain") {
						t.Errorf("target %s emitted no fragment entry point", target)
					}
				case selena.TargetGLES:
					if !strings.Contains(text, "#version 300 es") {
						t.Errorf("target GLES emitted no GLSL ES 3.00 version directive")
					}
				}
			}
		})
	}
}
