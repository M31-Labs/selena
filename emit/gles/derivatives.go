package gles

import (
	"fmt"

	"m31labs.dev/selena/ir"
)

// EmitDerivativeOp returns the GLSL ES builtin or helper function name for op.
func EmitDerivativeOp(op ir.DerivativeOp) (string, error) {
	if err := ir.ValidateDerivativeOp(op); err != nil {
		return "", err
	}
	switch op {
	case ir.DPDX:
		return "dFdx", nil
	case ir.DPDY:
		return "dFdy", nil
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
	return `vec3 normalFromHeight(vec3 worldPos, vec3 worldNormal, float height, float strength) {
  vec3 dPosDx = dFdx(worldPos);
  vec3 dPosDy = dFdy(worldPos);
  float dHeightDx = dFdx(height);
  float dHeightDy = dFdy(height);
  vec3 surfGrad = (cross(dPosDy, worldNormal) * dHeightDx + cross(worldNormal, dPosDx) * dHeightDy) / dot(dPosDx, cross(dPosDy, worldNormal));
  return normalize(worldNormal - strength * surfGrad);
}`
}

// EmitDisplaceNormal returns a finite-difference normal helper for displaced surfaces.
func EmitDisplaceNormal() string {
	return `vec3 displaceNormal(vec3 p, vec3 tangent, vec3 bitangent, float h0, float hU, float hV, float eps) {
  vec3 baseNormal = normalize(cross(tangent, bitangent));
  vec3 p0 = p + baseNormal * h0;
  vec3 pU = p + tangent * eps + baseNormal * hU;
  vec3 pV = p + bitangent * eps + baseNormal * hV;
  return normalize(cross(pU - p0, pV - p0));
}`
}

// EmitNormalFromHeightHelper is an explicitly named alias for EmitNormalFromHeight.
func EmitNormalFromHeightHelper() string { return EmitNormalFromHeight() }

// EmitDisplaceNormalHelper is an explicitly named alias for EmitDisplaceNormal.
func EmitDisplaceNormalHelper() string { return EmitDisplaceNormal() }
