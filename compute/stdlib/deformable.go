package stdlib

import (
	_ "embed"
	"fmt"

	"m31labs.dev/selena/compute/ir"
	"m31labs.dev/selena/compute/parse"
)

// InertialPredictSource is the .elio source of inertial_predict: VBD adaptive
// gravity inertial prediction Y = X^t + h V^t + adaptive(h^2 a_g).
//
//go:embed deformable/inertial_predict.elio
var InertialPredictSource string

// GradInertialAndExternalSource is the .elio source of grad_inertial_external:
// initial gradient pass combining inertial energy, target spring tethers, and
// aerodynamic wind/drag forces.
//
//go:embed deformable/grad_inertial_external.elio
var GradInertialAndExternalSource string

// GradTriangleMembraneSource is the .elio source of grad_triangle_membrane:
// vertex-centric CSR Stable Neo-Hookean triangle membrane gradient (zero float
// atomics).
//
//go:embed deformable/grad_triangle_membrane.elio
var GradTriangleMembraneSource string

// GradHingeBendingPlasticSource is the .elio source of grad_hinge_bending_plastic:
// vertex-centric CSR dihedral hinge bending with elastoplastic return mapping
// (NeDO Eq. 16, zero float atomics).
//
//go:embed deformable/grad_hinge_bending_plastic.elio
var GradHingeBendingPlasticSource string

// GradTetraNeoHookeanSource is the .elio source of grad_tetra_neohookean:
// vertex-centric CSR 3D volumetric tetrahedral Stable Neo-Hookean gradient
// (zero float atomics).
//
//go:embed deformable/grad_tetra_neohookean.elio
var GradTetraNeoHookeanSource string

// GradAnalyticalContactSource is the .elio source of grad_analytical_contact:
// Tier 1 analytical colliders (plane, sphere, capsule, box) with cubic contact
// penalty (NeDO Eq. 10) and smoothed Coulomb friction (Eq. 14-15).
//
//go:embed deformable/grad_analytical_contact.elio
var GradAnalyticalContactSource string

// SpatialHashInsertSource is the .elio source of spatial_hash_insert:
// deterministic GPU spatial hash cell count & scatter over vertex/triangle
// AABBs expanded by query radius r_q.
//
//go:embed deformable/spatial_hash_insert.elio
var SpatialHashInsertSource string

// SpatialHashCellRangeSource is the .elio source of spatial_hash_cell_range:
// computes [cell_start[h], cell_end[h]) ranges from sorted spatial hash keys.
//
//go:embed deformable/spatial_hash_cell_range.elio
var SpatialHashCellRangeSource string

// GradMeshContactSource is the .elio source of grad_mesh_contact: Tier 2
// vertex-centric VT and EE mesh-mesh cubic contact penalty and smoothed
// Coulomb friction (zero float atomics).
//
//go:embed deformable/grad_mesh_contact.elio
var GradMeshContactSource string

// BuildContactPlanesSource is the .elio source of build_contact_planes: Tier 2
// Divide-and-Truncate midpoint separating plane generator for active VT/EE
// contacts.
//
//go:embed deformable/build_contact_planes.elio
var BuildContactPlanesSource string

// DATTruncateAndUpdateSource is the .elio source of dat_truncate_and_update:
// Divide-and-Truncate planar truncation, anchor allowance clamping, position
// update, K_his=3 ring buffer shifts (grad_hist, dx_hist), and metric output.
//
//go:embed deformable/dat_truncate_and_update.elio
var DATTruncateAndUpdateSource string

// ScaleStateReduceSource is the .elio source of scale_state_reduce: single
// workgroup reduction of per-vertex DAT metrics into scale_state[4] for NeDO
// scale correction Pi_s (zero float atomics).
//
//go:embed deformable/scale_state_reduce.elio
var ScaleStateReduceSource string

// VelocityAndNormalUpdateSource is the .elio source of velocity_normal_update:
// end-of-step velocity update and area-weighted smooth unit vertex normal
// recomputation via vertex-centric CSR (zero float atomics).
//
//go:embed deformable/velocity_normal_update.elio
var VelocityAndNormalUpdateSource string

// StrainWrinkleSource is the .elio source of strain_wrinkle: vertex-centric
// CSR membrane principal strain, compression micro-wrinkle intensity, 1-ring
// concave crease micro-AO, and per-vertex optical speed (zero float atomics).
//
//go:embed deformable/strain_wrinkle.elio
var StrainWrinkleSource string

// FitLocalFramesSource is the .elio source of fit_local_frames: 10-iteration
// Muller quaternion polar decomposition rotating 1-ring vertex rest frames.
//
//go:embed deformable/fit_local_frames.elio
var FitLocalFramesSource string

func parseDeformable(name, src string) (*ir.Module, error) {
	mod, err := parse.Parse(src)
	if err != nil {
		return nil, fmt.Errorf("stdlib: deformable/%s: %w", name, err)
	}
	return mod, nil
}

// InertialPredict builds the inertial_predict module.
func InertialPredict() (*ir.Module, error) {
	return parseDeformable("inertial_predict.elio", InertialPredictSource)
}

// GradInertialAndExternal builds the grad_inertial_external module.
func GradInertialAndExternal() (*ir.Module, error) {
	return parseDeformable("grad_inertial_external.elio", GradInertialAndExternalSource)
}

// GradTriangleMembrane builds the grad_triangle_membrane module.
func GradTriangleMembrane() (*ir.Module, error) {
	return parseDeformable("grad_triangle_membrane.elio", GradTriangleMembraneSource)
}

// GradHingeBendingPlastic builds the grad_hinge_bending_plastic module.
func GradHingeBendingPlastic() (*ir.Module, error) {
	return parseDeformable("grad_hinge_bending_plastic.elio", GradHingeBendingPlasticSource)
}

// GradTetraNeoHookean builds the grad_tetra_neohookean module.
func GradTetraNeoHookean() (*ir.Module, error) {
	return parseDeformable("grad_tetra_neohookean.elio", GradTetraNeoHookeanSource)
}

// GradAnalyticalContact builds the grad_analytical_contact module.
func GradAnalyticalContact() (*ir.Module, error) {
	return parseDeformable("grad_analytical_contact.elio", GradAnalyticalContactSource)
}

// SpatialHashInsert builds the spatial_hash_insert module.
func SpatialHashInsert() (*ir.Module, error) {
	return parseDeformable("spatial_hash_insert.elio", SpatialHashInsertSource)
}

// SpatialHashCellRange builds the spatial_hash_cell_range module.
func SpatialHashCellRange() (*ir.Module, error) {
	return parseDeformable("spatial_hash_cell_range.elio", SpatialHashCellRangeSource)
}

// GradMeshContact builds the grad_mesh_contact module.
func GradMeshContact() (*ir.Module, error) {
	return parseDeformable("grad_mesh_contact.elio", GradMeshContactSource)
}

// BuildContactPlanes builds the build_contact_planes module.
func BuildContactPlanes() (*ir.Module, error) {
	return parseDeformable("build_contact_planes.elio", BuildContactPlanesSource)
}

// DATTruncateAndUpdate builds the dat_truncate_and_update module.
func DATTruncateAndUpdate() (*ir.Module, error) {
	return parseDeformable("dat_truncate_and_update.elio", DATTruncateAndUpdateSource)
}

// ScaleStateReduce builds the scale_state_reduce module.
func ScaleStateReduce() (*ir.Module, error) {
	return parseDeformable("scale_state_reduce.elio", ScaleStateReduceSource)
}

// VelocityAndNormalUpdate builds the velocity_normal_update module.
func VelocityAndNormalUpdate() (*ir.Module, error) {
	return parseDeformable("velocity_normal_update.elio", VelocityAndNormalUpdateSource)
}

// StrainWrinkle builds the strain_wrinkle module.
func StrainWrinkle() (*ir.Module, error) {
	return parseDeformable("strain_wrinkle.elio", StrainWrinkleSource)
}

// FitLocalFrames builds the fit_local_frames module.
func FitLocalFrames() (*ir.Module, error) {
	return parseDeformable("fit_local_frames.elio", FitLocalFramesSource)
}
