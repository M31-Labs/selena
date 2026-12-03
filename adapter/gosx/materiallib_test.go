package gosx

import (
	"os"
	"reflect"
	"testing"

	"m31labs.dev/selena"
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
	if material.CustomFragmentWGSL != wgsl.Source || material.CustomFragment != glsl.Fragment || !reflect.DeepEqual(layout, compiled.Layout) {
		t.Fatal("adapter differs from core compiler")
	}
	if material.CustomUniforms["roughness"] == nil {
		t.Fatal("adapter lost library material defaults")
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
