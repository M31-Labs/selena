package ir

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// FusedSpecular combines straight-line immutable stages into one evaluation.
// It alpha-renames companion locals and reuses structurally identical typed
// expressions. Control flow or mutation retains the separate-stage path: moving
// derivatives/sampling across discard, early returns, or assignments is unsafe.
// Unknown future expression nodes also decline optimization rather than emit a
// partially renamed program. Inputs are never mutated.
func FusedSpecular(m Module) (body []Stmt, color, specular Expr, ok bool) {
	if m.Specular == nil {
		return nil, nil, nil, false
	}
	for _, stage := range []Stage{m.Fragment, *m.Specular} {
		for _, s := range stage.Body {
			if s.CF != nil || s.Mutable || s.Target == "" {
				return nil, nil, nil, false
			}
		}
	}
	names := map[string]bool{}
	for _, bindings := range [][]Binding{m.Uniforms, m.Attributes, m.Varyings} {
		for _, b := range bindings {
			names[b.Name] = true
		}
	}
	for _, b := range m.ArrayUniforms {
		names[b.Name] = true
	}
	for _, b := range m.Textures {
		names[b.Name] = true
	}
	for _, stage := range []Stage{m.Fragment, *m.Specular} {
		for _, s := range stage.Body {
			names[s.Target] = true
		}
	}
	body = append([]Stmt(nil), m.Fragment.Body...)
	seen := make(map[string]string, len(body)+len(m.Specular.Body))
	for _, candidate := range body {
		if k, ok := exprKey(candidate.Type, candidate.Value); ok {
			if _, exists := seen[k]; !exists {
				seen[k] = candidate.Target
			}
		}
	}
	rename := map[string]string{}
	serial := 0
	for _, s := range m.Specular.Body {
		value, valid := renameRefs(s.Value, rename)
		if !valid {
			return nil, nil, nil, false
		}
		k, keyOK := exprKey(s.Type, value)
		shared := ""
		if keyOK {
			shared = seen[k]
		}
		if shared == "" {
			for {
				shared = fmt.Sprintf("selenaMRTLocal%d", serial)
				serial++
				if !names[shared] {
					break
				}
			}
			names[shared] = true
			body = append(body, Stmt{Target: shared, Type: s.Type, Value: value})
			if keyOK {
				seen[k] = shared
			}
		}
		rename[s.Target] = shared
	}
	specular, ok = renameRefs(m.Specular.Output, rename)
	if !ok {
		return nil, nil, nil, false
	}
	return body, m.Fragment.Output, specular, true
}

func renameRefs(e Expr, names map[string]string) (Expr, bool) {
	ok := true
	child := func(e Expr) Expr { r, valid := renameRefs(e, names); ok = ok && valid; return r }
	list := func(es []Expr) []Expr {
		out := make([]Expr, len(es))
		for i, e := range es {
			out[i] = child(e)
		}
		return out
	}
	switch x := e.(type) {
	case nil:
		return nil, true
	case Ref:
		if name, exists := names[x.Name]; exists {
			x.Name = name
		}
		return x, true
	case Lit, IntLit, UintLit, SceneSize, StateSample, CellUV:
		return e, true
	case Construct:
		x.Args = list(x.Args)
		return x, ok
	case Call:
		x.Args = list(x.Args)
		return x, ok
	case Binary:
		x.L = child(x.L)
		x.R = child(x.R)
		return x, ok
	case Unary:
		x.E = child(x.E)
		return x, ok
	case Swizzle:
		x.E = child(x.E)
		return x, ok
	case Sample:
		x.UV = child(x.UV)
		return x, ok
	case SampleLevel:
		x.UV = child(x.UV)
		x.LOD = child(x.LOD)
		return x, ok
	case SampleGrad:
		x.UV = child(x.UV)
		x.DX = child(x.DX)
		x.DY = child(x.DY)
		return x, ok
	case SampleDepth:
		x.UV = child(x.UV)
		if x.Layer != nil {
			x.Layer = child(x.Layer)
		}
		return x, ok
	case SampleCube:
		x.Dir = child(x.Dir)
		return x, ok
	case SampleCubeLevel:
		x.Dir = child(x.Dir)
		x.LOD = child(x.LOD)
		return x, ok
	case SceneSample:
		x.UV = child(x.UV)
		return x, ok
	case SceneSampleLevel:
		x.UV = child(x.UV)
		x.LOD = child(x.LOD)
		return x, ok
	case Conditional:
		x.Cond = child(x.Cond)
		x.Then = child(x.Then)
		x.Alt = child(x.Alt)
		return x, ok
	case StateSampleUV:
		x.UV = child(x.UV)
		return x, ok
	case Index:
		x.Arr = child(x.Arr)
		x.Idx = child(x.Idx)
		return x, ok
	case Load:
		x.X = child(x.X)
		x.Y = child(x.Y)
		return x, ok
	case TextureSize:
		return e, true
	default:
		return nil, false
	}
}

func writeExprKey(b *strings.Builder, e Expr) bool {
	switch x := e.(type) {
	case nil:
		b.WriteString("nil")
		return true
	case Ref:
		b.WriteString("r:")
		b.WriteString(x.Name)
		b.WriteByte(';')
		return true
	case Lit:
		b.WriteString("f:")
		b.WriteString(strconv.FormatUint(math.Float64bits(x.Value), 16))
		b.WriteByte(';')
		return true
	case IntLit:
		b.WriteString("i:")
		b.WriteString(strconv.FormatInt(x.Value, 10))
		b.WriteByte(';')
		return true
	case UintLit:
		b.WriteString("u:")
		b.WriteString(strconv.FormatUint(x.Value, 10))
		b.WriteByte(';')
		return true
	case SceneSize:
		b.WriteString("sz;")
		return true
	case CellUV:
		b.WriteString("cuv;")
		return true
	case StateSample:
		b.WriteString("ss:")
		b.WriteString(strconv.FormatInt(x.DX, 10))
		b.WriteByte(',')
		b.WriteString(strconv.FormatInt(x.DY, 10))
		b.WriteByte(';')
		return true
	case TextureSize:
		b.WriteString("ts:")
		b.WriteString(x.Texture)
		b.WriteByte(';')
		return true
	case Construct:
		b.WriteString("co:")
		b.WriteString(string(x.Type))
		b.WriteByte('(')
		for _, a := range x.Args {
			if !writeExprKey(b, a) {
				return false
			}
		}
		b.WriteByte(')')
		return true
	case Call:
		b.WriteString("ca:")
		b.WriteString(x.Func)
		b.WriteByte('[')
		for _, t := range x.ArgTypes {
			b.WriteString(string(t))
			b.WriteByte(',')
		}
		b.WriteString("](")
		for _, a := range x.Args {
			if !writeExprKey(b, a) {
				return false
			}
		}
		b.WriteByte(')')
		return true
	case Binary:
		b.WriteString("bi:")
		b.WriteString(x.Op)
		b.WriteByte('(')
		ok := writeExprKey(b, x.L) && writeExprKey(b, x.R)
		b.WriteByte(')')
		return ok
	case Unary:
		b.WriteString("un:")
		b.WriteString(x.Op)
		b.WriteByte('(')
		ok := writeExprKey(b, x.E)
		b.WriteByte(')')
		return ok
	case Swizzle:
		b.WriteString("sw:")
		b.WriteString(x.Field)
		b.WriteByte('(')
		ok := writeExprKey(b, x.E)
		b.WriteByte(')')
		return ok
	case Sample:
		b.WriteString("sa:")
		b.WriteString(x.Texture)
		b.WriteByte('(')
		ok := writeExprKey(b, x.UV)
		b.WriteByte(')')
		return ok
	case SampleLevel:
		b.WriteString("sl:")
		b.WriteString(x.Texture)
		b.WriteByte('(')
		ok := writeExprKey(b, x.UV) && writeExprKey(b, x.LOD)
		b.WriteByte(')')
		return ok
	case SampleGrad:
		b.WriteString("sg:")
		b.WriteString(x.Texture)
		b.WriteByte('(')
		ok := writeExprKey(b, x.UV) && writeExprKey(b, x.DX) && writeExprKey(b, x.DY)
		b.WriteByte(')')
		return ok
	case SampleDepth:
		b.WriteString("sd:")
		b.WriteString(x.Texture)
		b.WriteByte('(')
		ok := writeExprKey(b, x.UV) && writeExprKey(b, x.Layer)
		b.WriteByte(')')
		return ok
	case SampleCube:
		b.WriteString("sc:")
		b.WriteString(x.Texture)
		b.WriteByte('(')
		ok := writeExprKey(b, x.Dir)
		b.WriteByte(')')
		return ok
	case SampleCubeLevel:
		b.WriteString("scl:")
		b.WriteString(x.Texture)
		b.WriteByte('(')
		ok := writeExprKey(b, x.Dir) && writeExprKey(b, x.LOD)
		b.WriteByte(')')
		return ok
	case SceneSample:
		b.WriteString("cs:")
		b.WriteString(x.Name)
		b.WriteByte('(')
		ok := writeExprKey(b, x.UV)
		b.WriteByte(')')
		return ok
	case SceneSampleLevel:
		b.WriteString("csl:")
		b.WriteString(x.Name)
		b.WriteByte('(')
		ok := writeExprKey(b, x.UV) && writeExprKey(b, x.LOD)
		b.WriteByte(')')
		return ok
	case Conditional:
		b.WriteString("cd(")
		ok := writeExprKey(b, x.Cond) && writeExprKey(b, x.Then) && writeExprKey(b, x.Alt)
		b.WriteByte(')')
		return ok
	case StateSampleUV:
		b.WriteString("su(")
		ok := writeExprKey(b, x.UV)
		b.WriteByte(')')
		return ok
	case Index:
		b.WriteString("ix(")
		ok := writeExprKey(b, x.Arr) && writeExprKey(b, x.Idx)
		b.WriteByte(')')
		return ok
	case Load:
		b.WriteString("ld:")
		b.WriteString(x.Texture)
		b.WriteByte('(')
		ok := writeExprKey(b, x.X) && writeExprKey(b, x.Y)
		b.WriteByte(')')
		return ok
	default:
		return false
	}
}

func exprKey(typ Type, e Expr) (string, bool) {
	var b strings.Builder
	b.WriteString(string(typ))
	b.WriteByte('=')
	if !writeExprKey(&b, e) {
		return "", false
	}
	return b.String(), true
}
