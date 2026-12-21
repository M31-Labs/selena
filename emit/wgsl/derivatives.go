package wgsl

import (
	"fmt"

	"m31labs.dev/selena/ir"
)

// EmitDerivativeOp returns the WGSL builtin or helper function name for op.
func EmitDerivativeOp(op ir.DerivativeOp) (string, error) {
	if err := ir.ValidateDerivativeOp(op); err != nil {
		return "", err
	}
	switch op {
	case ir.DPDX:
		return "dpdx", nil
	case ir.DPDY:
		return "dpdy", nil
	case ir.FWidth:
		return "fwidth", nil
	case ir.NormalFromHeight:
		return "normalFromHeight", nil
	case ir.DisplaceNormal:
		return "displaceNormal", nil
	default:
		return "", fmt.Errorf("unsupported derivative operation %q", op)
	}
}

// EmitNormalFromHeight returns Mikkelsen's screen-space surface-gradient normal helper.
func EmitNormalFromHeight() string {
	return `fn normalFromHeight(worldPos: vec3<f32>, worldNormal: vec3<f32>, height: f32, strength: f32) -> vec3<f32> {
  let dPosDx = dpdx(worldPos);
  let dPosDy = dpdy(worldPos);
  let dHeightDx = dpdx(height);
  let dHeightDy = dpdy(height);
  let surfGrad = (cross(dPosDy, worldNormal) * dHeightDx + cross(worldNormal, dPosDx) * dHeightDy) / dot(dPosDx, cross(dPosDy, worldNormal));
  return normalize(worldNormal - strength * surfGrad);
}`
}

// EmitDisplaceNormal returns a finite-difference normal helper for displaced surfaces.
func EmitDisplaceNormal() string {
	return `fn displaceNormal(p: vec3<f32>, tangent: vec3<f32>, bitangent: vec3<f32>, h0: f32, hU: f32, hV: f32, eps: f32) -> vec3<f32> {
  let baseNormal = normalize(cross(tangent, bitangent));
  let p0 = p + baseNormal * h0;
  let pU = p + tangent * eps + baseNormal * hU;
  let pV = p + bitangent * eps + baseNormal * hV;
  return normalize(cross(pU - p0, pV - p0));
}`
}

// EmitNormalFromHeightHelper is an explicitly named alias for EmitNormalFromHeight.
func EmitNormalFromHeightHelper() string { return EmitNormalFromHeight() }

// EmitDisplaceNormalHelper is an explicitly named alias for EmitDisplaceNormal.
func EmitDisplaceNormalHelper() string { return EmitDisplaceNormal() }
