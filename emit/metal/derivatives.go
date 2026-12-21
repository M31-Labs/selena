package metal

import (
	"fmt"

	"m31labs.dev/selena/ir"
)

// EmitDerivativeOp returns the Metal builtin or helper function name for op.
func EmitDerivativeOp(op ir.DerivativeOp) (string, error) {
	if err := ir.ValidateDerivativeOp(op); err != nil {
		return "", err
	}
	switch op {
	case ir.DPDX:
		return "dfdx", nil
	case ir.DPDY:
		return "dfdy", nil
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
	return `float3 normalFromHeight(float3 worldPos, float3 worldNormal, float height, float strength) {
  float3 dPosDx = dfdx(worldPos);
  float3 dPosDy = dfdy(worldPos);
  float dHeightDx = dfdx(height);
  float dHeightDy = dfdy(height);
  float3 surfGrad = (cross(dPosDy, worldNormal) * dHeightDx + cross(worldNormal, dPosDx) * dHeightDy) / dot(dPosDx, cross(dPosDy, worldNormal));
  return normalize(worldNormal - strength * surfGrad);
}`
}

// EmitDisplaceNormal returns a finite-difference normal helper for displaced surfaces.
func EmitDisplaceNormal() string {
	return `float3 displaceNormal(float3 p, float3 tangent, float3 bitangent, float h0, float hU, float hV, float eps) {
  float3 baseNormal = normalize(cross(tangent, bitangent));
  float3 p0 = p + baseNormal * h0;
  float3 pU = p + tangent * eps + baseNormal * hU;
  float3 pV = p + bitangent * eps + baseNormal * hV;
  return normalize(cross(pU - p0, pV - p0));
}`
}

// EmitNormalFromHeightHelper is an explicitly named alias for EmitNormalFromHeight.
func EmitNormalFromHeightHelper() string { return EmitNormalFromHeight() }

// EmitDisplaceNormalHelper is an explicitly named alias for EmitDisplaceNormal.
func EmitDisplaceNormalHelper() string { return EmitDisplaceNormal() }
