package wgsl

import (
	"fmt"

	"m31labs.dev/selena/emit/internal"
	"m31labs.dev/selena/ir"
)

// wideElement returns the 16 byte WGSL storage type and the accessor that
// reads the value back, for an array element type whose own WGSL size is
// smaller than the 16 byte stride the descriptor reports. WGSL requires the
// element stride of an array in the uniform address space to be a multiple of
// 16, so array<f32, N> does not validate there. ok is false for other types.
func wideElement(t ir.Type) (typ, accessor string, ok bool) {
	switch t {
	case ir.Float:
		return "vec4<f32>", ".x", true
	case ir.Int:
		return "vec4<i32>", ".x", true
	case ir.Uint:
		return "vec4<u32>", ".x", true
	case ir.Vec2:
		return "vec4<f32>", ".xy", true
	}
	return "", "", false
}

// arrayFieldType spells the WGSL type of a uniform array member. Narrow
// elements widen to vec4 so the stride is the descriptor's 16 bytes.
func arrayFieldType(au ir.ArrayBinding) string {
	elem := typeName(au.ElemType)
	if au.Count > 1 {
		if w, _, ok := wideElement(au.ElemType); ok {
			elem = w
		}
	}
	return fmt.Sprintf("array<%s, %d>", elem, au.Count)
}

// wideArrayUniforms maps each widened uniform array to its read accessor.
func wideArrayUniforms(m ir.Module) map[string]string {
	var set map[string]string
	for _, au := range m.ArrayUniforms {
		if _, acc, ok := wideElement(au.ElemType); ok && au.Count > 1 {
			if set == nil {
				set = map[string]string{}
			}
			set[au.Name] = acc
		}
	}
	return set
}

// qualified builds the struct-qualified resolver for one stage and marks the
// widened uniform arrays.
func qualified(m ir.Module, fragment bool) internal.Resolver {
	r := internal.NewQualified(prismDialect, m, fragment)
	r.WideArrays = wideArrayUniforms(m)
	return r
}
