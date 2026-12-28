package kuda

import (
	"bytes"
	"encoding/json"
	"os"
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
	plan, err := Link(p)
	if err != nil {
		t.Fatal(err)
	}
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
		b, err := Link(loadProgram(t, file))
		if err != nil {
			t.Fatal(err)
		}
		if onlyCompute := strings.HasSuffix(file, ".elio"); onlyCompute != (b.Render == nil) || onlyCompute != (b.Compute != nil) {
			t.Fatalf("incorrect stages for %s", file)
		}
	}
}

func TestFragmentTargets(t *testing.T) {
	for _, file := range []string{"fragment-two", "fragment-four", "fragment-depth"} {
		p := loadProgram(t, "testdata/conformance/"+file+".sel")
		b, err := Link(p)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(b.Render.Outputs, p.Material.Layout.FragmentOutputs) || len(b.Render.Outputs) < 2 {
			t.Fatalf("lost outputs for %s: %+v", file, b.Render)
		}
		if p.Material.Layout.WritesDepth && (!b.Render.DepthTest || !b.Render.DepthWrite) {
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
