package opt

import (
	"strconv"

	"m31labs.dev/selena/ir"
)

// NonUniformSamplingDiagnostic identifies implicit-LOD sampling under
// conditional control flow. It is advisory: callers decide whether to report
// it as a warning or an error for their target environment.
type NonUniformSamplingDiagnostic struct {
	Stage   string
	Path    string
	Code    string
	Message string
}

// CheckNonUniformImplicitSampling finds fragment implicit-LOD samples nested
// beneath an if. Conditions are conservatively considered potentially
// non-uniform; loop control is intentionally not diagnosed here.
func CheckNonUniformImplicitSampling(m ir.Module) []NonUniformSamplingDiagnostic {
	var out []NonUniformSamplingDiagnostic
	var scanExpr func(ir.Expr) bool
	scanExpr = func(e ir.Expr) bool {
		switch x := e.(type) {
		case ir.Sample, ir.SampleCube, ir.SceneSample:
			return true
		case ir.Construct:
			for _, a := range x.Args {
				if scanExpr(a) {
					return true
				}
			}
		case ir.Call:
			for _, a := range x.Args {
				if scanExpr(a) {
					return true
				}
			}
		case ir.Binary:
			return scanExpr(x.L) || scanExpr(x.R)
		case ir.Unary:
			return scanExpr(x.E)
		case ir.Swizzle:
			return scanExpr(x.E)
		case ir.Conditional:
			return scanExpr(x.Cond) || scanExpr(x.Then) || scanExpr(x.Alt)
		case ir.SampleLevel:
			return scanExpr(x.UV) || scanExpr(x.LOD)
		case ir.SampleGrad:
			return scanExpr(x.UV) || scanExpr(x.DX) || scanExpr(x.DY)
		case ir.SampleDepth:
			return scanExpr(x.UV) || scanExpr(x.Layer)
		case ir.SampleCubeLevel:
			return scanExpr(x.Dir) || scanExpr(x.LOD)
		case ir.SceneSampleLevel:
			return scanExpr(x.UV) || scanExpr(x.LOD)
		case ir.StateSampleUV:
			return scanExpr(x.UV)
		case ir.Index:
			return scanExpr(x.Arr) || scanExpr(x.Idx)
		case ir.Load:
			return scanExpr(x.X) || scanExpr(x.Y)
		}
		return false
	}
	var walk func([]ir.Stmt, string, bool)
	walk = func(stmts []ir.Stmt, path string, conditional bool) {
		for i, s := range stmts {
			p := path + "/" + strconv.Itoa(i)
			if s.CF == nil {
				if conditional && scanExpr(s.Value) {
					out = append(out, NonUniformSamplingDiagnostic{Stage: "fragment", Path: p, Code: "SELW001", Message: "implicit-LOD texture sampling occurs inside potentially non-uniform control flow"})
				}
				continue
			}
			switch cf := s.CF.(type) {
			case ir.IfCF:
				walk(cf.Then, p+"/then", true)
				walk(cf.Else, p+"/else", true)
			case ir.AssignCF:
				if conditional && scanExpr(cf.Value) {
					out = append(out, NonUniformSamplingDiagnostic{Stage: "fragment", Path: p, Code: "SELW001", Message: "implicit-LOD texture sampling occurs inside potentially non-uniform control flow"})
				}
			case ir.ReturnCF:
				if conditional && scanExpr(cf.Value) {
					out = append(out, NonUniformSamplingDiagnostic{Stage: "fragment", Path: p, Code: "SELW001", Message: "implicit-LOD texture sampling occurs inside potentially non-uniform control flow"})
				}
			case ir.ForCF:
				walk(cf.Body, p+"/loop", conditional)
			}
		}
	}
	walk(m.Fragment.Body, "fragment", false)
	if scanExpr(m.Fragment.Output) {
		// Output expressions execute unconditionally unless represented by an
		// explicit IR conditional, whose branches are handled by scanExpr.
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
