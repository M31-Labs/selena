package conformance

import (
	"strings"
	"testing"

	prismvalidate "m31labs.dev/prism/validate"

	"m31labs.dev/selena/compute/emit/glsl"
	"m31labs.dev/selena/compute/emit/metal"
	"m31labs.dev/selena/compute/emit/ts"
	"m31labs.dev/selena/compute/emit/wgsl"
	"m31labs.dev/selena/compute/ir"
	"m31labs.dev/selena/compute/kernelsets"
	"m31labs.dev/selena/compute/sema"
	"m31labs.dev/selena/compute/stdlib"
)

type deformableKernel struct {
	name  string
	build func() (*ir.Module, error)
	metal []string
}

func deformableKernels() []deformableKernel {
	return []deformableKernel{
		{"inertial_predict", stdlib.InertialPredict, []string{"kernel void inertial_predict", "constant InertialPredictParams&"}},
		{"grad_inertial_external", stdlib.GradInertialAndExternal, []string{"kernel void grad_inertial_external", "constant GradInertialParams&"}},
		{"grad_triangle_membrane", stdlib.GradTriangleMembrane, []string{"kernel void grad_triangle_membrane", "constant TriMembraneParams&"}},
		{"grad_hinge_bending_plastic", stdlib.GradHingeBendingPlastic, []string{"kernel void grad_hinge_bending_plastic", "constant HingeBendingParams&", "atan2("}},
		{"grad_tetra_neohookean", stdlib.GradTetraNeoHookean, []string{"kernel void grad_tetra_neohookean", "constant TetNeoHookeanParams&"}},
		{"grad_analytical_contact", stdlib.GradAnalyticalContact, []string{"kernel void grad_analytical_contact", "struct ColliderRecord", "constant AnalyticalContactParams&"}},
		{"spatial_hash_insert", stdlib.SpatialHashInsert, []string{"kernel void spatial_hash_insert", "constant SpatialHashParams&", "atomic_fetch_add_explicit"}},
		{"spatial_hash_cell_range", stdlib.SpatialHashCellRange, []string{"kernel void spatial_hash_cell_range", "constant SpatialHashRangeParams&"}},
		{"grad_mesh_contact", stdlib.GradMeshContact, []string{"kernel void grad_mesh_contact", "constant MeshContactParams&"}},
		{"build_contact_planes", stdlib.BuildContactPlanes, []string{"kernel void build_contact_planes", "constant ContactPlaneParams&"}},
		{"dat_truncate_and_update", stdlib.DATTruncateAndUpdate, []string{"kernel void dat_truncate_and_update", "constant DATParams&"}},
		{"scale_state_reduce", stdlib.ScaleStateReduce, []string{"kernel void scale_state_reduce", "constant ScaleReduceParams&", "threadgroup_barrier"}},
		{"velocity_normal_update", stdlib.VelocityAndNormalUpdate, []string{"kernel void velocity_normal_update", "constant VelNormalParams&"}},
		{"strain_wrinkle", stdlib.StrainWrinkle, []string{"kernel void strain_wrinkle", "constant StrainWrinkleParams&"}},
		{"fit_local_frames", stdlib.FitLocalFrames, []string{"kernel void fit_local_frames", "constant FitLocalFramesParams&"}},
	}
}

// TestDeformableKernelsAllBackends validates every NeDO deformable kernel across
// sema, WGSL (naga + u32 const-multiply overflow check), GLSL 450
// (glslangValidator -> SPIR-V), and Metal MSL structure, confirming ZERO float
// atomics across the entire kernel set.
func TestDeformableKernelsAllBackends(t *testing.T) {
	for _, k := range deformableKernels() {
		t.Run(k.name, func(t *testing.T) {
			mod, err := k.build()
			if err != nil {
				t.Fatal(err)
			}
			if errs := sema.Check(mod); len(errs) > 0 {
				t.Fatalf("sema.Check: %v", errs)
			}

			wsrc, err := wgsl.Emit(mod)
			if err != nil {
				t.Fatalf("wgsl.Emit: %v", err)
			}
			if strings.Contains(wsrc, "atomic<f32>") {
				t.Fatalf("WGSL must not use float atomics:\n%s", wsrc)
			}
			checkNoU32ConstMultiplyOverflow(t, k.name, wsrc)
			prismvalidate.Shader(t, "naga", wsrc, ".wgsl", func(p string) []string { return []string{p} })

			for _, kn := range mod.Kernels {
				one := &ir.Module{Structs: mod.Structs, Consts: mod.Consts, Bindings: mod.Bindings, Kernels: []ir.Kernel{kn}}
				gsrc, err := glsl.Emit(one)
				if err != nil {
					t.Fatalf("glsl.Emit %s: %v", kn.Name, err)
				}
				if strings.Contains(gsrc, "__") {
					t.Errorf("GLSL contains reserved consecutive underscores:\n%s", gsrc)
				}
				prismvalidate.Shader(t, "glslangValidator", gsrc, ".comp", func(p string) []string { return []string{"-V", p, "-S", "comp"} })
			}

			msrc, err := metal.Emit(mod)
			if err != nil {
				t.Fatalf("metal.Emit: %v", err)
			}
			for _, want := range k.metal {
				if !strings.Contains(msrc, want) {
					t.Errorf("metal missing %q\n%s", want, msrc)
				}
			}
		})
	}
}

// TestDeformableKernelSetTSEmit verifies the complete deformable kernel set
// emits a valid WebGPU TypeScript module via emit/ts.
func TestDeformableKernelSetTSEmit(t *testing.T) {
	set, err := kernelsets.Deformable()
	if err != nil {
		t.Fatalf("kernelsets.Deformable: %v", err)
	}
	out, err := ts.Emit(set, ts.Meta{Version: "test", Backend: "webgpu"})
	if err != nil {
		t.Fatalf("ts.Emit: %v", err)
	}
	for _, want := range []string{
		"inertialPredictWGSL",
		"gradTriangleMembraneWGSL",
		"gradHingeBendingPlasticWGSL",
		"gradTetraNeohookeanWGSL",
		"gradAnalyticalContactWGSL",
		"spatialHashInsertWGSL",
		"spatialHashCellRangeWGSL",
		"gradMeshContactWGSL",
		"buildContactPlanesWGSL",
		"datTruncateAndUpdateWGSL",
		"scaleStateReduceWGSL",
		"velocityNormalUpdateWGSL",
		"strainWrinkleWGSL",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("emitted TS module missing %q", want)
		}
	}
}
