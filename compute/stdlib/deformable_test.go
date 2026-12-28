package stdlib

import (
	"math"
	"testing"

	"m31labs.dev/selena/compute/run"
)

func u32Slice(vs ...uint32) []float64 {
	out := make([]float64, len(vs))
	for i, v := range vs {
		out[i] = float64(v)
	}
	return out
}

func assertNear(t *testing.T, label string, got, want, tol float64) {
	t.Helper()
	if math.IsNaN(got) || math.Abs(got-want) > tol {
		t.Errorf("%s = %.8g, want %.8g (diff %.3e > tol %.3e)", label, got, want, math.Abs(got-want), tol)
	}
}

func assertRelNearVec(t *testing.T, label string, got, want []float64, relTol, absTol float64) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: len %d != %d", label, len(got), len(want))
	}
	var err2, ref2 float64
	for i := range got {
		if math.IsNaN(got[i]) || math.IsInf(got[i], 0) {
			t.Fatalf("%s[%d] is non-finite: %v", label, i, got[i])
		}
		d := got[i] - want[i]
		err2 += d * d
		ref2 += want[i] * want[i]
	}
	errNorm := math.Sqrt(err2)
	refNorm := math.Sqrt(ref2)
	if errNorm > absTol && errNorm/math.Max(refNorm, 1e-12) > relTol {
		t.Errorf("%s: relErr=%.3e (abs=%.3e) > tol %.3e\n  got:  %v\n  want: %v",
			label, errNorm/math.Max(refNorm, 1e-12), errNorm, relTol, got, want)
	}
}

// --- 1. InertialPredict ---

func TestDeformableInertialPredict(t *testing.T) {
	mod, err := InertialPredict()
	if err != nil {
		t.Fatal(err)
	}
	dt := 0.01
	g := -9.81
	// v0: free falling (vel changed by g*dt -> adaptive s_g = 1.0)
	// v1: resting (vel == vel_prev == 0 -> adaptive s_g = 0.0)
	// v2: pinned kinematic vertex (inv_mass == 0, follows target_pos)
	pos := []float64{
		0, 2, 0,
		1, 0, 0,
		2, 3, 4,
	}
	vel := []float64{
		0, g * dt, 0,
		0, 0, 0,
		0, 0, 0,
	}
	velPrev := []float64{
		0, 0, 0,
		0, 0, 0,
		0, 0, 0,
	}
	posPrev := make([]float64, 9)
	posY := make([]float64, 9)
	invMass := []float64{1, 1, 0}
	targetPos := []float64{
		0, 0, 0,
		0, 0, 0,
		5, 6, 7,
	}

	mem := &run.Memory{Vars: map[string]any{
		"params": map[string]any{
			"vertCount": int64(3), "useAdaptive": int64(1), "initPosToY": int64(1), "hasTargets": int64(1),
			"dt": dt, "damping": 0.0, "gravityX": 0.0, "gravityY": g, "gravityZ": 0.0,
			"_pad0": 0.0, "_pad1": 0.0, "_pad2": 0.0,
		},
		"pos": pos, "vel": vel, "pos_prev": posPrev, "pos_y": posY,
		"inv_mass": invMass, "target_pos": targetPos, "vel_prev": velPrev,
	}}
	if err := run.Run(mod, "inertial_predict", 3, mem); err != nil {
		t.Fatal(err)
	}
	// Start-of-step positions saved in pos_prev.
	assertNear(t, "pos_prev[0].y", posPrev[1], 2.0, 1e-6)
	assertNear(t, "pos_prev[2].x", posPrev[6], 2.0, 1e-6)
	// v0: full gravity prediction y = 2 + dt*(g*dt) + dt^2*g = 2 + 2*g*dt^2.
	wantY0 := 2.0 + 2.0*g*dt*dt
	assertNear(t, "v0 pos_y.y", posY[1], wantY0, 1e-6)
	assertNear(t, "v0 pos.y", pos[1], wantY0, 1e-6)
	// v1: adaptive gravity is 0 -> stays at (1, 0, 0).
	assertNear(t, "v1 pos_y.y", posY[4], 0.0, 1e-6)
	// v2: pinned kinematic target -> (5, 6, 7).
	assertNear(t, "v2 pos.x", pos[6], 5.0, 1e-6)
	assertNear(t, "v2 pos.y", pos[7], 6.0, 1e-6)
	assertNear(t, "v2 pos.z", pos[8], 7.0, 1e-6)
}

func TestDeformableInertialPredictVelocityOnly(t *testing.T) {
	mod, err := InertialPredict()
	if err != nil {
		t.Fatal(err)
	}
	dt := 0.02
	g := -9.81
	pos := []float64{0, 2, 0}
	vel := []float64{1, 0, 0}
	velPrev := []float64{1, 0, 0}
	posPrev := make([]float64, 3)
	posY := make([]float64, 3)
	invMass := []float64{1}
	targetPos := []float64{0, 0, 0}

	mem := &run.Memory{Vars: map[string]any{
		"params": map[string]any{
			"vertCount": int64(1), "useAdaptive": int64(2), "initPosToY": int64(1), "hasTargets": int64(0),
			"dt": dt, "damping": 0.0, "gravityX": 0.0, "gravityY": g, "gravityZ": 0.0,
			"_pad0": 0.0, "_pad1": 0.0, "_pad2": 0.0,
		},
		"pos": pos, "vel": vel, "pos_prev": posPrev, "pos_y": posY,
		"inv_mass": invMass, "target_pos": targetPos, "vel_prev": velPrev,
	}}
	if err := run.Run(mod, "inertial_predict", 1, mem); err != nil {
		t.Fatal(err)
	}
	// Inertial target pos_y uses full gravity; pos starts at velocity-only x + dt*v.
	assertNear(t, "pos_y.x", posY[0], dt*1.0, 1e-6)
	assertNear(t, "pos_y.y", posY[1], 2.0+g*dt*dt, 1e-6)
	assertNear(t, "pos.x", pos[0], dt*1.0, 1e-6)
	assertNear(t, "pos.y", pos[1], 2.0, 1e-6)
}

func TestDeformableFitLocalFrames(t *testing.T) {
	mod, err := FitLocalFrames()
	if err != nil {
		t.Fatal(err)
	}
	// Central vertex 0 at origin with 2 neighbors along +X and +Y in rest pose,
	// rigidly rotated +90 deg around +Z in current pose: (+X -> +Y, +Y -> -X).
	restPos := []float64{
		0, 0, 0,
		1, 0, 0,
		0, 1, 0,
	}
	pos := []float64{
		0, 0, 0,
		0, 1, 0,
		-1, 0, 0,
	}
	csrRowPtr := u32Slice(0, 2, 3, 4)
	csrColIdx := u32Slice(1, 2, 0, 0)
	restFrames := []float64{
		1, 0, 0, 0, 1, 0, 0, 0, 1,
		1, 0, 0, 0, 1, 0, 0, 0, 1,
		1, 0, 0, 0, 1, 0, 0, 0, 1,
	}
	frames := make([]float64, len(restFrames))

	mem := &run.Memory{Vars: map[string]any{
		"params": map[string]any{
			"vertCount": int64(3), "_pad0": int64(0), "_pad1": int64(0), "_pad2": int64(0),
		},
		"pos": pos, "rest_pos": restPos,
		"csr_row_ptr": csrRowPtr, "csr_col_idx": csrColIdx,
		"rest_frames": restFrames, "frames": frames,
	}}
	if err := run.Run(mod, "fit_local_frames", 3, mem); err != nil {
		t.Fatal(err)
	}
	// Rotated +90 deg around +Z maps rest u=(1,0,0) -> (0,1,0), v=(0,1,0) -> (-1,0,0), n=(0,0,1).
	assertNear(t, "u.x", frames[0], 0.0, 1e-3)
	assertNear(t, "u.y", frames[1], 1.0, 1e-3)
	assertNear(t, "v.x", frames[3], -1.0, 1e-3)
	assertNear(t, "v.y", frames[4], 0.0, 1e-3)
	assertNear(t, "n.z", frames[8], 1.0, 1e-3)
}

// --- 2. GradInertialAndExternal ---

func TestDeformableGradInertialAndExternal(t *testing.T) {
	mod, err := GradInertialAndExternal()
	if err != nil {
		t.Fatal(err)
	}
	// v0: dynamic (m=2), displaced from y & target, exposed to wind along +z normal.
	// v1: pinned (inv_mass=0) -> grad must be zeroed.
	dt := 0.02
	invDt := 1.0 / dt
	invDt2 := invDt * invDt
	grad := []float64{99, 99, 99, 99, 99, 99}
	mem := &run.Memory{Vars: map[string]any{
		"params": map[string]any{
			"vertCount": int64(2), "_pad0": int64(0), "_pad1": int64(0), "_pad2": int64(0),
			"invDt2": invDt2, "invDt": invDt, "dragCoeff": 0.5, "liftCoeff": 0.1,
			"windX": 1.0, "windY": 0.0, "windZ": 4.0, "targetStiffness": 10.0,
		},
		"pos":           []float64{1.2, 0.0, 0.1, 3.0, 4.0, 5.0},
		"pos_prev":      []float64{1.0, 0.0, 0.0, 3.0, 4.0, 5.0},
		"pos_y":         []float64{1.0, 0.0, 0.0, 0.0, 0.0, 0.0},
		"normals":       []float64{0.0, 0.0, 1.0, 0.0, 1.0, 0.0},
		"inv_mass":      []float64{0.5, 0.0},
		"target_pos":    []float64{1.0, 0.0, 0.0, 0.0, 0.0, 0.0},
		"target_weight": []float64{2.0, 1.0},
		"grad":          grad,
	}}
	if err := run.Run(mod, "grad_inertial_external", 2, mem); err != nil {
		t.Fatal(err)
	}
	// Analytical check for v0:
	// m = 2, x-y = (0.2, 0, 0.1) => gInertial = (2*2500)*(0.2, 0, 0.1) = (1000, 0, 500)
	// kTgt = 20, x-tgt = (0.2, 0, 0.1) => gTarget = (4, 0, 2)
	// vCurr = (0.2, 0, 0.1)*50 = (10, 0, 5), vRel = (1-10, 0, 4-5) = (-9, 0, -1)
	// n = (0,0,1) => vn = (0,0,-1), vt = (-9,0,0) => fWind = (-0.9, 0, -0.5)
	// g = gInertial + gTarget - fWind = (1004.9, 0, 502.5)
	assertNear(t, "v0 grad.x", grad[0], 1004.9, 1e-5)
	assertNear(t, "v0 grad.y", grad[1], 0.0, 1e-5)
	assertNear(t, "v0 grad.z", grad[2], 502.5, 1e-5)
	assertNear(t, "v1 pinned grad.x", grad[3], 0.0, 1e-6)
	assertNear(t, "v1 pinned grad.y", grad[4], 0.0, 1e-6)
	assertNear(t, "v1 pinned grad.z", grad[5], 0.0, 1e-6)
}

// --- 3. GradTriangleMembrane (Finite-Difference Gradient Check) ---

func triMembraneEnergy(pos []float64, dmInv [4]float64, area, thickness, mu, lam float64) float64 {
	x0 := [3]float64{pos[0], pos[1], pos[2]}
	x1 := [3]float64{pos[3], pos[4], pos[5]}
	x2 := [3]float64{pos[6], pos[7], pos[8]}
	e1 := [3]float64{x1[0] - x0[0], x1[1] - x0[1], x1[2] - x0[2]}
	e2 := [3]float64{x2[0] - x0[0], x2[1] - x0[1], x2[2] - x0[2]}
	b00, b01, b10, b11 := dmInv[0], dmInv[1], dmInv[2], dmInv[3]
	f0 := [3]float64{b00*e1[0] + b10*e2[0], b00*e1[1] + b10*e2[1], b00*e1[2] + b10*e2[2]}
	f1 := [3]float64{b01*e1[0] + b11*e2[0], b01*e1[1] + b11*e2[1], b01*e1[2] + b11*e2[2]}
	ic := f0[0]*f0[0] + f0[1]*f0[1] + f0[2]*f0[2] + f1[0]*f1[0] + f1[1]*f1[1] + f1[2]*f1[2]
	cx := f0[1]*f1[2] - f0[2]*f1[1]
	cy := f0[2]*f1[0] - f0[0]*f1[2]
	cz := f0[0]*f1[1] - f0[1]*f1[0]
	j := math.Sqrt(cx*cx + cy*cy + cz*cz + 1e-12)
	psi := 0.5*mu*(ic-2.0) - mu*(j-1.0) + 0.5*lam*(j-1.0)*(j-1.0)
	return area * thickness * psi
}

func TestDeformableGradTriangleMembraneFD(t *testing.T) {
	mod, err := GradTriangleMembrane()
	if err != nil {
		t.Fatal(err)
	}
	// Rest triangle in 3D: x0=(0,0,0), x1=(1.2,0,0), x2=(0.3,0.9,0).
	// Dm = [[1.2, 0.3], [0, 0.9]], det = 1.08, area = 0.54.
	dmInv := [4]float64{0.9 / 1.08, -0.3 / 1.08, 0.0, 1.2 / 1.08}
	area := 0.54
	mu, lam, thick := 12.5, 30.0, 0.1

	runTri := func(pos []float64, opts run.Options) []float64 {
		grad := make([]float64, 9)
		mem := &run.Memory{Vars: map[string]any{
			"params": map[string]any{
				"vertCount": int64(3), "_pad0": int64(0), "_pad1": int64(0), "_pad2": int64(0),
				"mu": mu, "lam": lam, "thickness": thick, "_pad3": 0.0,
			},
			"pos":            pos,
			"tri_row_ptr":    u32Slice(0, 1, 2, 3),
			"tri_inc_idx":    u32Slice(0, 0, 0),
			"tri_local_slot": u32Slice(0, 1, 2),
			"tri_v":          u32Slice(0, 1, 2),
			"tri_dm_inv":     []float64{dmInv[0], dmInv[1], dmInv[2], dmInv[3]},
			"tri_area":       []float64{area},
			"grad":           grad,
		}}
		if err := run.RunWith(mod, "grad_triangle_membrane", 3, mem, opts); err != nil {
			t.Fatal(err)
		}
		return grad
	}

	// 1. At rest pose -> gradient must vanish.
	restPos := []float64{0, 0, 0, 1.2, 0, 0, 0.3, 0.9, 0}
	restGrad := runTri(restPos, run.Options{})
	assertRelNearVec(t, "rest triangle grad", restGrad, make([]float64, 9), 1e-6, 1e-6)

	// 2. Stretched, sheared, and tilted 3D triangle -> finite-difference check!
	defPos := []float64{
		0.1, -0.05, 0.02,
		1.65, 0.18, 0.25,
		0.45, 1.25, -0.15,
	}
	gotGrad := runTri(defPos, run.Options{})
	gotGradF32 := runTri(defPos, run.Options{Float32: true})

	eps := 1e-5
	fdGrad := make([]float64, 9)
	for d := 0; d < 9; d++ {
		pPlus := append([]float64(nil), defPos...)
		pMinus := append([]float64(nil), defPos...)
		pPlus[d] += eps
		pMinus[d] -= eps
		eP := triMembraneEnergy(pPlus, dmInv, area, thick, mu, lam)
		eM := triMembraneEnergy(pMinus, dmInv, area, thick, mu, lam)
		fdGrad[d] = (eP - eM) / (2 * eps)
	}
	assertRelNearVec(t, "tri membrane FD (f64)", gotGrad, fdGrad, 1e-4, 1e-6)
	assertRelNearVec(t, "tri membrane FD (f32)", gotGradF32, fdGrad, 1e-3, 1e-4)

	// 3. Linear momentum conservation: sum of vertex gradients == 0.
	for c := 0; c < 3; c++ {
		sum := gotGrad[c] + gotGrad[3+c] + gotGrad[6+c]
		assertNear(t, "momentum sum", sum, 0.0, 1e-6)
	}
	// 4. Restoring direction: pure stretch along +x on v1 -> grad[v1].x > 0 (force -grad pulls back -x).
	stretchPos := []float64{0, 0, 0, 1.6, 0, 0, 0.3, 0.9, 0}
	sGrad := runTri(stretchPos, run.Options{})
	if sGrad[3] <= 0 {
		t.Errorf("stretched v1 grad.x = %v, want > 0 (restoring force along -x)", sGrad[3])
	}
}

// --- 4. GradHingeBendingPlastic (FD Check + Elastoplastic Return Mapping) ---

func dihedralEnergy(pos []float64, kb, weight, p0 float64) float64 {
	v := func(k int) [3]float64 { return [3]float64{pos[k*3], pos[k*3+1], pos[k*3+2]} }
	sub := func(a, b [3]float64) [3]float64 { return [3]float64{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
	dot := func(a, b [3]float64) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
	cross := func(a, b [3]float64) [3]float64 {
		return [3]float64{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
	}
	norm := func(a [3]float64) [3]float64 {
		l := math.Sqrt(dot(a, a))
		return [3]float64{a[0] / l, a[1] / l, a[2] / l}
	}
	x0, x1, x2, x3 := v(0), v(1), v(2), v(3)
	e := sub(x1, x0)
	n1 := norm(cross(e, sub(x2, x0)))
	n2 := norm(cross(sub(x3, x0), e))
	eHat := norm(e)
	c := math.Max(-1, math.Min(1, dot(n1, n2)))
	s := dot(cross(n1, n2), eHat)
	theta := math.Atan2(s, c)
	dt := theta - p0
	return 0.5 * kb * weight * dt * dt
}

func TestDeformableGradHingeBendingPlasticFD(t *testing.T) {
	mod, err := GradHingeBendingPlastic()
	if err != nil {
		t.Fatal(err)
	}
	// Non-flat 3D hinge with skewed wing projections along the shared edge (0, 1).
	pos := []float64{
		0.0, 0.0, 0.0,
		1.3, 0.1, -0.05,
		0.4, 0.9, 0.55,
		0.7, -0.85, 0.35,
	}
	kb, weight, p0 := 4.0, 2.5, 0.1
	runHinge := func(p []float64, state []float64, thetaY, hardening float64, commit int64, opts run.Options) []float64 {
		grad := make([]float64, 12)
		mem := &run.Memory{Vars: map[string]any{
			"params": map[string]any{
				"vertCount": int64(4), "commitMode": commit, "_pad0": int64(0), "_pad1": int64(0),
				"kb": kb, "thetaYield": thetaY, "hardening": hardening, "_pad2": 0.0,
			},
			"pos":              p,
			"hinge_row_ptr":    u32Slice(0, 1, 2, 3, 4),
			"hinge_inc_idx":    u32Slice(0, 0, 0, 0),
			"hinge_local_slot": u32Slice(0, 1, 2, 3),
			"hinge_v":          u32Slice(0, 1, 2, 3),
			"hinge_weight":     []float64{weight},
			"hinge_state":      state,
			"grad":             grad,
		}}
		if err := run.RunWith(mod, "grad_hinge_bending_plastic", 4, mem, opts); err != nil {
			t.Fatal(err)
		}
		return grad
	}

	// 1. Elastic finite-difference verification across all 12 DOFs.
	state := []float64{p0, 0, p0, 0}
	gotGrad := runHinge(pos, state, 0.0, 0.0, 0, run.Options{})
	gotGradF32 := runHinge(pos, []float64{p0, 0, p0, 0}, 0.0, 0.0, 0, run.Options{Float32: true})

	eps := 1e-5
	fdGrad := make([]float64, 12)
	for d := 0; d < 12; d++ {
		pPlus := append([]float64(nil), pos...)
		pMinus := append([]float64(nil), pos...)
		pPlus[d] += eps
		pMinus[d] -= eps
		fdGrad[d] = (dihedralEnergy(pPlus, kb, weight, p0) - dihedralEnergy(pMinus, kb, weight, p0)) / (2 * eps)
	}
	assertRelNearVec(t, "hinge bending FD (f64)", gotGrad, fdGrad, 1e-4, 1e-6)
	assertRelNearVec(t, "hinge bending FD (f32)", gotGradF32, fdGrad, 1e-3, 1e-4)

	// Linear momentum conservation: sum of all 4 vertex gradients == 0.
	for c := 0; c < 3; c++ {
		sum := gotGrad[c] + gotGrad[3+c] + gotGrad[6+c] + gotGrad[9+c]
		assertNear(t, "hinge momentum sum", sum, 0.0, 1e-6)
	}

	// 2. Elastoplastic return mapping (NeDO Eq. 16): bend a flat hinge to theta = -pi/2 (-1.5708).
	// x0=(0,0,0), x1=(1,0,0), x2=(0,0,1), x3=(0,-1,0) => exact dihedral angle theta = -pi/2.
	bentPos := []float64{
		0, 0, 0,
		1, 0, 0,
		0, 0, 1,
		0, -1, 0,
	}
	thetaY := 0.3
	hardening := 0.25
	pState := []float64{0, 0, 0, 0}
	gPlastic := runHinge(bentPos, pState, thetaY, hardening, 0, run.Options{})
	wantDGamma := (math.Pi/2.0 - thetaY) / (1.0 + hardening)
	wantPNew := -wantDGamma
	assertNear(t, "plastic p_next", pState[2], wantPNew, 1e-5)
	assertNear(t, "plastic alpha_next", pState[3], wantDGamma, 1e-5)
	// Effective elastic angle magnitude equals yield threshold theta_y + H * alpha_new.
	wantEff := thetaY + hardening*wantDGamma
	assertNear(t, "Kuhn-Tucker yield consistency", math.Abs(-math.Pi/2.0-pState[2]), wantEff, 1e-5)
	// Restoring direction: x2 was folded +z from (0,1,0) to (0,0,1); gradient on x2 should oppose return to (0,1,0), i.e., grad[x2].y < 0.
	if gPlastic[7] >= 0 {
		t.Errorf("bent hinge grad[x2].y = %v, want < 0 (force -grad unfolds toward +y)", gPlastic[7])
	}

	// Commit plastic state -> promotes (p_next, alpha_next) into (p_n, alpha_n).
	runHinge(bentPos, pState, thetaY, hardening, 1, run.Options{})
	assertNear(t, "committed p_n", pState[0], wantPNew, 1e-5)
	assertNear(t, "committed alpha_n", pState[1], wantDGamma, 1e-5)
}

// --- 5. GradTetraNeoHookean (3D Volumetric FD Check + Inversion Safety) ---

func tetSNHEnergy(pos []float64, dmInv [9]float64, vol, mu, lam float64) float64 {
	v := func(k int) [3]float64 { return [3]float64{pos[k*3], pos[k*3+1], pos[k*3+2]} }
	sub := func(a, b [3]float64) [3]float64 { return [3]float64{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
	x0, x1, x2, x3 := v(0), v(1), v(2), v(3)
	e1, e2, e3 := sub(x1, x0), sub(x2, x0), sub(x3, x0)
	col := func(c int) [3]float64 {
		return [3]float64{
			dmInv[0*3+c]*e1[0] + dmInv[1*3+c]*e2[0] + dmInv[2*3+c]*e3[0],
			dmInv[0*3+c]*e1[1] + dmInv[1*3+c]*e2[1] + dmInv[2*3+c]*e3[1],
			dmInv[0*3+c]*e1[2] + dmInv[1*3+c]*e2[2] + dmInv[2*3+c]*e3[2],
		}
	}
	f0, f1, f2 := col(0), col(1), col(2)
	dot := func(a, b [3]float64) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
	cross := func(a, b [3]float64) [3]float64 {
		return [3]float64{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
	}
	ic := dot(f0, f0) + dot(f1, f1) + dot(f2, f2)
	j := dot(f0, cross(f1, f2))
	psi := 0.5*mu*(ic-3.0) - mu*(j-1.0) + 0.5*lam*(j-1.0)*(j-1.0)
	return vol * psi
}

func TestDeformableGradTetraNeoHookeanFD(t *testing.T) {
	mod, err := GradTetraNeoHookean()
	if err != nil {
		t.Fatal(err)
	}
	// Unit right tetrahedron: Dm = I_3, DmInv = I_3, V0 = 1/6.
	dmInv := [9]float64{1, 0, 0, 0, 1, 0, 0, 0, 1}
	vol := 1.0 / 6.0
	mu, lam := 15.0, 45.0

	runTet := func(pos []float64, opts run.Options) []float64 {
		grad := make([]float64, 12)
		mem := &run.Memory{Vars: map[string]any{
			"params": map[string]any{
				"vertCount": int64(4), "_pad0": int64(0), "_pad1": int64(0), "_pad2": int64(0),
				"mu": mu, "lam": lam, "_pad3": 0.0, "_pad4": 0.0,
			},
			"pos":            pos,
			"tet_row_ptr":    u32Slice(0, 1, 2, 3, 4),
			"tet_inc_idx":    u32Slice(0, 0, 0, 0),
			"tet_local_slot": u32Slice(0, 1, 2, 3),
			"tet_v":          u32Slice(0, 1, 2, 3),
			"tet_dm_inv":     dmInv[:],
			"tet_vol":        []float64{vol},
			"grad":           grad,
		}}
		if err := run.RunWith(mod, "grad_tetra_neohookean", 4, mem, opts); err != nil {
			t.Fatal(err)
		}
		return grad
	}

	// 1. At rest -> zero gradient.
	restPos := []float64{0, 0, 0, 1, 0, 0, 0, 1, 0, 0, 0, 1}
	assertRelNearVec(t, "rest tet grad", runTet(restPos, run.Options{}), make([]float64, 12), 1e-6, 1e-6)

	// 2. Stretched + sheared 3D deformation -> FD check across all 12 DOFs.
	defPos := []float64{
		0.05, -0.02, 0.03,
		1.35, 0.15, -0.10,
		-0.12, 1.22, 0.18,
		0.08, -0.06, 0.78,
	}
	gotGrad := runTet(defPos, run.Options{})
	gotGradF32 := runTet(defPos, run.Options{Float32: true})

	eps := 1e-5
	fdGrad := make([]float64, 12)
	for d := 0; d < 12; d++ {
		pPlus := append([]float64(nil), defPos...)
		pMinus := append([]float64(nil), defPos...)
		pPlus[d] += eps
		pMinus[d] -= eps
		fdGrad[d] = (tetSNHEnergy(pPlus, dmInv, vol, mu, lam) - tetSNHEnergy(pMinus, dmInv, vol, mu, lam)) / (2 * eps)
	}
	assertRelNearVec(t, "tet SNH FD (f64)", gotGrad, fdGrad, 1e-4, 1e-6)
	assertRelNearVec(t, "tet SNH FD (f32)", gotGradF32, fdGrad, 1e-3, 1e-4)

	// 3. Inverted tetrahedron (v3 pushed to z = -0.5, J = -0.5 < 0): no NaN, exact FD, restoring force pushes +z.
	invPos := []float64{0, 0, 0, 1, 0, 0, 0, 1, 0, 0, 0, -0.5}
	invGrad := runTet(invPos, run.Options{})
	fdInv := make([]float64, 12)
	for d := 0; d < 12; d++ {
		pPlus := append([]float64(nil), invPos...)
		pMinus := append([]float64(nil), invPos...)
		pPlus[d] += eps
		pMinus[d] -= eps
		fdInv[d] = (tetSNHEnergy(pPlus, dmInv, vol, mu, lam) - tetSNHEnergy(pMinus, dmInv, vol, mu, lam)) / (2 * eps)
	}
	assertRelNearVec(t, "inverted tet SNH FD", invGrad, fdInv, 1e-4, 1e-6)
	if invGrad[11] >= 0 {
		t.Errorf("inverted apex grad.z = %v, want < 0 (restoring force -grad pushes apex back to +z)", invGrad[11])
	}
}

// --- 6. GradAnalyticalContact (Plane, Sphere, Capsule, Box + Friction + FD Check) ---

func TestDeformableGradAnalyticalContact(t *testing.T) {
	mod, err := GradAnalyticalContact()
	if err != nil {
		t.Fatal(err)
	}
	kc, muF, rc, epsF := 100.0, 0.4, 0.2, 0.05
	colliders := []any{
		// 0: plane y >= 0
		map[string]any{"a": []float64{0, 1, 0, 0}, "b": []float64{0, 0, 0, 0}, "c": []float64{kc, muF, rc, 0}},
		// 1: sphere centered at (5,5,0), radius 1 (well above plane y=0)
		map[string]any{"a": []float64{5, 5, 0, 1}, "b": []float64{0, 0, 0, 1.0}, "c": []float64{kc, muF, rc, 0}},
		// 2: capsule segment (10,5,0)->(10,7,0), radius 0.5
		map[string]any{"a": []float64{10, 5, 0, 2}, "b": []float64{10, 7, 0, 0.5}, "c": []float64{kc, muF, rc, 0}},
		// 3: box centered at (15,5,0), halfExtents (1,1,1), bevel 0
		map[string]any{"a": []float64{15, 5, 0, 3}, "b": []float64{1, 1, 1, 0}, "c": []float64{kc, muF, rc, 0}},
	}
	// Four vertices, each interacting cleanly with one collider:
	// v0: near plane y=0 at y=0.05 (gap=0.15), slipped +x by 0.1 (> epsF -> saturated Coulomb friction!)
	// v1: near sphere at (6.05, 5.0, 0) (d=0.05, gap=0.15), slipped +y by 0.02 (< epsF -> smooth friction!)
	// v2: near capsule at (10.55, 6.0, 0) (d=0.05, gap=0.15), zero slip
	// v3: inside box at (15.9, 5.0, 0) (d=-0.1, gap=0.3), zero slip
	pos := []float64{
		0.10, 0.05, 0.0,
		6.05, 5.00, 0.0,
		10.55, 6.0, 0.0,
		15.9, 5.0, 0.0,
	}
	posPrev := []float64{
		0.00, 0.05, 0.0,
		6.05, 4.98, 0.0,
		10.55, 6.0, 0.0,
		15.9, 5.0, 0.0,
	}
	grad := make([]float64, 12)
	mem := &run.Memory{Vars: map[string]any{
		"params": map[string]any{
			"vertCount": int64(4), "colliderCount": int64(4), "_pad0": int64(0), "_pad1": int64(0),
			"frictionEps": epsF, "_pad2": 0.0, "_pad3": 0.0, "_pad4": 0.0,
		},
		"pos": pos, "pos_prev": posPrev, "colliders": colliders, "grad": grad,
	}}
	if err := run.Run(mod, "grad_analytical_contact", 4, mem); err != nil {
		t.Fatal(err)
	}

	// v0 (plane, gap=0.15): N = 3*100*0.15^2 = 6.75; normal grad = -6.75 along +y; saturated friction = +muF*N along +x.
	wantN0 := 3.0 * kc * 0.15 * 0.15
	assertNear(t, "plane grad.y (repulsion)", grad[1], -wantN0, 1e-5)
	assertNear(t, "plane grad.x (saturated friction)", grad[0], muF*wantN0, 1e-5)

	// v1 (sphere, gap=0.15, tangential slip s=0.02 < eps=0.05): psi'(s)/s = (2 - s/eps)/eps, friction grad = muF*N*(psi'/s)*u.
	s1 := 0.02
	wantF1 := muF * wantN0 * ((2.0 - s1/epsF) / epsF) * s1
	assertNear(t, "sphere grad.x (repulsion)", grad[3], -wantN0, 1e-5)
	assertNear(t, "sphere grad.y (smooth friction)", grad[4], wantF1, 1e-5)

	// v2 (capsule, gap=0.15): outward normal +x -> grad.x = -N.
	assertNear(t, "capsule grad.x", grad[6], -wantN0, 1e-5)
	assertNear(t, "capsule grad.y", grad[7], 0.0, 1e-5)

	// v3 (inside box near +x face, d=-0.1 => gap=0.3): N = 3*100*0.09 = 27, grad.x = -27.
	wantN3 := 3.0 * kc * 0.3 * 0.3
	assertNear(t, "box interior grad.x", grad[9], -wantN3, 1e-5)
	assertNear(t, "box interior grad.y", grad[10], 0.0, 1e-5)

	// Finite-difference check on exterior box corner (3D beveled box SDF) and capsule end-cap.
	boxCol := []any{
		map[string]any{"a": []float64{0, 0, 0, 3}, "b": []float64{1, 1, 1, 0.05}, "c": []float64{kc, 0.0, 0.4, 0}},
	}
	boxSDF := func(p [3]float64) float64 {
		qx := math.Max(math.Abs(p[0])-1.0, 0)
		qy := math.Max(math.Abs(p[1])-1.0, 0)
		qz := math.Max(math.Abs(p[2])-1.0, 0)
		d := math.Sqrt(qx*qx+qy*qy+qz*qz) - 0.05
		if d >= 0.4 {
			return 0
		}
		g := 0.4 - d
		return kc * g * g * g
	}
	pt := []float64{1.12, 1.09, 1.06}
	bGrad := make([]float64, 3)
	bMem := &run.Memory{Vars: map[string]any{
		"params": map[string]any{
			"vertCount": int64(1), "colliderCount": int64(1), "_pad0": int64(0), "_pad1": int64(0),
			"frictionEps": epsF, "_pad2": 0.0, "_pad3": 0.0, "_pad4": 0.0,
		},
		"pos": pt, "pos_prev": pt, "colliders": boxCol, "grad": bGrad,
	}}
	if err := run.Run(mod, "grad_analytical_contact", 1, bMem); err != nil {
		t.Fatal(err)
	}
	fdBox := make([]float64, 3)
	eps := 1e-5
	for c := 0; c < 3; c++ {
		pP := [3]float64{pt[0], pt[1], pt[2]}
		pM := pP
		pP[c] += eps
		pM[c] -= eps
		fdBox[c] = (boxSDF(pP) - boxSDF(pM)) / (2 * eps)
	}
	assertRelNearVec(t, "box exterior corner FD", bGrad, fdBox, 1e-4, 1e-6)
}

// --- 7. Tier 2 Spatial Hash + GradMeshContact (VT & EE FD) + BuildContactPlanes ---

func TestDeformableSpatialHashBroadphase(t *testing.T) {
	insMod, err := SpatialHashInsert()
	if err != nil {
		t.Fatal(err)
	}
	rngMod, err := SpatialHashCellRange()
	if err != nil {
		t.Fatal(err)
	}

	const tableSize = 64
	// 4 vertices: v0 and v1 share cell (0,0,0), v2 in (-1,0,0), v3 in (2,1,0).
	pos := []float64{
		0.1, 0.2, 0.1,
		0.4, 0.3, 0.2,
		-0.5, 0.1, 0.1,
		2.2, 1.3, 0.1,
	}
	triV := u32Slice(0, 1, 2)
	cellCounts := make([]float64, tableSize)
	cellOffsets := make([]float64, tableSize)
	cellEntries := make([]float64, 32)
	cellKeys := make([]float64, 32)
	itemHash := make([]float64, 4)

	// Phase 0: count vertices with queryRadius = 0.0 (1 cell per vertex).
	mem := &run.Memory{Vars: map[string]any{
		"params": map[string]any{
			"itemCount": int64(4), "tableSize": int64(tableSize), "primKind": int64(0), "phase": int64(0),
			"invCellSize": 1.0, "queryRadius": 0.0, "maxCellsPerAxis": int64(4), "_pad0": int64(0),
		},
		"pos": pos, "tri_v": triV, "cell_counts": cellCounts,
		"cell_offsets": cellOffsets, "cell_entries": cellEntries, "cell_keys": cellKeys, "item_hash": itemHash,
	}}
	if err := run.Run(insMod, "spatial_hash_insert", 4, mem); err != nil {
		t.Fatal(err)
	}
	if itemHash[0] != itemHash[1] {
		t.Fatalf("v0 and v1 in same cell got different hashes: %v vs %v", itemHash[0], itemHash[1])
	}
	// Exclusive prefix sum -> cellOffsets, zero cellCounts as cursor.
	total := 0
	for h := 0; h < tableSize; h++ {
		cellOffsets[h] = float64(total)
		total += int(cellCounts[h])
		cellCounts[h] = 0
	}
	if total != 4 {
		t.Fatalf("total hashed entries = %d, want 4", total)
	}

	// Phase 1: scatter entries.
	mem.Vars["params"].(map[string]any)["phase"] = int64(1)
	if err := run.Run(insMod, "spatial_hash_insert", 4, mem); err != nil {
		t.Fatal(err)
	}

	// Build [cell_start, cell_end) ranges.
	cellStart := make([]float64, tableSize)
	cellEnd := make([]float64, tableSize)
	rngMem := &run.Memory{Vars: map[string]any{
		"params": map[string]any{
			"entryCount": int64(total), "tableSize": int64(tableSize), "_pad0": int64(0), "_pad1": int64(0),
		},
		"cell_keys": cellKeys, "cell_start": cellStart, "cell_end": cellEnd,
	}}
	if err := run.Run(rngMod, "spatial_hash_cell_range", total, rngMem); err != nil {
		t.Fatal(err)
	}
	h0 := int(itemHash[0])
	if int(cellEnd[h0]-cellStart[h0]) != 2 {
		t.Fatalf("bucket %d count = %v, want 2 (v0 and v1)", h0, cellEnd[h0]-cellStart[h0])
	}
	seen := map[int]bool{}
	for k := int(cellStart[h0]); k < int(cellEnd[h0]); k++ {
		seen[int(cellEntries[k])] = true
	}
	if !seen[0] || !seen[1] {
		t.Errorf("bucket %d entries = %v, want {0, 1}", h0, seen)
	}

	// Also verify triangle AABB mode (primKind == 1) with queryRadius > 0 spans multiple cells cleanly.
	triCounts := make([]float64, tableSize)
	triOffsets := make([]float64, tableSize)
	triEntries := make([]float64, 64)
	triKeys := make([]float64, 64)
	triHash := make([]float64, 1)
	triMem := &run.Memory{Vars: map[string]any{
		"params": map[string]any{
			"itemCount": int64(1), "tableSize": int64(tableSize), "primKind": int64(1), "phase": int64(0),
			"invCellSize": 1.0, "queryRadius": 0.25, "maxCellsPerAxis": int64(4), "_pad0": int64(0),
		},
		"pos": pos, "tri_v": triV, "cell_counts": triCounts,
		"cell_offsets": triOffsets, "cell_entries": triEntries, "cell_keys": triKeys, "item_hash": triHash,
	}}
	if err := run.Run(insMod, "spatial_hash_insert", 1, triMem); err != nil {
		t.Fatal(err)
	}
	triTotal := 0
	for h := 0; h < tableSize; h++ {
		triOffsets[h] = float64(triTotal)
		triTotal += int(triCounts[h])
		triCounts[h] = 0
	}
	if triTotal < 2 {
		t.Fatalf("triangle AABB across x in [-0.5, 0.4] with rq=0.25 should span >= 2 cells, got %d", triTotal)
	}
	triMem.Vars["params"].(map[string]any)["phase"] = int64(1)
	if err := run.Run(insMod, "spatial_hash_insert", 1, triMem); err != nil {
		t.Fatal(err)
	}
	for k := 0; k < triTotal; k++ {
		if int(triEntries[k]) != 0 {
			t.Errorf("triEntries[%d] = %v, want 0", k, triEntries[k])
		}
	}
}

func TestDeformableGradMeshContactAndPlanesFD(t *testing.T) {
	mcMod, err := GradMeshContact()
	if err != nil {
		t.Fatal(err)
	}
	plMod, err := BuildContactPlanes()
	if err != nil {
		t.Fatal(err)
	}
	kc, rc := 80.0, 0.4

	// VT contact: v0=(0.3, 0.25, 0.2) above triangle v1=(0,0,0), v2=(1,0,0), v3=(0,1,0) in XY plane (d = 0.2 < 0.4).
	vtPos := []float64{
		0.3, 0.25, 0.2,
		0.0, 0.0, 0.0,
		1.0, 0.0, 0.0,
		0.0, 1.0, 0.0,
	}
	vtPrev := []float64{
		0.2, 0.25, 0.2, // point slipped +x by 0.1 relative to triangle
		0.0, 0.0, 0.0,
		1.0, 0.0, 0.0,
		0.0, 1.0, 0.0,
	}
	vtGrad := make([]float64, 12)
	vtMem := &run.Memory{Vars: map[string]any{
		"params": map[string]any{
			"vertCount": int64(4), "_pad0": int64(0), "_pad1": int64(0), "_pad2": int64(0),
			"kc": kc, "muF": 0.5, "rc": rc, "frictionEps": 0.02,
		},
		"pos": vtPos, "pos_prev": vtPrev,
		"contact_row_ptr":    u32Slice(0, 1, 2, 3, 4),
		"contact_inc_idx":    u32Slice(0, 0, 0, 0),
		"contact_local_slot": u32Slice(0, 1, 2, 3),
		"contact_v":          u32Slice(0, 1, 2, 3),
		"contact_kind":       u32Slice(0),
		"grad":               vtGrad,
	}}
	if err := run.Run(mcMod, "grad_mesh_contact", 4, vtMem); err != nil {
		t.Fatal(err)
	}
	// Normal contact: gap = 0.2, N = 3*80*0.04 = 9.6, normal = +z.
	// Point v0 gets grad.z = -9.6, barycentric triangle weights (0.45, 0.30, 0.25) get +w*9.6.
	wantN := 3.0 * kc * 0.2 * 0.2
	assertNear(t, "VT v0 grad.z", vtGrad[2], -wantN, 1e-5)
	assertNear(t, "VT v1 grad.z", vtGrad[5], 0.45*wantN, 1e-5)
	assertNear(t, "VT v2 grad.z", vtGrad[8], 0.30*wantN, 1e-5)
	assertNear(t, "VT v3 grad.z", vtGrad[11], 0.25*wantN, 1e-5)
	// Saturated friction opposes +x slip on v0: grad[v0].x = +0.5*N.
	assertNear(t, "VT v0 friction grad.x", vtGrad[0], 0.5*wantN, 1e-5)
	// Exact momentum conservation across all 4 vertices (including friction!).
	for c := 0; c < 3; c++ {
		assertNear(t, "VT momentum sum", vtGrad[c]+vtGrad[3+c]+vtGrad[6+c]+vtGrad[9+c], 0.0, 1e-5)
	}

	// EE contact: edge A (0,0,0.15)-(1,0,0.15), edge B (0.4,-0.5,0)-(0.4,0.5,0) -> closest at s=0.4, t=0.5, d=0.15.
	eePos := []float64{
		0.0, 0.0, 0.15,
		1.0, 0.0, 0.15,
		0.4, -0.5, 0.0,
		0.4, 0.5, 0.0,
	}
	eeGrad := make([]float64, 12)
	eeMem := &run.Memory{Vars: map[string]any{
		"params": map[string]any{
			"vertCount": int64(4), "_pad0": int64(0), "_pad1": int64(0), "_pad2": int64(0),
			"kc": kc, "muF": 0.0, "rc": rc, "frictionEps": 0.02,
		},
		"pos": eePos, "pos_prev": eePos,
		"contact_row_ptr":    u32Slice(0, 1, 2, 3, 4),
		"contact_inc_idx":    u32Slice(0, 0, 0, 0),
		"contact_local_slot": u32Slice(0, 1, 2, 3),
		"contact_v":          u32Slice(0, 1, 2, 3),
		"contact_kind":       u32Slice(1),
		"grad":               eeGrad,
	}}
	if err := run.Run(mcMod, "grad_mesh_contact", 4, eeMem); err != nil {
		t.Fatal(err)
	}
	wantNEE := 3.0 * kc * 0.25 * 0.25
	assertNear(t, "EE v0 grad.z", eeGrad[2], -0.6*wantNEE, 1e-5)
	assertNear(t, "EE v1 grad.z", eeGrad[5], -0.4*wantNEE, 1e-5)
	assertNear(t, "EE v2 grad.z", eeGrad[8], 0.5*wantNEE, 1e-5)
	assertNear(t, "EE v3 grad.z", eeGrad[11], 0.5*wantNEE, 1e-5)

	// BuildContactPlanes: Verify Divide midpoint planes separate side A and side B.
	contactPlanes := []any{[]float64{0, 0, 0, 0}, []float64{0, 0, 0, 0}}
	plMem := &run.Memory{Vars: map[string]any{
		"params": map[string]any{
			"contactCount": int64(1), "_pad0": int64(0), "_pad1": int64(0), "_pad2": int64(0),
			"queryRadius": 0.5, "margin": 0.0, "_pad3": 0.0, "_pad4": 0.0,
		},
		"pos": vtPos, "contact_v": u32Slice(0, 1, 2, 3), "contact_kind": u32Slice(0),
		"contact_planes": contactPlanes,
	}}
	if err := run.Run(plMod, "build_contact_planes", 1, plMem); err != nil {
		t.Fatal(err)
	}
	plA := contactPlanes[0].([]float64)
	plB := contactPlanes[1].([]float64)
	// Midpoint between z=0.2 and z=0.0 is z=0.1 => side A: z >= 0.1, side B: -z >= -0.1.
	assertNear(t, "plane A normal.z", plA[2], 1.0, 1e-6)
	assertNear(t, "plane A offset", plA[3], 0.1, 1e-6)
	assertNear(t, "plane B normal.z", plB[2], -1.0, 1e-6)
	assertNear(t, "plane B offset", plB[3], -0.1, 1e-6)

	// General 3D finite-difference check on a tilted VT pair (all 12 DOFs) and skew 3D EE pair (all 12 DOFs).
	vtDistEnergy := func(p []float64) float64 {
		v := func(k int) [3]float64 { return [3]float64{p[k*3], p[k*3+1], p[k*3+2]} }
		sub := func(a, b [3]float64) [3]float64 { return [3]float64{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
		dot := func(a, b [3]float64) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
		x0, a, b, c := v(0), v(1), v(2), v(3)
		ab, ac, ap := sub(b, a), sub(c, a), sub(x0, a)
		// Solve 2x2 least squares for interior projection onto triangle plane (guaranteed interior for test config).
		m00, m01, m11 := dot(ab, ab), dot(ab, ac), dot(ac, ac)
		r0, r1 := dot(ab, ap), dot(ac, ap)
		det := m00*m11 - m01*m01
		wb := (m11*r0 - m01*r1) / det
		wc := (m00*r1 - m01*r0) / det
		wa := 1 - wb - wc
		q := [3]float64{wa*a[0] + wb*b[0] + wc*c[0], wa*a[1] + wb*b[1] + wc*c[1], wa*a[2] + wb*b[2] + wc*c[2]}
		r := sub(x0, q)
		d := math.Sqrt(dot(r, r))
		if d >= rc {
			return 0
		}
		g := rc - d
		return kc * g * g * g
	}
	tiltedVT := []float64{
		0.38, 0.42, 0.25,
		0.0, 0.0, 0.0,
		1.1, 0.2, 0.1,
		0.1, 1.0, -0.15,
	}
	vtFDGrad := make([]float64, 12)
	vtMemFD := &run.Memory{Vars: map[string]any{
		"params": map[string]any{
			"vertCount": int64(4), "_pad0": int64(0), "_pad1": int64(0), "_pad2": int64(0),
			"kc": kc, "muF": 0.0, "rc": rc, "frictionEps": 0.02,
		},
		"pos": tiltedVT, "pos_prev": tiltedVT,
		"contact_row_ptr":    u32Slice(0, 1, 2, 3, 4),
		"contact_inc_idx":    u32Slice(0, 0, 0, 0),
		"contact_local_slot": u32Slice(0, 1, 2, 3),
		"contact_v":          u32Slice(0, 1, 2, 3),
		"contact_kind":       u32Slice(0),
		"grad":               vtFDGrad,
	}}
	if err := run.Run(mcMod, "grad_mesh_contact", 4, vtMemFD); err != nil {
		t.Fatal(err)
	}
	wantVTFD := make([]float64, 12)
	eps := 1e-5
	for d := 0; d < 12; d++ {
		pP := append([]float64(nil), tiltedVT...)
		pM := append([]float64(nil), tiltedVT...)
		pP[d] += eps
		pM[d] -= eps
		wantVTFD[d] = (vtDistEnergy(pP) - vtDistEnergy(pM)) / (2 * eps)
	}
	assertRelNearVec(t, "tilted VT 3D contact FD", vtFDGrad, wantVTFD, 1e-4, 1e-6)

	// Skew 3D EE pair finite-difference check across all 12 DOFs.
	eeDistEnergy := func(p []float64) float64 {
		v := func(k int) [3]float64 { return [3]float64{p[k*3], p[k*3+1], p[k*3+2]} }
		sub := func(a, b [3]float64) [3]float64 { return [3]float64{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
		dot := func(a, b [3]float64) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
		x0, x1, x2, x3 := v(0), v(1), v(2), v(3)
		d1, d2, r := sub(x1, x0), sub(x3, x2), sub(x0, x2)
		aa, bb, ee, cc, ff := dot(d1, d1), dot(d1, d2), dot(d2, d2), dot(d1, r), dot(d2, r)
		den := aa*ee - bb*bb
		s := (bb*ff - cc*ee) / den
		tt := (aa*ff - bb*cc) / den
		pA := [3]float64{x0[0] + s*d1[0], x0[1] + s*d1[1], x0[2] + s*d1[2]}
		pB := [3]float64{x2[0] + tt*d2[0], x2[1] + tt*d2[1], x2[2] + tt*d2[2]}
		diff := sub(pA, pB)
		d := math.Sqrt(dot(diff, diff))
		if d >= rc {
			return 0
		}
		g := rc - d
		return kc * g * g * g
	}
	skewEE := []float64{
		0.0, 0.0, 0.18,
		1.0, 0.15, 0.22,
		0.45, -0.45, -0.02,
		0.55, 0.65, 0.05,
	}
	eeFDGrad := make([]float64, 12)
	eeMemFD := &run.Memory{Vars: map[string]any{
		"params": map[string]any{
			"vertCount": int64(4), "_pad0": int64(0), "_pad1": int64(0), "_pad2": int64(0),
			"kc": kc, "muF": 0.0, "rc": rc, "frictionEps": 0.02,
		},
		"pos": skewEE, "pos_prev": skewEE,
		"contact_row_ptr":    u32Slice(0, 1, 2, 3, 4),
		"contact_inc_idx":    u32Slice(0, 0, 0, 0),
		"contact_local_slot": u32Slice(0, 1, 2, 3),
		"contact_v":          u32Slice(0, 1, 2, 3),
		"contact_kind":       u32Slice(1),
		"grad":               eeFDGrad,
	}}
	if err := run.Run(mcMod, "grad_mesh_contact", 4, eeMemFD); err != nil {
		t.Fatal(err)
	}
	wantEEFD := make([]float64, 12)
	for d := 0; d < 12; d++ {
		pP := append([]float64(nil), skewEE...)
		pM := append([]float64(nil), skewEE...)
		pP[d] += eps
		pM[d] -= eps
		wantEEFD[d] = (eeDistEnergy(pP) - eeDistEnergy(pM)) / (2 * eps)
	}
	assertRelNearVec(t, "skew EE 3D contact FD", eeFDGrad, wantEEFD, 1e-4, 1e-6)
}

// --- 8. DATTruncateAndUpdate + ScaleStateReduce ---

func TestDeformableDATTruncateAndScaleReduce(t *testing.T) {
	datMod, err := DATTruncateAndUpdate()
	if err != nil {
		t.Fatal(err)
	}
	redMod, err := ScaleStateReduce()
	if err != nil {
		t.Fatal(err)
	}

	// 3 vertices:
	// v0 at (0, 0.5, 0) with floor separating plane y >= 0, candidate dx=(0.4, -2.0, 0) -> truncated to gamma=0.85!
	// v1 at (0, 0, 0), anchor at (0, 0, 0), no planes, queryRadius=1.0 (rAllow=0.425), candidate dx=(2.0, 0, 0) -> anchor-ball clamped!
	// v2 pinned (inv_mass=0), candidate dx=(5, 5, 5) -> must not move!
	pos := []float64{
		0.0, 0.5, 0.0,
		0.0, 0.0, 0.0,
		1.0, 2.0, 3.0,
	}
	posAnchor := append([]float64(nil), pos...)
	dxPred := []float64{
		0.4, -2.0, 0.0,
		2.0, 0.0, 0.0,
		5.0, 5.0, 5.0,
	}
	grad := []float64{
		3.0, 4.0, 0.0,
		0.0, 6.0, 0.0,
		9.0, 9.0, 9.0,
	}
	invMass := []float64{1.0, 1.0, 0.0}
	planeRowPtr := u32Slice(0, 1, 1, 1)
	planes := []any{[]float64{0.0, 1.0, 0.0, 0.0}}
	gradHist := make([]float64, 27)
	dxHist := make([]float64, 27)
	vertMetrics := []any{[]float64{0, 0, 0, 0}, []float64{0, 0, 0, 0}, []float64{0, 0, 0, 0}}

	gamma := 0.85
	rq := 1.0
	datMem := &run.Memory{Vars: map[string]any{
		"params": map[string]any{
			"vertCount": int64(3), "useAnchorLimit": int64(1), "_pad0": int64(0), "_pad1": int64(0),
			"gamma": gamma, "queryRadius": rq, "stepScale": 1.0, "_pad2": 0.0,
		},
		"pos": pos, "pos_anchor": posAnchor, "dx_pred": dxPred, "grad": grad,
		"inv_mass": invMass, "plane_row_ptr": planeRowPtr, "planes": planes,
		"grad_hist": gradHist, "dx_hist": dxHist, "vert_metrics": vertMetrics,
	}}
	if err := run.Run(datMod, "dat_truncate_and_update", 3, datMem); err != nil {
		t.Fatal(err)
	}

	// v0: alpha_plane = 0.85 * 0.5 / 2.0 = 0.2125.
	// At alpha=0.2125, |dx| = 0.2125 * sqrt(0.16 + 4) = 0.4334 > rAllow = 0.425, so anchor ball clamps slightly further!
	// Verify BOTH zero penetration (y > 0) AND anchor allowance <= 0.5*gamma*rq!
	rAllow := 0.5 * gamma * rq
	if pos[1] <= 0.0 {
		t.Fatalf("DAT failed to prevent plane penetration: v0.y = %v <= 0", pos[1])
	}
	d0 := math.Hypot(pos[0]-posAnchor[0], pos[1]-posAnchor[1])
	if d0 > rAllow+1e-5 {
		t.Errorf("v0 anchor displacement = %v > rAllow %v", d0, rAllow)
	}
	// v1: clamped strictly to rAllow = 0.425 along +x.
	assertNear(t, "v1 anchor-clamped x", pos[3], rAllow, 1e-5)
	// v2: pinned -> immobile.
	assertNear(t, "v2 pinned x", pos[6], 1.0, 1e-6)
	assertNear(t, "v2 pinned y", pos[7], 2.0, 1e-6)
	assertNear(t, "v2 pinned z", pos[8], 3.0, 1e-6)

	// Run two more iterations to verify K_his = 3 ring shift without anchor clamping.
	datMem.Vars["params"].(map[string]any)["useAnchorLimit"] = int64(0)
	pos[0], pos[1], pos[2] = 0.0, 0.5, 0.0
	dxPred[0], dxPred[1], dxPred[2] = 0.0, -2.0, 0.0
	grad[0], grad[1], grad[2] = 10.0, 0.0, 0.0
	if err := run.Run(datMod, "dat_truncate_and_update", 3, datMem); err != nil {
		t.Fatal(err)
	}
	// Without anchor limit, exact plane truncation: y_new = (1 - 0.85) * 0.5 = 0.075!
	assertNear(t, "v0 pure DAT plane y_new", pos[1], (1.0-gamma)*0.5, 1e-6)
	assertNear(t, "grad_hist slot0 (iter2)", gradHist[0], 10.0, 1e-6)
	assertNear(t, "grad_hist slot1 (iter1)", gradHist[3], 3.0, 1e-6)
	assertNear(t, "dx_hist slot0.y (iter2)", dxHist[1], -gamma*0.5, 1e-6)

	// Run 3rd iteration -> verify slot0 -> slot1 -> slot2 shift.
	grad[0], grad[1], grad[2] = 20.0, 0.0, 0.0
	if err := run.Run(datMod, "dat_truncate_and_update", 3, datMem); err != nil {
		t.Fatal(err)
	}
	assertNear(t, "grad_hist slot0 (iter3)", gradHist[0], 20.0, 1e-6)
	assertNear(t, "grad_hist slot1 (iter2)", gradHist[3], 10.0, 1e-6)
	assertNear(t, "grad_hist slot2 (iter1)", gradHist[6], 3.0, 1e-6)
	if pos[1] <= 0.0 {
		t.Errorf("iter3 penetrated plane: y = %v", pos[1])
	}

	// Reduce vert_metrics into scale_state[4] on a 64-lane workgroup!
	scaleState := []float64{1.0, 0.0, 0.0, 0.0}
	redMem := &run.Memory{Vars: map[string]any{
		"params": map[string]any{
			"vertCount": int64(3), "resetScale": int64(1), "_pad0": int64(0), "_pad1": int64(0),
			"minScale": 0.01, "maxScale": 1000.0, "emaBeta": 0.5, "_pad2": 0.0,
		},
		"vert_metrics": vertMetrics,
		"scale_state":  scaleState,
	}}
	if err := run.Run(redMod, "scale_state_reduce", 64, redMem); err != nil {
		t.Fatal(err)
	}
	// Expected rms_grad = sqrt((20^2 + 6^2 + 0) / (3*3)) = sqrt(436 / 9).
	wantRMS := math.Sqrt(436.0 / 9.0)
	assertNear(t, "scale_state[0] s_curr", scaleState[0], wantRMS, 1e-5)
	assertNear(t, "scale_state[1] rms_curr", scaleState[1], wantRMS, 1e-5)
	// Max anchor displacement across the 3 vertices should be positive and match vert_metrics max.
	wantMaxDisp := math.Max(vertMetrics[0].([]float64)[0], vertMetrics[1].([]float64)[0])
	assertNear(t, "scale_state[2] max_anchor_disp", scaleState[2], wantMaxDisp, 1e-5)
	if scaleState[3] <= 0.0 || scaleState[3] > 1.0 {
		t.Errorf("scale_state[3] trunc_ratio = %v, want in (0, 1]", scaleState[3])
	}
}

// --- 9. VelocityAndNormalUpdate (Curved 3D Octahedron Normal Check) ---

func TestDeformableVelocityAndNormalUpdate(t *testing.T) {
	mod, err := VelocityAndNormalUpdate()
	if err != nil {
		t.Fatal(err)
	}
	// Regular unit octahedron: 6 vertices, 8 outward CCW triangles.
	// Exact area-weighted vertex normal at each vertex equals its unit position vector!
	pos := []float64{
		1, 0, 0, // 0: +X
		-1, 0, 0, // 1: -X
		0, 1, 0, // 2: +Y
		0, -1, 0, // 3: -Y
		0, 0, 1, // 4: +Z
		0, 0, -1, // 5: -Z
	}
	posPrev := make([]float64, len(pos))
	for i := range pos {
		posPrev[i] = pos[i] - 0.05 // uniform +0.05 displacement in every coord
	}
	tris := []uint32{
		// Top (+Y) hemisphere:
		2, 4, 0,
		2, 0, 5,
		2, 5, 1,
		2, 1, 4,
		// Bottom (-Y) hemisphere:
		3, 0, 4,
		3, 5, 0,
		3, 1, 5,
		3, 4, 1,
	}
	// Build CSR incidence inline for the 6 vertices.
	rowPtr := []uint32{0}
	var incIdx []uint32
	for v := uint32(0); v < 6; v++ {
		for ti := uint32(0); ti < 8; ti++ {
			if tris[ti*3] == v || tris[ti*3+1] == v || tris[ti*3+2] == v {
				incIdx = append(incIdx, ti)
			}
		}
		rowPtr = append(rowPtr, uint32(len(incIdx)))
	}

	vel := make([]float64, 18)
	normals := make([]float64, 18)
	mem := &run.Memory{Vars: map[string]any{
		"params": map[string]any{
			"vertCount": int64(6), "_pad0": int64(0), "_pad1": int64(0), "_pad2": int64(0),
			"invDt": 100.0, "_pad3": 0.0, "_pad4": 0.0, "_pad5": 0.0,
		},
		"pos": pos, "pos_prev": posPrev,
		"tri_row_ptr": u32Slice(rowPtr...), "tri_inc_idx": u32Slice(incIdx...), "tri_v": u32Slice(tris...),
		"vel": vel, "normals": normals,
	}}
	if err := run.Run(mod, "velocity_normal_update", 6, mem); err != nil {
		t.Fatal(err)
	}

	for v := 0; v < 6; v++ {
		for c := 0; c < 3; c++ {
			assertNear(t, "vel", vel[v*3+c], 5.0, 1e-5)
		}
		nx, ny, nz := normals[v*3], normals[v*3+1], normals[v*3+2]
		nLen := math.Sqrt(nx*nx + ny*ny + nz*nz)
		assertNear(t, "unit normal length", nLen, 1.0, 1e-6)
		// Outward normal at octahedron vertex v equals pos[v] exactly.
		assertNear(t, "normal.x", nx, pos[v*3], 1e-6)
		assertNear(t, "normal.y", ny, pos[v*3+1], 1e-6)
		assertNear(t, "normal.z", nz, pos[v*3+2], 1e-6)
	}
}

// --- 10. StrainWrinkle (Membrane Principal Strain, Crease Micro-AO & Speed) ---

func TestDeformableStrainWrinkle(t *testing.T) {
	mod, err := StrainWrinkle()
	if err != nil {
		t.Fatal(err)
	}
	normMod, err := VelocityAndNormalUpdate()
	if err != nil {
		t.Fatal(err)
	}

	// 4-vertex, 2-triangle patch on XZ plane (normals +Y) hinged along (v0, v1):
	//   v0=(0,0,0), v1=(0,0,1), v2=(-1,0,0), v3=(+1,0,0)
	//   T0=(0,1,3): e1=(0,0,1), e2=(1,0,0) -> Dm = I_2, DmInv = I_2
	//   T1=(0,2,1): e1=(-1,0,0), e2=(0,0,1) -> Dm = I_2, DmInv = I_2
	restPos := []float64{
		0, 0, 0,
		0, 0, 1,
		-1, 0, 0,
		1, 0, 0,
	}
	triRowPtr := u32Slice(0, 2, 4, 5, 6)
	triIncIdx := u32Slice(0, 1, 0, 1, 1, 0)
	triV := u32Slice(0, 1, 3, 0, 2, 1)
	triDmInv := []float64{
		1, 0, 0, 1,
		1, 0, 0, 1,
	}
	// 1-ring CSR neighbors: v0:{1,2,3}, v1:{0,2,3}, v2:{0,1}, v3:{0,1}
	csrRowPtr := u32Slice(0, 3, 6, 8, 10)
	csrColIdx := u32Slice(1, 2, 3, 0, 2, 3, 0, 1, 0, 1)

	computeNormals := func(pos []float64) []float64 {
		vel := make([]float64, len(pos))
		norms := make([]float64, len(pos))
		mem := &run.Memory{Vars: map[string]any{
			"params": map[string]any{
				"vertCount": int64(4), "_pad0": int64(0), "_pad1": int64(0), "_pad2": int64(0),
				"invDt": 60.0, "_pad3": 0.0, "_pad4": 0.0, "_pad5": 0.0,
			},
			"pos": pos, "pos_prev": pos,
			"tri_row_ptr": triRowPtr, "tri_inc_idx": triIncIdx, "tri_v": triV,
			"vel": vel, "normals": norms,
		}}
		if err := run.Run(normMod, "velocity_normal_update", 4, mem); err != nil {
			t.Fatal(err)
		}
		return norms
	}

	runStrain := func(pos, posPrev, norms []float64, invDt float64, opts run.Options) []float64 {
		strainAO := make([]float64, 16)
		mem := &run.Memory{Vars: map[string]any{
			"params": map[string]any{
				"vertCount": int64(4), "_pad0": int64(0), "_pad1": int64(0), "_pad2": int64(0),
				"wrinkleGain": 1.0, "stretchGain": 1.0, "aoStrength": 1.0, "invDt": invDt,
			},
			"pos":         pos,
			"pos_prev":    posPrev,
			"normals":     norms,
			"tri_row_ptr": triRowPtr,
			"tri_inc_idx": triIncIdx,
			"tri_v":       triV,
			"tri_dm_inv":  triDmInv,
			"csr_row_ptr": csrRowPtr,
			"csr_col_idx": csrColIdx,
			"strain_ao":   strainAO,
		}}
		if err := run.RunWith(mod, "strain_wrinkle", 4, mem, opts); err != nil {
			t.Fatal(err)
		}
		return strainAO
	}

	// 1. Rest flat triangle patch -> compression==0, stretch==0, crease_ao==1.0, speed==0.
	flatNormals := computeNormals(restPos)
	restOut := runStrain(restPos, restPos, flatNormals, 60.0, run.Options{})
	for v := 0; v < 4; v++ {
		assertNear(t, "rest compression", restOut[v*4+0], 0.0, 1e-6)
		assertNear(t, "rest stretch", restOut[v*4+1], 0.0, 1e-6)
		assertNear(t, "rest crease_ao", restOut[v*4+2], 1.0, 1e-6)
		assertNear(t, "rest speed", restOut[v*4+3], 0.0, 1e-6)
	}

	// 2. Compressed triangle patch (0.75x scale along X) -> compression > 0.2, stretch == 0.
	compPos := append([]float64(nil), restPos...)
	for v := 0; v < 4; v++ {
		compPos[v*3] *= 0.75
	}
	compOut := runStrain(compPos, compPos, flatNormals, 60.0, run.Options{})
	compOutF32 := runStrain(compPos, compPos, flatNormals, 60.0, run.Options{Float32: true})
	for v := 0; v < 4; v++ {
		if compOut[v*4+0] <= 0.2 {
			t.Errorf("compressed v%d compression = %v, want > 0.2", v, compOut[v*4+0])
		}
		assertNear(t, "compressed compression (exact 0.25)", compOut[v*4+0], 0.25, 1e-6)
		assertNear(t, "compressed compression (f32)", compOutF32[v*4+0], 0.25, 1e-5)
		assertNear(t, "compressed stretch", compOut[v*4+1], 0.0, 1e-6)
		assertNear(t, "compressed crease_ao", compOut[v*4+2], 1.0, 1e-6)
	}

	// 3. Stretched triangle patch (1.35x scale along X) -> stretch > 0.3, compression == 0.
	stretchPos := append([]float64(nil), restPos...)
	for v := 0; v < 4; v++ {
		stretchPos[v*3] *= 1.35
	}
	stretchOut := runStrain(stretchPos, stretchPos, flatNormals, 60.0, run.Options{})
	stretchOutF32 := runStrain(stretchPos, stretchPos, flatNormals, 60.0, run.Options{Float32: true})
	for v := 0; v < 4; v++ {
		assertNear(t, "stretched compression", stretchOut[v*4+0], 0.0, 1e-6)
		if stretchOut[v*4+1] <= 0.3 {
			t.Errorf("stretched v%d stretch = %v, want > 0.3", v, stretchOut[v*4+1])
		}
		assertNear(t, "stretched stretch (exact 0.35)", stretchOut[v*4+1], 0.35, 1e-6)
		assertNear(t, "stretched stretch (f32)", stretchOutF32[v*4+1], 0.35, 1e-5)
		assertNear(t, "stretched crease_ao", stretchOut[v*4+2], 1.0, 1e-6)
	}

	// 4. Folded concave V-crease (45 deg lift on both wings around hinge (v0, v1))
	//    -> crease_ao < 0.9 at hinge vertices (strictly darker than flat 1.0),
	//       while pure rigid fold keeps membrane compression/stretch == 0.
	s45 := math.Sqrt(0.5)
	concavePos := []float64{
		0, 0, 0,
		0, 0, 1,
		-s45, s45, 0,
		s45, s45, 0,
	}
	concaveNormals := computeNormals(concavePos)
	concaveOut := runStrain(concavePos, concavePos, concaveNormals, 60.0, run.Options{})
	if concaveOut[0*4+2] >= 0.9 || concaveOut[1*4+2] >= 0.9 {
		t.Errorf("concave V-crease crease_ao = (v0:%.4f, v1:%.4f), want < 0.9", concaveOut[0*4+2], concaveOut[1*4+2])
	}
	if concaveOut[0*4+2] < 0.2 || concaveOut[1*4+2] < 0.2 {
		t.Errorf("concave V-crease crease_ao below floor 0.2: (v0:%.4f, v1:%.4f)", concaveOut[0*4+2], concaveOut[1*4+2])
	}
	assertNear(t, "isometric V-crease v0 compression", concaveOut[0*4+0], 0.0, 1e-5)
	assertNear(t, "isometric V-crease v0 stretch", concaveOut[0*4+1], 0.0, 1e-5)

	// Convex ridge fold (wings bent downward -Y) stays unoccluded (crease_ao == 1.0).
	convexPos := []float64{
		0, 0, 0,
		0, 0, 1,
		-s45, -s45, 0,
		s45, -s45, 0,
	}
	convexNormals := computeNormals(convexPos)
	convexOut := runStrain(convexPos, convexPos, convexNormals, 60.0, run.Options{})
	assertNear(t, "convex ridge v0 crease_ao", convexOut[0*4+2], 1.0, 1e-6)

	// 5. Moving vertex -> exact speed = |pos - pos_prev| / dt.
	dt := 1.0 / 60.0
	movingPos := append([]float64(nil), restPos...)
	movingPos[0] += 0.03
	movingPos[1] += 0.04
	// |pos[0] - pos_prev[0]| = sqrt(0.03^2 + 0.04^2) = 0.05 -> speed = 0.05 / (1/60) = 3.0.
	moveOut := runStrain(movingPos, restPos, flatNormals, 1.0/dt, run.Options{})
	assertNear(t, "moving v0 exact speed", moveOut[0*4+3], 0.05/dt, 1e-5)
	assertNear(t, "stationary v1 speed", moveOut[1*4+3], 0.0, 1e-6)
	assertNear(t, "stationary v2 speed", moveOut[2*4+3], 0.0, 1e-6)
	assertNear(t, "stationary v3 speed", moveOut[3*4+3], 0.0, 1e-6)
	t.Logf("StrainWrinkle verified: rest=(%.2f,%.2f,%.2f,%.2f) comp=%.4f stretch=%.4f concaveAO=(v0:%.4f,v1:%.4f) convexAO=%.4f speed=%.4f",
		restOut[0], restOut[1], restOut[2], restOut[3],
		compOut[0], stretchOut[1], concaveOut[2], concaveOut[6], convexOut[2], moveOut[3])
}
