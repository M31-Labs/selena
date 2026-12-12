package materiallib

import (
	"os"
	"strings"
	"testing"

	"m31labs.dev/selena"
	"m31labs.dev/selena/emit/gles"
	"m31labs.dev/selena/emit/wgsl"
	"m31labs.dev/selena/internal/shadertest"
)

// Derivative (fwidth) helpers only compile in fragment context; probe them
// from a surface hook with dynamic params so nothing constant-folds away.
func TestTextileDerivativeHelpersCompile(t *testing.T) {
	source := []byte(`material Probe {
param uv : vec2
param width : float
param inset : float
param count : float
param threadWidth : float
param frequency : float
surface(geo) -> color {
return rgb(mlBoundHemAA(uv, width) + mlTopstitchAA(uv, inset, count, threadWidth), mlClothNapAA(uv, frequency), 0.0)
}
}`)
	res, err := Compile(source, selena.CompileOptions{}, Textile)
	if err != nil {
		t.Fatal(err)
	}
	validateArtifacts(t, res)
}

func TestTextileModuleRegistered(t *testing.T) {
	functions, err := Functions(Textile)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, f := range functions {
		seen[f.Name] = true
	}
	for _, want := range []string{"mlBoundHemAA", "mlTopstitchAA", "mlClothNapAA"} {
		if !seen[want] {
			t.Fatalf("Textile module missing %s", want)
		}
	}
}

// TestTextileDocExampleCompiles compiles the exact fenced selena snippet
// published in the textile doc via Textile alone (pbr is a builtin; no
// surface module) and validates its WGSL/GLES surface harnesses.
func TestTextileDocExampleCompiles(t *testing.T) {
	raw, err := os.ReadFile("../docs/material-library/textile.md")
	if err != nil {
		t.Fatal(err)
	}
	const fence = "```selena\n"
	start := strings.Index(string(raw), fence)
	if start < 0 {
		t.Fatal("textile.md: no selena fence")
	}
	rest := string(raw)[start+len(fence):]
	end := strings.Index(rest, "\n```")
	if end < 0 {
		t.Fatal("textile.md: unterminated selena fence")
	}
	if strings.Contains(rest[end+len("\n```"):], fence) {
		t.Fatal("textile.md: expected exactly one selena snippet")
	}
	source := []byte(rest[:end] + "\n")
	if !strings.Contains(string(source), "material ClothPanel") {
		t.Fatalf("textile.md snippet is not ClothPanel:\n%s", source)
	}
	res, err := Compile(source, selena.CompileOptions{}, Textile)
	if err != nil {
		t.Fatal(err)
	}
	w, ok := res.Artifact(selena.TargetWGSL)
	g, ok2 := res.Artifact(selena.TargetGLES)
	if !ok || !ok2 {
		t.Fatalf("doc example artifacts: wgsl=%v gles=%v total=%d", ok, ok2, len(res.Artifacts))
	}
	shadertest.Shader(t, "naga", wgsl.SurfaceHarness(w.Source, len(res.Layout.Textures)), ".wgsl", nil)
	shadertest.Shader(t, "glslangValidator", gles.SurfaceHarness(g.Fragment, len(res.Layout.Textures)), ".frag", nil)
}
