package materiallib

import (
	"testing"

	"m31labs.dev/selena"
	"m31labs.dev/selena/wgslcheck"
)

func TestCreativeModulesCatalogAndUniqueNames(t *testing.T) {
	want := []Module{NoiseNextGen, SDFArt, Stylized, StudioIBL, PBRSurface}
	got := CreativeModules()
	if len(got) != len(want) {
		t.Fatalf("CreativeModules() = %v, want %v", got, want)
	}
	creative := make(map[Module]bool, len(want))
	for i, module := range want {
		creative[module] = true
		if got[i] != module {
			t.Errorf("CreativeModules()[%d] = %q, want %q", i, got[i], module)
		}
		if _, err := Source(module); err != nil {
			t.Errorf("Source(%q): %v", module, err)
		}
	}

	owners := make(map[string]Module)
	for _, module := range Modules() {
		functions, err := Functions(module)
		if err != nil {
			t.Fatalf("Functions(%q): %v", module, err)
		}
		for _, function := range functions {
			if previous, ok := owners[function.Name]; ok {
				if creative[previous] || creative[module] {
					t.Errorf("function %q is duplicated by modules %q and %q", function.Name, previous, module)
				}
				continue
			}
			owners[function.Name] = module
		}
	}
}

func TestCreativeBeautyHelpersCompileForAllTargets(t *testing.T) {
	cases := []struct {
		name    string
		modules []Module
		source  string
	}{
		{
			name:    "noise-nextgen",
			modules: []Module{NoiseNextGen, Surface},
			source: `material CreativeNoiseNextGen {
    surface(geo) -> color {
        let p = vec3f(0.37, 1.21, -0.63)
        let simplex = mlSimplex3D(p)
        let curl = mlCurlNoise3D(p)
        let cells = mlVoronoi3D(p)
        let edge = mlVoronoiEdge(p)
        let warped = mlDomainWarpFBM(p, 0.35)
        let weights = mlTriplanarWeights(normalize(p), 4.0)
        let caustic = mlProceduralCaustics(p, 1.25)
        let heightNormal = mlNormalFromHeightTap(0.2, 0.4, 0.1, 0.3, vec2f(0.01, 0.01), 0.5)
        let normal = mlPerturbDisplacedNormal(normalize(p), heightNormal, 0.7)
        let value = simplex + length(curl) + cells.x + edge + warped + weights.x + caustic + normal.x
        return vec3f(value, cells.y, caustic)
    }
}`,
		},
		{
			name:    "sdf-art",
			modules: []Module{SDFArt},
			source: `material CreativeSDFArt {
    surface(geo) -> color {
        let p = vec3f(0.3, -0.2, 0.7)
        let sphere = mlSDFSphere(p, 0.8)
        let box = mlSDFBox(p, vec3f(0.7, 0.6, 0.5))
        let roundBox = mlSDFRoundBox(p, vec3f(0.8, 0.7, 0.6), 0.1)
        let torus = mlSDFTorus(p, vec2f(0.6, 0.2))
        let capsule = mlSDFCapsule(p, vec3f(0.0, -0.5, 0.0), vec3f(0.0, 0.5, 0.0), 0.2)
        let unionDistance = mlSDFSmoothUnion(sphere, box, 0.2)
        let subtract = mlSDFSmoothSubtract(unionDistance, torus, 0.15)
        let intersect = mlSDFSmoothIntersect(subtract, capsule, 0.12)
        let twist = mlSDFTwist(p, 0.3)
        let bend = mlSDFBend(p, 0.2)
        let repeat = mlSDFRepeat(p, vec3f(2.0, 2.0, 2.0))
        let limited = mlSDFRepeatLimited(p, vec3f(1.5, 1.5, 1.5), vec3f(2.0, 2.0, 2.0))
        let ao = mlSDFAmbientOcclusion(0.1, 0.4, 0.9, 1.5, 0.3, 1.0)
        let shadow = mlSDFSoftShadow(0.1, 0.3, 0.7, 1.2, 4.0)
        let value = intersect + length(twist) + length(bend) + length(repeat) + length(limited) + ao + shadow + roundBox
        return vec3f(value, sphere, box)
    }
}`,
		},
		{
			name:    "stylized",
			modules: []Module{Stylized},
			source: `material CreativeStylized {
    surface(geo) -> color {
        let normal = normalize(vec3f(0.2, 0.7, 0.5))
        let light = normalize(vec3f(-0.3, 0.8, 0.4))
        let base = vec3f(0.65, 0.28, 0.12)
        let toon = mlToonShade(normal, light, base, 4.0)
        let holo = mlHologramShade(vec2f(0.3, 0.7), 1.2, normal, light, base)
        let dots = mlHalftoneShade(vec2f(0.3, 0.7), base, 28.0, 0.4)
        let hatch = mlHatchShade(vec2f(0.3, 0.7), base, 0.35, 18.0)
        let painterly = mlPainterlyContrast(base, 1.2, 0.8)
        return toon + holo * 0.1 + dots * 0.2 + hatch * 0.3 + painterly * 0.2
    }
}`,
		},
		{
			name:    "studio-ibl",
			modules: []Module{StudioIBL},
			source: `material CreativeStudioIBL {
    surface(geo) -> color {
        let direction = normalize(vec3f(0.2, 0.6, 0.7))
        let roughness = 0.35
        let studio = mlStudioSoftboxEnv(direction, roughness)
        let sunset = mlSunsetDomeEnv(direction, roughness)
        let neon = mlCyberNeonEnv(direction, roughness)
        let gallery = mlGalleryRoomEnv(direction, roughness)
        return studio * 0.25 + sunset * 0.25 + neon * 0.25 + gallery * 0.25
    }
}`,
		},
	}

	targets := selena.AllTargets()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result, err := Compile([]byte(tc.source), selena.CompileOptions{Targets: targets}, tc.modules...)
			if err != nil {
				t.Fatalf("compile for all targets: %v", err)
			}
			if len(result.Artifacts) != len(targets) {
				t.Fatalf("got %d artifacts, want %d (%v)", len(result.Artifacts), len(targets), targets)
			}
			for index, target := range targets {
				artifact := result.Artifacts[index]
				if artifact.Target != target {
					t.Errorf("artifact[%d].Target = %q, want %q", index, artifact.Target, target)
				}
				text := artifactText(artifact)
				if text == "" {
					t.Errorf("target %s emitted an empty shader", target)
				}
				if target == selena.TargetWGSL {
					checked := wgslcheck.Validate(text)
					if err := checked.Err(); err != nil {
						t.Errorf("WGSL validation: %v", err)
					}
				}
			}
		})
	}
}
