package opt

import (
	"math"
	"strconv"
	"strings"

	"m31labs.dev/selena/ir"
)

// Optimize runs semantics-preserving straight-line optimizations (immutable alias
// copy propagation, pure structural CSE, and dead immutable-local elimination)
// on m without altering control-flow stages, sampling order, or ABI outputs.
func Optimize(m ir.Module) ir.Module {
	var vertexRoots []string
	for _, v := range m.Varyings {
		vertexRoots = append(vertexRoots, v.Name)
	}
	if m.SurfaceHasDisplace {
		displaceRefs := make(map[string]bool)
		markRefs(m.SurfaceDisplacePos, displaceRefs)
		if m.SurfaceDisplaceNormal {
			markRefs(m.SurfaceDisplaceNorm, displaceRefs)
		}
		for name := range displaceRefs {
			vertexRoots = append(vertexRoots, name)
		}
	}
	m.Vertex = optimizeStage(m.Vertex, vertexRoots...)
	var fragRoots []string
	for _, fo := range m.FragmentOutputs {
		fragRoots = append(fragRoots, fo.Name)
	}
	for _, so := range m.SurfaceOutputs {
		fragRoots = append(fragRoots, so)
	}
	m.Fragment = optimizeStage(m.Fragment, fragRoots...)
	if m.Specular != nil {
		sp := optimizeStage(*m.Specular)
		m.Specular = &sp
	}
	return m
}

func optimizeStage(st ir.Stage, extraLiveNames ...string) ir.Stage {
	if len(st.Body) == 0 {
		return st
	}
	for _, s := range st.Body {
		if s.CF != nil || s.Mutable || s.Target == "" {
			return st
		}
	}
	alias := make(map[string]string, len(st.Body))
	exprTable := make(map[string]string, len(st.Body))
	body := make([]ir.Stmt, 0, len(st.Body))

	for _, s := range st.Body {
		val := rewriteAliases(s.Value, alias)
		if ref, ok := val.(ir.Ref); ok {
			alias[s.Target] = ref.Name
			s.Value = val
			body = append(body, s)
			continue
		}
		if key, ok := pureExprKey(s.Type, val); ok {
			if prev, exists := exprTable[key]; exists {
				alias[s.Target] = prev
				s.Value = ir.Ref{Name: prev}
				body = append(body, s)
				continue
			}
			exprTable[key] = s.Target
		}
		s.Value = val
		body = append(body, s)
	}

	outExpr := rewriteAliases(st.Output, alias)
	live := make(map[string]bool, len(st.Body))
	markRefs(outExpr, live)
	for _, name := range extraLiveNames {
		live[name] = true
	}
	keep := make([]bool, len(body))
	for i := len(body) - 1; i >= 0; i-- {
		s := body[i]
		if live[s.Target] || hasObservableSideEffect(s.Value) {
			keep[i] = true
			markRefs(s.Value, live)
		}
	}
	compacted := make([]ir.Stmt, 0, len(body))
	for i, s := range body {
		if keep[i] {
			compacted = append(compacted, s)
		}
	}
	st.Body = compacted
	st.Output = outExpr
	return st
}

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
	}
}

func hasObservableSideEffect(e ir.Expr) bool {
	if e == nil {
		return false
	}
	switch x := e.(type) {
	case ir.Sample, ir.SampleLevel, ir.SampleGrad, ir.SampleDepth, ir.SampleCube, ir.SampleCubeLevel,
		ir.SceneSample, ir.SceneSampleLevel, ir.StateSample, ir.StateSampleUV, ir.Load:
		return true
	case ir.Call:
		if !isPureBuiltin(x.Func) {
			return true
		}
		for _, a := range x.Args {
			if hasObservableSideEffect(a) {
				return true
			}
		}
		return false
	case ir.Construct:
		for _, a := range x.Args {
			if hasObservableSideEffect(a) {
				return true
			}
		}
	case ir.Binary:
		return hasObservableSideEffect(x.L) || hasObservableSideEffect(x.R)
	case ir.Unary:
		return hasObservableSideEffect(x.E)
	case ir.Swizzle:
		return hasObservableSideEffect(x.E)
	case ir.Conditional:
		return hasObservableSideEffect(x.Cond) || hasObservableSideEffect(x.Then) || hasObservableSideEffect(x.Alt)
	case ir.Index:
		return hasObservableSideEffect(x.Arr) || hasObservableSideEffect(x.Idx)
	}
	return false
}

func rewriteAliases(e ir.Expr, alias map[string]string) ir.Expr {
	if e == nil {
		return nil
	}
	switch x := e.(type) {
	case ir.Ref:
		if dst, ok := alias[x.Name]; ok {
			x.Name = dst
		}
		return x
	case ir.Lit, ir.IntLit, ir.UintLit, ir.SceneSize, ir.CellUV, ir.StateSample, ir.TextureSize:
		return e
	case ir.Construct:
		out := make([]ir.Expr, len(x.Args))
		for i, a := range x.Args {
			out[i] = rewriteAliases(a, alias)
		}
		x.Args = out
		return x
	case ir.Call:
		out := make([]ir.Expr, len(x.Args))
		for i, a := range x.Args {
			out[i] = rewriteAliases(a, alias)
		}
		x.Args = out
		return x
	case ir.Binary:
		x.L = rewriteAliases(x.L, alias)
		x.R = rewriteAliases(x.R, alias)
		return x
	case ir.Unary:
		x.E = rewriteAliases(x.E, alias)
		return x
	case ir.Swizzle:
		x.E = rewriteAliases(x.E, alias)
		return x
	case ir.Sample:
		x.UV = rewriteAliases(x.UV, alias)
		return x
	case ir.SampleLevel:
		x.UV = rewriteAliases(x.UV, alias)
		x.LOD = rewriteAliases(x.LOD, alias)
		return x
	case ir.SampleGrad:
		x.UV = rewriteAliases(x.UV, alias)
		x.DX = rewriteAliases(x.DX, alias)
		x.DY = rewriteAliases(x.DY, alias)
		return x
	case ir.SampleDepth:
		x.UV = rewriteAliases(x.UV, alias)
		if x.Layer != nil {
			x.Layer = rewriteAliases(x.Layer, alias)
		}
		return x
	case ir.SampleCube:
		x.Dir = rewriteAliases(x.Dir, alias)
		return x
	case ir.SampleCubeLevel:
		x.Dir = rewriteAliases(x.Dir, alias)
		x.LOD = rewriteAliases(x.LOD, alias)
		return x
	case ir.SceneSample:
		x.UV = rewriteAliases(x.UV, alias)
		return x
	case ir.SceneSampleLevel:
		x.UV = rewriteAliases(x.UV, alias)
		x.LOD = rewriteAliases(x.LOD, alias)
		return x
	case ir.Conditional:
		x.Cond = rewriteAliases(x.Cond, alias)
		x.Then = rewriteAliases(x.Then, alias)
		x.Alt = rewriteAliases(x.Alt, alias)
		return x
	case ir.StateSampleUV:
		x.UV = rewriteAliases(x.UV, alias)
		return x
	case ir.Index:
		x.Arr = rewriteAliases(x.Arr, alias)
		x.Idx = rewriteAliases(x.Idx, alias)
		return x
	case ir.Load:
		x.X = rewriteAliases(x.X, alias)
		x.Y = rewriteAliases(x.Y, alias)
		return x
	default:
		return e
	}
}

func isPureBuiltin(name string) bool {
	switch name {
	case "abs", "acos", "asin", "atan", "ceil", "clamp", "cos", "cross", "degrees",
		"distance", "dot", "exp", "exp2", "floor", "fract", "inversesqrt", "length",
		"log", "log2", "max", "min", "mix", "mod", "normalize", "pow", "radians",
		"reflect", "refract", "round", "sign", "sin", "smoothstep", "sqrt", "step",
		"tan", "rgb":
		return true
	}
	return false
}

func writePureKey(b *strings.Builder, e ir.Expr) bool {
	switch x := e.(type) {
	case ir.Ref:
		b.WriteString("r:")
		b.WriteString(x.Name)
		b.WriteByte(';')
		return true
	case ir.Lit:
		b.WriteString("f:")
		b.WriteString(strconv.FormatUint(math.Float64bits(x.Value), 16))
		b.WriteByte(';')
		return true
	case ir.IntLit:
		b.WriteString("i:")
		b.WriteString(strconv.FormatInt(x.Value, 10))
		b.WriteByte(';')
		return true
	case ir.UintLit:
		b.WriteString("u:")
		b.WriteString(strconv.FormatUint(x.Value, 10))
		b.WriteByte(';')
		return true
	case ir.Construct:
		b.WriteString("co:")
		b.WriteString(string(x.Type))
		b.WriteByte('(')
		for _, a := range x.Args {
			if !writePureKey(b, a) {
				return false
			}
		}
		b.WriteByte(')')
		return true
	case ir.Call:
		if !isPureBuiltin(x.Func) {
			return false
		}
		b.WriteString("ca:")
		b.WriteString(x.Func)
		b.WriteByte('(')
		for _, a := range x.Args {
			if !writePureKey(b, a) {
				return false
			}
		}
		b.WriteByte(')')
		return true
	case ir.Binary:
		b.WriteString("bi:")
		b.WriteString(x.Op)
		b.WriteByte('(')
		ok := writePureKey(b, x.L) && writePureKey(b, x.R)
		b.WriteByte(')')
		return ok
	case ir.Unary:
		b.WriteString("un:")
		b.WriteString(x.Op)
		b.WriteByte('(')
		ok := writePureKey(b, x.E)
		b.WriteByte(')')
		return ok
	case ir.Swizzle:
		b.WriteString("sw:")
		b.WriteString(x.Field)
		b.WriteByte('(')
		ok := writePureKey(b, x.E)
		b.WriteByte(')')
		return ok
	case ir.Conditional:
		b.WriteString("cd(")
		ok := writePureKey(b, x.Cond) && writePureKey(b, x.Then) && writePureKey(b, x.Alt)
		b.WriteByte(')')
		return ok
	case ir.Index:
		b.WriteString("ix(")
		ok := writePureKey(b, x.Arr) && writePureKey(b, x.Idx)
		b.WriteByte(')')
		return ok
	default:
		return false
	}
}

func pureExprKey(typ ir.Type, e ir.Expr) (string, bool) {
	var b strings.Builder
	b.WriteString(string(typ))
	b.WriteByte('=')
	if !writePureKey(&b, e) {
		return "", false
	}
	return b.String(), true
}
