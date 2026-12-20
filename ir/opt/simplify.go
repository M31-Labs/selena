package opt

import (
	"math"

	"m31labs.dev/selena/ir"
)

// isSimpleExpr reports whether e is a leaf that can be referenced twice
// without extra cost: a variable reference or an integer/float literal.
func isSimpleExpr(e ir.Expr) bool {
	switch e.(type) {
	case ir.Ref, ir.Lit, ir.IntLit, ir.UintLit:
		return true
	}
	return false
}

// swizzleIndex maps a vector component letter to its lane index, accepting
// both the xyzw and the rgba spelling. It returns -1 for any other byte.
func swizzleIndex(ch byte) int {
	switch ch {
	case 'x', 'r':
		return 0
	case 'y', 'g':
		return 1
	case 'z', 'b':
		return 2
	case 'w', 'a':
		return 3
	}
	return -1
}

// simpFiniteLit returns the value of e when e is a float literal holding a
// finite number. NaN and infinities never participate in folding.
func simpFiniteLit(e ir.Expr) (float64, bool) {
	lit, ok := e.(ir.Lit)
	if !ok {
		return 0, false
	}
	if math.IsNaN(lit.Value) || math.IsInf(lit.Value, 0) {
		return 0, false
	}
	return lit.Value, true
}

func simpIsLitZero(e ir.Expr) bool {
	v, ok := simpFiniteLit(e)
	return ok && v == 0
}

func simpIsLitOne(e ir.Expr) bool {
	v, ok := simpFiniteLit(e)
	return ok && v == 1
}

func simpIsFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// simplifyExpr rewrites e bottom-up with constant folding, NaN/signed-zero
// safe algebraic identities, strength reduction, scalar builtin folding and
// constructor/swizzle folding. defs holds immutable local definitions that a
// swizzle may look through to find a vector constructor; varTypes holds the
// IR type of locals so constructor argument widths are known.
func simplifyExpr(e ir.Expr, defs map[string]ir.Expr, varTypes map[string]ir.Type) ir.Expr {
	if e == nil {
		return nil
	}
	switch x := e.(type) {
	case ir.Ref:
		if defs != nil {
			if d, ok := defs[x.Name]; ok && isConstantExpr(d) {
				return d
			}
		}
		return x
	case ir.Construct:
		var args []ir.Expr
		for i, a := range x.Args {
			na := simplifyExpr(a, defs, varTypes)
			if args == nil && !sameExpr(a, na) {
				args = make([]ir.Expr, len(x.Args))
				copy(args, x.Args[:i])
			}
			if args != nil {
				args[i] = na
			}
		}
		if args != nil {
			x.Args = args
		}
		return simpConstruct(x, varTypes)
	case ir.Call:
		var args []ir.Expr
		for i, a := range x.Args {
			na := simplifyExpr(a, defs, varTypes)
			if args == nil && !sameExpr(a, na) {
				args = make([]ir.Expr, len(x.Args))
				copy(args, x.Args[:i])
			}
			if args != nil {
				args[i] = na
			}
		}
		if args != nil {
			x.Args = args
		}
		return simpCall(x)
	case ir.Binary:
		l := simplifyExpr(x.L, defs, varTypes)
		r := simplifyExpr(x.R, defs, varTypes)
		res := simpBinary(x.Op, l, r)
		if b, ok := res.(ir.Binary); ok {
			if contracted, ok := simpFMA(b.Op, b.L, b.R, defs, varTypes); ok {
				return contracted
			}
		}
		return res
	case ir.Unary:
		x.E = simplifyExpr(x.E, defs, varTypes)
		return simpUnary(x)
	case ir.Swizzle:
		x.E = simplifyExpr(x.E, defs, varTypes)
		return simpSwizzle(x, defs, varTypes)
	case ir.Conditional:
		x.Cond = simplifyExpr(x.Cond, defs, varTypes)
		x.Then = simplifyExpr(x.Then, defs, varTypes)
		x.Alt = simplifyExpr(x.Alt, defs, varTypes)
		if sameExpr(x.Then, x.Alt) && exprEffect(x.Cond) == effectPure && exprEffect(x.Then) == effectPure {
			return x.Then
		}
		return x
	case ir.Index:
		x.Arr = simplifyExpr(x.Arr, defs, varTypes)
		x.Idx = simplifyExpr(x.Idx, defs, varTypes)
		return x
	case ir.Sample:
		x.UV = simplifyExpr(x.UV, defs, varTypes)
		return x
	case ir.SampleLevel:
		x.UV = simplifyExpr(x.UV, defs, varTypes)
		x.LOD = simplifyExpr(x.LOD, defs, varTypes)
		return x
	case ir.SampleGrad:
		x.UV = simplifyExpr(x.UV, defs, varTypes)
		x.DX = simplifyExpr(x.DX, defs, varTypes)
		x.DY = simplifyExpr(x.DY, defs, varTypes)
		return x
	case ir.SampleDepth:
		x.UV = simplifyExpr(x.UV, defs, varTypes)
		if x.Layer != nil {
			x.Layer = simplifyExpr(x.Layer, defs, varTypes)
		}
		return x
	case ir.SampleCube:
		x.Dir = simplifyExpr(x.Dir, defs, varTypes)
		return x
	case ir.SampleCubeLevel:
		x.Dir = simplifyExpr(x.Dir, defs, varTypes)
		x.LOD = simplifyExpr(x.LOD, defs, varTypes)
		return x
	case ir.SceneSample:
		x.UV = simplifyExpr(x.UV, defs, varTypes)
		return x
	case ir.SceneSampleLevel:
		x.UV = simplifyExpr(x.UV, defs, varTypes)
		x.LOD = simplifyExpr(x.LOD, defs, varTypes)
		return x
	case ir.StateSampleUV:
		x.UV = simplifyExpr(x.UV, defs, varTypes)
		return x
	case ir.Load:
		x.X = simplifyExpr(x.X, defs, varTypes)
		x.Y = simplifyExpr(x.Y, defs, varTypes)
		return x
	default:
		// Ref, Lit, IntLit, UintLit, SceneSize, CellUV, StateSample,
		// TextureSize are leaves.
		return e
	}
}

func isConstantExpr(e ir.Expr) bool {
	switch x := e.(type) {
	case ir.Lit:
		return simpIsFinite(x.Value)
	case ir.IntLit, ir.UintLit:
		return true
	case ir.Construct:
		for _, a := range x.Args {
			if !isConstantExpr(a) {
				return false
			}
		}
		return true
	}
	return false
}

// simpUnary folds double negation and negation of a finite float literal.
func simpUnary(x ir.Unary) ir.Expr {
	switch x.Op {
	case "-":
		if inner, ok := x.E.(ir.Unary); ok && inner.Op == "-" {
			return inner.E
		}
		if v, ok := simpFiniteLit(x.E); ok {
			return ir.Lit{Value: -v}
		}
	case "!":
		if inner, ok := x.E.(ir.Unary); ok && inner.Op == "!" {
			return inner.E
		}
	}
	return x
}

// simpFMA contracts matching float or float-vector multiplication-plus-addition
// expressions. It is reached only by the optimizer, which callers enable
// explicitly; ordinary compilation retains the original expression tree.
func simpFMA(op string, l, r ir.Expr, defs map[string]ir.Expr, varTypes map[string]ir.Type) (ir.Expr, bool) {
	if op != "+" && op != "-" {
		return nil, false
	}
	var a, b, c ir.Expr
	if product, ok := l.(ir.Binary); ok && product.Op == "*" {
		a, b, c = product.L, product.R, r
		if op == "-" {
			c = simpUnary(ir.Unary{Op: "-", E: r})
		}
	} else if product, ok := r.(ir.Binary); ok && product.Op == "*" {
		if op == "+" {
			a, b, c = product.L, product.R, l
		} else {
			a, b, c = simpUnary(ir.Unary{Op: "-", E: product.L}), product.R, l
		}
	} else {
		return nil, false
	}
	ta, oka := simpFloatType(a, defs, varTypes)
	tb, okb := simpFloatType(b, defs, varTypes)
	tc, okc := simpFloatType(c, defs, varTypes)
	if !oka || !okb || !okc || ta != tb || tb != tc {
		return nil, false
	}
	return ir.Call{Func: "fma", Args: []ir.Expr{a, b, c}}, true
}

func simpIsFloatValueType(t ir.Type) bool {
	return t == ir.Float || t == ir.Vec2 || t == ir.Vec3 || t == ir.Vec4
}

func simpFloatType(e ir.Expr, defs map[string]ir.Expr, varTypes map[string]ir.Type) (ir.Type, bool) {
	return simpFloatTypeDepth(e, defs, varTypes, 0)
}

func simpFloatTypeDepth(e ir.Expr, defs map[string]ir.Expr, varTypes map[string]ir.Type, depth int) (ir.Type, bool) {
	if e == nil || depth > 8 {
		return "", false
	}
	switch x := e.(type) {
	case ir.Lit:
		return ir.Float, true
	case ir.IntLit, ir.UintLit:
		return "", false
	case ir.Ref:
		if varTypes != nil {
			if t, ok := varTypes[x.Name]; ok {
				return t, simpIsFloatValueType(t)
			}
		}
		if defs != nil {
			if d, ok := defs[x.Name]; ok {
				return simpFloatTypeDepth(d, defs, varTypes, depth+1)
			}
		}
		return "", false
	case ir.Construct:
		return x.Type, simpIsFloatValueType(x.Type)
	case ir.Swizzle:
		if _, ok := simpFloatTypeDepth(x.E, defs, varTypes, depth+1); !ok {
			return "", false
		}
		switch len(x.Field) {
		case 1:
			return ir.Float, true
		case 2:
			return ir.Vec2, true
		case 3:
			return ir.Vec3, true
		case 4:
			return ir.Vec4, true
		}
		return "", false
	case ir.Unary:
		if x.Op == "+" || x.Op == "-" {
			return simpFloatTypeDepth(x.E, defs, varTypes, depth+1)
		}
		return "", false
	case ir.Binary:
		if x.Op != "+" && x.Op != "-" && x.Op != "*" && x.Op != "/" {
			return "", false
		}
		lt, lok := simpFloatTypeDepth(x.L, defs, varTypes, depth+1)
		rt, rok := simpFloatTypeDepth(x.R, defs, varTypes, depth+1)
		if !lok || !rok {
			return "", false
		}
		if lt == rt {
			return lt, true
		}
		if lt == ir.Float && simpIsFloatValueType(rt) {
			return rt, true
		}
		if rt == ir.Float && simpIsFloatValueType(lt) {
			return lt, true
		}
		return "", false
	case ir.Sample, ir.SampleLevel, ir.SampleGrad, ir.SampleCube, ir.SampleCubeLevel,
		ir.SceneSample, ir.SceneSampleLevel, ir.StateSample, ir.StateSampleUV, ir.Load:
		return ir.Vec4, true
	case ir.SampleDepth:
		return ir.Float, true
	case ir.Call:
		switch x.Func {
		case "dot", "length", "distance":
			return ir.Float, true
		case "cross":
			return ir.Vec3, true
		case "sin", "cos", "tan", "asin", "acos", "atan",
			"exp", "exp2", "log", "log2", "sqrt", "inverseSqrt",
			"abs", "sign", "floor", "ceil", "round", "fract",
			"normalize", "dFdx", "dFdy", "fwidth":
			if len(x.Args) > 0 {
				return simpFloatTypeDepth(x.Args[0], defs, varTypes, depth+1)
			}
		case "min", "max", "pow", "step", "mod", "reflect":
			if len(x.Args) == 2 {
				lt, lok := simpFloatTypeDepth(x.Args[0], defs, varTypes, depth+1)
				rt, rok := simpFloatTypeDepth(x.Args[1], defs, varTypes, depth+1)
				if !lok || !rok {
					return "", false
				}
				if lt == rt {
					return lt, true
				}
				if rt == ir.Float {
					return lt, true
				}
				if lt == ir.Float {
					return rt, true
				}
			}
		case "fma", "mix", "clamp", "smoothstep", "refract":
			if len(x.Args) > 0 {
				return simpFloatTypeDepth(x.Args[0], defs, varTypes, depth+1)
			}
		}
		return "", false
	default:
		return "", false
	}
}

// simpMatrixComponents extracts a fully literal matrix or vector constructor.
// Matrix and vector literals are deliberately evaluated as floating-point
// expressions below instead of applying identities to unknown values: even a
// zero matrix times NaN is NaN, and eliminating zero terms can change signed
// zero. The returned matrix lanes use the IR's column-major constructor order.
func simpMatrixComponents(e ir.Expr, matrix bool) ([]float64, int, bool) {
	ctor, ok := e.(ir.Construct)
	if !ok {
		return nil, 0, false
	}
	width := 0
	if matrix {
		switch ctor.Type {
		case ir.Mat3:
			width = 3
		case ir.Mat4:
			width = 4
		default:
			return nil, 0, false
		}
	} else {
		var valid bool
		width, valid = simpTypeWidth(ctor.Type)
		if !valid || width < 2 {
			return nil, 0, false
		}
	}
	count := width
	if matrix {
		count *= width
	}
	lanes := make([]float64, count)
	if len(ctor.Args) == 1 {
		value, ok := simpFiniteLit(ctor.Args[0])
		if !ok {
			return nil, 0, false
		}
		if matrix {
			for i := 0; i < width; i++ {
				lanes[i*width+i] = value
			}
		} else {
			for i := range lanes {
				lanes[i] = value
			}
		}
		return lanes, width, true
	}
	if len(ctor.Args) != count {
		return nil, 0, false
	}
	for i, arg := range ctor.Args {
		value, ok := simpFiniteLit(arg)
		if !ok {
			return nil, 0, false
		}
		lanes[i] = value
	}
	return lanes, width, true
}

// simpMatrixProduct evaluates a matrix-vector or matrix-matrix product only
// when both operands are known finite literals and pure. This retains NaN and
// signed-zero behavior instead of replacing algebraic identities blindly.
func simpMatrixProduct(l, r ir.Expr) (ir.Expr, bool) {
	if exprEffect(l) != effectPure || exprEffect(r) != effectPure {
		return nil, false
	}
	left, n, leftMatrix := simpMatrixComponents(l, true)
	if !leftMatrix {
		return nil, false
	}
	if rightVector, width, ok := simpMatrixComponents(r, false); ok && width == n {
		result := make([]ir.Expr, n)
		for row := 0; row < n; row++ {
			sum := left[row] * rightVector[0]
			if !simpIsFinite(sum) {
				return nil, false
			}
			for col := 1; col < n; col++ {
				product := left[col*n+row] * rightVector[col]
				sum += product
				if !simpIsFinite(sum) {
					return nil, false
				}
			}
			result[row] = ir.Lit{Value: sum}
		}
		vecType, ok := simpVecType(n)
		if !ok {
			return nil, false
		}
		return ir.Construct{Type: vecType, Args: result}, true
	}
	right, width, rightMatrix := simpMatrixComponents(r, true)
	if !rightMatrix || width != n {
		return nil, false
	}
	result := make([]ir.Expr, n*n)
	for col := 0; col < n; col++ {
		for row := 0; row < n; row++ {
			sum := left[row] * right[col*n]
			if !simpIsFinite(sum) {
				return nil, false
			}
			for k := 1; k < n; k++ {
				product := left[k*n+row] * right[col*n+k]
				sum += product
				if !simpIsFinite(sum) {
					return nil, false
				}
			}
			result[col*n+row] = ir.Lit{Value: sum}
		}
	}
	matType := ir.Mat3
	if n == 4 {
		matType = ir.Mat4
	}
	return ir.Construct{Type: matType, Args: result}, true
}

// simpBinary folds constant arithmetic and applies identities that preserve
// NaN and signed zero. Multiplication by 0 and x-x are deliberately never
// rewritten: they turn NaN into 0 and lose signed zero.
func simpBinary(op string, l, r ir.Expr) ir.Expr {
	if op == "*" {
		if folded, ok := simpMatrixProduct(l, r); ok {
			return folded
		}
	}

	if op == "&&" || op == "||" {
		lv, lok := constantBool(l)
		rv, rok := constantBool(r)
		if lok && rok {
			v := lv && rv
			if op == "||" {
				v = lv || rv
			}
			if v {
				return ir.Binary{Op: "==", L: ir.Lit{Value: 1}, R: ir.Lit{Value: 1}}
			}
			return ir.Binary{Op: "!=", L: ir.Lit{Value: 1}, R: ir.Lit{Value: 1}}
		}
		return ir.Binary{Op: op, L: l, R: r}
	}
	if op == "==" || op == "!=" || op == "<" || op == "<=" || op == ">" || op == ">=" {
		if lv, lok := simpFiniteLit(l); lok {
			if rv, rok := simpFiniteLit(r); rok {
				v := false
				switch op {
				case "==":
					v = lv == rv
				case "!=":
					v = lv != rv
				case "<":
					v = lv < rv
				case "<=":
					v = lv <= rv
				case ">":
					v = lv > rv
				case ">=":
					v = lv >= rv
				}
				// The IR has no boolean literal node; 1==1 and 1!=1 encode truth values.
				if v {
					return ir.Binary{Op: "==", L: ir.Lit{Value: 1}, R: ir.Lit{Value: 1}}
				}
				return ir.Binary{Op: "!=", L: ir.Lit{Value: 1}, R: ir.Lit{Value: 1}}
			}
		}
		return ir.Binary{Op: op, L: l, R: r}
	}
	switch op {
	case "+", "-", "*", "/":
	default:
		return ir.Binary{Op: op, L: l, R: r}
	}
	if op == "*" {
		if v, ok := simpFiniteLit(r); ok && v == -1 {
			return ir.Unary{Op: "-", E: l}
		}
		if v, ok := simpFiniteLit(l); ok && v == -1 {
			return ir.Unary{Op: "-", E: r}
		}
	}
	if op == "+" {
		if n, ok := r.(ir.Unary); ok && n.Op == "-" {
			return ir.Binary{Op: "-", L: l, R: n.E}
		}
		if n, ok := l.(ir.Unary); ok && n.Op == "-" {
			return ir.Binary{Op: "-", L: r, R: n.E}
		}
	}
	if op == "/" {
		if c, ok := simpFiniteLit(r); ok && c != 0 {
			inv := 1 / c
			if simpIsFinite(inv) && math.Abs(inv) > 0 && inv != c {
				return ir.Binary{Op: "*", L: l, R: ir.Lit{Value: inv}}
			}
		}
	}
	if op == "*" || op == "+" {
		if inner, ok := l.(ir.Binary); ok && inner.Op == op {
			if a, ok := simpFiniteLit(inner.R); ok {
				if b, ok := simpFiniteLit(r); ok {
					v := a + b
					if op == "*" {
						v = a * b
					}
					if simpIsFinite(v) {
						return ir.Binary{Op: op, L: inner.L, R: ir.Lit{Value: v}}
					}
				}
			}
		}
	}
	if lv, lok := simpFiniteLit(l); lok {
		if rv, rok := simpFiniteLit(r); rok {
			if op != "/" || rv != 0 {
				var v float64
				switch op {
				case "+":
					v = lv + rv
				case "-":
					v = lv - rv
				case "*":
					v = lv * rv
				case "/":
					v = lv / rv
				}
				if simpIsFinite(v) {
					return ir.Lit{Value: v}
				}
			}
		}
	}
	switch op {
	case "+":
		if simpIsLitZero(r) {
			return l
		}
		if simpIsLitZero(l) {
			return r
		}
	case "-":
		if simpIsLitZero(r) {
			return l
		}
		if simpIsLitZero(l) {
			if n, ok := r.(ir.Unary); ok && n.Op == "-" {
				return n.E
			}
			return ir.Unary{Op: "-", E: r}
		}
	case "*":
		if simpIsLitOne(r) {
			return l
		}
		if simpIsLitOne(l) {
			return r
		}
	case "/":
		if simpIsLitOne(r) {
			return l
		}
		if v, ok := simpFiniteLit(l); ok && v == 1 {
			if c, ok := r.(ir.Call); ok && c.Func == "sqrt" && len(c.Args) == 1 {
				return ir.Call{Func: "inverseSqrt", Args: []ir.Expr{c.Args[0]}}
			}
		}
	}
	return ir.Binary{Op: op, L: l, R: r}
}

// simpCall folds scalar pure math builtins on finite literal arguments and
// applies the mix/clamp/pow algebraic rules.
func simpCall(x ir.Call) ir.Expr {
	if x.Func == "sqrt" && len(x.Args) == 1 {
		if dot, ok := x.Args[0].(ir.Call); ok && dot.Func == "dot" && len(dot.Args) == 2 &&
			sameExpr(dot.Args[0], dot.Args[1]) && exprEffect(dot.Args[0]) == effectPure {
			return ir.Call{Func: "length", Args: []ir.Expr{dot.Args[0]}}
		}
	}
	if lit, ok := simpFoldScalarCall(x); ok {
		return lit
	}
	switch x.Func {
	case "mix":
		if len(x.Args) == 3 {
			if lit, ok := x.Args[2].(ir.Lit); ok {
				if lit.Value == 0 && exprEffect(x.Args[1]) < effectBarrier {
					return x.Args[0]
				}
				if lit.Value == 1 && exprEffect(x.Args[0]) < effectBarrier {
					return x.Args[1]
				}
			}
		}
	case "clamp":
		if len(x.Args) == 3 {
			if inner, ok := x.Args[0].(ir.Call); ok && inner.Func == "clamp" && len(inner.Args) == 3 {
				if clampBoundEqual(x.Args[1], inner.Args[1]) && clampBoundEqual(x.Args[2], inner.Args[2]) {
					return inner
				}
			}
		}
	case "pow":
		if len(x.Args) == 2 {
			base, exp := x.Args[0], x.Args[1]
			if ev, ok := simpFiniteLit(exp); ok {
				if ev == -0.5 {
					return ir.Call{Func: "inverseSqrt", Args: []ir.Expr{base}}
				}
				if ev == -1 {
					return ir.Binary{Op: "/", L: ir.Lit{Value: 1}, R: base}
				}
				if ev >= 2 && ev <= 8 && math.Trunc(ev) == ev {
					return ir.Call{Func: "pow", Args: []ir.Expr{base, exp}}
				}
				switch ev {
				case 1:
					return base
				case 2:
					if isSimpleExpr(base) {
						return ir.Binary{Op: "*", L: base, R: base}
					}
				case 0.5:
					return ir.Call{Func: "sqrt", Args: []ir.Expr{base}}
				}
			}
			if bv, ok := simpFiniteLit(base); ok && bv == 2 {
				return ir.Call{Func: "exp2", Args: []ir.Expr{exp}}
			}
		}
	}
	return x
}

// clampBoundEqual reports whether both clamp bounds are equal float literals.
func clampBoundEqual(a, b ir.Expr) bool {
	la, ok := a.(ir.Lit)
	if !ok {
		return false
	}
	lb, ok := b.(ir.Lit)
	if !ok {
		return false
	}
	return la.Value == lb.Value
}

// simpFoldScalarCall constant-folds a scalar builtin call whose arguments are
// all finite float literals, provided the result is finite too.
func simpFoldScalarCall(x ir.Call) (ir.Expr, bool) {
	vals := make([]float64, len(x.Args))
	for i, a := range x.Args {
		v, ok := simpFiniteLit(a)
		if !ok {
			return nil, false
		}
		vals[i] = v
	}
	v, ok := simpEvalScalarCall(x.Func, vals)
	if !ok || !simpIsFinite(v) {
		return nil, false
	}
	return ir.Lit{Value: v}, true
}

// simpEvalScalarCall evaluates a foldable scalar math builtin. It returns
// ok == false for functions outside the foldable set, wrong arities, or inputs
// where the builtin's result is undefined (log of a non-positive value, sqrt
// of a negative value, and so on).
func simpEvalScalarCall(name string, v []float64) (float64, bool) {
	switch name {
	case "abs":
		if len(v) != 1 {
			return 0, false
		}
		return math.Abs(v[0]), true
	case "floor":
		if len(v) != 1 {
			return 0, false
		}
		return math.Floor(v[0]), true
	case "ceil":
		if len(v) != 1 {
			return 0, false
		}
		return math.Ceil(v[0]), true
	case "round":
		if len(v) != 1 {
			return 0, false
		}
		return math.Round(v[0]), true
	case "sqrt":
		if len(v) != 1 || v[0] < 0 {
			return 0, false
		}
		return math.Sqrt(v[0]), true
	case "sin":
		if len(v) != 1 {
			return 0, false
		}
		return math.Sin(v[0]), true
	case "cos":
		if len(v) != 1 {
			return 0, false
		}
		return math.Cos(v[0]), true
	case "tan":
		if len(v) != 1 {
			return 0, false
		}
		return math.Tan(v[0]), true
	case "exp":
		if len(v) != 1 {
			return 0, false
		}
		return math.Exp(v[0]), true
	case "exp2":
		if len(v) != 1 {
			return 0, false
		}
		return math.Exp2(v[0]), true
	case "log":
		if len(v) != 1 || v[0] <= 0 {
			return 0, false
		}
		return math.Log(v[0]), true
	case "log2":
		if len(v) != 1 || v[0] <= 0 {
			return 0, false
		}
		return math.Log2(v[0]), true
	case "fract":
		if len(v) != 1 {
			return 0, false
		}
		return v[0] - math.Floor(v[0]), true
	case "sign":
		if len(v) != 1 {
			return 0, false
		}
		switch {
		case v[0] > 0:
			return 1, true
		case v[0] < 0:
			return -1, true
		default:
			return 0, true
		}
	case "radians":
		if len(v) != 1 {
			return 0, false
		}
		return v[0] * (math.Pi / 180), true
	case "degrees":
		if len(v) != 1 {
			return 0, false
		}
		return v[0] * (180 / math.Pi), true
	case "inverseSqrt", "inversesqrt":
		if len(v) != 1 || v[0] <= 0 {
			return 0, false
		}
		return 1 / math.Sqrt(v[0]), true
	case "min":
		if len(v) != 2 {
			return 0, false
		}
		return math.Min(v[0], v[1]), true
	case "max":
		if len(v) != 2 {
			return 0, false
		}
		return math.Max(v[0], v[1]), true
	case "pow":
		if len(v) != 2 {
			return 0, false
		}
		return math.Pow(v[0], v[1]), true
	case "step":
		if len(v) != 2 {
			return 0, false
		}
		if v[1] < v[0] {
			return 0, true
		}
		return 1, true
	case "clamp":
		if len(v) != 3 {
			return 0, false
		}
		return math.Min(math.Max(v[0], v[1]), v[2]), true
	case "mix":
		if len(v) != 3 {
			return 0, false
		}
		return v[0]*(1-v[2]) + v[1]*v[2], true
	case "smoothstep":
		if len(v) != 3 {
			return 0, false
		}
		t := (v[2] - v[0]) / (v[1] - v[0])
		if t < 0 {
			t = 0
		} else if t > 1 {
			t = 1
		}
		return t * t * (3 - 2*t), true
	}
	return 0, false
}

// simpTypeWidth returns the component count of a scalar or vector type.
func simpTypeWidth(t ir.Type) (int, bool) {
	switch t {
	case ir.Float, ir.Int, ir.Uint, ir.Bool:
		return 1, true
	case ir.Vec2:
		return 2, true
	case ir.Vec3:
		return 3, true
	case ir.Vec4:
		return 4, true
	}
	return 0, false
}

// simpVecType returns the vector type holding n components.
func simpVecType(n int) (ir.Type, bool) {
	switch n {
	case 2:
		return ir.Vec2, true
	case 3:
		return ir.Vec3, true
	case 4:
		return ir.Vec4, true
	}
	return "", false
}

// simpArgWidth returns how many vector lanes e contributes when e is an
// argument to a vector constructor. Widths are only reported when they are
// exactly known; an unknown width prevents folding across that lane.
func simpArgWidth(e ir.Expr, defs map[string]ir.Expr, varTypes map[string]ir.Type) (int, bool) {
	switch a := e.(type) {
	case ir.Lit, ir.IntLit, ir.UintLit:
		return 1, true
	case ir.Swizzle:
		if len(a.Field) == 0 || len(a.Field) > 4 {
			return 0, false
		}
		for i := 0; i < len(a.Field); i++ {
			if swizzleIndex(a.Field[i]) < 0 {
				return 0, false
			}
		}
		return len(a.Field), true
	case ir.Construct:
		return simpTypeWidth(a.Type)
	case ir.Ref:
		if varTypes != nil {
			if t, ok := varTypes[a.Name]; ok {
				if w, ok := simpTypeWidth(t); ok {
					return w, true
				}
			}
		}
		if defs != nil {
			if d, ok := defs[a.Name]; ok {
				switch y := d.(type) {
				case ir.Lit, ir.IntLit, ir.UintLit:
					return 1, true
				case ir.Construct:
					return simpTypeWidth(y.Type)
				case ir.Swizzle:
					if len(y.Field) == 0 || len(y.Field) > 4 {
						return 0, false
					}
					for i := 0; i < len(y.Field); i++ {
						if swizzleIndex(y.Field[i]) < 0 {
							return 0, false
						}
					}
					return len(y.Field), true
				}
			}
		}
		return 0, false
	default:
		return 0, false
	}
}

// simpConstruct collapses the identity reconstruction
// vecN(v.x, v.y, ...) back to the vector variable v when its type is known.
func simpConstruct(x ir.Construct, varTypes map[string]ir.Type) ir.Expr {
	w, ok := simpTypeWidth(x.Type)
	if !ok || w < 2 || len(x.Args) != w {
		return x
	}
	var name string
	for i, a := range x.Args {
		sw, ok := a.(ir.Swizzle)
		if !ok || len(sw.Field) != 1 || swizzleIndex(sw.Field[0]) != i {
			return x
		}
		ref, ok := sw.E.(ir.Ref)
		if !ok {
			return x
		}
		if i == 0 {
			name = ref.Name
		} else if ref.Name != name {
			return x
		}
	}
	if varTypes == nil || varTypes[name] != x.Type {
		return x
	}
	return ir.Ref{Name: name}
}

// simpSwizzle folds e.g. vec3(a, b, c).x to a and vec4(v3, w).xyz to v3,
// resolving the target through defs and using varTypes/defs to know each
// constructor argument's lane width. Arguments that the selection drops are
// only discarded when they carry no barrier side effect (implicit-derivative
// lanes such as unused derivatives are intentionally droppable).
func simpSwizzle(x ir.Swizzle, defs map[string]ir.Expr, varTypes map[string]ir.Type) ir.Expr {
	// Compose nested swizzles: (e.f).g -> e.<composed>.
	if inner, ok := x.E.(ir.Swizzle); ok {
		if len(x.Field) == 0 || len(x.Field) > 4 {
			return x
		}
		f := make([]byte, 0, len(x.Field))
		for i := 0; i < len(x.Field); i++ {
			idx := swizzleIndex(x.Field[i])
			if idx < 0 || idx >= len(inner.Field) {
				return x
			}
			f = append(f, inner.Field[idx])
		}
		return simplifyExpr(ir.Swizzle{E: inner.E, Field: string(f)}, defs, varTypes)
	}

	base := x.E
	if ref, ok := base.(ir.Ref); ok && defs != nil {
		if d, ok := defs[ref.Name]; ok {
			base = d
		}
	}
	ctor, ok := base.(ir.Construct)
	if !ok {
		return x
	}
	switch ctor.Type {
	case ir.Vec2, ir.Vec3, ir.Vec4:
	default:
		return x
	}

	field := x.Field
	if len(field) == 0 || len(field) > 4 {
		return x
	}
	lanes := make([]int, len(field))
	for i := 0; i < len(field); i++ {
		idx := swizzleIndex(field[i])
		if idx < 0 {
			return x
		}
		lanes[i] = idx
	}

	type laneSrc struct {
		arg   int
		off   int
		width int
	}
	srcs := make([]laneSrc, len(lanes))
	resolved := 0
	ctorWidth, hasCtorWidth := simpTypeWidth(ctor.Type)
	pos := 0
	for ai, a := range ctor.Args {
		var w int
		var ok bool
		if hasCtorWidth && len(ctor.Args) == ctorWidth {
			w, ok = 1, true
		} else {
			w, ok = simpArgWidth(a, defs, varTypes)
		}
		if !ok {
			break
		}
		for li, lane := range lanes {
			if srcs[li].width == 0 && lane >= pos && lane < pos+w {
				srcs[li] = laneSrc{arg: ai, off: lane - pos, width: w}
				resolved++
			}
		}
		pos += w
		if resolved == len(lanes) {
			break
		}
	}
	for _, s := range srcs {
		if s.width == 0 {
			return x
		}
	}

	used := make([]bool, len(ctor.Args))
	for _, s := range srcs {
		used[s.arg] = true
	}
	for ai, a := range ctor.Args {
		if !used[ai] && exprEffect(a) >= effectBarrier {
			return x
		}
	}

	parts := make([]ir.Expr, 0, len(lanes))
	for i := 0; i < len(lanes); {
		s := srcs[i]
		argExpr := ctor.Args[s.arg]
		if s.width <= 1 {
			parts = append(parts, argExpr)
			i++
			continue
		}
		j := i
		for j+1 < len(lanes) && srcs[j+1].arg == s.arg {
			j++
		}
		count := j - i + 1
		whole := count == s.width && srcs[i].off == 0
		if whole {
			for k := i; k <= j; k++ {
				if srcs[k].off != k-i {
					whole = false
					break
				}
			}
		}
		if whole {
			parts = append(parts, argExpr)
			i = j + 1
			continue
		}
		f := make([]byte, 0, count)
		for k := i; k <= j; k++ {
			f = append(f, "xyzw"[srcs[k].off])
		}
		var part ir.Expr = simpSwizzle(ir.Swizzle{E: argExpr, Field: string(f)}, defs, varTypes)
		parts = append(parts, part)
		i = j + 1
	}
	if len(parts) == 1 {
		return parts[0]
	}
	t, ok := simpVecType(len(lanes))
	if !ok {
		return x
	}
	return ir.Construct{Type: t, Args: parts}
}

// expandSmallPows strength-reduces let y = pow(x, n) for small integer
// exponents n in {2,...,8} into a multiplication chain, hoisting a
// non-trivial base into a temporary so it is evaluated once. Statements that
// are not immutable let declarations of a pow call are returned unchanged.
func expandSmallPows(s ir.Stmt, fresh func(string) string) []ir.Stmt {
	if s.CF != nil || s.Mutable || s.Target == "" {
		return []ir.Stmt{s}
	}
	call, ok := s.Value.(ir.Call)
	if !ok || call.Func != "pow" || len(call.Args) != 2 {
		return []ir.Stmt{s}
	}
	exp, ok := simpPowExponent(call.Args[1])
	if !ok {
		return []ir.Stmt{s}
	}
	if exp < 2 || exp > 8 || math.Trunc(exp) != exp {
		return []ir.Stmt{s}
	}
	x := call.Args[0]
	xType := s.Type
	if len(call.ArgTypes) > 0 && call.ArgTypes[0] != "" {
		xType = call.ArgTypes[0]
	}
	if xType == "" {
		return []ir.Stmt{s}
	}

	out := make([]ir.Stmt, 0, 4)
	base := x
	if !isSimpleExpr(x) {
		bName := fresh(s.Target + "_b")
		out = append(out, ir.Stmt{Target: bName, Type: xType, Value: x})
		base = ir.Ref{Name: bName}
	}
	var sqName, x4Name string
	sqName = fresh(s.Target + "_sq")
	out = append(out, ir.Stmt{Target: sqName, Type: xType, Value: ir.Binary{Op: "*", L: base, R: base}})
	if exp >= 4 {
		x4Name = fresh(s.Target + "_x4")
		out = append(out, ir.Stmt{Target: x4Name, Type: xType, Value: ir.Binary{Op: "*", L: ir.Ref{Name: sqName}, R: ir.Ref{Name: sqName}}})
	}
	switch int(exp) {
	case 2:
		s.Value = ir.Binary{Op: "*", L: base, R: base}
	case 3:
		s.Value = ir.Binary{Op: "*", L: ir.Ref{Name: sqName}, R: base}
	case 4:
		s.Value = ir.Ref{Name: x4Name}
	case 5:
		s.Value = ir.Binary{Op: "*", L: ir.Ref{Name: x4Name}, R: base}
	case 6:
		s.Value = ir.Binary{Op: "*", L: ir.Ref{Name: x4Name}, R: ir.Ref{Name: sqName}}
	case 7:
		s.Value = ir.Binary{Op: "*", L: ir.Binary{Op: "*", L: ir.Ref{Name: x4Name}, R: ir.Ref{Name: sqName}}, R: base}
	case 8:
		s.Value = ir.Binary{Op: "*", L: ir.Ref{Name: x4Name}, R: ir.Ref{Name: x4Name}}
	}
	out = append(out, s)
	return out
}

// simpPowExponent extracts a finite scalar exponent from a literal or from a
// uniform vector constructor whose arguments are all the same float literal.
func simpPowExponent(e ir.Expr) (float64, bool) {
	switch x := e.(type) {
	case ir.Lit:
		if math.IsNaN(x.Value) || math.IsInf(x.Value, 0) {
			return 0, false
		}
		return x.Value, true
	case ir.Construct:
		if len(x.Args) == 0 {
			return 0, false
		}
		var val float64
		for i, a := range x.Args {
			lit, ok := a.(ir.Lit)
			if !ok || math.IsNaN(lit.Value) || math.IsInf(lit.Value, 0) {
				return 0, false
			}
			if i == 0 {
				val = lit.Value
			} else if lit.Value != val {
				return 0, false
			}
		}
		return val, true
	}
	return 0, false
}
