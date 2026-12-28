package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"m31labs.dev/selena"
	"m31labs.dev/selena/mslcheck"
)

func bundleFile(t *testing.T, dir, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func readShaderBundle(t *testing.T, dir string) shaderManifest {
	t.Helper()
	var manifest shaderManifest
	if err := json.Unmarshal(bundleFile(t, dir, "manifest.json"), &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.SourceCount != len(manifest.Sources) {
		t.Fatalf("source_count = %d, have %d entries", manifest.SourceCount, len(manifest.Sources))
	}
	for _, e := range manifest.Sources {
		if len(bundleFile(t, dir, e.SourceFile)) != e.SourceBytes {
			t.Fatalf("wrong source_bytes for %s", e.SourceFile)
		}
	}
	return manifest
}

func TestCompilePipelineBundle(t *testing.T) {
	// A second block sees the first block's resources. Its name sorts before
	// double_value so the test also checks declaration order.
	const second = `compute {
		@workgroup(4) kernel copy_value(gid: global_invocation_id) {
			dst[gid.x] = src[gid.x];
		}
	}`
	src := "compute {\n" + computeFixture + "\n}\n" + surfaceV1Source + "\n" + second
	file, dir := writeFixture(t, src), t.TempDir()
	if err := run([]string{"compile", "--bundle", dir, "--validate-shaders", file, "Wet"}); err != nil {
		t.Fatal(err)
	}
	if string(bundleFile(t, dir, "source.sel")) != src {
		t.Fatal("mixed source was altered")
	}
	manifest := readShaderBundle(t, dir)
	if manifest.Material != "Wet" || manifest.SourceCount != 8 || !slices.Equal(manifest.Targets, []string{"gles", "glsl", "metal", "wgsl"}) {
		t.Fatalf("mixed bundle: %+v", manifest)
	}
	var graph graphReport
	if err := json.Unmarshal(bundleFile(t, dir, "graph.json"), &graph); err != nil {
		t.Fatal(err)
	}
	c := graph.Compute
	if graph.Material != "Wet" || c == nil || len(c.Kernels) != 2 || c.Kernels[0].WorkgroupSize != [3]int{8, 1, 1} ||
		c.Kernels[1].Name != "copy_value" || len(c.Bindings) != 2 || c.Bindings[1].Name != "dst" || c.Bindings[1].Binding != 1 {
		t.Fatalf("graph missing material or kernel metadata: %s", bundleFile(t, dir, "graph.json"))
	}
	_, naga := exec.LookPath("naga")
	_, glslang := exec.LookPath("glslangValidator")
	_, metal := mslcheck.Find()
	for i, e := range manifest.Sources {
		v := e.Validation
		if v == nil || !v.EntryChecked || v.BuiltInError != "" || v.ToolError != "" {
			t.Fatalf("invalid %s: %+v", e.SourceFile, v)
		}
		if i < 2 {
			if e.Kernel != "" || !slices.Equal(v.Entries, []string{"selenaSurface"}) {
				t.Fatalf("bad material entry: %+v", e)
			}
			continue
		}
		wantEntry := "double_value"
		path := "shaders/compute/000-double_value."
		if i >= 5 {
			wantEntry, path = "copy_value", "shaders/compute/001-copy_value."
		}
		if e.Stage != "compute" || e.Kernel != wantEntry {
			t.Fatalf("bad kernel entry: %+v", e)
		}
		var available bool
		switch e.Target {
		case selena.TargetWGSL:
			available, path = naga == nil, path+"wgsl"
			if !v.BuiltInChecked {
				t.Fatal("missing WGSL validation")
			}
		case selena.TargetGLSL:
			available, path, wantEntry = glslang == nil, path+"comp", "main"
		case selena.TargetMetal:
			available, path = metal, path+"metal"
		}
		if e.SourceFile != path || !slices.Equal(v.Entries, []string{wantEntry}) || v.ToolSkipped == available {
			t.Fatalf("unexpected kernel validation for %s: %+v", e.SourceFile, v)
		}
	}
}

func TestCompilePipelineComputeOnly(t *testing.T) {
	var first string
	for _, ext := range []string{"elio", "sel"} {
		file, dir := filepath.Join(t.TempDir(), "kernels."+ext), t.TempDir()
		src := computeFixture
		if ext == "sel" {
			src = "compute {\n" + src + "\n}"
		}
		if err := os.WriteFile(file, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := run([]string{"compile", "--bundle", dir, file}); err != nil {
			t.Fatal(err)
		}
		manifest := readShaderBundle(t, dir)
		if manifest.CreatedAt != "" || manifest.Material != "" || manifest.SourceCount != 3 || string(bundleFile(t, dir, "source."+ext)) != src {
			t.Fatalf("compute-only bundle: %+v", manifest)
		}
		for _, e := range manifest.Sources {
			if e.Validation != nil || e.Kernel != "double_value" {
				t.Fatalf("unexpected kernel metadata: %+v", e)
			}
			if first != "" && !bytes.Equal(bundleFile(t, dir, e.SourceFile), bundleFile(t, first, e.SourceFile)) {
				t.Fatalf("different source for %s", e.SourceFile)
			}
		}
		first = dir
		if err := run([]string{"compile", "--bundle", dir, file, "Wet"}); err == nil {
			t.Fatal("selected material in compute-only program")
		}
	}
}

func TestCompilePipelineDisplacement(t *testing.T) {
	src := "compute {\n" + computeFixture + "\n}\n" + `material Wind {
		param amplitude : float = 0.25
		vertex(geo) -> vec3 { return geo.position + geo.normal * (amplitude * sin(geo.time)) }
		surface(geo) -> Surface { return pbr(geo.color.rgb, 0.5, 0.0) }
	}`
	dir := t.TempDir()
	if err := run([]string{"compile", "--bundle", dir, "--validate-shaders", writeFixture(t, src)}); err != nil {
		t.Fatal(err)
	}
	manifest := readShaderBundle(t, dir)
	if manifest.SourceCount != 7 {
		t.Fatalf("want two hooks for both surface backends plus three kernels: %+v", manifest)
	}
	for _, name := range []string{"wgsl.vertex.wgsl", "gles.vertex.glsl"} {
		src := string(bundleFile(t, dir, filepath.Join("shaders", name)))
		if !strings.Contains(src, "selenaDisplace") || strings.Contains(src, "vertexMain") || strings.Contains(src, "void main") {
			t.Fatalf("bad raw displacement hook: %s", src)
		}
	}
}

func TestCompilePipelineValidationFailure(t *testing.T) {
	v := validateKernelSource(selena.TargetWGSL, "broken", "@compute @workgroup_size(8) fn broken( {")
	if !v.EntryChecked || v.BuiltInError == "" {
		t.Fatalf("malformed kernel escaped WGSL validation: %+v", v)
	}
	m := shaderManifest{Sources: []shaderEntry{{Target: selena.TargetWGSL, Stage: "compute", Kernel: "broken", Validation: v}}}
	if err := surfaceValidationError(selena.Result{}, m); err == nil || !strings.Contains(err.Error(), "validate compute shader wgsl broken") {
		t.Fatalf("kernel failure = %v", err)
	}
}
