package selena

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"m31labs.dev/selena/bindings"
)

func TestFragmentOutputDescriptors(t *testing.T) {
	cases := []struct {
		name    string
		outputs []bindings.FragmentOutput
		depth   bool
	}{
		{"fragment-two", []bindings.FragmentOutput{{Name: "albedo", Location: 0, Type: "vec4"}, {Name: "normal", Location: 1, Type: "vec2"}}, false},
		{"fragment-four", []bindings.FragmentOutput{{Name: "coverage", Location: 3, Type: "float"}, {Name: "motion", Location: 0, Type: "vec2"}, {Name: "radiance", Location: 2, Type: "vec3"}, {Name: "metadata", Location: 1, Type: "vec4"}}, false},
		{"fragment-depth", []bindings.FragmentOutput{{Name: "albedo", Location: 0, Type: "vec4"}, {Name: "auxiliary", Location: 1, Type: "vec4"}, {Name: "materialData", Location: 2, Type: "vec2"}}, true},
		{"fragment-mesh-depth", []bindings.FragmentOutput{{Name: "albedo", Location: 0, Type: "vec4"}}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src, err := os.ReadFile("testdata/conformance/" + tc.name + ".sel")
			if err != nil {
				t.Fatal(err)
			}
			r, err := Compile(src, CompileOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(r.Layout.FragmentOutputs, tc.outputs) || r.Layout.WritesDepth != tc.depth {
				t.Fatalf("outputs=%+v depth=%v; want %+v depth=%v", r.Layout.FragmentOutputs, r.Layout.WritesDepth, tc.outputs, tc.depth)
			}
			text, err := r.Layout.JSON()
			if err != nil {
				t.Fatal(err)
			}
			assertGolden(t, "testdata/conformance/golden/"+tc.name+".json", text)
			var decoded bindings.Layout
			if err := json.Unmarshal([]byte(text), &decoded); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(decoded.FragmentOutputs, tc.outputs) || decoded.WritesDepth != tc.depth {
				t.Fatal("fragment descriptor did not survive JSON round trip")
			}
		})
	}
}

func TestFragmentOutputDiagnostics(t *testing.T) {
	files, err := filepath.Glob("testdata/conformance/diagnostics/fragment-*.sel")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no fragment diagnostic fixtures")
	}
	for _, path := range files {
		t.Run(filepath.Base(path), func(t *testing.T) {
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			opts := CompileOptions{}
			if strings.HasSuffix(path, "fragment-integer-webgl1.sel") {
				opts.Targets = []Target{TargetGLSL}
			}
			if strings.HasSuffix(path, "fragment-specular-option.sel") {
				opts.SpecularMRT = true
			}
			_, err = Compile(src, opts)
			if err == nil {
				t.Fatal("expected a diagnostic")
			}
			assertGolden(t, strings.TrimSuffix(path, ".sel")+".error", err.Error())
			t.Log(err.Error())
		})
	}
}

func TestFragmentOutputIntegerAndDepthOnly(t *testing.T) {
	for _, src := range []string{
		`material M kind screen { output objectID : uint depth z : float surface(s) -> Fragment { return Fragment(7u, 0.5) } }`,
		`material M kind mesh { depth z : float surface(g) -> Fragment { return Fragment(0.5) } }`,
	} {
		r, err := Compile([]byte(src), CompileOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if !r.Layout.WritesDepth {
			t.Fatal("depth output missing")
		}
		if strings.Contains(src, "uint") {
			if _, ok := r.Artifact(TargetGLSL); ok {
				t.Fatal("integer outputs must exclude WebGL 1 from default targets")
			}
			if len(r.Artifacts) != 3 {
				t.Fatalf("artifacts=%d, want 3", len(r.Artifacts))
			}
		}
	}
	legacy, err := Compile([]byte(`material Legacy { surface(g) -> color { return rgb(1, 0, 0) } }`), CompileOptions{})
	if err != nil {
		t.Fatal(err)
	}
	text, err := legacy.Layout.JSON()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text, "fragmentOutputs") || strings.Contains(text, "writesDepth") {
		t.Fatal("legacy descriptors must omit new optional fields")
	}
	// New generated names must not invalidate existing single-output sources.
	_, err = Compile([]byte(`material LegacyNames {
        param SelenaFragment : float
        surface(g) -> color {
            let selenaTarget0 = SelenaFragment
            return rgb(selenaTarget0, 0.0, 0.0)
        }
    }`), CompileOptions{})
	if err != nil {
		t.Fatal(err)
	}
}
