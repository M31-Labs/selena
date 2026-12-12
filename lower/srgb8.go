package lower

import (
	"math"

	"m31labs.dev/selena/hir"
	"m31labs.dev/selena/ir"
)

// srgb8Call validates a srgb8(r, g, b[, a]) call. Channels must be finite
// whole-valued literals in 0...255 (hir.Lit, hir.IntLit, or hir.UintLit);
// runtime references and any other expression are rejected. When dst is
// non-nil it also decodes into dst[:len(call.Args)]: RGB channels are
// sRGB-decoded, alpha is linear straight (byte/255), each result rounded to
// f32 exactly once. When dst is nil (type checking) it validates only: no
// conversion and no allocation.
func srgb8Call(call hir.Call, dst *[4]float32) (ir.Type, error) {
	if len(call.Args) != 3 && len(call.Args) != 4 {
		return "", diagnostic(CodeInvalidCall, call.Span, "srgb8 expects 3 or 4 arguments, got %d", len(call.Args))
	}
	for i, arg := range call.Args {
		b, ok := srgb8Channel(arg)
		if !ok {
			return "", diagnostic(CodeInvalidCall, hir.ExprSpan(arg), "srgb8 argument %d must be a whole-valued literal channel in 0...255", i+1)
		}
		if dst != nil {
			if i < 3 {
				dst[i] = float32(srgb8Linear(b))
			} else {
				dst[i] = float32(b / 255)
			}
		}
	}
	if len(call.Args) == 4 {
		return ir.Vec4, nil
	}
	return ir.Vec3, nil
}

func srgb8Channel(e hir.Expr) (float64, bool) {
	switch x := e.(type) {
	case hir.Lit:
		v := x.Value
		if math.IsNaN(v) || math.IsInf(v, 0) || v != math.Trunc(v) || v < 0 || v > 255 {
			return 0, false
		}
		return v, true
	case hir.IntLit:
		if x.Value < 0 || x.Value > 255 {
			return 0, false
		}
		return float64(x.Value), true
	case hir.UintLit:
		if x.Value > 255 {
			return 0, false
		}
		return float64(x.Value), true
	default:
		return 0, false
	}
}

func srgb8Linear(b float64) float64 {
	s := b / 255
	if s <= 0.04045 {
		return s / 12.92
	}
	return math.Pow((s+0.055)/1.055, 2.4)
}
