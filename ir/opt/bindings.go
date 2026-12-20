package opt

import "m31labs.dev/selena/ir"

// Options controls optional optimizer passes. A zero Options value preserves
// the behavior of Optimize.
type Options struct {
	// UnrollMaxTrips enables unrolling loops with a statically known trip count
	// no greater than this value. Zero disables unrolling.
	UnrollMaxTrips int
	// PruneDeadBindings removes uniforms, uniform arrays, and textures that are
	// not referenced by the optimized module.
	PruneDeadBindings bool
}

// Optimize retains the historical optimizer pipeline exactly: optional passes
// are disabled unless explicitly requested through OptimizeWithOptions.
func Optimize(m ir.Module) ir.Module {
	return optimizeModule(m)
}

// OptimizeWithOptions runs the standard optimizer and then any requested
// optional passes. When unrolling changes the module, optimization is repeated
// so constants and newly dead declarations are handled by the existing passes.
func OptimizeWithOptions(m ir.Module, opts Options) ir.Module {
	m = optimizeModule(m)
	if opts.UnrollMaxTrips > 0 {
		var changed bool
		m, changed = unrollModule(m, opts.UnrollMaxTrips)
		if changed {
			m = optimizeModule(m)
		}
	}
	if opts.PruneDeadBindings {
		m = PruneDeadBindings(m)
	}
	return m
}

// PruneDeadBindings removes unused ordinary uniforms, fixed-size uniform
// arrays, and textures. Stage locals are expected to have been DCE'd first when
// callers need liveness after optimization.
func PruneDeadBindings(m ir.Module) ir.Module {
	refs := make(map[string]bool)
	collectStageRefs(m.Vertex, refs)
	collectStageRefs(m.Fragment, refs)
	if m.Specular != nil {
		collectStageRefs(*m.Specular, refs)
	}
	if m.SurfaceHasDisplace {
		markRefs(m.SurfaceDisplacePos, refs)
		if m.SurfaceDisplaceNormal {
			markRefs(m.SurfaceDisplaceNorm, refs)
		}
	}
	uniforms := make([]ir.Binding, 0, len(m.Uniforms))
	for _, b := range m.Uniforms {
		if refs[b.Name] {
			uniforms = append(uniforms, b)
		}
	}
	m.Uniforms = uniforms
	arrays := make([]ir.ArrayBinding, 0, len(m.ArrayUniforms))
	for _, b := range m.ArrayUniforms {
		if refs[b.Name] {
			arrays = append(arrays, b)
		}
	}
	m.ArrayUniforms = arrays

	textureRefs := make(map[string]bool)
	collectStageTextures(m.Vertex, textureRefs)
	collectStageTextures(m.Fragment, textureRefs)
	if m.Specular != nil {
		collectStageTextures(*m.Specular, textureRefs)
	}
	if m.SurfaceHasDisplace {
		collectExprTextures(m.SurfaceDisplacePos, textureRefs)
		if m.SurfaceDisplaceNormal {
			collectExprTextures(m.SurfaceDisplaceNorm, textureRefs)
		}
	}
	textures := make([]ir.Texture, 0, len(m.Textures))
	for _, tex := range m.Textures {
		if textureRefs[tex.Name] {
			textures = append(textures, tex)
		}
	}
	m.Textures = textures
	return m
}

func collectStageRefs(st ir.Stage, refs map[string]bool) {
	markRefs(st.Output, refs)
	for _, s := range st.Body {
		if s.CF == nil {
			markRefs(s.Value, refs)
			continue
		}
		switch cf := s.CF.(type) {
		case ir.AssignCF:
			markRefs(cf.Value, refs)
		case ir.IndexAssignCF:
			markRefs(cf.Index, refs)
			markRefs(cf.Value, refs)
		case ir.ReturnCF:
			markRefs(cf.Value, refs)
		case ir.IfCF:
			markRefs(cf.Cond, refs)
			collectStatementsRefs(cf.Then, refs)
			collectStatementsRefs(cf.Else, refs)
		case ir.ForCF:
			markRefs(cf.InitValue, refs)
			markRefs(cf.Cond, refs)
			markRefs(cf.PostValue, refs)
			collectStatementsRefs(cf.Body, refs)
		}
	}
}

func collectStatementsRefs(stmts []ir.Stmt, refs map[string]bool) {
	st := ir.Stage{Body: stmts}
	collectStageRefs(st, refs)
}

func collectStageTextures(st ir.Stage, textures map[string]bool) {
	for _, s := range st.Body {
		if s.CF == nil {
			collectExprTextures(s.Value, textures)
			continue
		}
		switch cf := s.CF.(type) {
		case ir.AssignCF:
			collectExprTextures(cf.Value, textures)
		case ir.IndexAssignCF:
			collectExprTextures(cf.Index, textures)
			collectExprTextures(cf.Value, textures)
		case ir.ReturnCF:
			collectExprTextures(cf.Value, textures)
		case ir.IfCF:
			collectExprTextures(cf.Cond, textures)
			collectStageTextures(ir.Stage{Body: cf.Then}, textures)
			collectStageTextures(ir.Stage{Body: cf.Else}, textures)
		case ir.ForCF:
			collectExprTextures(cf.InitValue, textures)
			collectExprTextures(cf.Cond, textures)
			collectExprTextures(cf.PostValue, textures)
			collectStageTextures(ir.Stage{Body: cf.Body}, textures)
		}
	}
	collectExprTextures(st.Output, textures)
}

func collectExprTextures(e ir.Expr, textures map[string]bool) {
	if e == nil {
		return
	}
	switch x := e.(type) {
	case ir.Sample:
		textures[x.Texture] = true
		collectExprTextures(x.UV, textures)
	case ir.SampleLevel:
		textures[x.Texture] = true
		collectExprTextures(x.UV, textures)
		collectExprTextures(x.LOD, textures)
	case ir.SampleGrad:
		textures[x.Texture] = true
		collectExprTextures(x.UV, textures)
		collectExprTextures(x.DX, textures)
		collectExprTextures(x.DY, textures)
	case ir.SampleDepth:
		textures[x.Texture] = true
		collectExprTextures(x.UV, textures)
		collectExprTextures(x.Layer, textures)
	case ir.SampleCube:
		textures[x.Texture] = true
		collectExprTextures(x.Dir, textures)
	case ir.SampleCubeLevel:
		textures[x.Texture] = true
		collectExprTextures(x.Dir, textures)
		collectExprTextures(x.LOD, textures)
	case ir.TextureSize:
		textures[x.Texture] = true
	case ir.Load:
		textures[x.Texture] = true
		collectExprTextures(x.X, textures)
		collectExprTextures(x.Y, textures)
	case ir.Construct:
		for _, a := range x.Args {
			collectExprTextures(a, textures)
		}
	case ir.Call:
		for _, a := range x.Args {
			collectExprTextures(a, textures)
		}
	case ir.Binary:
		collectExprTextures(x.L, textures)
		collectExprTextures(x.R, textures)
	case ir.Unary:
		collectExprTextures(x.E, textures)
	case ir.Swizzle:
		collectExprTextures(x.E, textures)
	case ir.SceneSample:
		collectExprTextures(x.UV, textures)
	case ir.SceneSampleLevel:
		collectExprTextures(x.UV, textures)
		collectExprTextures(x.LOD, textures)
	case ir.Conditional:
		collectExprTextures(x.Cond, textures)
		collectExprTextures(x.Then, textures)
		collectExprTextures(x.Alt, textures)
	case ir.StateSampleUV:
		collectExprTextures(x.UV, textures)
	case ir.Index:
		collectExprTextures(x.Arr, textures)
		collectExprTextures(x.Idx, textures)
	}
}
