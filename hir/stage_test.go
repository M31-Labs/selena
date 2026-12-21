package hir

import "testing"

func TestStageSpecValidateResources(t *testing.T) {
	spec := StageSpec{
		Name:          "integrate",
		Kind:          KindCompute,
		WorkgroupSize: [3]uint32{8, 4, 1},
		StorageBuffers: []StorageBuffer{{
			Name: "inputData", Group: 0, Binding: 1, Type: Vec4, Access: StorageRead,
		}},
		WorkgroupShared: []WorkgroupShared{{Name: "scratch", Type: Float, Count: 8}},
	}
	if err := spec.Validate(); err != nil {
		t.Fatalf("valid stage rejected: %v", err)
	}

	bad := spec
	bad.WorkgroupSize[1] = 0
	if err := bad.Validate(); err == nil {
		t.Fatal("zero workgroup dimension accepted")
	}
	bad = spec
	bad.StorageBuffers = append(bad.StorageBuffers, StorageBuffer{
		Name: "other", Group: 0, Binding: 1, Type: Float,
	})
	if err := ValidateStageSpec(bad); err == nil {
		t.Fatal("duplicate resource binding accepted")
	}
}

func TestStageSpecValidateMeshLimits(t *testing.T) {
	spec := StageSpec{
		Kind: KindMeshShader, WorkgroupSize: [3]uint32{32, 1, 1},
		MeshOutput: &MeshOutput{Topology: MeshTopologyTriangles, MaxVertices: 64, MaxPrimitives: 32},
	}
	if err := spec.Validate(); err != nil {
		t.Fatalf("valid mesh stage rejected: %v", err)
	}
	spec.MeshOutput.MaxVertices = 0
	if err := spec.Validate(); err == nil {
		t.Fatal("zero mesh vertex limit accepted")
	}
}

func TestStageKindsAreDistinct(t *testing.T) {
	if KindCompute == KindTask || KindCompute == KindMeshShader || KindTask == KindMeshShader {
		t.Fatal("programmable stage kinds must be distinct")
	}
}
