package validate

import (
	"strings"
	"testing"

	selena "m31labs.dev/selena"
	"m31labs.dev/selena/internal/shadertest"
	"m31labs.dev/selena/materiallib"
	"m31labs.dev/selena/mslcheck"
	"m31labs.dev/selena/wgslcheck"
)

// The numerical reference tests for these helpers live beside their CPU
// evaluator in materiallib. This test checks that each numerical kernel makes
// it into every emitted backend and that the backend-specific source remains
// structurally valid. Target-specific numeric anchors pin the emitted formulas
// to the same constants exercised by the materiallib reference tests.
func TestConformanceNumeric(t *testing.T) {
	cases := []struct {
		name, module, source, numericAnchor string
	}{
		{
			name:   "sky",
			module: string(materiallib.Sky),
			source: `material SkyNumericProbe {
    context {
        skyBetaR : vec4
        skyBetaM : vec4
        skySun : vec4
        skyG : float
        probeDir : vec3
    }
    surface(geo) -> color {
        return physicalSky(normalize(probeDir), skyBetaR, skyBetaM, skySun, skyG)
    }
}`,
			numericAnchor: "8400.0",
		},
		{
			name:   "pbr",
			module: string(materiallib.LightingPBR),
			source: `material PBRNumericProbe {
    param normal : vec3
    param viewDir : vec3
    param lightDir : vec3
    param radiance : vec3
    param baseColor : vec3
    param roughness : float
    param metallic : float
    param singleScatterEnergy : float
    surface(geo) -> color {
        return mlEvaluatePBRLight(normal, viewDir, lightDir, radiance, baseColor, roughness, metallic, singleScatterEnergy)
    }
}`,
			numericAnchor: "3.14159265359",
		},
		{
			name:   "cinema",
			module: string(materiallib.Cinema),
			source: `material CinemaNumericProbe {
    param color : vec3
    surface(geo) -> color {
        return mlLinearToSRGB(mlToneMapAgX(color))
    }
}`,
			numericAnchor: "0.0031308",
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			res, err := materiallib.Compile([]byte(tc.source), selena.CompileOptions{}, materiallib.Module(tc.module))
			if err != nil {
				t.Fatalf("compile material: %v", err)
			}
			for _, target := range selena.AllTargets() {
				artifact, ok := res.Artifact(target)
				if !ok {
					t.Fatalf("missing %s artifact", target)
				}
				text := artifact.Source + artifact.Vertex + artifact.Fragment
				if strings.TrimSpace(text) == "" {
					t.Errorf("%s output is empty", target)
				}
				if !strings.Contains(text, tc.numericAnchor) {
					t.Errorf("%s output omits numeric formula anchor %q", target, tc.numericAnchor)
				}
			}

			wgsl, ok := res.Artifact(selena.TargetWGSL)
			if !ok {
				t.Fatal("missing WGSL artifact")
			}
			if checked := wgslcheck.Validate(wgsl.Source); !checked.OK() {
				t.Errorf("wgslcheck: %v", checked.Err())
			}

			gles, ok := res.Artifact(selena.TargetGLES)
			if !ok {
				t.Fatal("missing GLES artifact")
			}
			t.Run("gles-vertex", func(t *testing.T) {
				shadertest.Shader(t, "glslangValidator", gles.Vertex, ".vert", nil)
			})
			t.Run("gles-fragment", func(t *testing.T) {
				shadertest.Shader(t, "glslangValidator", gles.Fragment, ".frag", nil)
			})

			metal, ok := res.Artifact(selena.TargetMetal)
			if !ok {
				t.Fatal("missing Metal artifact")
			}
			if _, available := mslcheck.Find(); !available {
				t.Log("Metal compile skipped: xcrun metal is unavailable")
			} else if _, err := mslcheck.Compile(metal.Source); err != nil {
				t.Errorf("mslcheck: %v", err)
			}
		})
	}
}
