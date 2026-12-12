package validate

import (
	"os"
	"strings"
	"testing"

	"m31labs.dev/selena"
	"m31labs.dev/selena/internal/shadertest"
	"m31labs.dev/selena/wgslcheck"
)

func TestTidalGlass(t *testing.T) {
	src, err := os.ReadFile("../examples/tidal-glass.sel")
	if err != nil {
		t.Fatal(err)
	}
	r, err := selena.Compile(src, selena.CompileOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		target      selena.Target
		orient, inv string
	}{
		{selena.TargetWGSL, "faceForward", "inverseSqrt"},
		{selena.TargetGLSL, "faceforward", "inversesqrt"},
		{selena.TargetGLES, "faceforward", "inversesqrt"},
		{selena.TargetMetal, "faceforward", "rsqrt"},
	} {
		t.Run(string(tc.target), func(t *testing.T) {
			a, ok := r.Artifact(tc.target)
			if !ok {
				t.Fatal("missing shader")
			}
			code := a.Source + a.Fragment
			for _, name := range []string{tc.orient, tc.inv, "refract"} {
				if strings.Count(code, name+"(") != 1 {
					t.Fatalf("expected one %s call in %s", name, code)
				}
			}
			switch tc.target {
			case selena.TargetWGSL:
				if err := wgslcheck.Validate(code).Err(); err != nil {
					t.Fatal(err)
				}
				shadertest.Shader(t, "naga", code, ".wgsl", nil)
			case selena.TargetGLSL:
				shadertest.Shader(t, "glslangValidator", essl100(code), ".frag", nil)
			case selena.TargetGLES:
				shadertest.Shader(t, "glslangValidator", code, ".frag", nil)
			}
		})
	}
}

func TestOpticsArgumentTypes(t *testing.T) {
	for expr, want := range map[string]string{
		"faceForward(n,n)":         "expects 3",
		"faceForward(n,1.0,n)":     "argument 2",
		"faceForward(n,n,geo.uv)":  "argument 3",
		"faceForward(1.0,1.0,1.0)": "vector",
		"refract(n,n,n)":           "argument 3",
		"refract(n,1.0,0.75)":      "argument 2",
		"refract(n,n,1i)":          "argument 3",
		"inverseSqrt(true)":        "float",
		"inverseSqrt(1i)":          "float",
		"inverseSqrt(n,n)":         "expects 1",
	} {
		_, err := selena.Compile([]byte("material Bad { surface(geo) -> color { let n = geo.worldNormal let v = "+expr+" return n } }"), selena.CompileOptions{})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: expected %s, got %v", expr, want, err)
		}
	}
}
