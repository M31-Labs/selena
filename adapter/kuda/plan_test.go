package kuda

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"m31labs.dev/selena/compute/ir"
	"m31labs.dev/selena/pipeline"
	"m31labs.dev/selena/result"
)

func loadProgram(t *testing.T, file string) pipeline.Program {
	t.Helper()
	src, err := os.ReadFile("../../" + file)
	if err != nil {
		t.Fatal(err)
	}
	p, err := pipeline.Compile(src, pipeline.Options{File: file, Material: result.CompileOptions{Targets: []result.Target{result.TargetWGSL}}})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLinkMixed(t *testing.T) {
	p := loadProgram(t, "examples/kuda/pulse.sel")
	b, err := GenerateStdlib(p)
	if err != nil {
		t.Fatal(err)
	}
	plan := b.Plan
	if plan.Schema != Schema || plan.Render == nil || plan.Compute == nil || plan.Layout.Material != "Pulse" {
		t.Fatalf("missing stages: %+v", plan)
	}
	if got := plan.Compute.Kernels; !reflect.DeepEqual(got, []Kernel{{"advance", [3]int{64, 1, 1}}}) {
		t.Fatalf("kernels = %v", got)
	}
	if got := plan.Compute.Groups[0][0]; got.Name != "instances" || got.Kind != "storage" || got.Binding != 0 {
		t.Fatal(got)
	}
	if got := plan.Render.Buffers; !reflect.DeepEqual(got, []Buffer{{"instances", 16, "instance", []Attribute{{0, 0, "float32x4"}}}}) {
		t.Fatal(got)
	}
	if got := plan.Render.Groups[0][0]; got.Name != "uniforms" || got.Kind != "uniform" || got.Binding != 0 {
		t.Fatal(got)
	}
	if _, found := b.Files["commands.kd"]; found || !bytes.Contains(b.Files["pipeline.kd"], []byte("import std.selena")) {
		t.Fatal("builtin shader bundled a duplicate command library")
	}
	portable, err := Generate(p)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(portable.Files["commands.kd"], []byte("pkg selena")) || !bytes.Equal(portable.Files["plan.json"], b.Files["plan.json"]) {
		t.Fatal("standalone package changed the plan")
	}
	dir := filepath.Join(t.TempDir(), "out")
	if err := b.WriteDir(dir); err != nil {
		t.Fatal(err)
	}
	if err := portable.WriteDir(dir); err == nil {
		t.Fatal("overwrote existing output")
	}
	if _, err := os.Stat(filepath.Join(dir, "commands.kd")); !os.IsNotExist(err) {
		t.Fatal("merged stale files")
	}
}

func TestInvalidLink(t *testing.T) {
	if _, err := Link(pipeline.Program{}); err == nil {
		t.Fatal("accepted empty program")
	}
	p := loadProgram(t, "examples/kuda/pulse.sel")
	plan, err := Link(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		typ  ir.Type
		want string
	}{
		{ir.Vec{N: 2, Elem: ir.F32}, "stride"},
		{ir.Vec{N: 3, Elem: ir.F32}, "padding"},
		{ir.Vec{N: 4, Elem: ir.U32}, "u32"},
		{ir.Named{Name: "Cycle"}, "recursive"},
	} {
		m := *p.Compute
		m.Bindings = []ir.Binding{{Name: "instances", Space: ir.Storage, Type: ir.Array{Elem: tc.typ}}}
		m.Structs = []ir.Struct{{Name: "Cycle", Fields: []ir.Field{{Name: "v", Type: ir.Named{Name: "Cycle"}}}}}
		if err := checkSharing(plan, &m); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%v: got %v", tc.typ, err)
		}
	}
	p.Compute.Kernels[0].WorkgroupSize = [3]int{256, 2, 1}
	if _, err := Link(p); err == nil {
		t.Fatal("accepted oversized workgroup")
	}
	p.Compute = nil
	p.Material.Artifacts = nil
	if _, err := Link(p); err == nil {
		t.Fatal("accepted missing shader")
	}
}

func TestSlotsAndStandaloneInputs(t *testing.T) {
	for _, rs := range [][]resource{
		{slot(0, 0, "a", "uniform"), slot(0, 0, "b", "uniform")},
		{slot(0, 0, "a", "uniform"), slot(1, 0, "a", "uniform")},
		{slot(4, 0, "a", "uniform")},
	} {
		if _, err := groups(rs); err == nil {
			t.Fatal("invalid slots accepted", rs)
		}
	}
	g, err := groups([]resource{slot(2, 4, "b", "uniform"), slot(2, 1, "a", "uniform")})
	if err != nil || len(g) != 3 || g[0] == nil || g[2][0].Name != "a" {
		t.Fatalf("group order: %v %v", g, err)
	}
	for _, file := range []string{"artifact/builder/testdata/tinted.sel.json", "compute/parse/testdata/cull.elio"} {
		b, err := GenerateStdlib(loadProgram(t, file))
		if err != nil {
			t.Fatal(err)
		}
		if onlyCompute := strings.HasSuffix(file, ".elio"); onlyCompute != (b.Plan.Render == nil) || onlyCompute != (b.Plan.Compute != nil) {
			t.Fatalf("incorrect stages for %s", file)
		}
	}
}

func TestFragmentTargets(t *testing.T) {
	for _, file := range []string{"fragment-two", "fragment-four", "fragment-depth"} {
		p := loadProgram(t, "testdata/conformance/"+file+".sel")
		b, err := GenerateStdlib(p)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(b.Plan.Render.Outputs, p.Material.Layout.FragmentOutputs) || len(b.Plan.Render.Outputs) < 2 {
			t.Fatalf("lost outputs for %s: %+v", file, b.Plan.Render)
		}
		if p.Material.Layout.WritesDepth && (!b.Plan.Render.DepthTest || !b.Plan.Render.DepthWrite) {
			t.Fatal("missing depth")
		}
		l := p.Material.Layout
		l.FragmentOutputs[0].Location = l.FragmentOutputs[1].Location
		if _, err := renderLayout(l); err == nil {
			t.Fatal("duplicate output location")
		}
		l.FragmentOutputs = nil
		l.WritesDepth = true
		r, err := renderLayout(l)
		if err != nil {
			t.Fatal(err)
		}
		blob, err := json.Marshal(r)
		if err != nil || !bytes.Contains(blob, []byte(`"outputs":[]`)) {
			t.Fatal("depth-only target omitted")
		}
	}
}

func TestScenePackage(t *testing.T) {
	b, err := GenerateStdlib(loadProgram(t, "examples/kuda/scene.sel"))
	if err != nil {
		t.Fatal(err)
	}
	if err := b.AddScene(); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(b.Files["plan.json"])
	if !bytes.Equal(b.Files["scene.digest"], digest[:]) || string(b.Files["render.wgsl"]) != b.Plan.Render.Source ||
		!bytes.Contains(b.Files["scene.mjs"], []byte("createSelenaScene")) || !bytes.Contains(b.Files["scene.kd"], []byte("RenderSource()")) {
		t.Fatal("incomplete Scene3D package")
	}
	b.Plan.Layout.UniformBlock.Size += 16
	if err := b.AddScene(); err == nil {
		t.Fatal("accepted wrong uniform block size")
	}
	bad, err := GenerateStdlib(loadProgram(t, "examples/kuda/pulse.sel"))
	if err != nil {
		t.Fatal(err)
	}
	if err := bad.AddScene(); err == nil {
		t.Fatal("accepted compute in KGPU v2 scene")
	}
}
