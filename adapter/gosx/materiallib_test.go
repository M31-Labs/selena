package gosx

import (
	"os"
	"reflect"
	"testing"

	"m31labs.dev/selena"
	"m31labs.dev/selena/bindings"
	"m31labs.dev/selena/materiallib"
	"m31labs.dev/selena/parse"
)

func TestLibraryFeedsGoSXAdapter(t *testing.T) {
	source, err := os.ReadFile("../../examples/material-library/brdf.sel")
	if err != nil {
		t.Fatal(err)
	}
	program, err := parse.Program(source)
	if err != nil {
		t.Fatal(err)
	}
	functions, err := materiallib.Functions(materiallib.BRDF)
	if err != nil {
		t.Fatal(err)
	}
	material, layout, err := Material(program.Materials[0], functions)
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := materiallib.Compile(source, selena.CompileOptions{}, materiallib.BRDF)
	if err != nil {
		t.Fatal(err)
	}
	wgsl, _ := compiled.Artifact(selena.TargetWGSL)
	glsl, _ := compiled.Artifact(selena.TargetGLSL)
	metal, _ := compiled.Artifact(selena.TargetMetal)
	if material.CustomFragmentWGSL != wgsl.Source || material.CustomFragment != glsl.Fragment || !reflect.DeepEqual(layout, compiled.Layout) {
		t.Fatal("adapter differs from core compiler")
	}
	if metalProg, ok := material.ShaderProgram("metal"); !ok || metalProg.Source != metal.Source {
		t.Fatalf("adapter Metal artifact differs from core compiler: ok=%v", ok)
	}
	if wgslProg, ok := material.ShaderProgram("wgsl"); !ok || wgslProg.Source != wgsl.Source {
		t.Fatalf("adapter WGSL ShaderProgram differs from core compiler: ok=%v", ok)
	}
	if glslProg, ok := material.ShaderProgram("glsl"); !ok || glslProg.Fragment != glsl.Fragment || glslProg.Vertex != glsl.Vertex {
		t.Fatalf("adapter GLSL ShaderProgram differs from core compiler: ok=%v", ok)
	}
	if material.CustomUniforms["roughness"] == nil {
		t.Fatal("adapter lost library material defaults")
	}
}

func TestLibrarySurfaceMaterialEmitsMetal(t *testing.T) {
	source, err := os.ReadFile("../../examples/material-library/sculpted-rock.sel")
	if err != nil {
		t.Fatal(err)
	}
	program, err := parse.Program(source)
	if err != nil {
		t.Fatal(err)
	}
	functions, err := materiallib.Functions(materiallib.Surface)
	if err != nil {
		t.Fatal(err)
	}
	im, layout, err := Material(program.Materials[0], functions)
	if err != nil {
		t.Fatalf("Material(sculpted-rock) failed: %v", err)
	}
	compiled, err := materiallib.Compile(source, selena.CompileOptions{
		Targets: []selena.Target{selena.TargetWGSL, selena.TargetGLES, selena.TargetMetal},
	}, materiallib.Surface)
	if err != nil {
		t.Fatalf("materiallib.Compile(sculpted-rock) failed: %v", err)
	}
	wgsl, _ := compiled.Artifact(selena.TargetWGSL)
	gles, _ := compiled.Artifact(selena.TargetGLES)
	metal, _ := compiled.Artifact(selena.TargetMetal)
	if metalProg, ok := im.ShaderProgram("metal"); !ok || metalProg.Source != metal.Source {
		t.Fatalf("adapter Metal surface hook differs from core compiler: ok=%v", ok)
	}
	if wgslProg, ok := im.ShaderProgram("wgsl"); !ok || wgslProg.Source != wgsl.Source {
		t.Fatalf("adapter WGSL surface hook differs from core compiler: ok=%v", ok)
	}
	if glesProg, _ := im.ShaderProgram("gles"); glesProg.Fragment != gles.Fragment || glesProg.Vertex != gles.Vertex {
		t.Fatalf("adapter GLES surface hook differs from core compiler")
	}
	wantMetal := bindings.ComputeMetalSurfaceBinding(len(layout.Textures))
	if layout.Surface == nil || !reflect.DeepEqual(layout.Surface.Metal, &wantMetal) {
		t.Fatalf("layout.Surface.Metal = %+v, want %+v", layout.Surface, &wantMetal)
	}
	surfaceMap, ok := im.ShaderLayout["surface"].(map[string]any)
	if !ok {
		t.Fatalf("ShaderLayout[surface] missing: %#v", im.ShaderLayout["surface"])
	}
	metalMap, ok := surfaceMap["metal"].(map[string]any)
	if !ok || metalMap["paramsBuffer"] != float64(bindings.SurfaceMetalParamsBuffer) {
		t.Fatalf("ShaderLayout[surface][metal] = %#v, want paramsBuffer=%d", surfaceMap["metal"], bindings.SurfaceMetalParamsBuffer)
	}
	if im.CustomUniforms["scale"] == nil {
		t.Fatal("adapter lost sculpted-rock library material defaults")
	}
}

func BenchmarkLibraryCompile(b *testing.B) {
	source, err := os.ReadFile("../../examples/material-library/brdf.sel")
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := materiallib.Compile(source, selena.CompileOptions{}, materiallib.BRDF); err != nil {
			b.Fatal(err)
		}
	}
}
