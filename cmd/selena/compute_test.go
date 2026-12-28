package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const computeFixture = `@group(0) @binding(0) storage read src: []f32;
@group(0) @binding(1) storage read_write dst: []f32;
@workgroup(8) kernel double_value(gid: global_invocation_id) {
    let i = gid.x;
    dst[i] = src[i] * 2.0;
}`

func TestComputeCLI(t *testing.T) {
	dir := t.TempDir()
	standalone := filepath.Join(dir, "double.elio")
	if err := os.WriteFile(standalone, []byte(computeFixture), 0o644); err != nil {
		t.Fatal(err)
	}
	mixed := writeFixture(t, "compute {\n"+computeFixture+"\n}\n"+surfaceV1Source)
	var want string
	for _, file := range []string{standalone, mixed} {
		if err := run([]string{"compute", "check", file}); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err := computeCommand([]string{"emit", "wgsl", "-kernel", "double_value", file}, &out); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "@compute") || (want != "" && out.String() != want) {
			t.Fatalf("%s: output %q", file, out.String())
		}
		want = out.String()
	}
	bad := writeFixture(t, "compute { "+strings.Replace(computeFixture, "dst[i]", "src[i]", 1)+" }")
	for _, args := range [][]string{
		{"check", bad}, {"check", writeFixture(t, surfaceV1Source)},
		{"emit", "metal", bad}, {"emit", "wgsl", "-o", standalone, standalone},
		{"emit", "ts", "--set", "unknown"}, {"emit", "ts", "--set", "deformable", "--backend", "webgl2"},
	} {
		if err := computeCommand(args, &bytes.Buffer{}); err == nil {
			t.Fatalf("compute %v succeeded", args)
		}
	}
}

func TestComputeCLITypeScript(t *testing.T) {
	for _, tc := range []struct{ set, backend, want string }{
		{"ocean", "webgl2", "ocean_spectrum"},
		{"deformable", "webgpu", "inertial_predict"},
	} {
		var out bytes.Buffer
		if err := computeCommand([]string{"emit", "ts", "--set", tc.set, "--global", "Demo", "--backend", tc.backend}, &out); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "window.Demo") || !strings.Contains(out.String(), tc.want) {
			t.Errorf("%s lacks %q", tc.set, tc.want)
		}
	}
}

func TestComputeCLISPIRV(t *testing.T) {
	requireSPIRV(t)
	out := filepath.Join(t.TempDir(), "compute.spv")
	file := writeFixture(t, "compute {\n"+computeFixture+"\n}\n"+surfaceV1Source)
	if err := run([]string{"compute", "spirv", "-o", out, file}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(out)
	if err != nil || !bytes.Contains(got, []byte("double_value\x00")) {
		t.Fatalf("missing double_value in compute SPIR-V: %v", err)
	}
}
