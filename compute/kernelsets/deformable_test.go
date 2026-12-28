package kernelsets

import (
	"math"
	"strings"
	"testing"
)

func TestDeformableGraphAndBundle(t *testing.T) {
	g, err := NewDeformableGraph(DefaultDeformableGraphConfig())
	if err != nil {
		t.Fatalf("NewDeformableGraph: %v", err)
	}
	if len(g.Bundle.Kernels) != 15 {
		t.Fatalf("expected 15 compiled kernels, got %d", len(g.Bundle.Kernels))
	}
	for _, ck := range g.Bundle.Kernels {
		if ck.WGSL == "" || ck.GLSL == "" || ck.Metal == "" {
			t.Errorf("kernel %s missing emitted shader source", ck.Name)
		}
		if !strings.Contains(ck.WGSL, "fn "+ck.Entry) {
			t.Errorf("kernel %s WGSL missing entry %q", ck.Name, ck.Entry)
		}
		if !strings.Contains(ck.GLSL, "#version 450") {
			t.Errorf("kernel %s GLSL missing #version 450", ck.Name)
		}
		if !strings.Contains(ck.Metal, "kernel void "+ck.Entry) {
			t.Errorf("kernel %s Metal missing entry %q", ck.Name, ck.Entry)
		}
	}

	// Verify graph contains the full NeDO lifecycle including external Eos step
	// and optical strain/wrinkle micro-AO pass.
	var sawPredict, sawBroadphase, sawEos, sawDAT, sawUpdate, sawStrain bool
	for _, p := range g.Passes {
		switch p.Name {
		case "inertial_predict":
			sawPredict = true
		case "spatial_hash_cell_range":
			sawBroadphase = true
		case "eos_nedo_infer":
			sawEos = p.External && p.Iterative
		case "dat_truncate_and_update":
			sawDAT = p.Iterative
		case "velocity_normal_update":
			sawUpdate = true
		case "strain_wrinkle":
			sawStrain = true
		}
		if !p.External {
			if _, ok := g.Bundle.ByName[p.Kernel]; !ok {
				t.Errorf("pass %q references unknown kernel %q", p.Name, p.Kernel)
			}
		}
	}
	if !sawPredict || !sawBroadphase || !sawEos || !sawDAT || !sawUpdate || !sawStrain {
		t.Fatalf("incomplete pass graph: predict=%v broadphase=%v eos=%v dat=%v update=%v strain=%v",
			sawPredict, sawBroadphase, sawEos, sawDAT, sawUpdate, sawStrain)
	}

	cfgLF := DefaultDeformableGraphConfig()
	cfgLF.EnableLocalFrames = true
	gLF, err := NewDeformableGraph(cfgLF)
	if err != nil {
		t.Fatalf("NewDeformableGraph(EnableLocalFrames): %v", err)
	}
	var fitIdx, eosIdx = -1, -1
	for idx, p := range gLF.Passes {
		if p.Name == "fit_local_frames" {
			fitIdx = idx
		}
		if p.Name == "eos_nedo_infer" {
			eosIdx = idx
		}
	}
	if fitIdx < 0 || eosIdx < 0 || fitIdx >= eosIdx {
		t.Fatalf("expected fit_local_frames before eos_nedo_infer, got fitIdx=%d eosIdx=%d", fitIdx, eosIdx)
	}
}

func TestBuildTriangleAndHingeCSR(t *testing.T) {
	// Two triangles forming a unit square on XY plane sharing diagonal (0, 2):
	// v0=(0,0,0), v1=(1,0,0), v2=(1,1,0), v3=(0,1,0)
	// T0=(0,1,2), T1=(0,2,3) — both CCW with normal +Z.
	pos := []float32{
		0, 0, 0,
		1, 0, 0,
		1, 1, 0,
		0, 1, 0,
	}
	tris := []uint32{0, 1, 2, 0, 2, 3}

	tcsr, err := BuildTriangleCSR(4, pos, tris)
	if err != nil {
		t.Fatalf("BuildTriangleCSR: %v", err)
	}
	if tcsr.TriCount != 2 || len(tcsr.RowPtr) != 5 || len(tcsr.IncIdx) != 6 {
		t.Fatalf("unexpected tri CSR sizes: %+v", tcsr)
	}
	// v0 and v2 each touch 2 triangles; v1 and v3 each touch 1 triangle.
	wantDeg := []uint32{2, 1, 2, 1}
	for i, w := range wantDeg {
		got := tcsr.RowPtr[i+1] - tcsr.RowPtr[i]
		if got != w {
			t.Errorf("vertex %d degree = %d, want %d", i, got, w)
		}
	}
	for ti := 0; ti < 2; ti++ {
		if math.Abs(float64(tcsr.Area[ti])-0.5) > 1e-6 {
			t.Errorf("tri %d area = %v, want 0.5", ti, tcsr.Area[ti])
		}
	}

	hcsr, err := BuildHingeCSR(4, pos, tris)
	if err != nil {
		t.Fatalf("BuildHingeCSR: %v", err)
	}
	if hcsr.HingeCount != 1 {
		t.Fatalf("expected 1 interior hinge, got %d", hcsr.HingeCount)
	}
	// Shared edge (0,2), flat square => rest dihedral angle == 0.
	if math.Abs(float64(hcsr.State[0])) > 1e-6 {
		t.Errorf("flat hinge rest angle = %v, want 0", hcsr.State[0])
	}
	if hcsr.Weight[0] <= 0 {
		t.Errorf("hinge weight = %v, want > 0", hcsr.Weight[0])
	}

	ncsr, err := BuildNeighborCSR(4, tris)
	if err != nil {
		t.Fatalf("BuildNeighborCSR: %v", err)
	}
	wantNbrDeg := []uint32{3, 2, 3, 2}
	for i, w := range wantNbrDeg {
		got := ncsr.RowPtr[i+1] - ncsr.RowPtr[i]
		if got != w {
			t.Errorf("vertex %d 1-ring degree = %d, want %d", i, got, w)
		}
	}
}

func TestBuildTetraAndContactCSR(t *testing.T) {
	// Unit right tetrahedron: volume = 1/6, Dm = I_3 => DmInv = I_3.
	pos := []float32{
		0, 0, 0,
		1, 0, 0,
		0, 1, 0,
		0, 0, 1,
	}
	tets := []uint32{0, 1, 2, 3}
	csr, err := BuildTetraCSR(4, pos, tets)
	if err != nil {
		t.Fatalf("BuildTetraCSR: %v", err)
	}
	if math.Abs(float64(csr.Vol[0])-1.0/6.0) > 1e-6 {
		t.Fatalf("tet vol = %v, want 1/6", csr.Vol[0])
	}
	wantI := []float32{1, 0, 0, 0, 1, 0, 0, 0, 1}
	for k, w := range wantI {
		if math.Abs(float64(csr.DmInv[k]-w)) > 1e-6 {
			t.Errorf("DmInv[%d] = %v, want %v", k, csr.DmInv[k], w)
		}
	}

	ccsr, err := BuildContactCSR(4, []uint32{0, 1, 2, 3}, []uint32{0})
	if err != nil {
		t.Fatalf("BuildContactCSR: %v", err)
	}
	if ccsr.ContactCount != 1 || ccsr.RowPtr[4] != 4 {
		t.Fatalf("unexpected contact CSR: %+v", ccsr)
	}
}
