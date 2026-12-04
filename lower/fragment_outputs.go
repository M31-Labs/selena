package lower

import (
	"fmt"
	"sort"
	"strings"

	"m31labs.dev/selena/bindings"
	"m31labs.dev/selena/hir"
	"m31labs.dev/selena/ir"
)

// MaxFragmentOutputs is the portable WebGL 2 / WebGPU compatibility limit.
// OpenGL ES 3.0 table 6.28 guarantees four draw buffers; WebGPU guarantees
// at least four in compatibility mode. See docs/language-guide.md.
const MaxFragmentOutputs = 4

const CodeInvalidOutput = "SEL1009"

func checkFragmentOutputs(m hir.Material) error {
	if len(m.FragmentOutputs) == 0 {
		if m.Surface.Returns == "Fragment" {
			return diagnostic(CodeInvalidOutput, m.Surface.Span, "Fragment requires output or depth declarations")
		}
		return nil
	}
	if m.Kind != "" && m.Kind != hir.KindMesh && m.Kind != hir.KindScreen {
		return diagnostic(CodeInvalidOutput, m.FragmentOutputs[0].Span,
			"fragment outputs (including depth) are supported only by mesh and screen materials, not %s", m.Kind)
	}
	if m.Specular != nil {
		return diagnostic(CodeInvalidOutput, m.Specular.Span, "named fragment outputs cannot be combined with a specular companion")
	}
	// These names were legal in legacy materials. Reserve them only when
	// their generated declarations are actually emitted.
	names := materialNames(m)
	for _, o := range m.FragmentOutputs {
		names[o.Name] = true
	}
	var sortedNames []string
	for name := range names {
		sortedNames = append(sortedNames, name)
	}
	sort.Strings(sortedNames)
	for _, name := range sortedNames {
		switch name {
		case "Fragment", "SelenaFragment", "selenaFragmentResult", "selenaFragmentBody", "selenaFragmentValue":
			return diagnostic(CodeReservedName, m.Span, "name %q is reserved for generated fragment outputs", name)
		}
		if strings.HasPrefix(name, "selenaTarget") {
			return diagnostic(CodeReservedName, m.Span, "name %q is reserved for generated fragment attachments", name)
		}
	}
	seenNames, seenLocations := map[string]bool{}, map[int]bool{}
	colors, depths := 0, 0
	for _, o := range m.FragmentOutputs {
		if err := validateAuthorName("fragment output", o.Name, o.Span); err != nil {
			return err
		}
		if seenNames[o.Name] {
			return diagnostic(CodeInvalidOutput, o.Span, "duplicate fragment output name %q", o.Name)
		}
		seenNames[o.Name] = true
		if o.Depth {
			depths++
			if depths > 1 {
				return diagnostic(CodeInvalidOutput, o.Span, "only one fragment depth output is allowed")
			}
			if o.Type != hir.Float || o.Location != nil {
				return diagnostic(CodeInvalidOutput, o.Span, "fragment depth output %q must have type float and no location", o.Name)
			}
			continue
		}
		colors++
		if colors > MaxFragmentOutputs {
			return diagnostic(CodeInvalidOutput, o.Span, "too many fragment outputs: maximum is %d (WebGL 2 / WebGPU portable limit)", MaxFragmentOutputs)
		}
		switch o.Type {
		case hir.Float, hir.Int, hir.Uint, hir.Vec2, hir.Vec3, hir.Vec4, hir.Color:
		default:
			return diagnostic(CodeInvalidOutput, o.Span, "fragment output %q has unsupported type %q (expected float, int, uint, vec2, vec3, vec4, or color)", o.Name, o.Type)
		}
		loc := colors - 1
		if o.Location != nil {
			loc = *o.Location
		}
		if loc < 0 || loc >= MaxFragmentOutputs {
			return diagnostic(CodeInvalidOutput, o.Span, "fragment output location %d is outside 0..%d", loc, MaxFragmentOutputs-1)
		}
		if seenLocations[loc] {
			return diagnostic(CodeInvalidOutput, o.Span, "duplicate fragment output location %d", loc)
		}
		seenLocations[loc] = true
	}
	if m.Surface.Returns != "Fragment" {
		return diagnostic(CodeInvalidOutput, m.Surface.Span, "named fragment outputs require surface(...) -> Fragment")
	}
	return nil
}

func fragmentFields(m hir.Material) []ir.FragmentOutput {
	var fields []ir.FragmentOutput
	color := 0
	for _, o := range m.FragmentOutputs {
		t, _ := hirToIRType(o.Type) // checked by checkFragmentOutputs
		loc := color
		if o.Location != nil {
			loc = *o.Location
		}
		if !o.Depth {
			color++
		}
		fields = append(fields, ir.FragmentOutput{Name: o.Name, Type: t, Location: loc, Depth: o.Depth})
	}
	return fields
}

// lowerFragmentResult is used for every return, including nested early exits.
// A single constructor ensures every successful exit writes every attachment.
func (lc *lowerCtx) lowerFragmentResult(e hir.Expr) (ir.Expr, error) {
	c, ok := e.(hir.Call)
	if !ok || c.Func != "Fragment" {
		return nil, diagnostic(CodeInvalidOutput, hir.ExprSpan(e), "named outputs must return Fragment(...) in declaration order")
	}
	if len(c.Args) != len(lc.fragmentOutputs) {
		return nil, diagnostic(CodeInvalidOutput, c.Span, "Fragment expects %d output values in declaration order, got %d", len(lc.fragmentOutputs), len(c.Args))
	}
	var args []ir.Expr
	for i, a := range c.Args {
		field := lc.fragmentOutputs[i]
		t, err := lc.tp.typeOf(a)
		if err != nil {
			return nil, fmt.Errorf("fragment output %q: %w", field.Name, err)
		}
		if t != field.Type {
			return nil, diagnostic(CodeTypeMismatch, hir.ExprSpan(a), "fragment output %q: got %s, want %s", field.Name, t, field.Type)
		}
		v, err := lc.rs.expr(a)
		if err != nil {
			return nil, err
		}
		args = append(args, v)
	}
	return ir.Call{Func: "selenaFragmentResult", Args: args}, nil
}

func stampFragmentOutputs(m hir.Material, mod *ir.Module, layout *bindings.Layout) {
	mod.FragmentOutputs = fragmentFields(m)
	for _, o := range mod.FragmentOutputs {
		if o.Depth {
			layout.WritesDepth = true
		} else {
			layout.FragmentOutputs = append(layout.FragmentOutputs, bindings.FragmentOutput{Name: o.Name, Location: o.Location, Type: string(o.Type)})
		}
	}
}
