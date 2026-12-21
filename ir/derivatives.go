package ir

import "fmt"

// DerivativeOp identifies a screen-space derivative or normal-construction helper.
type DerivativeOp string

const (
	// DPDX computes the partial derivative with respect to screen-space x.
	DPDX DerivativeOp = "dpdx"
	// DPDY computes the partial derivative with respect to screen-space y.
	DPDY DerivativeOp = "dpdy"
	// FWidth computes the sum of the absolute screen-space partial derivatives.
	FWidth DerivativeOp = "fwidth"
	// NormalFromHeight derives a perturbed normal from a screen-space height field.
	NormalFromHeight DerivativeOp = "normalFromHeight"
	// DisplaceNormal derives a normal from finite-difference height samples.
	DisplaceNormal DerivativeOp = "displaceNormal"
)

// ValidateDerivativeOp reports whether op is a supported derivative operation.
func ValidateDerivativeOp(op DerivativeOp) error {
	switch op {
	case DPDX, DPDY, FWidth, NormalFromHeight, DisplaceNormal:
		return nil
	default:
		return fmt.Errorf("unsupported derivative operation %q", op)
	}
}
