package pipeline_test

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"m31labs.dev/selena/compute/run"
	"m31labs.dev/selena/pipeline"
	"m31labs.dev/selena/result"
)

func TestUnifiedProgram(t *testing.T) {
	src, err := os.ReadFile("../examples/kuda/pulse.sel")
	if err != nil {
		t.Fatal(err)
	}
	p, err := pipeline.Compile(src, pipeline.Options{Material: result.CompileOptions{Targets: []result.Target{result.TargetWGSL}, FirstInstanceLocation: 4}})
	if err != nil {
		t.Fatal(err)
	}
	if p.Material == nil || p.Material.Layout.Material != "Pulse" || p.Material.Layout.InstanceAttributes[0].Location != 4 || p.Compute == nil || len(p.Compute.Kernels) != 1 {
		t.Fatalf("incomplete program: %+v", p)
	}
	// Run one padded workgroup on the CPU with the same initial data used
	// by the GPU test. The 63 excess invocations must leave the buffer alone.
	instances := []any{[]float64{0, 1, 0, 1}}
	mem := run.Memory{Vars: map[string]any{"instances": instances}}
	for _, want := range [][]float64{{1, 0, 0, 1}, {0, 0, 1, 1}, {0, 1, 0, 1}} {
		if err := run.Run(p.Compute, "advance", 64, &mem); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(instances[0], want) {
			t.Fatalf("got %v want %v", instances[0], want)
		}
	}
	material, kernels, err := pipeline.Split(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, src := range [][]byte{kernels, []byte("compute { @workgroup(8) kernel test(id: global_invocation_id) {} }")} {
		file := "test.elio"
		if strings.HasPrefix(string(src), "compute") {
			file = "test.sel"
		}
		only, err := pipeline.Compile(src, pipeline.Options{File: file})
		if err != nil || only.Compute == nil || only.Material != nil {
			t.Fatalf("%s: %+v %v", file, only, err)
		}
		if _, err := pipeline.Compile(src, pipeline.Options{File: file, Material: result.CompileOptions{Material: "Pulse"}}); err == nil {
			t.Fatal("accepted material option for compute input")
		}
	}
	if _, err := pipeline.Compile(append(material, []byte("\ncompute {}")...), pipeline.Options{}); err == nil {
		t.Fatal("ignored empty kernel module")
	}
}

func TestSavedMaterial(t *testing.T) {
	file := "../artifact/builder/testdata/tinted.sel.json"
	src, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	opts := pipeline.Options{File: file, Material: result.CompileOptions{Targets: []result.Target{result.TargetWGSL}}}
	p, err := pipeline.Compile(src, opts)
	if err != nil {
		t.Fatal(err)
	}
	if p.Material == nil || p.Material.Layout.Material != "Tinted" || len(p.Material.Artifacts) != 1 || p.Material.Artifacts[0].Target != result.TargetWGSL || p.Compute != nil {
		t.Fatalf("unexpected result: %+v", p)
	}
	opts.Material.Optimize = true
	if _, err := pipeline.Compile(src, opts); err == nil {
		t.Fatal("reconfigured a saved shader")
	}
}
