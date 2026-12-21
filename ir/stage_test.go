package ir

import "testing"

func TestStageModuleValidateResources(t *testing.T) {
	module := StageModule{
		Name: "integrate", Kind: KindCompute, WorkgroupSize: [3]uint32{8, 4, 1},
		StorageBuffers: []StorageBuffer{{
			Name: "inputData", Group: 0, Binding: 1, Type: Vec4, Access: StorageRead,
		}},
		WorkgroupShared: []WorkgroupShared{{Name: "scratch", Type: Float, Count: 8}},
	}
	if err := module.Validate(); err != nil {
		t.Fatalf("valid stage rejected: %v", err)
	}

	bad := module
	bad.WorkgroupSize[2] = 0
	if err := bad.Validate(); err == nil {
		t.Fatal("zero workgroup dimension accepted")
	}
	bad = module
	bad.StorageBuffers = append(bad.StorageBuffers, StorageBuffer{
		Name: "other", Group: 0, Binding: 1, Type: Float,
	})
	if err := ValidateStageModule(bad); err == nil {
		t.Fatal("duplicate resource binding accepted")
	}
}

func TestStageModuleValidateMeshOutput(t *testing.T) {
	module := StageModule{
		Kind: KindMeshShader, WorkgroupSize: [3]uint32{32, 1, 1},
		MeshOutput: &MeshOutput{Topology: MeshTopologyTriangles, MaxVertices: 64, MaxPrimitives: 32},
	}
	if err := module.Validate(); err != nil {
		t.Fatalf("valid mesh stage rejected: %v", err)
	}
	module.MeshOutput.MaxPrimitives = 0
	if err := module.Validate(); err == nil {
		t.Fatal("zero mesh primitive limit accepted")
	}
}
