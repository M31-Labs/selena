package lower

import (
	"fmt"

	"m31labs.dev/selena/bindings"
	"m31labs.dev/selena/hir"
	"m31labs.dev/selena/ir"
)

// resolveExtends flattens m's `extends` chain: it merges the parent's params
// and context fields (child overrides by name), inherits the parent's vertex stage (with the
// varyings and statefield it goes with) when the child declares none of its
// own, and inlines super.surface(geo) into the child's surface using the
// parent's (recursively flattened) surface. all is the set of materials
// parents resolve against.
func resolveExtends(m hir.Material, all []hir.Material) (hir.Material, error) {
	if m.Extends == "" {
		return m, nil
	}
	parent, ok := findMaterial(all, m.Extends)
	if !ok {
		return m, fmt.Errorf("material %q extends unknown material %q", m.Name, m.Extends)
	}
	parent, err := resolveExtends(parent, all)
	if err != nil {
		return m, err
	}

	out := m
	out.Extends = ""
	out.Params = mergeParams(parent.Params, m.Params)
	// The parent's surface is inlined into the child below, so every context
	// field it reads must exist in the child. Without this merge a parent that
	// declares context { sunDir : vec3 } fails with "unknown name" as soon as a
	// child calls super.surface(geo).
	out.Context = mergeContext(parent.Context, m.Context)
	if len(out.FragmentOutputs) == 0 {
		out.FragmentOutputs = parent.FragmentOutputs
	}
	// An omitted companion inherits; an authored companion explicitly overrides.
	if out.Specular == nil {
		out.Specular = parent.Specular
	}

	// A derived screen material inherits the parent's pipeline state unless it
	// writes its own render block.
	if out.Render == nil {
		out.Render = parent.Render
	}

	// A parent's vertex() stage — and the varyings/statefield it writes and
	// reads — used to be dropped here with no diagnostic: out := m above
	// already carries the CHILD's own Vertex/Varyings/States (nil/empty when
	// the child declares none), and nothing below ever consulted the parent's.
	// A material that extended a `Ripple`-style vertex-authoring parent lost
	// its geometry silently while surface() composition kept working, so the
	// compile reported success and emitted the parent's default (undisplaced)
	// transform instead. Inherit instead: when the child declares no vertex
	// stage, it takes the parent's, complete with the parent's varyings and
	// statefield declaration, so surface() (including an inlined
	// super.surface(geo)) keeps resolving the geo fields the parent stage
	// produces. A child that declares its own vertex() while extending a
	// parent that also declares one is rejected — silently preferring either
	// side would just move the silent drop, and super.vertex() composition
	// (like control-flow parents in super.surface, see inline.go) is not
	// supported yet.
	// Instance attributes are inherited like params: parent first, so the
	// record layout of a derived material starts with its parent's.
	if len(parent.Instances) > 0 {
		out.Instances = append(append([]hir.InstanceAttr(nil), parent.Instances...), m.Instances...)
	}
	if parent.Vertex != nil {
		if m.Vertex != nil {
			return m, diagnostic(CodeUnsupportedFeat, m.Span,
				"material %q declares vertex() and extends %q, which also declares vertex(); a child material cannot override or merge a parent's vertex stage",
				m.Name, m.Extends,
			)
		}
		out.Vertex = parent.Vertex
		out.Varyings = parent.Varyings
		out.States = parent.States
	}

	in := &inliner{parent: &parent.Surface}
	surf := m.Surface
	body, err := in.stmts(m.Surface.Body, nil)
	if err != nil {
		return m, err
	}
	surf.Body = body
	r, err := in.expr(m.Surface.Result, nil)
	if err != nil {
		return m, err
	}
	surf.Result = r
	out.Surface = surf
	return out, nil
}

func findMaterial(all []hir.Material, name string) (hir.Material, bool) {
	for _, m := range all {
		if m.Name == name {
			return m, true
		}
	}
	return hir.Material{}, false
}

// mergeParams returns parent params followed by child params, child overriding
// a parent of the same name (kept in the child's position, not duplicated).
func mergeParams(parent, child []hir.Param) []hir.Param {
	childHas := make(map[string]bool, len(child))
	for _, p := range child {
		childHas[p.Name] = true
	}
	out := make([]hir.Param, 0, len(parent)+len(child))
	for _, p := range parent {
		if !childHas[p.Name] {
			out = append(out, p)
		}
	}
	return append(out, child...)
}

// mergeContext returns parent context fields followed by child fields, a child
// field replacing a parent field of the same name in the child's position.
func mergeContext(parent, child []hir.ContextField) []hir.ContextField {
	if len(parent) == 0 {
		return child
	}
	childHas := make(map[string]bool, len(child))
	for _, f := range child {
		childHas[f.Name] = true
	}
	out := make([]hir.ContextField, 0, len(parent)+len(child))
	for _, f := range parent {
		if !childHas[f.Name] {
			out = append(out, f)
		}
	}
	return append(out, child...)
}

// LowerProgram resolves extends and inlines functions for material i in p, then
// lowers it to an ir.Module + binding layout.
func LowerProgram(p hir.Program, i int) (ir.Module, bindings.Layout, error) {
	return LowerProgramAdaptive(p, i, false)
}

func LowerProgramAdaptive(p hir.Program, i int, adaptiveInline bool) (ir.Module, bindings.Layout, error) {
	if i < 0 || i >= len(p.Materials) {
		return ir.Module{}, bindings.Layout{}, fmt.Errorf("material index %d out of range", i)
	}
	flat, err := resolveExtends(p.Materials[i], p.Materials)
	if err != nil {
		return ir.Module{}, bindings.Layout{}, err
	}
	inlined, err := inlineFuncsAdaptive(flat, p.Funcs, adaptiveInline)
	if err != nil {
		return ir.Module{}, bindings.Layout{}, err
	}
	return Lower(inlined)
}
