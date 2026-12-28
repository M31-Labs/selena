package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckSharedBuffers(t *testing.T) {
	const pulse = "../../examples/kuda/pulse.sel"
	if err := run([]string{"check", pulse}); err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(pulse)
	if err != nil {
		t.Fatal(err)
	}
	// The same-named storage buffer has a fourth padding lane. A draw
	// expecting vec4 would read undefined data even though the strides match.
	broken := strings.Replace(string(src), "[]vec4", "[]vec3", 1)
	broken = strings.Replace(broken, "vec4(previous.y, previous.z, previous.x, 1.0)", "vec3(previous.y, previous.z, previous.x)", 1)
	file := filepath.Join(t.TempDir(), "mismatch.sel")
	if err := os.WriteFile(file, []byte(broken), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"check", file}); err == nil || !strings.Contains(err.Error(), "padding") {
		t.Fatalf("unexpected diagnostic: %v", err)
	}
	if err := run([]string{"artifact", "-o", "-", pulse}); err == nil || !strings.Contains(err.Error(), "--bundle") {
		t.Fatalf("expected a mixed artifact diagnostic: %v", err)
	}
}

func TestMixedShaderExtraction(t *testing.T) {
	for _, cmd := range []string{"kernels", "shaders"} {
		dir := t.TempDir()
		if err := run([]string{cmd, "--target", "wgsl", "--out", dir, "../../examples/kuda/pulse.sel"}); err != nil {
			t.Fatal(err)
		}
		src, err := os.ReadFile(filepath.Join(dir, "compute", "000-advance.wgsl"))
		if err != nil || !strings.Contains(string(src), "@compute") {
			t.Fatalf("missing compute source: %v", err)
		}
		data, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
		if err != nil || strings.Contains(string(data), ".metal") || strings.Contains(string(data), "Pulse") != (cmd == "shaders") {
			t.Fatalf("incorrect manifest: %s %v", data, err)
		}
	}
}
