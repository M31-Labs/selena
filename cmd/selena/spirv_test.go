package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"m31labs.dev/selena/internal/shadertest"
)

func requireSPIRV(t *testing.T) {
	t.Helper()
	for _, tool := range []string{"naga", "spirv-val"} {
		if _, err := exec.LookPath(tool); err != nil {
			shadertest.Missing(t, tool)
		}
	}
}

func TestSPIRVCLI(t *testing.T) {
	requireSPIRV(t)
	out := filepath.Join(t.TempDir(), "shader.spv")
	for _, tc := range []struct {
		args  []string
		entry string
	}{
		{[]string{"-specular-mrt", "../../examples/tinted.sel", "Tinted"}, "fragmentMainSpecular"},
		{[]string{"-specular-mrt", "../../artifact/builder/testdata/brdf-specular.sel.json", "Glossy"}, "fragmentMainSpecular"},
		{[]string{"../../compute/parse/testdata/reduce.elio", "reduce"}, "reduce"},
		{[]string{"-modules", "cinema", "-optimize", writeFixture(t, cinemaFixture)}, "fragmentMain"},
		{[]string{"-kuda-surface", writeFixture(t, surfaceV2Source)}, "fragmentMain"},
		{[]string{"--first-instance-location=8", "../../testdata/conformance/instance-quad.sel"}, "vertexMain"},
		{[]string{"../../testdata/conformance/water-step.sel"}, "computeMain"},
	} {
		if err := run(append([]string{"spirv", "-o", out}, tc.args...)); err != nil {
			t.Fatalf("%v: %v", tc.args, err)
		}
		data, err := os.ReadFile(out)
		if err != nil || !bytes.Contains(data, []byte(tc.entry+"\x00")) {
			t.Fatalf("%v: missing %s (%v)", tc.args, tc.entry, err)
		}
	}
	var stdout bytes.Buffer
	if err := spirvCommand([]string{"-o", "-", "textured"}, &stdout, 0, nil); err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(stdout.Bytes(), []byte{3, 2, 35, 7}) {
		t.Fatal("expected binary SPIR-V on stdout")
	}
}

func TestSPIRVCLIProtectsInputAndRejectsHooks(t *testing.T) {
	file := writeFixture(t, surfaceV1Source)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{file}, "usage"},
		{[]string{"-o", file, file}, "overwrite"},
		{[]string{"-o", "-", file}, "-kuda-surface"},
		{[]string{"-o", "-", "-kuda-surface", "textured"}, "requires a surface hook"},
		{[]string{"-o", "-", "-specular-mrt", "../../testdata/conformance/water-step.sel"}, "no specular MRT"},
	} {
		if err := run(append([]string{"spirv"}, tc.args...)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%v: got %v, want %q", tc.args, err, tc.want)
		}
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != surfaceV1Source {
		t.Fatalf("input changed: %v", err)
	}
}
