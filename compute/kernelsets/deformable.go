package kernelsets

import (
	"errors"
	"fmt"
	"math"
	"sort"

	"m31labs.dev/selena/compute/emit/glsl"
	"m31labs.dev/selena/compute/emit/metal"
	"m31labs.dev/selena/compute/emit/ts"
	"m31labs.dev/selena/compute/emit/wgsl"
	"m31labs.dev/selena/compute/ir"
	"m31labs.dev/selena/compute/sema"
	"m31labs.dev/selena/compute/stdlib"
)

// DeformableKernelSpec describes one kernel in the NeDO deformable kernel set.
type DeformableKernelSpec struct {
	Name  string
	Entry string
	Stage string // "predict", "grad", "broadphase", "dat", "update"
	Build func() (*ir.Module, error)
}

// DeformableKernelSpecs returns the ordered list of all NeDO deformable GPU
// compute kernels.
func DeformableKernelSpecs() []DeformableKernelSpec {
	return []DeformableKernelSpec{
		{Name: "inertial_predict", Entry: "inertial_predict", Stage: "predict", Build: stdlib.InertialPredict},
		{Name: "grad_inertial_external", Entry: "grad_inertial_external", Stage: "grad", Build: stdlib.GradInertialAndExternal},
		{Name: "grad_triangle_membrane", Entry: "grad_triangle_membrane", Stage: "grad", Build: stdlib.GradTriangleMembrane},
		{Name: "grad_hinge_bending_plastic", Entry: "grad_hinge_bending_plastic", Stage: "grad", Build: stdlib.GradHingeBendingPlastic},
		{Name: "grad_tetra_neohookean", Entry: "grad_tetra_neohookean", Stage: "grad", Build: stdlib.GradTetraNeoHookean},
		{Name: "grad_analytical_contact", Entry: "grad_analytical_contact", Stage: "grad", Build: stdlib.GradAnalyticalContact},
		{Name: "spatial_hash_insert", Entry: "spatial_hash_insert", Stage: "broadphase", Build: stdlib.SpatialHashInsert},
		{Name: "spatial_hash_cell_range", Entry: "spatial_hash_cell_range", Stage: "broadphase", Build: stdlib.SpatialHashCellRange},
		{Name: "grad_mesh_contact", Entry: "grad_mesh_contact", Stage: "grad", Build: stdlib.GradMeshContact},
		{Name: "build_contact_planes", Entry: "build_contact_planes", Stage: "dat", Build: stdlib.BuildContactPlanes},
		{Name: "dat_truncate_and_update", Entry: "dat_truncate_and_update", Stage: "dat", Build: stdlib.DATTruncateAndUpdate},
		{Name: "scale_state_reduce", Entry: "scale_state_reduce", Stage: "dat", Build: stdlib.ScaleStateReduce},
		{Name: "velocity_normal_update", Entry: "velocity_normal_update", Stage: "update", Build: stdlib.VelocityAndNormalUpdate},
		{Name: "strain_wrinkle", Entry: "strain_wrinkle", Stage: "update", Build: stdlib.StrainWrinkle},
		{Name: "fit_local_frames", Entry: "fit_local_frames", Stage: "iteration", Build: stdlib.FitLocalFrames},
	}
}

// Deformable returns the NeDO deformable compute kernel set for TypeScript and
// WebGPU host emission (`ts.Emit`).
func Deformable() (ts.KernelSet, error) {
	set := ts.KernelSet{Name: "deformable"}
	for _, spec := range DeformableKernelSpecs() {
		mod, err := spec.Build()
		if err != nil {
			return ts.KernelSet{}, err
		}
		if errs := sema.Check(mod); len(errs) > 0 {
			return ts.KernelSet{}, fmt.Errorf("kernelsets: %s: %w", spec.Name, errors.Join(errs...))
		}
		set.Kernels = append(set.Kernels, ts.Kernel{
			Name:   spec.Name,
			Entry:  spec.Entry,
			Module: mod,
			Gather: false,
		})
	}
	return set, nil
}

// CompiledKernel holds one Elio deformable kernel lowered to all three GPU
// shading languages alongside its parsed IR module.
type CompiledKernel struct {
	Name          string
	Entry         string
	Stage         string
	WorkgroupSize [3]int
	Module        *ir.Module
	WGSL          string
	GLSL          string
	Metal         string
}

// DeformableBundle is the complete multi-backend shader bundle for the NeDO
// deformable compute pipeline (WGSL + GLSL 450 + Metal MSL).
type DeformableBundle struct {
	Kernels []CompiledKernel
	ByName  map[string]CompiledKernel
}

// DeformablePass is one scheduled pass inside a DeformableGraph step.
type DeformablePass struct {
	Name      string
	Kernel    string // kernel name in DeformableBundle, or "eos_nedo_infer" for the external neural step
	Stage     string // "predict", "broadphase", "iteration", "update"
	External  bool   // true for the Eos NeDO neural displacement prediction step
	Iterative bool   // true for passes repeated K_iter times per physics substep
	Dispatch  string // "vertices", "contacts", "entries", "single_workgroup", "external"
}

// DeformableGraphConfig selects which elastic and collision subsystems are
// wired into a DeformableGraph.
type DeformableGraphConfig struct {
	EnableTriangles          bool
	EnableHinges             bool
	EnableTetrahedra         bool
	EnableAnalyticalContacts bool
	EnableMeshContacts       bool
	EnableLocalFrames        bool
	Iterations               int // K_iter NeDO optimization iterations per substep (default 4)
}

// DefaultDeformableGraphConfig enables all Tier 1 and Tier 2 deformable passes.
func DefaultDeformableGraphConfig() DeformableGraphConfig {
	return DeformableGraphConfig{
		EnableTriangles:          true,
		EnableHinges:             true,
		EnableTetrahedra:         true,
		EnableAnalyticalContacts: true,
		EnableMeshContacts:       true,
		Iterations:               4,
	}
}

// DeformableGraph pairs the ordered NeDO pass schedule with the compiled
// WGSL / GLSL 450 / Metal MSL shader bundle.
type DeformableGraph struct {
	Config DeformableGraphConfig
	Passes []DeformablePass
	Bundle DeformableBundle
}

// NewDeformableGraph builds and validates a DeformableGraph, lowering every
// required kernel from one Elio IR source to WGSL, GLSL 450, and Metal MSL.
func NewDeformableGraph(cfg DeformableGraphConfig) (*DeformableGraph, error) {
	if cfg.Iterations <= 0 {
		cfg.Iterations = 4
	}
	bundle, err := EmitDeformableBundle()
	if err != nil {
		return nil, err
	}

	var passes []DeformablePass
	add := func(name, kernel, stage, dispatch string, iterative, external bool) {
		passes = append(passes, DeformablePass{
			Name:      name,
			Kernel:    kernel,
			Stage:     stage,
			Dispatch:  dispatch,
			Iterative: iterative,
			External:  external,
		})
	}

	// 1. Start-of-step adaptive inertial prediction.
	add("inertial_predict", "inertial_predict", "predict", "vertices", false, false)

	// 2. Tier 2 broadphase spatial hash build (anchor refresh).
	if cfg.EnableMeshContacts {
		add("spatial_hash_count", "spatial_hash_insert", "broadphase", "vertices", false, false)
		add("spatial_hash_scatter", "spatial_hash_insert", "broadphase", "vertices", false, false)
		add("spatial_hash_cell_range", "spatial_hash_cell_range", "broadphase", "entries", false, false)
	}

	// 3. Per-iteration NeDO gradient assembly, neural prediction, DAT truncation, and scale update.
	add("grad_inertial_external", "grad_inertial_external", "iteration", "vertices", true, false)
	if cfg.EnableTriangles {
		add("grad_triangle_membrane", "grad_triangle_membrane", "iteration", "vertices", true, false)
	}
	if cfg.EnableHinges {
		add("grad_hinge_bending_plastic", "grad_hinge_bending_plastic", "iteration", "vertices", true, false)
	}
	if cfg.EnableTetrahedra {
		add("grad_tetra_neohookean", "grad_tetra_neohookean", "iteration", "vertices", true, false)
	}
	if cfg.EnableAnalyticalContacts {
		add("grad_analytical_contact", "grad_analytical_contact", "iteration", "vertices", true, false)
	}
	if cfg.EnableMeshContacts {
		add("grad_mesh_contact", "grad_mesh_contact", "iteration", "vertices", true, false)
		add("build_contact_planes", "build_contact_planes", "iteration", "contacts", true, false)
	}
	if cfg.EnableLocalFrames {
		add("fit_local_frames", "fit_local_frames", "iteration", "vertices", true, false)
	}
	add("eos_nedo_infer", "eos_nedo_infer", "iteration", "external", true, true)
	add("dat_truncate_and_update", "dat_truncate_and_update", "iteration", "vertices", true, false)
	add("scale_state_reduce", "scale_state_reduce", "iteration", "single_workgroup", true, false)

	// 4. End-of-step plastic commit, velocity update, RoleVertex smooth normals,
	// and optical strain/wrinkle/crease-AO stream.
	if cfg.EnableHinges {
		add("commit_hinge_plastic", "grad_hinge_bending_plastic", "update", "vertices", false, false)
	}
	add("velocity_normal_update", "velocity_normal_update", "update", "vertices", false, false)
	add("strain_wrinkle", "strain_wrinkle", "update", "vertices", false, false)

	return &DeformableGraph{
		Config: cfg,
		Passes: passes,
		Bundle: bundle,
	}, nil
}

// EmitDeformableBundle compiles all NeDO deformable kernels to WGSL, GLSL 450,
// and Metal MSL, running sema.Check before emission.
func EmitDeformableBundle() (DeformableBundle, error) {
	specs := DeformableKernelSpecs()
	bundle := DeformableBundle{
		Kernels: make([]CompiledKernel, 0, len(specs)),
		ByName:  make(map[string]CompiledKernel, len(specs)),
	}
	for _, spec := range specs {
		mod, err := spec.Build()
		if err != nil {
			return DeformableBundle{}, err
		}
		if errs := sema.Check(mod); len(errs) > 0 {
			return DeformableBundle{}, fmt.Errorf("kernelsets: %s: %w", spec.Name, errors.Join(errs...))
		}
		wsrc, err := wgsl.Emit(mod)
		if err != nil {
			return DeformableBundle{}, fmt.Errorf("kernelsets: %s wgsl: %w", spec.Name, err)
		}
		gsrc, err := glsl.Emit(mod)
		if err != nil {
			return DeformableBundle{}, fmt.Errorf("kernelsets: %s glsl: %w", spec.Name, err)
		}
		msrc, err := metal.Emit(mod)
		if err != nil {
			return DeformableBundle{}, fmt.Errorf("kernelsets: %s metal: %w", spec.Name, err)
		}
		wg := [3]int{64, 1, 1}
		if len(mod.Kernels) > 0 {
			wg = mod.Kernels[0].WorkgroupSize
		}
		ck := CompiledKernel{
			Name:          spec.Name,
			Entry:         spec.Entry,
			Stage:         spec.Stage,
			WorkgroupSize: wg,
			Module:        mod,
			WGSL:          wsrc,
			GLSL:          gsrc,
			Metal:         msrc,
		}
		bundle.Kernels = append(bundle.Kernels, ck)
		bundle.ByName[spec.Name] = ck
	}
	return bundle, nil
}

// --- CPU Reference CSR & Rest-Geometry Builders ---

// TriangleMeshCSR holds static vertex-centric incident triangle CSR tables and
// rest-configuration inverse shape matrices for grad_triangle_membrane and
// velocity_normal_update.
type TriangleMeshCSR struct {
	VertCount int
	TriCount  int
	RowPtr    []uint32  // length VertCount + 1
	IncIdx    []uint32  // length 3 * TriCount
	LocalSlot []uint32  // length 3 * TriCount, values in {0, 1, 2}
	TriV      []uint32  // length 3 * TriCount
	DmInv     []float32 // length 4 * TriCount, row-major [b00, b01, b10, b11]
	Area      []float32 // length TriCount
}

// BuildTriangleCSR builds vertex-centric CSR incidence tables and exact 2D
// local-frame rest inverse matrices DmInv and rest areas from a 3D triangle mesh.
func BuildTriangleCSR(vertCount int, restPos []float32, triV []uint32) (TriangleMeshCSR, error) {
	if len(restPos) < vertCount*3 {
		return TriangleMeshCSR{}, fmt.Errorf("deformable: restPos len %d < %d", len(restPos), vertCount*3)
	}
	if len(triV)%3 != 0 {
		return TriangleMeshCSR{}, fmt.Errorf("deformable: triV len %d not divisible by 3", len(triV))
	}
	triCount := len(triV) / 3
	out := TriangleMeshCSR{
		VertCount: vertCount,
		TriCount:  triCount,
		RowPtr:    make([]uint32, vertCount+1),
		IncIdx:    make([]uint32, triCount*3),
		LocalSlot: make([]uint32, triCount*3),
		TriV:      append([]uint32(nil), triV...),
		DmInv:     make([]float32, triCount*4),
		Area:      make([]float32, triCount),
	}

	counts := make([]uint32, vertCount)
	for t := 0; t < triCount; t++ {
		for s := 0; s < 3; s++ {
			v := int(triV[t*3+s])
			if v < 0 || v >= vertCount {
				return TriangleMeshCSR{}, fmt.Errorf("deformable: triangle %d vertex %d out of range [0,%d)", t, v, vertCount)
			}
			counts[v]++
		}
	}
	for i := 0; i < vertCount; i++ {
		out.RowPtr[i+1] = out.RowPtr[i] + counts[i]
	}
	cursor := make([]uint32, vertCount)
	copy(cursor, out.RowPtr[:vertCount])
	for t := 0; t < triCount; t++ {
		for s := 0; s < 3; s++ {
			v := triV[t*3+s]
			dst := cursor[v]
			cursor[v]++
			out.IncIdx[dst] = uint32(t)
			out.LocalSlot[dst] = uint32(s)
		}
		x0 := vec3At(restPos, int(triV[t*3]))
		x1 := vec3At(restPos, int(triV[t*3+1]))
		x2 := vec3At(restPos, int(triV[t*3+2]))
		e1 := v3Sub(x1, x0)
		e2 := v3Sub(x2, x0)
		l1 := v3Len(e1)
		cr := v3Cross(e1, e2)
		crLen := v3Len(cr)
		if l1 <= 1e-12 || crLen <= 1e-12 {
			continue
		}
		ux := v3Scale(e1, 1.0/l1)
		n0 := v3Scale(cr, 1.0/crLen)
		uy := v3Cross(n0, ux)
		// Dm = [[l1, e2.ux], [0, e2.uy]], det = l1 * (e2.uy) = crLen.
		m00 := l1
		m01 := v3Dot(e2, ux)
		m11 := v3Dot(e2, uy)
		det := m00 * m11
		if math.Abs(det) <= 1e-12 {
			continue
		}
		invDet := 1.0 / det
		out.DmInv[t*4+0] = float32(m11 * invDet)
		out.DmInv[t*4+1] = float32(-m01 * invDet)
		out.DmInv[t*4+2] = 0
		out.DmInv[t*4+3] = float32(m00 * invDet)
		out.Area[t] = float32(0.5 * crLen)
	}
	return out, nil
}

// HingeMeshCSR holds extracted interior hinges, vertex-centric CSR incidence
// tables, Discrete Shells weights, and initial rest/plastic dihedral angles for
// grad_hinge_bending_plastic.
type HingeMeshCSR struct {
	VertCount  int
	HingeCount int
	RowPtr     []uint32  // length VertCount + 1
	IncIdx     []uint32  // length 4 * HingeCount
	LocalSlot  []uint32  // length 4 * HingeCount, values in {0, 1, 2, 3}
	HingeV     []uint32  // length 4 * HingeCount ([v0, v1, v2, v3])
	Weight     []float32 // length HingeCount (Discrete Shells 3*|e|^2 / (A1 + A2))
	State      []float32 // length 4 * HingeCount ([p0, 0, p0, 0])
}

// BuildHingeCSR extracts all interior edge hinges from an oriented triangle
// mesh and constructs vertex-centric CSR tables, geometric bending weights,
// and initial rest dihedral angles.
func BuildHingeCSR(vertCount int, restPos []float32, triV []uint32) (HingeMeshCSR, error) {
	if len(restPos) < vertCount*3 {
		return HingeMeshCSR{}, fmt.Errorf("deformable: restPos len %d < %d", len(restPos), vertCount*3)
	}
	if len(triV)%3 != 0 {
		return HingeMeshCSR{}, fmt.Errorf("deformable: triV len %d not divisible by 3", len(triV))
	}
	type dirEdge struct{ a, b uint32 }
	type wing struct {
		opp  uint32
		area float64
	}
	halfEdges := make(map[dirEdge]wing, len(triV))
	triCount := len(triV) / 3
	for t := 0; t < triCount; t++ {
		v0, v1, v2 := triV[t*3], triV[t*3+1], triV[t*3+2]
		if int(v0) >= vertCount || int(v1) >= vertCount || int(v2) >= vertCount {
			return HingeMeshCSR{}, fmt.Errorf("deformable: triangle %d vertex out of range [0,%d)", t, vertCount)
		}
		x0, x1, x2 := vec3At(restPos, int(v0)), vec3At(restPos, int(v1)), vec3At(restPos, int(v2))
		area := 0.5 * v3Len(v3Cross(v3Sub(x1, x0), v3Sub(x2, x0)))
		halfEdges[dirEdge{v0, v1}] = wing{opp: v2, area: area}
		halfEdges[dirEdge{v1, v2}] = wing{opp: v0, area: area}
		halfEdges[dirEdge{v2, v0}] = wing{opp: v1, area: area}
	}

	type hingeRec struct {
		v      [4]uint32
		weight float32
		angle  float32
	}
	var hinges []hingeRec
	for e, w1 := range halfEdges {
		if e.a >= e.b {
			continue
		}
		w2, ok := halfEdges[dirEdge{e.b, e.a}]
		if !ok {
			continue
		}
		x0 := vec3At(restPos, int(e.a))
		x1 := vec3At(restPos, int(e.b))
		x2 := vec3At(restPos, int(w1.opp))
		x3 := vec3At(restPos, int(w2.opp))
		edge := v3Sub(x1, x0)
		eLen2 := v3Dot(edge, edge)
		weight := 1.0
		if w1.area+w2.area > 1e-12 {
			weight = 3.0 * eLen2 / (w1.area + w2.area)
		}
		theta := dihedralAngle(x0, x1, x2, x3)
		hinges = append(hinges, hingeRec{
			v:      [4]uint32{e.a, e.b, w1.opp, w2.opp},
			weight: float32(weight),
			angle:  float32(theta),
		})
	}
	// Deterministic hinge ordering by (v0, v1, v2, v3).
	sort.Slice(hinges, func(i, j int) bool {
		for k := 0; k < 4; k++ {
			if hinges[i].v[k] != hinges[j].v[k] {
				return hinges[i].v[k] < hinges[j].v[k]
			}
		}
		return false
	})

	hCount := len(hinges)
	out := HingeMeshCSR{
		VertCount:  vertCount,
		HingeCount: hCount,
		RowPtr:     make([]uint32, vertCount+1),
		IncIdx:     make([]uint32, hCount*4),
		LocalSlot:  make([]uint32, hCount*4),
		HingeV:     make([]uint32, hCount*4),
		Weight:     make([]float32, hCount),
		State:      make([]float32, hCount*4),
	}
	counts := make([]uint32, vertCount)
	for h, hr := range hinges {
		out.Weight[h] = hr.weight
		out.State[h*4+0] = hr.angle
		out.State[h*4+2] = hr.angle
		for s := 0; s < 4; s++ {
			out.HingeV[h*4+s] = hr.v[s]
			counts[hr.v[s]]++
		}
	}
	for i := 0; i < vertCount; i++ {
		out.RowPtr[i+1] = out.RowPtr[i] + counts[i]
	}
	cursor := make([]uint32, vertCount)
	copy(cursor, out.RowPtr[:vertCount])
	for h, hr := range hinges {
		for s := 0; s < 4; s++ {
			v := hr.v[s]
			dst := cursor[v]
			cursor[v]++
			out.IncIdx[dst] = uint32(h)
			out.LocalSlot[dst] = uint32(s)
		}
	}
	return out, nil
}

// TetraMeshCSR holds static vertex-centric incident tetrahedron CSR tables,
// 3x3 rest inverse shape matrices DmInv, and rest volumes V0 for
// grad_tetra_neohookean.
type TetraMeshCSR struct {
	VertCount int
	TetCount  int
	RowPtr    []uint32  // length VertCount + 1
	IncIdx    []uint32  // length 4 * TetCount
	LocalSlot []uint32  // length 4 * TetCount, values in {0, 1, 2, 3}
	TetV      []uint32  // length 4 * TetCount
	DmInv     []float32 // length 9 * TetCount, row-major 3x3
	Vol       []float32 // length TetCount
}

// BuildTetraCSR builds vertex-centric CSR incidence tables, exact 3x3 DmInv,
// and rest volumes from a 3D tetrahedral mesh.
func BuildTetraCSR(vertCount int, restPos []float32, tetV []uint32) (TetraMeshCSR, error) {
	if len(restPos) < vertCount*3 {
		return TetraMeshCSR{}, fmt.Errorf("deformable: restPos len %d < %d", len(restPos), vertCount*3)
	}
	if len(tetV)%4 != 0 {
		return TetraMeshCSR{}, fmt.Errorf("deformable: tetV len %d not divisible by 4", len(tetV))
	}
	tetCount := len(tetV) / 4
	out := TetraMeshCSR{
		VertCount: vertCount,
		TetCount:  tetCount,
		RowPtr:    make([]uint32, vertCount+1),
		IncIdx:    make([]uint32, tetCount*4),
		LocalSlot: make([]uint32, tetCount*4),
		TetV:      append([]uint32(nil), tetV...),
		DmInv:     make([]float32, tetCount*9),
		Vol:       make([]float32, tetCount),
	}

	counts := make([]uint32, vertCount)
	for t := 0; t < tetCount; t++ {
		for s := 0; s < 4; s++ {
			v := int(tetV[t*4+s])
			if v < 0 || v >= vertCount {
				return TetraMeshCSR{}, fmt.Errorf("deformable: tet %d vertex %d out of range [0,%d)", t, v, vertCount)
			}
			counts[v]++
		}
	}
	for i := 0; i < vertCount; i++ {
		out.RowPtr[i+1] = out.RowPtr[i] + counts[i]
	}
	cursor := make([]uint32, vertCount)
	copy(cursor, out.RowPtr[:vertCount])
	for t := 0; t < tetCount; t++ {
		for s := 0; s < 4; s++ {
			v := tetV[t*4+s]
			dst := cursor[v]
			cursor[v]++
			out.IncIdx[dst] = uint32(t)
			out.LocalSlot[dst] = uint32(s)
		}
		x0 := vec3At(restPos, int(tetV[t*4+0]))
		x1 := vec3At(restPos, int(tetV[t*4+1]))
		x2 := vec3At(restPos, int(tetV[t*4+2]))
		x3 := vec3At(restPos, int(tetV[t*4+3]))
		c0 := v3Sub(x1, x0)
		c1 := v3Sub(x2, x0)
		c2 := v3Sub(x3, x0)
		// Columns of Dm are [c0, c1, c2]; invert via cross-product rows of adj(Dm).
		r0 := v3Cross(c1, c2)
		r1 := v3Cross(c2, c0)
		r2 := v3Cross(c0, c1)
		det := v3Dot(c0, r0)
		if math.Abs(det) <= 1e-12 {
			continue
		}
		invDet := 1.0 / det
		b := t * 9
		out.DmInv[b+0] = float32(r0[0] * invDet)
		out.DmInv[b+1] = float32(r0[1] * invDet)
		out.DmInv[b+2] = float32(r0[2] * invDet)
		out.DmInv[b+3] = float32(r1[0] * invDet)
		out.DmInv[b+4] = float32(r1[1] * invDet)
		out.DmInv[b+5] = float32(r1[2] * invDet)
		out.DmInv[b+6] = float32(r2[0] * invDet)
		out.DmInv[b+7] = float32(r2[1] * invDet)
		out.DmInv[b+8] = float32(r2[2] * invDet)
		out.Vol[t] = float32(math.Abs(det) / 6.0)
	}
	return out, nil
}

// ContactCSR holds vertex-centric CSR incidence tables for active VT/EE
// contact pairs consumed by grad_mesh_contact.
type ContactCSR struct {
	VertCount    int
	ContactCount int
	RowPtr       []uint32 // length VertCount + 1
	IncIdx       []uint32 // length 4 * ContactCount
	LocalSlot    []uint32 // length 4 * ContactCount, values in {0, 1, 2, 3}
	ContactV     []uint32 // length 4 * ContactCount
	ContactKind  []uint32 // length ContactCount (0=VT, 1=EE)
}

// BuildContactCSR builds vertex-centric CSR tables from active VT/EE contact
// 4-tuples so grad_mesh_contact runs with zero float atomics.
func BuildContactCSR(vertCount int, contactV []uint32, contactKind []uint32) (ContactCSR, error) {
	if len(contactV)%4 != 0 {
		return ContactCSR{}, fmt.Errorf("deformable: contactV len %d not divisible by 4", len(contactV))
	}
	cCount := len(contactV) / 4
	if len(contactKind) != cCount {
		return ContactCSR{}, fmt.Errorf("deformable: contactKind len %d != contactCount %d", len(contactKind), cCount)
	}
	out := ContactCSR{
		VertCount:    vertCount,
		ContactCount: cCount,
		RowPtr:       make([]uint32, vertCount+1),
		IncIdx:       make([]uint32, cCount*4),
		LocalSlot:    make([]uint32, cCount*4),
		ContactV:     append([]uint32(nil), contactV...),
		ContactKind:  append([]uint32(nil), contactKind...),
	}
	counts := make([]uint32, vertCount)
	for c := 0; c < cCount; c++ {
		for s := 0; s < 4; s++ {
			v := int(contactV[c*4+s])
			if v < 0 || v >= vertCount {
				return ContactCSR{}, fmt.Errorf("deformable: contact %d vertex %d out of range [0,%d)", c, v, vertCount)
			}
			counts[v]++
		}
	}
	for i := 0; i < vertCount; i++ {
		out.RowPtr[i+1] = out.RowPtr[i] + counts[i]
	}
	cursor := make([]uint32, vertCount)
	copy(cursor, out.RowPtr[:vertCount])
	for c := 0; c < cCount; c++ {
		for s := 0; s < 4; s++ {
			v := contactV[c*4+s]
			dst := cursor[v]
			cursor[v]++
			out.IncIdx[dst] = uint32(c)
			out.LocalSlot[dst] = uint32(s)
		}
	}
	return out, nil
}

// VertexNeighborCSR holds static deduplicated 1-ring vertex adjacency CSR
// tables consumed by strain_wrinkle for concave crease micro-AO.
type VertexNeighborCSR struct {
	VertCount int
	RowPtr    []uint32 // length VertCount + 1
	ColIdx    []uint32 // sorted unique 1-ring neighbor indices per vertex
}

// BuildNeighborCSR builds deterministic sorted 1-ring neighbor CSR tables from
// a triangle mesh's index buffer.
func BuildNeighborCSR(vertCount int, triV []uint32) (VertexNeighborCSR, error) {
	if len(triV)%3 != 0 {
		return VertexNeighborCSR{}, fmt.Errorf("deformable: triV len %d not divisible by 3", len(triV))
	}
	adj := make([]map[uint32]struct{}, vertCount)
	triCount := len(triV) / 3
	for t := 0; t < triCount; t++ {
		v0, v1, v2 := triV[t*3], triV[t*3+1], triV[t*3+2]
		for _, v := range [3]uint32{v0, v1, v2} {
			if int(v) >= vertCount {
				return VertexNeighborCSR{}, fmt.Errorf("deformable: triangle %d vertex %d out of range [0,%d)", t, v, vertCount)
			}
		}
		edges := [3][2]uint32{{v0, v1}, {v1, v2}, {v2, v0}}
		for _, e := range edges {
			if e[0] == e[1] {
				continue
			}
			if adj[e[0]] == nil {
				adj[e[0]] = make(map[uint32]struct{}, 6)
			}
			if adj[e[1]] == nil {
				adj[e[1]] = make(map[uint32]struct{}, 6)
			}
			adj[e[0]][e[1]] = struct{}{}
			adj[e[1]][e[0]] = struct{}{}
		}
	}
	out := VertexNeighborCSR{
		VertCount: vertCount,
		RowPtr:    make([]uint32, vertCount+1),
	}
	for i := 0; i < vertCount; i++ {
		nbrs := make([]uint32, 0, len(adj[i]))
		for j := range adj[i] {
			nbrs = append(nbrs, j)
		}
		sort.Slice(nbrs, func(a, b int) bool { return nbrs[a] < nbrs[b] })
		out.ColIdx = append(out.ColIdx, nbrs...)
		out.RowPtr[i+1] = uint32(len(out.ColIdx))
	}
	return out, nil
}

func vec3At(buf []float32, i int) [3]float64 {
	return [3]float64{float64(buf[i*3]), float64(buf[i*3+1]), float64(buf[i*3+2])}
}

func v3Sub(a, b [3]float64) [3]float64 { return [3]float64{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
func v3Dot(a, b [3]float64) float64    { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
func v3Len(a [3]float64) float64       { return math.Sqrt(v3Dot(a, a)) }
func v3Scale(a [3]float64, s float64) [3]float64 {
	return [3]float64{a[0] * s, a[1] * s, a[2] * s}
}
func v3Cross(a, b [3]float64) [3]float64 {
	return [3]float64{
		a[1]*b[2] - a[2]*b[1],
		a[2]*b[0] - a[0]*b[2],
		a[0]*b[1] - a[1]*b[0],
	}
}

func dihedralAngle(x0, x1, x2, x3 [3]float64) float64 {
	e := v3Sub(x1, x0)
	eLen := v3Len(e)
	n1 := v3Cross(e, v3Sub(x2, x0))
	n2 := v3Cross(v3Sub(x3, x0), e)
	n1Len, n2Len := v3Len(n1), v3Len(n2)
	if eLen <= 1e-12 || n1Len <= 1e-12 || n2Len <= 1e-12 {
		return 0
	}
	eHat := v3Scale(e, 1.0/eLen)
	n1Hat := v3Scale(n1, 1.0/n1Len)
	n2Hat := v3Scale(n2, 1.0/n2Len)
	c := math.Max(-1.0, math.Min(1.0, v3Dot(n1Hat, n2Hat)))
	s := v3Dot(v3Cross(n1Hat, n2Hat), eHat)
	return math.Atan2(s, c)
}
