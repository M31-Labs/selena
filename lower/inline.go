package lower

import (
	"fmt"

	"m31labs.dev/selena/hir"
)

// inlineFuncs rewrites a material's surface so every call to a user-defined
// function is replaced by that function's result, with parameters (and the
// function's own locals) substituted. Selena functions are total and
// non-recursive, so this terminates and needs no backend function support — the
// LIR and all emitters are untouched.
func inlineFuncs(m hir.Material, funcs []hir.FuncDecl) (hir.Material, error) {
	fm := make(map[string]hir.FuncDecl, len(funcs))
	for _, f := range funcs {
		fm[f.Name] = f
	}
	in := &inliner{funcs: fm, names: materialNames(m)}

	out := m
	body, err := in.stmts(m.Surface.Body, nil)
	if err != nil {
		return m, err
	}
	out.Surface.Body = body
	r, err := in.expr(m.Surface.Result, nil)
	if err != nil {
		return m, err
	}
	out.Surface.Result = r
	out.Surface.Body = append(out.Surface.Body, in.pending...)
	in.pending = nil
	if m.Specular != nil {
		s := *m.Specular
		s.Body, err = in.stmts(s.Body, nil)
		if err != nil {
			return m, err
		}
		s.Result, err = in.expr(s.Result, nil)
		if err != nil {
			return m, err
		}
		s.Body = append(s.Body, in.pending...)
		in.pending = nil
		out.Specular = &s
	}
	if m.Vertex != nil {
		v := *m.Vertex
		v.Body, err = in.stmts(v.Body, nil)
		if err != nil {
			return m, err
		}
		v.Result, err = in.expr(v.Result, nil)
		if err != nil {
			return m, err
		}
		v.Body = append(v.Body, in.pending...)
		out.Vertex = &v
	}
	return out, nil
}

type inliner struct {
	funcs   map[string]hir.FuncDecl
	parent  *hir.Func // parent material's surface, for super.surface(...)
	depth   int
	pending []hir.Stmt
	names   map[string]bool
	serial  int
}

// stmts applies substitutions + inlining to all statements in a slice.
func (in *inliner) stmts(ss []hir.Stmt, env map[string]hir.Expr) ([]hir.Stmt, error) {
	parent := in.pending
	in.pending = nil
	defer func() { in.pending = parent }()
	out := make([]hir.Stmt, 0, len(ss))
	for _, s := range ss {
		processed, err := in.stmt(s, env)
		if err != nil {
			return nil, err
		}
		out = append(out, in.pending...)
		in.pending = nil
		out = append(out, processed)
	}
	return out, nil
}

// A nested loop owns its own continue statements.
func continuesHere(body []hir.Stmt) bool {
	for _, st := range body {
		switch s := st.(type) {
		case hir.Continue:
			return true
		case hir.If:
			if continuesHere(s.Then) || continuesHere(s.Else) {
				return true
			}
		}
	}
	return false
}

// stmt applies substitutions + inlining to a single HIR statement.
func (in *inliner) stmt(s hir.Stmt, env map[string]hir.Expr) (hir.Stmt, error) {
	switch x := s.(type) {
	case hir.Let:
		v, err := in.expr(x.Value, env)
		if err != nil {
			return nil, err
		}
		x.Value = v
		return x, nil
	case hir.VarDecl:
		v, err := in.expr(x.Value, env)
		if err != nil {
			return nil, err
		}
		return hir.VarDecl{Name: x.Name, Value: v, Span: x.Span}, nil
	case hir.Assign:
		v, err := in.expr(x.Value, env)
		if err != nil {
			return nil, err
		}
		return hir.Assign{Name: x.Name, Value: v, Span: x.Span}, nil
	case hir.If:
		cond, err := in.expr(x.Cond, env)
		if err != nil {
			return nil, err
		}
		then, err := in.stmts(x.Then, env)
		if err != nil {
			return nil, err
		}
		var els []hir.Stmt
		if len(x.Else) > 0 {
			els, err = in.stmts(x.Else, env)
			if err != nil {
				return nil, err
			}
		}
		return hir.If{Cond: cond, Then: then, Else: els, Span: x.Span}, nil
	case hir.For:
		initVal, err := in.expr(x.InitValue, env)
		if err != nil {
			return nil, err
		}
		before := in.pending
		in.pending = nil
		cond, err := in.expr(x.Cond, env)
		if err != nil {
			return nil, err
		}
		conditionBindings := in.pending
		in.pending = nil
		postVal, err := in.expr(x.PostValue, env)
		if err != nil {
			return nil, err
		}
		postBindings := in.pending
		in.pending = before
		body, err := in.stmts(x.Body, env)
		if err != nil {
			return nil, err
		}
		// An inlined post expression may need several declarations, which
		// cannot live in a for header. With continue, a tail update would
		// be skipped. Run it on re-entry, before evaluating the condition.
		if len(postBindings) > 0 && continuesHere(body) {
			flag := in.freshName()
			in.pending = append(in.pending, hir.VarDecl{Name: flag, Value: hir.Ref{Name: "false"}, Span: x.Span})
			update := append(postBindings, hir.Assign{Name: x.PostName, Value: postVal, Span: x.Span})
			first := hir.Assign{Name: flag, Value: hir.Ref{Name: "true"}, Span: x.Span}
			onEntry := hir.If{Cond: hir.Ref{Name: flag}, Then: update, Else: []hir.Stmt{first}, Span: x.Span}
			conditionBindings = append([]hir.Stmt{onEntry}, conditionBindings...)
			postBindings = nil
			postVal = hir.Ref{Name: x.PostName, Span: x.Span}
		}
		if len(conditionBindings) > 0 {
			guard := hir.If{Cond: hir.Unary{Op: "!", E: cond}, Then: []hir.Stmt{hir.Break{}}, Span: x.Span}
			body = append(append(conditionBindings, guard), body...)
			cond = hir.Binary{Op: "==", L: hir.Lit{Value: 1}, R: hir.Lit{Value: 1}}
		}
		if len(postBindings) > 0 {
			body = append(body, postBindings...)
			body = append(body, hir.Assign{Name: x.PostName, Value: postVal, Span: x.Span})
			postVal = hir.Ref{Name: x.PostName}
		}
		return hir.For{
			InitName: x.InitName, InitValue: initVal,
			Cond:     cond,
			PostName: x.PostName, PostValue: postVal,
			Body: body,
			Span: x.Span,
		}, nil
	case hir.VarArrayDecl:
		// No expressions to inline inside a typed array declaration.
		return x, nil
	case hir.Discard:
		// No expressions to inline in a bare discard statement.
		return x, nil
	case hir.Break, hir.Continue:
		return x, nil
	case hir.Return:
		v, err := in.expr(x.Value, env)
		if err != nil {
			return nil, err
		}
		return hir.Return{Value: v, Span: x.Span}, nil
	case hir.IndexUpdate:
		idx, err := in.expr(x.Index, env)
		if err != nil {
			return nil, err
		}
		// Inheritance runs before function inlining, with no name allocator.
		if in.parent != nil {
			x.Index = idx
			x.Value, err = in.expr(x.Value, env)
			return x, err
		}
		switch idx.(type) {
		case hir.Ref, hir.IntLit, hir.UintLit, hir.Lit:
		default:
			idx = in.bind(idx, "", hir.ExprSpan(x.Index))
		}
		rhs, err := in.expr(x.Value, env)
		if err != nil {
			return nil, err
		}
		read := hir.IndexExpr{Arr: hir.Ref{Name: x.Name, Span: x.Span}, Index: idx, Span: x.Span}
		return hir.IndexAssign{Name: x.Name, Index: idx, Value: hir.Binary{L: read, Op: x.Op, R: rhs, Span: x.Span}, Span: x.Span}, nil
	case hir.IndexAssign:
		idx, err := in.expr(x.Index, env)
		if err != nil {
			return nil, err
		}
		val, err := in.expr(x.Value, env)
		if err != nil {
			return nil, err
		}
		return hir.IndexAssign{Name: x.Name, Index: idx, Value: val, Span: x.Span}, nil
	}
	return nil, fmt.Errorf("unsupported stmt type %T in inliner", s)
}

// expr returns e with env substitutions applied and user-function calls inlined.
func (in *inliner) expr(e hir.Expr, env map[string]hir.Expr) (hir.Expr, error) {
	switch x := e.(type) {
	case hir.Lit:
		return x, nil
	case hir.IntLit:
		return x, nil
	case hir.UintLit:
		return x, nil
	case hir.Ref:
		if env != nil {
			if v, ok := env[x.Name]; ok {
				return v, nil
			}
		}
		return x, nil
	case hir.Member:
		obj, err := in.expr(x.E, env)
		if err != nil {
			return nil, err
		}
		return hir.Member{E: obj, Field: x.Field, Span: x.Span}, nil
	case hir.Binary:
		l, err := in.expr(x.L, env)
		if err != nil {
			return nil, err
		}
		r, err := in.expr(x.R, env)
		if err != nil {
			return nil, err
		}
		return hir.Binary{Op: x.Op, L: l, R: r, Span: x.Span}, nil
	case hir.Unary:
		e, err := in.expr(x.E, env)
		if err != nil {
			return nil, err
		}
		return hir.Unary{Op: x.Op, E: e, Span: x.Span}, nil
	case hir.Call:
		args := make([]hir.Expr, len(x.Args))
		for i, a := range x.Args {
			v, err := in.expr(a, env)
			if err != nil {
				return nil, err
			}
			args[i] = v
		}
		fn, ok := in.funcs[x.Func]
		if !ok {
			return hir.Call{Func: x.Func, Args: args, Span: x.Span}, nil // builtin / stdlib
		}
		if len(args) != len(fn.Params) {
			return nil, diagnostic(CodeInvalidCall, x.Span, "fn %s expects %d args, got %d", fn.Name, len(fn.Params), len(args))
		}
		in.depth++
		if in.depth > 64 {
			return nil, diagnostic(CodeInvalidCall, x.Span, "fn inlining too deep (recursive call to %s?)", fn.Name)
		}
		env2 := make(map[string]hir.Expr, len(fn.Params)+len(fn.Body))
		for i, p := range fn.Params {
			// Texture handles are bindings, not numeric values. Keep their
			// references through library calls so sample builtins resolve the
			// original material texture and descriptor instead of a local copy.
			if fn.BindLocals && p.Type != hir.Texture2D && p.Type != hir.TextureCube {
				env2[p.Name] = in.bind(args[i], p.Type, x.Span)
			} else {
				env2[p.Name] = args[i]
			}
		}
		for _, l := range fn.Body {
			v, err := in.expr(l.Value, env2)
			if err != nil {
				in.depth--
				return nil, err
			}
			if fn.BindLocals {
				v = in.bind(v, "", x.Span)
			}
			env2[l.Name] = v
		}
		res, err := in.expr(fn.Result, env2)
		in.depth--
		if err == nil && fn.BindLocals {
			res = in.bind(res, fn.Returns, x.Span)
		}
		return res, err
	case hir.Conditional:
		cond, err := in.expr(x.Cond, env)
		if err != nil {
			return nil, err
		}
		then, err := in.expr(x.Then, env)
		if err != nil {
			return nil, err
		}
		alt, err := in.expr(x.Alt, env)
		if err != nil {
			return nil, err
		}
		return hir.Conditional{Cond: cond, Then: then, Alt: alt, Span: x.Span}, nil
	case hir.IndexExpr:
		arr, err := in.expr(x.Arr, env)
		if err != nil {
			return nil, err
		}
		idx, err := in.expr(x.Index, env)
		if err != nil {
			return nil, err
		}
		return hir.IndexExpr{Arr: arr, Index: idx, Span: x.Span}, nil
	case hir.SuperCall:
		if in.parent == nil {
			return nil, diagnostic(CodeInvalidCall, x.Span, "super.%s used in a material with no parent (extends)", x.Method)
		}
		if x.Method != "surface" {
			return nil, diagnostic(CodeInvalidCall, x.Span, "super.%s is not supported (only super.surface)", x.Method)
		}
		if len(x.Args) != 1 {
			return nil, diagnostic(CodeInvalidCall, x.Span, "super.surface expects 1 argument (the geometry), got %d", len(x.Args))
		}
		geoArg, err := in.expr(x.Args[0], env)
		if err != nil {
			return nil, err
		}
		// inline the parent surface with its geo param bound to the passed arg.
		// Only Let statements in the parent body are supported for inlining;
		// control flow in a parent surface (var/assign/if/for, including an
		// early return) is expression-substituted, not compiled, so it has no
		// statement stream to splice a child's usage into — super.surface(...)
		// on such a parent is not yet supported.
		env2 := map[string]hir.Expr{in.parent.Geo: geoArg}
		for _, s := range in.parent.Body {
			l, ok := s.(hir.Let)
			if !ok {
				return nil, diagnostic(CodeInvalidCall, x.Span,
					"super.surface: parent surface body contains control flow (if, for, or an early return) that cannot be inlined; only let bindings are supported here")
			}
			v, err := in.expr(l.Value, env2)
			if err != nil {
				return nil, err
			}
			env2[l.Name] = v
		}
		return in.expr(in.parent.Result, env2)
	}
	return nil, fmt.Errorf("unsupported expression %T in inliner", e)
}
