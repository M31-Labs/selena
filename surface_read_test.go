package selena_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"m31labs.dev/selena"
	"m31labs.dev/selena/bindings"
	"m31labs.dev/selena/ir"
)

// Regression: reading a v2 field (s.sheenColor) used to compute a v1 field
// promoted the hook to selena.surface.v2 with EVERY lobe active (absent
// outputs on V2 mean ALL to both GoSX renderers), overwriting host defaults
// with desugaring defaults. A read authors no lobe, so the hook must stay
// v1 with exactly the 11 baseline outputs. Explicit v2 writes must retain
// v2 with exactly the authored outputs.

func compileSurfaceHook(t *testing.T, src string) selena.Result {
	t.Helper()
	res, err := selena.Compile([]byte(src), selena.CompileOptions{})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	if res.Layout.Surface == nil {
		t.Fatalf("Layout.Surface = nil, want surface hook descriptor; layout=%+v", res.Layout)
	}
	// Emitted hook validation: every target produced a selenaSurface hook.
	// Surface hooks support only WGSL and GLES targets.
	if len(res.Artifacts) != 2 {
		t.Fatalf("len(Artifacts) = %d, want 2 (WGSL, GLES); artifacts=%+v", len(res.Artifacts), res.Artifacts)
	}
	for _, target := range []selena.Target{selena.TargetWGSL, selena.TargetGLES} {
		art, ok := res.Artifact(target)
		if !ok {
			t.Fatalf("missing %s artifact", target)
		}
		body := art.Source
		if body == "" {
			body = art.Fragment
		}
		if body == "" {
			t.Errorf("%s artifact has neither Source nor Fragment", target)
		}
		if !strings.Contains(body, "selenaSurface") {
			t.Errorf("%s artifact missing selenaSurface hook", target)
		}
	}
	return res
}

func checkV1(t *testing.T, res selena.Result) {
	t.Helper()
	if got := res.Module.SurfaceABIVersion; got != 0 {
		t.Errorf("SurfaceABIVersion = %d, want 0 (v1)", got)
	}
	if len(res.Module.SurfaceOutputs) != len(ir.SurfaceFields) {
		t.Fatalf("SurfaceOutputs = %v, want %d v1 fields", res.Module.SurfaceOutputs, len(ir.SurfaceFields))
	}
	for i, f := range ir.SurfaceFields {
		if want := "selenaOut_" + f.Name; res.Module.SurfaceOutputs[i] != want {
			t.Errorf("SurfaceOutputs[%d] = %q, want %q", i, res.Module.SurfaceOutputs[i], want)
		}
	}
	hook := res.Layout.Surface
	if hook.ABI != bindings.SurfaceABI {
		t.Errorf("hook.ABI = %q, want %q", hook.ABI, bindings.SurfaceABI)
	}
	if hook.Version != 0 {
		t.Errorf("hook.Version = %d, want 0 for v1", hook.Version)
	}
	if len(hook.Outputs) != 0 {
		t.Errorf("hook.Outputs = %v, want absent/empty for v1", hook.Outputs)
	}
	// Descriptor: v1 omits outputs/version entirely (omitempty).
	js, err := json.Marshal(res.Layout)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(js), `"outputs"`) {
		t.Errorf("v1 descriptor contains outputs: %s", js)
	}
	if strings.Contains(string(js), `"version"`) {
		t.Errorf("v1 descriptor contains version: %s", js)
	}
}

func checkV2(t *testing.T, res selena.Result, wantOutputs []string) {
	t.Helper()
	if got := res.Module.SurfaceABIVersion; got != bindings.SurfaceV2Version {
		t.Errorf("SurfaceABIVersion = %d, want %d (v2)", got, bindings.SurfaceV2Version)
	}
	if len(res.Module.SurfaceOutputs) != len(ir.SurfaceV2Fields()) {
		t.Fatalf("SurfaceOutputs = %v, want %d v2 fields", res.Module.SurfaceOutputs, len(ir.SurfaceV2Fields()))
	}
	hook := res.Layout.Surface
	if hook.ABI != bindings.SurfaceABIv2 {
		t.Errorf("hook.ABI = %q, want %q", hook.ABI, bindings.SurfaceABIv2)
	}
	if hook.Version != bindings.SurfaceV2Version {
		t.Errorf("hook.Version = %d, want %d", hook.Version, bindings.SurfaceV2Version)
	}
	if !reflect.DeepEqual(hook.Outputs, wantOutputs) {
		t.Errorf("hook.Outputs = %v, want exactly authored %v", hook.Outputs, wantOutputs)
	}
	js, err := json.Marshal(res.Layout)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range wantOutputs {
		if !strings.Contains(string(js), `"`+name+`"`) {
			t.Errorf("v2 descriptor missing authored output %q: %s", name, js)
		}
	}
}

func TestSurfaceReadV2FieldStaysV1(t *testing.T) {
	// Read s.sheenColor to compute the base color; no v2 setter called.
	res := compileSurfaceHook(t, `material ReadOnly {
    surface(geo) -> Surface {
        let s = pbr(rgb(0.2, 0.3, 0.4), 0.8, 0.0)
        let b = s.sheenColor + vec3f(0.1, 0.2, 0.3)
        return withBaseColor(s, b)
    }
}`)
	checkV1(t, res)
	// The v1 record must not claim the sheenColor output.
	for _, out := range res.Module.SurfaceOutputs {
		if out == "selenaOut_sheenColor" {
			t.Errorf("read-only material emitted selenaOut_sheenColor; outputs=%v", res.Module.SurfaceOutputs)
		}
	}
}

func TestSurfaceReadPlusV2SetterRetainsExactlyAuthoredOutputs(t *testing.T) {
	// Mixed: a sheenColor read plus an explicit withAnisotropy write.
	res := compileSurfaceHook(t, `material Mixed {
    surface(geo) -> Surface {
        let s = pbr(rgb(0.2, 0.3, 0.4), 0.8, 0.0)
        let b = s.sheenColor + vec3f(0.1, 0.2, 0.3)
        return withAnisotropy(withBaseColor(s, b), 0.5, 0.25)
    }
}`)
	checkV2(t, res, []string{"anisotropy", "anisotropyRotation"})
}

func TestSurfaceTrueV2SetterRetainsV2(t *testing.T) {
	res := compileSurfaceHook(t, `material TrueV2 {
    surface(geo) -> Surface {
        let s = pbr(rgb(0.2, 0.3, 0.4), 0.8, 0.0)
        return withSheenColor(s, vec3f(1.0, 0.5, 0.25))
    }
}`)
	checkV2(t, res, []string{"sheenColor"})
}

func TestSurfaceOrdinaryV1Unchanged(t *testing.T) {
	res := compileSurfaceHook(t, `material Ordinary {
    surface(geo) -> Surface {
        let s = pbr(rgb(0.2, 0.3, 0.4), 0.8, 0.0)
        return withRoughness(s, 0.4)
    }
}`)
	checkV1(t, res)
}
