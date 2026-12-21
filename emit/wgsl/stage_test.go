package wgsl

import (
	"strings"
	"testing"

	"m31labs.dev/selena/ir"
	"m31labs.dev/selena/wgslcheck"
)

func TestEmitStageComputeWGSL(t *testing.T) {
	stage := ir.StageModule{
		Name:          "integrate",
		Kind:          ir.KindCompute,
		WorkgroupSize: [3]uint32{8, 4, 1},
		StorageBuffers: []ir.StorageBuffer{
			{Name: "inputData", Group: 0, Binding: 1, Type: ir.Vec4, Access: ir.StorageRead},
			{Name: "outputData", Group: 2, Binding: 3, Type: ir.Float, Access: ir.StorageReadWrite},
		},
		WorkgroupShared: []ir.WorkgroupShared{{Name: "scratch", Type: ir.Float, Count: 8}},
	}
	source, err := EmitStage(stage)
	if err != nil {
		t.Fatalf("EmitStage: %v", err)
	}
	for _, want := range []string{
		"@group(0) @binding(1) var<storage, read> inputData : array<vec4<f32>>;",
		"@group(2) @binding(3) var<storage, read_write> outputData : array<f32>;",
		"var<workgroup> scratch : array<f32, 8>;",
		"@compute @workgroup_size(8, 4, 1)\nfn integrate()",
	} {
		if !strings.Contains(source, want) {
			t.Errorf("WGSL missing %q:\n%s", want, source)
		}
	}
	if result := wgslcheck.Validate(source); !result.OK() {
		t.Fatalf("wgslcheck rejected emitted WGSL: %v\n%s", result.Err(), source)
	}
}

func TestEmitStageRejectsNonComputeWGSL(t *testing.T) {
	stage := ir.StageModule{Kind: ir.KindTask, WorkgroupSize: [3]uint32{1, 1, 1}}
	if _, err := EmitStage(stage); err == nil || !strings.Contains(err.Error(), "does not support task") {
		t.Fatalf("expected explicit unsupported-stage error, got %v", err)
	}
}
