package metal

import (
	"strings"
	"testing"

	"m31labs.dev/selena/ir"
	"m31labs.dev/selena/mslcheck"
)

func TestEmitStageMetal(t *testing.T) {
	tests := []struct {
		name  string
		stage ir.StageModule
		want  []string
	}{
		{
			name: "compute",
			stage: ir.StageModule{
				Name: "integrate", Kind: ir.KindCompute, WorkgroupSize: [3]uint32{8, 4, 1},
				StorageBuffers:  []ir.StorageBuffer{{Name: "state", Group: 0, Binding: 2, Type: ir.Vec4, Access: ir.StorageRead}},
				WorkgroupShared: []ir.WorkgroupShared{{Name: "scratch", Type: ir.Float, Count: 8}},
			},
			want: []string{"kernel void integrate(device const float4* state [[buffer(2)]])", "threadgroup float scratch[8];"},
		},
		{
			name: "task",
			stage: ir.StageModule{
				Name: "emitTasks", Kind: ir.KindTask, WorkgroupSize: [3]uint32{32, 1, 1},
				TaskPayload: &ir.TaskPayload{Fields: []ir.PayloadField{{Name: "count", Type: ir.Uint}}},
			},
			want: []string{"struct SelenaTaskPayload {", "uint count;", "[[object]] void emitTasks(SelenaTaskPayload& payload [[object_data]])", "[[max_total_threads_per_threadgroup(32)]]"},
		},
		{
			name: "mesh",
			stage: ir.StageModule{
				Name: "drawMesh", Kind: ir.KindMeshShader, WorkgroupSize: [3]uint32{32, 1, 1},
				TaskPayload: &ir.TaskPayload{Type: ir.Uint},
				MeshOutput:  &ir.MeshOutput{Topology: ir.MeshTopologyTriangles, MaxVertices: 64, MaxPrimitives: 32},
			},
			want: []string{"struct SelenaMeshVertex", "mesh<SelenaMeshVertex, SelenaMeshPrimitive, topology::triangle> output [[mesh]]", "const SelenaTaskPayload& payload [[object_data]]", "[[max_vertex_count(64)]]", "[[max_primitive_count(32)]]", "[[topology(\"triangle\")]]"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			source, err := EmitStage(tt.stage)
			if err != nil {
				t.Fatalf("EmitStage: %v", err)
			}
			for _, want := range tt.want {
				if !strings.Contains(source, want) {
					t.Errorf("MSL missing %q:\n%s", want, source)
				}
			}
			result, err := mslcheck.Compile(source)
			if err != nil {
				t.Fatalf("mslcheck rejected emitted MSL: %v\n%s", err, source)
			}
			if result.Skipped {
				t.Log("MSL compilation skipped: Apple Metal toolchain is unavailable")
			}
		})
	}
}

func TestEmitStageRejectsReturnValue(t *testing.T) {
	stage := ir.StageModule{Kind: ir.KindCompute, WorkgroupSize: [3]uint32{1, 1, 1}}
	stage.Body.Output = ir.Lit{Value: 1}
	if _, err := EmitStage(stage); err == nil || !strings.Contains(err.Error(), "cannot return") {
		t.Fatalf("expected unsupported-return error, got %v", err)
	}
}
