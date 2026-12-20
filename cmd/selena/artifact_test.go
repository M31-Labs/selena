package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"m31labs.dev/selena/artifact"
	"m31labs.dev/selena/artifact/builder"
)

func TestArtifactCommandWritesAndChecks(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "tinted.sel")
	data, err := os.ReadFile(examplePath(t, "tinted.sel"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, data, 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := artifactCommand([]string{"-targets", "wgsl,gles", src}, &out); err != nil {
		t.Fatal(err)
	}
	written, err := os.ReadFile(src + ".json")
	if err != nil {
		t.Fatalf("default output path: %v", err)
	}
	file, err := artifact.Decode(written)
	if err != nil {
		t.Fatal(err)
	}
	if file.Source.Path != "tinted.sel" || len(file.Options.Targets) != 2 || file.Compiler != builder.Version() {
		t.Fatalf("path %q targets %v compiler %q", file.Source.Path, file.Options.Targets, file.Compiler)
	}

	out.Reset()
	if err := artifactCommand([]string{"-targets", "wgsl,gles", src}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "unchanged") {
		t.Fatalf("second write output %q, want unchanged", out.String())
	}

	out.Reset()
	if err := artifactCommand([]string{"-check", src}, &out); err != nil {
		t.Fatalf("fresh artifact failed -check: %v", err)
	}

	if err := os.WriteFile(src, append(data, []byte("\n// edit\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	err = artifactCommand([]string{"-check", src}, &out)
	if err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatalf("-check after an edit = %v, want a stale error", err)
	}
}

func TestArtifactCommandStdoutAndErrors(t *testing.T) {
	var out bytes.Buffer
	if err := artifactCommand([]string{"-o", "-", "-materials", "Base", "-path", "x/tinted.sel", examplePath(t, "tinted.sel")}, &out); err != nil {
		t.Fatal(err)
	}
	file, err := artifact.Decode(out.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if file.Source.Path != "x/tinted.sel" || file.Default != "Base" {
		t.Fatalf("path %q default %q", file.Source.Path, file.Default)
	}
	for _, args := range [][]string{
		{},
		{"-targets", "hlsl", examplePath(t, "tinted.sel")},
		{"-check", "-o", "-", examplePath(t, "tinted.sel")},
		{"-o", "-", "-modules", "missing", examplePath(t, "tinted.sel")},
	} {
		if err := artifactCommand(args, &out); err == nil {
			t.Errorf("artifact %v succeeded", args)
		}
	}
}

// A uniform array of float, int, uint or vec2 must build for every default
// target, Metal included.
func TestArtifactDefaultTargetsWithNarrowArrays(t *testing.T) {
	src := "material Levels kind screen {\n param levels : array<float, 16>\n surface(screen) -> color { return vec3f(levels[3i], 0.0, 0.0) }\n}\n"
	path := filepath.Join(t.TempDir(), "levels.sel")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := artifactCommand([]string{"-o", "-", path}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "float4 levels[16]") {
		t.Errorf("artifact lacks the widened Metal array")
	}
	if err := run([]string{"inspect", path}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"emit", "metal", path}); err != nil {
		t.Fatal(err)
	}
}

func TestArtifactCommandDiffReporting(t *testing.T) {
	sourcePath := examplePath(t, "tinted.sel")
	source, err := os.ReadFile(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	previous, err := builder.Build(source, builder.Options{Path: filepath.Base(sourcePath)})
	if err != nil {
		t.Fatal(err)
	}
	shader := &previous.Materials[0].Shaders[0]
	switch {
	case shader.Source != "":
		shader.Source += "\\n// previous shader\\n"
	case shader.Vertex != "":
		shader.Vertex += "\\n// previous shader\\n"
	default:
		shader.Fragment += "\\n// previous shader\\n"
	}
	previousData, err := artifact.Encode(previous)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	previousPath := filepath.Join(dir, "previous.json")
	if err := os.WriteFile(previousPath, previousData, 0o644); err != nil {
		t.Fatal(err)
	}
	outputPath := filepath.Join(dir, "next.json")
	var out bytes.Buffer
	if err := artifactCommand([]string{"-diff", previousPath, "-diff-format", "json", "-o", outputPath, sourcePath}, &out); err != nil {
		t.Fatal(err)
	}
	var diff artifact.ArtifactDiff
	if err := json.Unmarshal(out.Bytes(), &diff); err != nil {
		t.Fatalf("JSON diff report %q: %v", out.String(), err)
	}
	if !diff.Changed {
		t.Fatalf("expected shader diff, got %+v", diff)
	}
	foundShaderOnly := false
	for _, material := range diff.Materials {
		if material.Change == artifact.ChangeShaderOnly && len(material.ChangedShaders) != 0 {
			foundShaderOnly = true
		}
	}
	if !foundShaderOnly {
		t.Fatalf("JSON report has no shader-only material change: %+v", diff)
	}

	out.Reset()
	if err := artifactCommand([]string{"-diff", previousPath, "-diff-format", "text", "-o", outputPath, sourcePath}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "artifact diff: changed") || !strings.Contains(out.String(), "shader-only") {
		t.Fatalf("text diff report %q lacks the change summary", out.String())
	}

	for _, args := range [][]string{
		{"-diff", previousPath, "-diff-format", "yaml", sourcePath},
		{"-diff", previousPath, "-check", sourcePath},
		{"-diff", previousPath, "-o", "-", sourcePath},
	} {
		if err := artifactCommand(args, &out); err == nil {
			t.Errorf("artifact %v succeeded", args)
		}
	}
}
