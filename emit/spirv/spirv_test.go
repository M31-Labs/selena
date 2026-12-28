package spirv_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"m31labs.dev/selena"
	"m31labs.dev/selena/emit/spirv"
	"m31labs.dev/selena/internal/shadertest"
)

func requireTools(t *testing.T) {
	t.Helper()
	for _, tool := range []string{"naga", "spirv-val"} {
		if _, err := exec.LookPath(tool); err != nil {
			shadertest.Missing(t, tool)
		}
	}
}

func TestSPIRVConformance(t *testing.T) {
	requireTools(t)
	files, err := filepath.Glob("../../testdata/conformance/*.sel")
	if err != nil || len(files) == 0 {
		t.Fatalf("conformance corpus unavailable: %v", err)
	}
	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			source, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			res, err := selena.Compile(source, selena.CompileOptions{Targets: []selena.Target{selena.TargetWGSL}})
			if err != nil {
				t.Fatal(err)
			}
			data, err := spirv.EmitMaterial(t.Context(), res, spirv.Options{})
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.HasPrefix(data, []byte{3, 2, 35, 7, 0, 3, 1, 0}) {
				t.Fatal("expected little-endian SPIR-V 1.3")
			}
		})
	}
}

func TestSPIRVRejectsIncompleteModule(t *testing.T) {
	requireTools(t)
	for _, tc := range []struct{ source, want string }{
		{"fn hook() -> f32 { return 0.0; }", "incomplete module"},
		{"// @fragment\n@vertex fn vert() -> @builtin(position) vec4f { return vec4f(1); }", "incomplete module"},
		{"@compute @workgroup_size(1) fn bad() { broken }", "naga"},
	} {
		out, err := spirv.Emit(t.Context(), tc.source)
		if err == nil || !strings.Contains(err.Error(), tc.want) || out != nil {
			t.Errorf("%q produced %d bytes and %v, expected %q", tc.source, len(out), err, tc.want)
		}
	}
}

func TestSPIRVMissingToolsAndCancellation(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	const src = "@compute @workgroup_size(1) fn step() {}"
	if out, err := spirv.Emit(t.Context(), src); !errors.Is(err, exec.ErrNotFound) || out != nil {
		t.Fatalf("missing naga: %v, %d bytes", err, len(out))
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if out, err := spirv.Emit(ctx, src); !errors.Is(err, context.Canceled) || out != nil {
		t.Fatalf("cancelled invocation: %v, %d bytes", err, len(out))
	}
}
