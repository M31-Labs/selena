package materiallib

import (
	"fmt"

	"m31labs.dev/selena/bindings"
	"m31labs.dev/selena/hir"
	"m31labs.dev/selena/ir"
	"m31labs.dev/selena/ir/opt"
	"m31labs.dev/selena/lower"
	"m31labs.dev/selena/parse"
)

// SpecializeOptions configures opt-in library linking and compile-time folding.
type SpecializeOptions struct {
	Modules   []Module
	Constants map[string]hir.SpecValue
	// Consts is an alias for Constants for callers already using the HIR name.
	// Entries in Constants take precedence when both maps contain a key.
	Consts         map[string]hir.SpecValue
	UnrollMaxTrips int
}

// LinkSpecialized parses and links source like Link, specializes its first
// material, lowers it, then runs the optional optimizer passes with dead binding
// pruning enabled. Legacy Link and Compile behavior are unchanged.
func LinkSpecialized(src string, opts SpecializeOptions) (ir.Module, bindings.Layout, error) {
	program, err := parse.Program([]byte(src))
	if err != nil {
		return ir.Module{}, bindings.Layout{}, err
	}
	program, err = Link(program, opts.Modules...)
	if err != nil {
		return ir.Module{}, bindings.Layout{}, err
	}
	if len(program.Materials) == 0 {
		return ir.Module{}, bindings.Layout{}, fmt.Errorf("no material declared")
	}
	consts := make(map[string]hir.SpecValue, len(opts.Constants)+len(opts.Consts))
	for k, v := range opts.Consts {
		consts[k] = v
	}
	for k, v := range opts.Constants {
		consts[k] = v
	}
	material, funcs := hir.Specialize(program.Materials[0], program.Funcs, consts)
	module, layout, err := lower.LowerWith(material, funcs)
	if err != nil {
		return ir.Module{}, bindings.Layout{}, err
	}
	before := module
	module = opt.OptimizeWithOptions(module, opt.Options{
		UnrollMaxTrips:    opts.UnrollMaxTrips,
		PruneDeadBindings: true,
	})
	pruneSpecializedLayout(&layout, before, module)
	return module, layout, nil
}

func pruneSpecializedLayout(layout *bindings.Layout, before, after ir.Module) {
	oldUniforms := map[string]bool{}
	liveUniforms := map[string]bool{}
	for _, b := range before.Uniforms {
		oldUniforms[b.Name] = true
	}
	for _, b := range before.ArrayUniforms {
		oldUniforms[b.Name] = true
	}
	for _, b := range after.Uniforms {
		liveUniforms[b.Name] = true
	}
	for _, b := range after.ArrayUniforms {
		liveUniforms[b.Name] = true
	}
	removed := map[string]bool{}
	for name := range oldUniforms {
		if !liveUniforms[name] {
			removed[name] = true
		}
	}
	fields := layout.UniformBlock.Fields[:0]
	for _, field := range layout.UniformBlock.Fields {
		if !removed[field.Name] {
			fields = append(fields, field)
		}
	}
	layout.UniformBlock.Fields = fields
	named := make([]bindings.NamedType, 0, len(fields))
	for _, field := range fields {
		named = append(named, bindings.NamedType{
			Name: field.Name, Type: ir.Type(field.Type), Count: field.Count,
		})
	}
	packed := bindings.ComputeUniformBlock(named)
	packedByName := make(map[string]bindings.Field, len(packed.Fields))
	for _, field := range packed.Fields {
		packedByName[field.Name] = field
	}
	for i := range layout.UniformBlock.Fields {
		field := &layout.UniformBlock.Fields[i]
		if packed, ok := packedByName[field.Name]; ok {
			field.Offset, field.Size = packed.Offset, packed.Size
			field.Count, field.Stride = packed.Count, packed.Stride
		}
	}
	layout.UniformBlock.Size = packed.Size
	defaults := layout.UniformBlock.Defaults[:0]
	for _, value := range layout.UniformBlock.Defaults {
		if !removed[value.Name] {
			defaults = append(defaults, value)
		}
	}
	layout.UniformBlock.Defaults = defaults
	contexts := layout.Context[:0]
	for _, name := range layout.Context {
		if !removed[name] {
			contexts = append(contexts, name)
		}
	}
	layout.Context = contexts
	liveTextures := make(map[string]bool, len(after.Textures))
	for _, tex := range after.Textures {
		liveTextures[tex.Name] = true
	}
	textures := layout.Textures[:0]
	for _, tex := range layout.Textures {
		if liveTextures[tex.Name] {
			textures = append(textures, tex)
		}
	}
	layout.Textures = textures
}
