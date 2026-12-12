package materiallib

import (
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"m31labs.dev/selena"
)

// The derivative fabric helpers are the only cinema helpers not exercised by
// cinema_test.go: they were only checked (if at all) through the interpreter
// or not at all, and the interpreter has no fwidth. These tests compile them
// to every applicable target and inspect the emitted shader text, layout
// determinism, dead-helper elimination, and vertex-stage rejection.

// derivativeTokens are the spellings a backend may use for fwidth lowering.
var derivativeTokens = []string{"fwidth", "dpdx", "dpdy", "dfdx", "dfdy"}

// artifactText flattens an artifact (Source for WGSL/Metal, Vertex+Fragment
// for GLSL/GLES) into one searchable string.
func artifactText(a selena.Artifact) string {
	return a.Source + "\n" + a.Vertex + "\n" + a.Fragment
}

func fragmentText(a selena.Artifact) string {
	// WGSL/Metal carry the whole module in Source; the fragment entry is in it.
	if a.Fragment != "" {
		return a.Fragment
	}
	return a.Source
}

func hasDerivative(s string) bool {
	for _, tok := range derivativeTokens {
		if strings.Contains(s, tok) {
			return true
		}
	}
	return false
}

// cinemaFabricSource calls every derivative fabric helper from surface()
// under uniform control flow, and returns a plain color material.
const cinemaFabricSource = `material CinemaFabrics {
    param freq : float = 90.0
    param col : vec3 = vec3f(0.4, 0.1, 0.12)
    surface(geo) -> color {
        let clothUV = geo.uv
        let weave = mlWeaveAA(clothUV, freq)
        let twill = mlTwillAA(clothUV, freq)
        let herring = mlHerringboneAA(clothUV, freq)
        let brushed = mlBrushedGrainAA(clothUV, freq, 4.0)
        let h = (weave + twill + herring + brushed) * 0.25
        return col * (0.35 + 0.65 * h)
    }
}`

func compileCinema(t *testing.T, source []byte, targets []selena.Target) selena.Result {
	t.Helper()
	res, err := Compile(source, selena.CompileOptions{Targets: targets}, Cinema)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	return res
}

func TestCinemaDerivativeFabricsEmitAllTargets(t *testing.T) {
	targets := selena.AllTargets()
	res := compileCinema(t, []byte(cinemaFabricSource), targets)

	if len(res.Artifacts) != len(targets) {
		t.Fatalf("artifacts = %d, want %d (%v)", len(res.Artifacts), len(targets), targets)
	}
	// Deterministic target order matching AllTargets.
	for i, tgt := range targets {
		if res.Artifacts[i].Target != tgt {
			t.Errorf("artifact[%d].Target = %q, want %q", i, res.Artifacts[i].Target, tgt)
		}
		art := res.Artifacts[i]
		text := artifactText(art)
		if strings.TrimSpace(text) == "" {
			t.Errorf("target %s: empty artifact", tgt)
			continue
		}
		// Derivative lowering must appear in the fragment path on every
		// applicable target (all four): GLSL/GLES fwidth, WGSL dpdx/dpdy
		// (or fwidth alias), Metal fwidth-equivalent.
		if !hasDerivative(fragmentText(art)) {
			t.Errorf("target %s: no derivative token in fragment:\n%s", tgt, fragmentText(art))
		}
		// Sanity anchors per backend family.
		switch tgt {
		case selena.TargetWGSL, selena.TargetMetal:
			if !strings.Contains(text, "fragmentMain") {
				t.Errorf("target %s: missing fragmentMain", tgt)
			}
		case selena.TargetGLSL:
			if !strings.Contains(text, "gl_FragColor") && !strings.Contains(text, "fragColor") {
				t.Errorf("target %s: missing fragment output", tgt)
			}
		case selena.TargetGLES:
			if !strings.Contains(text, "#version 300 es") {
				t.Errorf("target %s: missing #version 300 es", tgt)
			}
		}
	}
}

func TestCinemaDerivativeFabricsDeterministicLayout(t *testing.T) {
	targets := selena.AllTargets()
	first := compileCinema(t, []byte(cinemaFabricSource), targets)
	second := compileCinema(t, []byte(cinemaFabricSource), targets)

	if !reflect.DeepEqual(first.Layout, second.Layout) {
		t.Fatalf("layout not deterministic:\nfirst:  %+v\nsecond: %+v", first.Layout, second.Layout)
	}
	if fmt.Sprintf("%#v", first.Layout) != fmt.Sprintf("%#v", second.Layout) {
		t.Fatalf("layout rendering differs between compiles")
	}
	if len(first.Artifacts) != len(second.Artifacts) {
		t.Fatalf("artifact count differs: %d vs %d", len(first.Artifacts), len(second.Artifacts))
	}
	for i := range first.Artifacts {
		if first.Artifacts[i] != second.Artifacts[i] {
			t.Errorf("artifact[%d] (%s) not byte-identical across compiles", i, first.Artifacts[i].Target)
		}
	}
}

func TestCinemaEmissionUnreachableHelpersGone(t *testing.T) {
	// Only mlWeaveAA is called; every other cinema helper (including the
	// other derivative fabrics and the AgX chain) must not be emitted.
	source := []byte(`material CinemaWeaveOnly {
    param freq : float = 42.0
    surface(geo) -> color {
        let w = mlWeaveAA(geo.uv, freq)
        return vec3f(w, w, w)
    }
}`)
	res := compileCinema(t, source, selena.AllTargets())

	unused := []string{
		"mlTwillAA", "mlHerringboneAA", "mlBrushedGrainAA",
		"mlToneMapAgX", "mlToneMapAgXPunchy", "mlAgXCore", "mlAgXInset",
		"mlAgXOutset", "mlAgXContrast", "mlLinearToSRGB", "mlIGN",
		"mlDither8", "mlSoftThreshold", "mlWarmHalation", "mlVignette",
		"mlVogelDisk", "mlBeerLambert", "mlFresnelDielectric", "mlVelvetNap",
		"mlStudioIBL", "mlSplitTone", "mlFocusRingGrade", "mlDamageRim",
		"mlClothSheen", "mlLuminance",
	}
	for _, art := range res.Artifacts {
		text := artifactText(art)
		for _, name := range unused {
			if strings.Contains(text, name) {
				t.Errorf("target %s: unreachable helper %s present in emitted shader", art.Target, name)
			}
		}
		// The called helper's transitive derivative work must survive.
		if !hasDerivative(fragmentText(art)) {
			t.Errorf("target %s: called mlWeaveAA derivative missing in fragment", art.Target)
		}
	}
	// Correct target set diagnostics: an unknown/empty emission request is
	// covered by AllTargets above; also assert each artifact is retrievable.
	for _, tgt := range selena.AllTargets() {
		if _, ok := res.Artifact(tgt); !ok {
			t.Errorf("missing artifact for target %s", tgt)
		}
	}
}

func TestCinemaDerivativeRejectedInVertex(t *testing.T) {
	cases := map[string]string{
		// Direct call in vertex().
		"direct": `material CinemaVertexDirect {
    param freq : float = 42.0
    vertex(geo) -> vec4 {
        let w = mlTwillAA(geo.uv, freq)
        return mvp * vec4f(geo.position + vec3f(w, 0.0, 0.0), 1.0)
    }
    surface(geo) -> color { return vec3f(0.5, 0.2, 0.2) }
}`,
		// Transitive: user fn -> mlWeaveAA -> mlFilteredWave/fwidth.
		"transitive": `fn weaveHeight(clothUV: vec2, freq: float) -> float {
    return mlWeaveAA(clothUV, freq)
}
material CinemaVertexTransitive {
    param freq : float = 42.0
    vertex(geo) -> vec4 {
        let w = weaveHeight(geo.uv, freq)
        return mvp * vec4f(geo.position + vec3f(w, 0.0, 0.0), 1.0)
    }
    surface(geo) -> color { return vec3f(0.5, 0.2, 0.2) }
}`,
		// Transitive through a brushed-grain wrapper.
		"transitiveBrushed": `fn brushedHeight(clothUV: vec2) -> float {
    return mlBrushedGrainAA(clothUV, 80.0, 6.0)
}
material CinemaVertexBrushed {
    vertex(geo) -> vec4 {
        let w = brushedHeight(geo.uv)
        return mvp * vec4f(geo.position * (0.9 + 0.1 * w), 1.0)
    }
    surface(geo) -> color { return vec3f(0.2, 0.4, 0.3) }
}`,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			for _, tgt := range selena.AllTargets() {
				_, err := Compile([]byte(src), selena.CompileOptions{Targets: []selena.Target{tgt}}, Cinema)
				if err == nil {
					t.Fatalf("target %s: derivative helper in vertex() compiled without error", tgt)
				}
				// Must be the intended derivative/vertex rejection, not an
				// unrelated compile error (e.g. a name-resolution failure).
				msg := strings.ToLower(err.Error())
				if !strings.Contains(msg, "fwidth") && !strings.Contains(msg, "derivative") && !strings.Contains(msg, "vertex") {
					t.Fatalf("target %s: unexpected error (want derivative-in-vertex rejection): %v", tgt, err)
				}
			}
			// Also rejected when emitting everything at once.
			if _, err := Compile([]byte(src), selena.CompileOptions{Targets: selena.AllTargets()}, Cinema); err == nil {
				t.Fatalf("derivative helper in vertex() compiled without error (all targets)")
			}
		})
	}

	// Control: the same helpers in surface() must compile on all targets.
	res := compileCinema(t, []byte(cinemaFabricSource), selena.AllTargets())
	if len(res.Artifacts) == 0 {
		t.Fatalf("control surface() compile produced no artifacts")
	}
}

func TestCinemaExamplesCompile(t *testing.T) {
	examples := []struct {
		path       string
		derivative bool // fragment must contain derivative lowering
	}{
		{"../examples/material-library/cinema-cloth.sel", true},  // mlTwillAA in surface()
		{"../examples/material-library/cinema-grade.sel", false}, // split-tone/vignette/focus only
	}
	for _, ex := range examples {
		t.Run(ex.path, func(t *testing.T) {
			data, err := os.ReadFile(ex.path)
			if err != nil {
				t.Fatalf("read example: %v", err)
			}
			targets := selena.AllTargets()
			res := compileCinema(t, data, targets)
			if len(res.Artifacts) != len(targets) {
				t.Fatalf("artifacts = %d, want %d", len(res.Artifacts), len(targets))
			}
			for _, tgt := range targets {
				art, ok := res.Artifact(tgt)
				if !ok {
					t.Errorf("missing artifact for target %s", tgt)
					continue
				}
				if strings.TrimSpace(artifactText(art)) == "" {
					t.Errorf("target %s: empty artifact", tgt)
					continue
				}
				if ex.derivative && !hasDerivative(fragmentText(art)) {
					t.Errorf("target %s: expected derivative lowering in fragment for %s", tgt, ex.path)
				}
			}
			// Determinism for the shipped examples too.
			again := compileCinema(t, data, targets)
			if !reflect.DeepEqual(res.Layout, again.Layout) {
				t.Errorf("example %s: layout not deterministic", ex.path)
			}
			for i := range res.Artifacts {
				if res.Artifacts[i] != again.Artifacts[i] {
					t.Errorf("example %s: artifact %s not byte-identical", ex.path, res.Artifacts[i].Target)
				}
			}
		})
	}
}
