package lower

import (
	"reflect"
	"testing"

	"m31labs.dev/selena/hir"
	"m31labs.dev/selena/ir"
)

func TestLowerStageCompute(t *testing.T) {
	spec := hir.StageSpec{
		Name: "integrate", Kind: hir.KindCompute, WorkgroupSize: [3]uint32{8, 4, 1},
		StorageBuffers: []hir.StorageBuffer{{
			Name: "inputData", Group: 0, Binding: 2, Type: hir.Vec4, Access: hir.StorageRead,
		}},
		WorkgroupShared: []hir.WorkgroupShared{{Name: "scratch", Type: hir.Float, Count: 8}},
		Body: hir.Func{
			Body:   []hir.Stmt{hir.Let{Name: "value", Value: hir.IntLit{Value: 7}}},
			Result: hir.Ref{Name: "value"}, Returns: hir.Int,
		},
	}
	module, err := LowerStage(spec)
	if err != nil {
		t.Fatalf("LowerStage: %v", err)
	}
	if module.Kind != ir.KindCompute || module.Name != spec.Name || module.WorkgroupSize != spec.WorkgroupSize {
		t.Fatalf("stage descriptor not preserved: %#v", module)
	}
	if len(module.StorageBuffers) != 1 || module.StorageBuffers[0].Binding != 2 || module.StorageBuffers[0].Type != ir.Vec4 {
		t.Fatalf("storage buffer not lowered: %#v", module.StorageBuffers)
	}
	if len(module.WorkgroupShared) != 1 || module.WorkgroupShared[0].Count != 8 {
		t.Fatalf("workgroup storage not lowered: %#v", module.WorkgroupShared)
	}
	if len(module.Body.Body) != 1 || module.Body.Body[0].Target != "value" {
		t.Fatalf("body statements not lowered: %#v", module.Body.Body)
	}
	if got, ok := module.Body.Output.(ir.Ref); !ok || got.Name != "value" {
		t.Fatalf("body result not lowered: %#v", module.Body.Output)
	}
}

func TestLowerStageTaskAndMeshDescriptors(t *testing.T) {
	task := hir.StageSpec{
		Name: "produce", Kind: hir.KindTask, WorkgroupSize: [3]uint32{4, 1, 1},
		TaskPayload: &hir.TaskPayload{Fields: []hir.PayloadField{{Name: "count", Type: hir.Uint}}},
	}
	gotTask, err := LowerStage(task)
	if err != nil {
		t.Fatalf("lower task stage: %v", err)
	}
	wantPayload := &ir.TaskPayload{Fields: []ir.PayloadField{{Name: "count", Type: ir.Uint}}}
	if gotTask.Kind != ir.KindTask || !reflect.DeepEqual(gotTask.TaskPayload, wantPayload) {
		t.Fatalf("task payload not lowered: %#v", gotTask)
	}

	mesh := hir.StageSpec{
		Name: "emit", Kind: hir.KindMeshShader, WorkgroupSize: [3]uint32{32, 1, 1},
		MeshOutput: &hir.MeshOutput{Topology: hir.MeshTopologyTriangles, MaxVertices: 64, MaxPrimitives: 32},
	}
	gotMesh, err := LowerStage(mesh)
	if err != nil {
		t.Fatalf("lower mesh stage: %v", err)
	}
	if gotMesh.Kind != ir.KindMeshShader || gotMesh.MeshOutput == nil || gotMesh.MeshOutput.MaxVertices != 64 || gotMesh.MeshOutput.MaxPrimitives != 32 {
		t.Fatalf("mesh limits not lowered: %#v", gotMesh.MeshOutput)
	}
}

func TestLowerStageRejectsInvalidSpec(t *testing.T) {
	_, err := LowerStage(hir.StageSpec{Kind: hir.KindCompute, WorkgroupSize: [3]uint32{1, 0, 1}})
	if err == nil {
		t.Fatal("invalid stage accepted")
	}
}
