package opt

import (
	"strconv"
	"strings"

	"m31labs.dev/selena/ir"
)

// NonUniformSamplingDiagnostic identifies implicit-LOD sampling or derivative
// queries under potentially divergent control flow. It is advisory: callers
// decide whether to report it as a warning or an error for their target.
type NonUniformSamplingDiagnostic struct {
	Stage   string
	Path    string
	Code    string
	Message string
}

// CheckNonUniformImplicitSampling finds fragment implicit-LOD samples and
// derivative queries that execute under potentially divergent control flow.
// Uniformity is propagated through local assignments, branch joins, and loops.
func CheckNonUniformImplicitSampling(m ir.Module) []NonUniformSamplingDiagnostic {
	var out []NonUniformSamplingDiagnostic
	uniformInputs := make(map[string]bool, len(m.Uniforms))
	for _, binding := range m.Uniforms {
		uniformInputs[binding.Name] = true
	}

	type valueUniformity struct {
		uniform bool
		expr    ir.Expr
	}
	type state map[string]valueUniformity
	cloneState := func(src state) state {
		dst := make(state, len(src))
		for name, value := range src {
			dst[name] = value
		}
		return dst
	}
	exprUniform := func(e ir.Expr, values state) bool { return false }
	exprUniform = func(e ir.Expr, values state) bool {
		if e == nil {
			return true
		}
		all := func(args ...ir.Expr) bool {
			for _, arg := range args {
				if !exprUniform(arg, values) {
					return false
				}
			}
			return true
		}
		switch x := e.(type) {
		case ir.Lit, ir.IntLit, ir.UintLit, ir.SceneSize, ir.TextureSize:
			return true
		case ir.Ref:
			if value, ok := values[x.Name]; ok {
				return value.uniform
			}
			return uniformInputs[x.Name]
		case ir.CellUV, ir.Sample, ir.SampleLevel, ir.SampleDepth, ir.SampleCube,
			ir.SampleCubeLevel, ir.SampleGrad, ir.SceneSample, ir.SceneSampleLevel,
			ir.StateSample, ir.StateSampleUV:
			return false
		case ir.Call:
			name := strings.ToLower(x.Func)
			if name == "dpdx" || name == "dpdy" || name == "dfdx" || name == "dfdy" || name == "fwidth" {
				return false
			}
			if !isPureBuiltin(x.Func) {
				return false
			}
			return all(x.Args...)
		case ir.Construct:
			return all(x.Args...)
		case ir.Binary:
			return all(x.L, x.R)
		case ir.Unary:
			return all(x.E)
		case ir.Swizzle:
			return all(x.E)
		case ir.Conditional:
			if sameExpr(x.Then, x.Alt) {
				return exprUniform(x.Then, values)
			}
			return all(x.Cond, x.Then, x.Alt)
		case ir.Index:
			// Array/resource contents are not assumed uniform, even with a uniform index.
			return false
		case ir.Load:
			return false
		default:
			return false
		}
	}

	sameValue := func(a, b valueUniformity) bool {
		if a.expr == nil || b.expr == nil {
			return a.expr == nil && b.expr == nil
		}
		return sameExpr(a.expr, b.expr)
	}
	mergeStates := func(a, b state, controlDivergent bool, cond ir.Expr) state {
		merged := make(state, len(a)+len(b))
		for name := range a {
			av, aok := a[name]
			bv, bok := b[name]
			if !aok || !bok {
				merged[name] = valueUniformity{}
				continue
			}
			uniform := av.uniform && bv.uniform
			if controlDivergent {
				uniform = uniform && sameValue(av, bv)
			}
			value := valueUniformity{uniform: uniform}
			if sameValue(av, bv) {
				value.expr = av.expr
			} else if !controlDivergent && uniform {
				value.expr = ir.Conditional{Cond: cond, Then: av.expr, Alt: bv.expr}
			}
			merged[name] = value
		}
		for name := range b {
			if _, ok := merged[name]; ok {
				continue
			}
			// A declaration made on only one path is not available uniformly after
			// the join, even when its initializer is uniform.
			merged[name] = valueUniformity{}
		}
		return merged
	}
	checkExpr := func(e ir.Expr, divergent bool, values state) bool { return false }
	checkExpr = func(e ir.Expr, divergent bool, values state) bool {
		if e == nil {
			return false
		}
		found := false
		check := func(child ir.Expr, underDivergent bool) {
			if checkExpr(child, underDivergent, values) {
				found = true
			}
		}
		switch x := e.(type) {
		case ir.Sample:
			found = divergent
			check(x.UV, divergent)
		case ir.SampleCube:
			found = divergent
			check(x.Dir, divergent)
		case ir.SceneSample:
			found = divergent
			check(x.UV, divergent)
		case ir.Call:
			name := strings.ToLower(x.Func)
			if divergent && (name == "dpdx" || name == "dpdy" || name == "dfdx" || name == "dfdy" || name == "fwidth") {
				found = true
			}
			for _, arg := range x.Args {
				check(arg, divergent)
			}
		case ir.Construct:
			for _, arg := range x.Args {
				check(arg, divergent)
			}
		case ir.Binary:
			check(x.L, divergent)
			check(x.R, divergent)
		case ir.Unary:
			check(x.E, divergent)
		case ir.Swizzle:
			check(x.E, divergent)
		case ir.Conditional:
			check(x.Cond, divergent)
			branchDivergent := divergent || !exprUniform(x.Cond, values)
			check(x.Then, branchDivergent)
			check(x.Alt, branchDivergent)
		case ir.SampleLevel:
			check(x.UV, divergent)
			check(x.LOD, divergent)
		case ir.SampleGrad:
			check(x.UV, divergent)
			check(x.DX, divergent)
			check(x.DY, divergent)
		case ir.SampleDepth:
			check(x.UV, divergent)
			check(x.Layer, divergent)
		case ir.SampleCubeLevel:
			check(x.Dir, divergent)
			check(x.LOD, divergent)
		case ir.SceneSampleLevel:
			check(x.UV, divergent)
			check(x.LOD, divergent)
		case ir.StateSampleUV:
			check(x.UV, divergent)
		case ir.Index:
			check(x.Arr, divergent)
			check(x.Idx, divergent)
		case ir.Load:
			check(x.X, divergent)
			check(x.Y, divergent)
		}
		return found
	}
	addDiagnostic := func(path string) {
		out = append(out, NonUniformSamplingDiagnostic{
			Stage: "fragment", Path: path, Code: "SELW001",
			Message: "implicit-LOD texture sampling or a derivative query occurs inside potentially non-uniform control flow",
		})
	}

	var walk func([]ir.Stmt, string, state, bool) state
	walk = func(stmts []ir.Stmt, path string, values state, divergent bool) state {
		for i, stmt := range stmts {
			p := path + "/" + strconv.Itoa(i)
			if stmt.CF == nil {
				if checkExpr(stmt.Value, divergent, values) {
					addDiagnostic(p)
				}
				values[stmt.Target] = valueUniformity{uniform: exprUniform(stmt.Value, values), expr: stmt.Value}
				continue
			}
			switch cf := stmt.CF.(type) {
			case ir.IfCF:
				if checkExpr(cf.Cond, divergent, values) {
					addDiagnostic(p)
				}
				branchDivergent := divergent || !exprUniform(cf.Cond, values)
				thenValues := walk(cf.Then, p+"/then", cloneState(values), branchDivergent)
				elseValues := walk(cf.Else, p+"/else", cloneState(values), branchDivergent)
				values = mergeStates(thenValues, elseValues, !exprUniform(cf.Cond, values), cf.Cond)
			case ir.AssignCF:
				if checkExpr(cf.Value, divergent, values) {
					addDiagnostic(p)
				}
				values[cf.Target] = valueUniformity{uniform: exprUniform(cf.Value, values), expr: cf.Value}
			case ir.ReturnCF:
				if checkExpr(cf.Value, divergent, values) {
					addDiagnostic(p)
				}
			case ir.ForCF:
				if checkExpr(cf.InitValue, divergent, values) || checkExpr(cf.Cond, divergent, values) {
					addDiagnostic(p)
				}
				before := cloneState(values)
				before[cf.InitTarget] = valueUniformity{uniform: exprUniform(cf.InitValue, before), expr: cf.InitValue}
				loopDivergent := divergent || !exprUniform(cf.Cond, before)
				bodyDiagnosticStart := len(out)
				bodyValues := walk(cf.Body, p+"/loop", cloneState(before), loopDivergent)
				if checkExpr(cf.PostValue, loopDivergent, bodyValues) {
					addDiagnostic(p)
				}
				after := cloneState(bodyValues)
				after[cf.PostTarget] = valueUniformity{uniform: exprUniform(cf.PostValue, bodyValues) && !loopDivergent, expr: cf.PostValue}
				if !loopDivergent && !exprUniform(cf.Cond, after) {
					// A value made divergent by the body can make later loop iterations
					// diverge even when the initial condition was uniform.
					loopDivergent = true
					out = out[:bodyDiagnosticStart]
					bodyValues = walk(cf.Body, p+"/loop", cloneState(before), true)
					if checkExpr(cf.PostValue, true, bodyValues) {
						addDiagnostic(p)
					}
					after = cloneState(bodyValues)
					after[cf.PostTarget] = valueUniformity{expr: cf.PostValue}
				}
				values = mergeStates(before, after, loopDivergent, cf.Cond)
			case ir.IndexAssignCF:
				if checkExpr(cf.Index, divergent, values) || checkExpr(cf.Value, divergent, values) {
					addDiagnostic(p)
				}
			default:
				// The remaining control-flow nodes (array declarations, discard,
				// break, and continue) do not evaluate expressions.
			}
		}
		return values
	}

	finalState := walk(m.Fragment.Body, "fragment", make(state), false)
	if checkExpr(m.Fragment.Output, false, finalState) {
		addDiagnostic("fragment/output")
	}
	return out
}

// common-subexpression elimination (CSE), and dead-code elimination (DCE).
// The classes are monotonic: a higher value is strictly harder to move or
// discard than a lower one, so maxEffect picks the strongest effect across an
// expression's children.
type effectClass uint8

const (
	// effectPure: no resource read, no derivative, no observable behavior.
	// Pure expressions can be CSE'd and dropped when dead.
	effectPure effectClass = iota
	// effectReadOnlyResource: an explicitly addressed resource read
	// (explicit-LOD / explicit-gradient sample, texel load, depth read). It
	// does not depend on screen-space derivatives, so a dead one can be DCE'd
	// and identical ones can be CSE'd.
	effectReadOnlyResource
	effectDerivQuery
	// effectImplicitDeriv: an implicit-LOD sample, a screen-space derivative
	// builtin, or a statefield gather. Its value depends on neighboring
	// fragment invocations (or on the statefield read order), so its relative
	// order must be preserved.
	effectImplicitDeriv
	// effectBarrier: an unknown or side-effecting expression; it blocks
	// reordering and CSE.
	effectBarrier
)

// maxEffect returns the stronger (higher-ordered) of two effect classes.
func maxEffect(a, b effectClass) effectClass {
	if b > a {
		return b
	}
	return a
}

// isPureBuiltin reports whether name is a side-effect-free builtin call that
// does not depend on screen-space derivatives or resource state.
func isPureBuiltin(name string) bool {
	switch name {
	case "abs", "acos", "asin", "atan", "atan2", "bool", "ceil", "clamp", "cos",
		"cross", "degrees", "distance", "dot", "exp", "exp2", "faceForward",
		"float", "floor", "fract", "int", "inverseSqrt", "inversesqrt", "length",
		"log", "log2", "max", "min", "mix", "mod", "normalize", "pow", "radians",
		"reflect", "refract", "rgb", "round", "saturate", "sign", "sin",
		"smoothstep", "sqrt", "step", "tan", "uint":
		return true
	}
	return false
}

// exprEffect classifies e by its strongest observable effect.
func exprEffect(e ir.Expr) effectClass {
	if e == nil {
		return effectPure
	}
	switch x := e.(type) {
	case ir.Lit, ir.IntLit, ir.UintLit, ir.Ref, ir.SceneSize, ir.CellUV, ir.TextureSize:
		return effectPure
	case ir.Sample, ir.SampleCube, ir.SceneSample, ir.StateSample, ir.StateSampleUV:
		// Implicit-derivative sampling quads and statefield gathers must keep
		// their order relative to each other and to surrounding reads.
		return effectImplicitDeriv
	case ir.SampleLevel:
		return maxEffect(effectReadOnlyResource, maxEffect(exprEffect(x.UV), exprEffect(x.LOD)))
	case ir.SampleGrad:
		eff := effectReadOnlyResource
		eff = maxEffect(eff, exprEffect(x.UV))
		eff = maxEffect(eff, exprEffect(x.DX))
		eff = maxEffect(eff, exprEffect(x.DY))
		return eff
	case ir.SampleDepth:
		return maxEffect(effectReadOnlyResource, maxEffect(exprEffect(x.UV), exprEffect(x.Layer)))
	case ir.SampleCubeLevel:
		return maxEffect(effectReadOnlyResource, maxEffect(exprEffect(x.Dir), exprEffect(x.LOD)))
	case ir.SceneSampleLevel:
		return maxEffect(effectReadOnlyResource, maxEffect(exprEffect(x.UV), exprEffect(x.LOD)))
	case ir.Load:
		return maxEffect(effectReadOnlyResource, maxEffect(exprEffect(x.X), exprEffect(x.Y)))
	case ir.Call:
		eff := effectPure
		if x.Func == "dpdx" || x.Func == "dpdy" || x.Func == "fwidth" {
			eff = effectDerivQuery
		} else if !isPureBuiltin(x.Func) {
			return effectBarrier
		}
		for _, a := range x.Args {
			eff = maxEffect(eff, exprEffect(a))
		}
		return eff
	case ir.Construct:
		eff := effectPure
		for _, a := range x.Args {
			eff = maxEffect(eff, exprEffect(a))
		}
		return eff
	case ir.Binary:
		return maxEffect(exprEffect(x.L), exprEffect(x.R))
	case ir.Unary:
		return exprEffect(x.E)
	case ir.Swizzle:
		return exprEffect(x.E)
	case ir.Conditional:
		eff := exprEffect(x.Cond)
		eff = maxEffect(eff, exprEffect(x.Then))
		eff = maxEffect(eff, exprEffect(x.Alt))
		return eff
	case ir.Index:
		return maxEffect(exprEffect(x.Arr), exprEffect(x.Idx))
	default:
		return effectBarrier
	}
}

// hasObservableSideEffect reports whether e must be preserved even when its
// result is unused: anything at or above the implicit-derivative class.
func hasObservableSideEffect(e ir.Expr) bool {
	return exprEffect(e) >= effectImplicitDeriv
}

// markRefs walks every expression variant of e and records each referenced
// Ref.Name in live.
func markRefs(e ir.Expr, live map[string]bool) {
	if e == nil {
		return
	}
	switch x := e.(type) {
	case ir.Ref:
		live[x.Name] = true
	case ir.Construct:
		for _, a := range x.Args {
			markRefs(a, live)
		}
	case ir.Call:
		for _, a := range x.Args {
			markRefs(a, live)
		}
	case ir.Binary:
		markRefs(x.L, live)
		markRefs(x.R, live)
	case ir.Unary:
		markRefs(x.E, live)
	case ir.Swizzle:
		markRefs(x.E, live)
	case ir.Sample:
		markRefs(x.UV, live)
	case ir.SampleLevel:
		markRefs(x.UV, live)
		markRefs(x.LOD, live)
	case ir.SampleGrad:
		markRefs(x.UV, live)
		markRefs(x.DX, live)
		markRefs(x.DY, live)
	case ir.SampleDepth:
		markRefs(x.UV, live)
		markRefs(x.Layer, live)
	case ir.SampleCube:
		markRefs(x.Dir, live)
	case ir.SampleCubeLevel:
		markRefs(x.Dir, live)
		markRefs(x.LOD, live)
	case ir.SceneSample:
		markRefs(x.UV, live)
	case ir.SceneSampleLevel:
		markRefs(x.UV, live)
		markRefs(x.LOD, live)
	case ir.Conditional:
		markRefs(x.Cond, live)
		markRefs(x.Then, live)
		markRefs(x.Alt, live)
	case ir.StateSampleUV:
		markRefs(x.UV, live)
	case ir.Index:
		markRefs(x.Arr, live)
		markRefs(x.Idx, live)
	case ir.Load:
		markRefs(x.X, live)
		markRefs(x.Y, live)
	case ir.Lit, ir.IntLit, ir.UintLit, ir.SceneSize, ir.CellUV, ir.StateSample, ir.TextureSize:
		// Leaves with no child expressions.
	}
}

// collectWrittenVars walks stmts (recursing into control-flow bodies) and
// records every variable name written: mutable declarations, assignment and
// index-assign targets, local array declarations, and for-loop induction
// variables.
func collectWrittenVars(stmts []ir.Stmt, out map[string]bool) {
	for _, s := range stmts {
		if s.CF == nil {
			if s.Mutable && s.Target != "" {
				out[s.Target] = true
			}
			continue
		}
		switch cf := s.CF.(type) {
		case ir.AssignCF:
			if cf.Target != "" {
				out[cf.Target] = true
			}
		case ir.IndexAssignCF:
			if cf.Target != "" {
				out[cf.Target] = true
			}
		case ir.VarArrayCF:
			if cf.Target != "" {
				out[cf.Target] = true
			}
		case ir.IfCF:
			collectWrittenVars(cf.Then, out)
			collectWrittenVars(cf.Else, out)
		case ir.ForCF:
			if cf.InitTarget != "" {
				out[cf.InitTarget] = true
			}
			if cf.PostTarget != "" {
				out[cf.PostTarget] = true
			}
			collectWrittenVars(cf.Body, out)
		}
	}
}

// collectDeclaredVars walks stmts (recursing into control-flow bodies) and
// records every locally declared variable name: simple let/var declarations,
// local array declarations, and for-loop induction variables.
func collectDeclaredVars(stmts []ir.Stmt, out map[string]bool) {
	for _, s := range stmts {
		if s.CF == nil {
			if s.Target != "" {
				out[s.Target] = true
			}
			continue
		}
		switch cf := s.CF.(type) {
		case ir.VarArrayCF:
			if cf.Target != "" {
				out[cf.Target] = true
			}
		case ir.ForCF:
			if cf.InitTarget != "" {
				out[cf.InitTarget] = true
			}
			collectDeclaredVars(cf.Body, out)
		case ir.IfCF:
			collectDeclaredVars(cf.Then, out)
			collectDeclaredVars(cf.Else, out)
		}
	}
}

// exprReadsAny reports whether e references any variable named in names.
// It walks the expression graph directly without allocating.
func exprReadsAny(e ir.Expr, names map[string]bool) bool {
	if e == nil || len(names) == 0 {
		return false
	}
	switch x := e.(type) {
	case ir.Ref:
		return names[x.Name]
	case ir.Lit, ir.IntLit, ir.UintLit, ir.SceneSize, ir.CellUV, ir.StateSample, ir.TextureSize:
		return false
	case ir.Construct:
		for _, a := range x.Args {
			if exprReadsAny(a, names) {
				return true
			}
		}
		return false
	case ir.Call:
		for _, a := range x.Args {
			if exprReadsAny(a, names) {
				return true
			}
		}
		return false
	case ir.Binary:
		return exprReadsAny(x.L, names) || exprReadsAny(x.R, names)
	case ir.Unary:
		return exprReadsAny(x.E, names)
	case ir.Swizzle:
		return exprReadsAny(x.E, names)
	case ir.Sample:
		return exprReadsAny(x.UV, names)
	case ir.SampleLevel:
		return exprReadsAny(x.UV, names) || exprReadsAny(x.LOD, names)
	case ir.SampleGrad:
		return exprReadsAny(x.UV, names) || exprReadsAny(x.DX, names) || exprReadsAny(x.DY, names)
	case ir.SampleDepth:
		return exprReadsAny(x.UV, names) || exprReadsAny(x.Layer, names)
	case ir.SampleCube:
		return exprReadsAny(x.Dir, names)
	case ir.SampleCubeLevel:
		return exprReadsAny(x.Dir, names) || exprReadsAny(x.LOD, names)
	case ir.SceneSample:
		return exprReadsAny(x.UV, names)
	case ir.SceneSampleLevel:
		return exprReadsAny(x.UV, names) || exprReadsAny(x.LOD, names)
	case ir.Conditional:
		return exprReadsAny(x.Cond, names) || exprReadsAny(x.Then, names) || exprReadsAny(x.Alt, names)
	case ir.StateSampleUV:
		return exprReadsAny(x.UV, names)
	case ir.Index:
		return exprReadsAny(x.Arr, names) || exprReadsAny(x.Idx, names)
	case ir.Load:
		return exprReadsAny(x.X, names) || exprReadsAny(x.Y, names)
	default:
		return false
	}
}
