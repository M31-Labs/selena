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

func TestOpticalModules(t *testing.T) {
	targets := []selena.Target{selena.TargetWGSL, selena.TargetGLES, selena.TargetMetal}
	cases := []struct {
		module Module
		source string
	}{
		{module: Module("skin"), source: `material SkinProbe {
    param n : vec3
    param v : vec3
    param l : vec3
    param color : vec3
    param radialDistance : float
    param roughness : float
    surface(geo) -> color {
        let diffuse = mlSkinBurleyDiffuse(dot(normalize(n), normalize(l)), dot(normalize(n), normalize(v)), dot(normalize(l), normalize(v)), roughness)
        let profile = mlSkinSeparableProfile(radialDistance, roughness)
        let pores = mlSkinPoreRoughness(roughness, geo.uv.x, 96.0)
        let back = mlSkinBackscatter(dot(normalize(n), normalize(l)), radialDistance, roughness, color)
        return color * (diffuse + profile + pores * 0.01) + back
    }
}`},
		{module: Module("caustics"), source: `material CausticsProbe {
    param cosine : float
    param index : float
    param spread : float
    param thickness : float
    param focus : float
    param tint : vec3
    surface(geo) -> color {
        let transmitted = mlCausticSnellCosine(cosine, index, spread)
        let film = mlCausticThinFilmFresnel(transmitted, index, thickness)
        return film * mlCausticIntensity(cosine, transmitted, focus, tint)
    }
}`},
		{module: Module("cloth"), source: `material ClothProbe {
    param n : vec3
    param v : vec3
    param l : vec3
    param warp : vec3
    param weft : vec3
    param color : vec3
    param roughness : float
    param anisotropy : float
    surface(geo) -> color {
        let sheen = mlClothCharlieSheen(n, v, l, roughness, color)
        let fibers = mlClothWarpWeftSpecular(n, v, l, warp, weft, roughness, anisotropy)
        let fuzz = mlClothGrazingFuzz(n, v, color, 0.5)
        return sheen + color * (fibers.x + fibers.y) + fuzz
    }
}`},
	}

	for _, tc := range cases {
		t.Run(string(tc.module), func(t *testing.T) {
			program, err := parse.Program([]byte(tc.source))
			if err != nil {
				t.Fatalf("parse material: %v", err)
			}
			linked, err := Link(program, tc.module)
			if err != nil {
				t.Fatalf("link module: %v", err)
			}
			if len(linked.Funcs) <= len(program.Funcs) {
				t.Fatalf("link added no module functions: got %d, source has %d", len(linked.Funcs), len(program.Funcs))
			}

			result, err := Compile([]byte(tc.source), selena.CompileOptions{Targets: targets}, tc.module)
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
				text := artifactText(artifact)
				if strings.TrimSpace(text) == "" {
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
		})
	}
}
