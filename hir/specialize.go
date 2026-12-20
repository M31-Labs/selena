package hir

import "math"

// SpecValue is a compile-time scalar value. Type selects the active value field;
// Bool is intentionally represented by Type("bool") because booleans are
// expressions (comparisons) rather than material parameter types in HIR.
type SpecValue struct {
	Type  Type
	Float float64
	Int   int64
	Uint  uint64
	Bool  bool
}

func SpecFloat(v float64) SpecValue { return SpecValue{Type: Float, Float: v} }
func SpecInt(v int64) SpecValue     { return SpecValue{Type: Int, Int: v} }
func SpecUint(v uint64) SpecValue   { return SpecValue{Type: Uint, Uint: v} }
func SpecBool(v bool) SpecValue     { return SpecValue{Type: Type("bool"), Bool: v} }

// Specialize propagates scalar constants through a material, folds constant
// arithmetic and conditions, and retains only helper functions reachable from
// the material. The input trees are not modified.
func Specialize(m Material, funcs []FuncDecl, consts map[string]SpecValue) (Material, []FuncDecl) {
	funcs = append([]FuncDecl(nil), funcs...)
	global := copySpecValues(consts)
	m.Params = specializeParams(m.Params, global)
	m.Context = specializeContext(m.Context, global)
	m.Surface = specializeFunc(m.Surface, global)
	if m.Specular != nil {
		f := specializeFunc(*m.Specular, global)
		m.Specular = &f
	}
	if m.Vertex != nil {
		f := specializeFunc(*m.Vertex, global)
		m.Vertex = &f
	}

	byName := make(map[string]int, len(funcs))
	for i := range funcs {
		byName[funcs[i].Name] = i
	}
	for i := range funcs {
		funcs[i] = specializeDecl(funcs[i], global)
	}
	used := map[string]bool{}
	// Walk from material roots, following only declared helpers.
	var mark func(string)
	mark = func(name string) {
		if used[name] {
			return
		}
		used[name] = true
		if i, ok := byName[name]; ok {
			calls := map[string]bool{}
			collectDeclCalls(funcs[i], calls)
			for called := range calls {
				if _, ok := byName[called]; ok {
					mark(called)
				}
			}
		}
	}
	roots := map[string]bool{}
	collectMaterialCalls(m, roots)
	for name := range roots {
		if _, ok := byName[name]; ok {
			mark(name)
		}
	}
	kept := make([]FuncDecl, 0, len(used))
	for _, f := range funcs {
		if used[f.Name] {
			kept = append(kept, f)
		}
	}
	return m, kept
}

func specializeParams(in []Param, env map[string]SpecValue) []Param {
	out := make([]Param, 0, len(in))
	for _, p := range in {
		if _, constant := env[p.Name]; constant {
			continue
		}
		if p.Default != nil {
			p.Default, _ = specializeExpr(p.Default, env)
		}
		out = append(out, p)
	}
	return out
}

func specializeContext(in []ContextField, env map[string]SpecValue) []ContextField {
	out := make([]ContextField, 0, len(in))
	for _, p := range in {
		if _, constant := env[p.Name]; constant {
			continue
		}
		if p.Default != nil {
			p.Default, _ = specializeExpr(p.Default, env)
		}
		out = append(out, p)
	}
	return out
}

func specializeFunc(f Func, global map[string]SpecValue) Func {
	env := copySpecValues(global)
	f.Body = specializeStatements(f.Body, env, global)
	if f.Result != nil {
		f.Result, _ = specializeExpr(f.Result, env)
	}
	return f
}

func specializeDecl(f FuncDecl, global map[string]SpecValue) FuncDecl {
	env := copySpecValues(global)
	for _, p := range f.Params {
		delete(env, p.Name)
	}
	f.Body = append([]Let(nil), f.Body...)
	for i := range f.Body {
		f.Body[i].Value, _ = specializeExpr(f.Body[i].Value, env)
		if v, ok := evalSpec(f.Body[i].Value, env); ok {
			env[f.Body[i].Name] = v
		} else {
			delete(env, f.Body[i].Name)
		}
	}
	f.Result, _ = specializeExpr(f.Result, env)
	return f
}

func specializeStatements(in []Stmt, env, global map[string]SpecValue) []Stmt {
	out := make([]Stmt, 0, len(in))
	for _, stmt := range in {
		switch s := stmt.(type) {
		case Let:
			s.Value, _ = specializeExpr(s.Value, env)
			if v, ok := evalSpec(s.Value, env); ok {
				env[s.Name] = v
			} else {
				delete(env, s.Name)
			}
			out = append(out, s)
		case VarDecl:
			s.Value, _ = specializeExpr(s.Value, env)
			if v, ok := evalSpec(s.Value, env); ok {
				env[s.Name] = v
			} else {
				delete(env, s.Name)
			}
			out = append(out, s)
		case Assign:
			s.Value, _ = specializeExpr(s.Value, env)
			if v, ok := evalSpec(s.Value, env); ok {
				env[s.Name] = v
			} else {
				delete(env, s.Name)
			}
			out = append(out, s)
		case If:
			s.Cond, _ = specializeExpr(s.Cond, env)
			if v, ok := evalSpec(s.Cond, env); ok && v.Type == Type("bool") {
				branch := s.Else
				if v.Bool {
					branch = s.Then
				}
				out = append(out, specializeStatements(branch, env, global)...)
				continue
			}
			thenEnv, elseEnv := copySpecValues(env), copySpecValues(env)
			s.Then = specializeStatements(s.Then, thenEnv, global)
			s.Else = specializeStatements(s.Else, elseEnv, global)
			writes := map[string]bool{}
			collectWrites(s.Then, writes)
			collectWrites(s.Else, writes)
			for name := range writes {
				if _, isGlobal := global[name]; !isGlobal {
					delete(env, name)
				}
			}
			out = append(out, s)
		case For:
			s.InitValue, _ = specializeExpr(s.InitValue, env)
			loopEnv := copySpecValues(env)
			if v, ok := evalSpec(s.InitValue, loopEnv); ok {
				loopEnv[s.InitName] = v
			} else {
				delete(loopEnv, s.InitName)
			}
			s.Cond, _ = specializeExpr(s.Cond, loopEnv)
			if v, ok := evalSpec(s.Cond, loopEnv); ok && v.Type == Type("bool") && !v.Bool {
				continue
			}
			s.Body = specializeStatements(s.Body, loopEnv, global)
			s.PostValue, _ = specializeExpr(s.PostValue, loopEnv)
			out = append(out, s)
			delete(env, s.InitName)
			delete(env, s.PostName)
			writes := map[string]bool{}
			collectWrites(s.Body, writes)
			for name := range writes {
				if _, isGlobal := global[name]; !isGlobal {
					delete(env, name)
				}
			}
		case IndexAssign:
			s.Index, _ = specializeExpr(s.Index, env)
			s.Value, _ = specializeExpr(s.Value, env)
			out = append(out, s)
		case IndexUpdate:
			s.Index, _ = specializeExpr(s.Index, env)
			s.Value, _ = specializeExpr(s.Value, env)
			out = append(out, s)
		case Return:
			s.Value, _ = specializeExpr(s.Value, env)
			out = append(out, s)
		default:
			out = append(out, stmt)
		}
	}
	return out
}

func specializeExpr(e Expr, env map[string]SpecValue) (Expr, bool) {
	switch x := e.(type) {
	case Ref:
		if v, ok := env[x.Name]; ok {
			return specExpr(v, x.Span), true
		}
		return x, false
	case Member:
		x.E, _ = specializeExpr(x.E, env)
		return x, false
	case Call:
		x.Args = append([]Expr(nil), x.Args...)
		for i := range x.Args {
			x.Args[i], _ = specializeExpr(x.Args[i], env)
		}
		return x, false
	case Binary:
		x.L, _ = specializeExpr(x.L, env)
		x.R, _ = specializeExpr(x.R, env)
		if v, ok := evalSpec(x, env); ok && v.Type != Type("bool") {
			return specExpr(v, x.Span), true
		}
		return x, false
	case Unary:
		x.E, _ = specializeExpr(x.E, env)
		if v, ok := evalSpec(x, env); ok && v.Type != Type("bool") {
			return specExpr(v, x.Span), true
		}
		return x, false
	case Conditional:
		x.Cond, _ = specializeExpr(x.Cond, env)
		if v, ok := evalSpec(x.Cond, env); ok && v.Type == Type("bool") {
			choice := x.Alt
			if v.Bool {
				choice = x.Then
			}
			return specializeExpr(choice, env)
		}
		x.Then, _ = specializeExpr(x.Then, env)
		x.Alt, _ = specializeExpr(x.Alt, env)
		return x, false
	case SuperCall:
		x.Args = append([]Expr(nil), x.Args...)
		for i := range x.Args {
			x.Args[i], _ = specializeExpr(x.Args[i], env)
		}
		return x, false
	case IndexExpr:
		x.Arr, _ = specializeExpr(x.Arr, env)
		x.Index, _ = specializeExpr(x.Index, env)
		return x, false
	default:
		return e, false
	}
}

func evalSpec(e Expr, env map[string]SpecValue) (SpecValue, bool) {
	switch x := e.(type) {
	case Ref:
		v, ok := env[x.Name]
		return v, ok
	case Lit:
		return SpecFloat(x.Value), true
	case IntLit:
		return SpecInt(x.Value), true
	case UintLit:
		return SpecUint(x.Value), true
	case Unary:
		v, ok := evalSpec(x.E, env)
		if !ok {
			return SpecValue{}, false
		}
		switch x.Op {
		case "-":
			switch v.Type {
			case Float:
				v.Float = -v.Float
			case Int:
				v.Int = -v.Int
			default:
				return SpecValue{}, false
			}
			return v, true
		case "+":
			if v.Type == Float || v.Type == Int || v.Type == Uint {
				return v, true
			}
		case "!", "not":
			if v.Type == Type("bool") {
				return SpecBool(!v.Bool), true
			}
		}
	case Binary:
		l, lok := evalSpec(x.L, env)
		r, rok := evalSpec(x.R, env)
		if !lok || !rok {
			return SpecValue{}, false
		}
		return evalBinary(x.Op, l, r)
	case Conditional:
		c, ok := evalSpec(x.Cond, env)
		if !ok || c.Type != Type("bool") {
			return SpecValue{}, false
		}
		if c.Bool {
			return evalSpec(x.Then, env)
		}
		return evalSpec(x.Alt, env)
	}
	return SpecValue{}, false
}

func evalBinary(op string, l, r SpecValue) (SpecValue, bool) {
	if l.Type == Type("bool") && r.Type == Type("bool") {
		switch op {
		case "&&", "and":
			return SpecBool(l.Bool && r.Bool), true
		case "||", "or":
			return SpecBool(l.Bool || r.Bool), true
		case "==":
			return SpecBool(l.Bool == r.Bool), true
		case "!=":
			return SpecBool(l.Bool != r.Bool), true
		}
		return SpecValue{}, false
	}
	if !isSpecNumber(l) || !isSpecNumber(r) {
		return SpecValue{}, false
	}
	if l.Type == Float || r.Type == Float {
		a, b := specAsFloat(l), specAsFloat(r)
		switch op {
		case "+":
			return finiteSpecFloat(a + b)
		case "-":
			return finiteSpecFloat(a - b)
		case "*":
			return finiteSpecFloat(a * b)
		case "/":
			if b != 0 {
				return finiteSpecFloat(a / b)
			}
		case "==":
			return SpecBool(a == b), true
		case "!=":
			return SpecBool(a != b), true
		case "<":
			return SpecBool(a < b), true
		case "<=":
			return SpecBool(a <= b), true
		case ">":
			return SpecBool(a > b), true
		case ">=":
			return SpecBool(a >= b), true
		}
		return SpecValue{}, false
	}
	if l.Type == Uint || r.Type == Uint {
		a, b := specAsUint(l), specAsUint(r)
		switch op {
		case "+":
			return SpecUint(a + b), true
		case "-":
			return SpecUint(a - b), true
		case "*":
			return SpecUint(a * b), true
		case "/":
			if b != 0 {
				return SpecUint(a / b), true
			}
		case "%":
			if b != 0 {
				return SpecUint(a % b), true
			}
		case "==":
			return SpecBool(a == b), true
		case "!=":
			return SpecBool(a != b), true
		case "<":
			return SpecBool(a < b), true
		case "<=":
			return SpecBool(a <= b), true
		case ">":
			return SpecBool(a > b), true
		case ">=":
			return SpecBool(a >= b), true
		}
		return SpecValue{}, false
	}
	a, b := l.Int, r.Int
	switch op {
	case "+":
		return SpecInt(a + b), true
	case "-":
		return SpecInt(a - b), true
	case "*":
		return SpecInt(a * b), true
	case "/":
		if b != 0 {
			return SpecInt(a / b), true
		}
	case "%":
		if b != 0 {
			return SpecInt(a % b), true
		}
	case "==":
		return SpecBool(a == b), true
	case "!=":
		return SpecBool(a != b), true
	case "<":
		return SpecBool(a < b), true
	case "<=":
		return SpecBool(a <= b), true
	case ">":
		return SpecBool(a > b), true
	case ">=":
		return SpecBool(a >= b), true
	}
	return SpecValue{}, false
}

func specExpr(v SpecValue, span Span) Expr {
	switch v.Type {
	case Float:
		return Lit{Value: v.Float, Span: span}
	case Int:
		return IntLit{Value: v.Int, Span: span}
	case Uint:
		return UintLit{Value: v.Uint, Span: span}
	case Type("bool"):
		value := int64(0)
		if v.Bool {
			value = 1
		}
		return Binary{Op: "==", L: IntLit{Value: value, Span: span}, R: IntLit{Value: 1, Span: span}, Span: span}
	default:
		return Lit{Value: v.Float, Span: span}
	}
}

func finiteSpecFloat(v float64) (SpecValue, bool) {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return SpecValue{}, false
	}
	return SpecFloat(v), true
}

func isSpecNumber(v SpecValue) bool { return v.Type == Float || v.Type == Int || v.Type == Uint }
func specAsFloat(v SpecValue) float64 {
	switch v.Type {
	case Float:
		return v.Float
	case Uint:
		return float64(v.Uint)
	default:
		return float64(v.Int)
	}
}
func specAsUint(v SpecValue) uint64 {
	if v.Type == Uint {
		return v.Uint
	}
	return uint64(v.Int)
}

func copySpecValues(in map[string]SpecValue) map[string]SpecValue {
	out := make(map[string]SpecValue, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func collectWrites(stmts []Stmt, out map[string]bool) {
	for _, stmt := range stmts {
		switch s := stmt.(type) {
		case VarDecl:
			out[s.Name] = true
		case Assign:
			out[s.Name] = true
		case If:
			collectWrites(s.Then, out)
			collectWrites(s.Else, out)
		case For:
			out[s.InitName] = true
			out[s.PostName] = true
			collectWrites(s.Body, out)
		}
	}
}

func collectMaterialCalls(m Material, out map[string]bool) {
	collectStmtCalls(m.Surface.Body, out)
	collectExprCalls(m.Surface.Result, out)
	if m.Specular != nil {
		collectStmtCalls(m.Specular.Body, out)
		collectExprCalls(m.Specular.Result, out)
	}
	if m.Vertex != nil {
		collectStmtCalls(m.Vertex.Body, out)
		collectExprCalls(m.Vertex.Result, out)
	}
}
func collectDeclCalls(f FuncDecl, out map[string]bool) {
	for _, b := range f.Body {
		collectExprCalls(b.Value, out)
	}
	collectExprCalls(f.Result, out)
}
func collectStmtCalls(stmts []Stmt, out map[string]bool) {
	for _, stmt := range stmts {
		switch s := stmt.(type) {
		case Let:
			collectExprCalls(s.Value, out)
		case VarDecl:
			collectExprCalls(s.Value, out)
		case Assign:
			collectExprCalls(s.Value, out)
		case If:
			collectExprCalls(s.Cond, out)
			collectStmtCalls(s.Then, out)
			collectStmtCalls(s.Else, out)
		case For:
			collectExprCalls(s.InitValue, out)
			collectExprCalls(s.Cond, out)
			collectExprCalls(s.PostValue, out)
			collectStmtCalls(s.Body, out)
		case IndexAssign:
			collectExprCalls(s.Index, out)
			collectExprCalls(s.Value, out)
		case IndexUpdate:
			collectExprCalls(s.Index, out)
			collectExprCalls(s.Value, out)
		case Return:
			collectExprCalls(s.Value, out)
		}
	}
}
func collectExprCalls(e Expr, out map[string]bool) {
	switch x := e.(type) {
	case Call:
		out[x.Func] = true
		for _, a := range x.Args {
			collectExprCalls(a, out)
		}
	case Member:
		collectExprCalls(x.E, out)
	case Binary:
		collectExprCalls(x.L, out)
		collectExprCalls(x.R, out)
	case Unary:
		collectExprCalls(x.E, out)
	case Conditional:
		collectExprCalls(x.Cond, out)
		collectExprCalls(x.Then, out)
		collectExprCalls(x.Alt, out)
	case IndexExpr:
		collectExprCalls(x.Arr, out)
		collectExprCalls(x.Index, out)
	case SuperCall:
		for _, a := range x.Args {
			collectExprCalls(a, out)
		}
	}
}
