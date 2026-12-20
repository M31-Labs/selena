package opt

import (
	"fmt"
	"math"

	"m31labs.dev/selena/ir"
)

// unrollModule expands eligible loops in every shader stage. The transformation
// is deliberately conservative: it accepts only canonical signed-integer loops
// with a literal initial value and a constant unit stride, and rejects any loop
// body with an early exit.
func unrollModule(m ir.Module, maxTrips int) (ir.Module, bool) {
	used := make(map[string]bool)
	optCollectStageNames(m.Vertex, used)
	optCollectStageNames(m.Fragment, used)
	if m.Specular != nil {
		optCollectStageNames(*m.Specular, used)
	}
	seq := 0
	fresh := func(prefix string) string {
		for {
			name := fmt.Sprintf("%s_unroll%d", prefix, seq)
			seq++
			if !used[name] {
				used[name] = true
				return name
			}
		}
	}
	var changed, c bool
	m.Vertex.Body, changed = unrollStatements(m.Vertex.Body, maxTrips, fresh)
	m.Fragment.Body, c = unrollStatements(m.Fragment.Body, maxTrips, fresh)
	changed = changed || c
	if m.Specular != nil {
		sp := *m.Specular
		sp.Body, c = unrollStatements(sp.Body, maxTrips, fresh)
		changed = changed || c
		m.Specular = &sp
	}
	return m, changed
}

func unrollStatements(stmts []ir.Stmt, maxTrips int, fresh func(string) string) ([]ir.Stmt, bool) {
	out := make([]ir.Stmt, 0, len(stmts))
	changed := false
	for _, s := range stmts {
		if s.CF == nil {
			out = append(out, s)
			continue
		}
		switch cf := s.CF.(type) {
		case ir.IfCF:
			var c bool
			cf.Then, c = unrollStatements(cf.Then, maxTrips, fresh)
			changed = changed || c
			cf.Else, c = unrollStatements(cf.Else, maxTrips, fresh)
			changed = changed || c
			s.CF = cf
			out = append(out, s)
		case ir.ForCF:
			var c bool
			cf.Body, c = unrollStatements(cf.Body, maxTrips, fresh)
			changed = changed || c
			if expanded, ok := unrollFor(cf, maxTrips, fresh); ok {
				out = append(out, expanded...)
				changed = true
			} else {
				s.CF = cf
				out = append(out, s)
			}
		default:
			out = append(out, s)
		}
	}
	return out, changed
}

func unrollFor(cf ir.ForCF, maxTrips int, fresh func(string) string) ([]ir.Stmt, bool) {
	if maxTrips <= 0 || cf.InitType != ir.Int || cf.InitTarget == "" || cf.PostTarget != cf.InitTarget {
		return nil, false
	}
	start, ok := integerConstant(cf.InitValue)
	if !ok {
		return nil, false
	}
	stepExpr, ok := cf.PostValue.(ir.Binary)
	if !ok || (stepExpr.Op != "+" && stepExpr.Op != "-") {
		return nil, false
	}
	ref, isRef := stepExpr.L.(ir.Ref)
	step, isInt := integerConstant(stepExpr.R)
	if !isRef || ref.Name != cf.InitTarget || !isInt {
		return nil, false
	}
	if stepExpr.Op == "-" {
		step = -step
	}
	if step != 1 && step != -1 {
		return nil, false
	}
	cond, ok := cf.Cond.(ir.Binary)
	if !ok {
		return nil, false
	}
	left, leftRef := cond.L.(ir.Ref)
	if right, rightRef := cond.R.(ir.Ref); rightRef && right.Name == cf.InitTarget {
		cond = ir.Binary{Op: reverseCompare(cond.Op), L: cond.R, R: cond.L}
		left, leftRef = cond.L.(ir.Ref)
	}
	if !leftRef || left.Name != cf.InitTarget {
		return nil, false
	}
	bound, ok := integerConstant(cond.R)
	if !ok || !validLoopDirection(cond.Op, step) || containsLoopExit(cf.Body) {
		return nil, false
	}
	writes := make(map[string]bool)
	collectWrittenVars(cf.Body, writes)
	if writes[cf.InitTarget] || containsDeclaration(cf.Body, cf.InitTarget) {
		return nil, false
	}
	localNames := make(map[string]bool)
	collectLocalNames(cf.Body, localNames)
	if localNames[cf.InitTarget] {
		return nil, false
	}

	values := make([]int64, 0)
	value := start
	for loopCondition(value, bound, cond.Op) {
		if len(values) >= maxTrips || (step > 0 && value > math.MaxInt64-step) || (step < 0 && value < math.MinInt64-step) {
			return nil, false
		}
		values = append(values, value)
		value += step
	}
	out := make([]ir.Stmt, 0, len(values)*len(cf.Body))
	for _, v := range values {
		body := cloneStatements(cf.Body)
		for i := range body {
			body[i] = substituteStmt(body[i], cf.InitTarget, v)
		}
		for name := range localNames {
			for i := range body {
				body[i] = renameStmt(body[i], name, fresh(name))
			}
		}
		out = append(out, body...)
	}
	return out, true
}

func integerConstant(e ir.Expr) (int64, bool) {
	switch x := e.(type) {
	case ir.IntLit:
		return x.Value, true
	case ir.Unary:
		if x.Op == "-" {
			v, ok := integerConstant(x.E)
			if ok && v != math.MinInt64 {
				return -v, true
			}
		}
	case ir.Binary:
		l, lok := integerConstant(x.L)
		r, rok := integerConstant(x.R)
		if !lok || !rok {
			return 0, false
		}
		switch x.Op {
		case "+":
			if (r > 0 && l > math.MaxInt64-r) || (r < 0 && l < math.MinInt64-r) {
				return 0, false
			}
			return l + r, true
		case "-":
			if (r < 0 && l > math.MaxInt64+r) || (r > 0 && l < math.MinInt64+r) {
				return 0, false
			}
			return l - r, true
		case "*":
			if l == 0 || r == 0 {
				return 0, true
			}
			if l == math.MinInt64 && r == -1 || r == math.MinInt64 && l == -1 {
				return 0, false
			}
			v := l * r
			if v/r != l {
				return 0, false
			}
			return v, true
		}
	}
	return 0, false
}

func reverseCompare(op string) string {
	switch op {
	case "<":
		return ">"
	case "<=":
		return ">="
	case ">":
		return "<"
	case ">=":
		return "<="
	default:
		return op
	}
}

func validLoopDirection(op string, step int64) bool {
	switch op {
	case "<", "<=":
		return step > 0
	case ">", ">=":
		return step < 0
	case "!=":
		return true
	default:
		return false
	}
}

func loopCondition(a, b int64, op string) bool {
	switch op {
	case "<":
		return a < b
	case "<=":
		return a <= b
	case ">":
		return a > b
	case ">=":
		return a >= b
	case "!=":
		return a != b
	default:
		return false
	}
}

func containsLoopExit(stmts []ir.Stmt) bool {
	for _, s := range stmts {
		if s.CF == nil {
			continue
		}
		switch cf := s.CF.(type) {
		case ir.BreakCF, ir.ContinueCF, ir.ReturnCF:
			return true
		case ir.IfCF:
			if containsLoopExit(cf.Then) || containsLoopExit(cf.Else) {
				return true
			}
		case ir.ForCF:
			// The inner loop's exits do not exit the outer loop.
			continue
		}
	}
	return false
}

func containsDeclaration(stmts []ir.Stmt, target string) bool {
	for _, s := range stmts {
		if s.CF == nil && s.Target == target {
			return true
		}
		if cf, ok := s.CF.(ir.IfCF); ok && (containsDeclaration(cf.Then, target) || containsDeclaration(cf.Else, target)) {
			return true
		}
	}
	return false
}

func collectLocalNames(stmts []ir.Stmt, names map[string]bool) {
	for _, s := range stmts {
		if s.CF == nil {
			if s.Target != "" {
				names[s.Target] = true
			}
			continue
		}
		switch cf := s.CF.(type) {
		case ir.VarArrayCF:
			names[cf.Target] = true
		case ir.IfCF:
			collectLocalNames(cf.Then, names)
			collectLocalNames(cf.Else, names)
		case ir.ForCF:
			names[cf.InitTarget] = true
			names[cf.PostTarget] = true
			collectLocalNames(cf.Body, names)
		}
	}
}

func renameStmt(s ir.Stmt, from, to string) ir.Stmt {
	if s.CF == nil {
		if s.Target == from {
			s.Target = to
		}
		s.Value = renameExpr(s.Value, from, to)
		return s
	}
	switch cf := s.CF.(type) {
	case ir.AssignCF:
		if cf.Target == from {
			cf.Target = to
		}
		cf.Value = renameExpr(cf.Value, from, to)
		s.CF = cf
	case ir.IndexAssignCF:
		if cf.Target == from {
			cf.Target = to
		}
		cf.Index = renameExpr(cf.Index, from, to)
		cf.Value = renameExpr(cf.Value, from, to)
		s.CF = cf
	case ir.VarArrayCF:
		if cf.Target == from {
			cf.Target = to
		}
		s.CF = cf
	case ir.ReturnCF:
		cf.Value = renameExpr(cf.Value, from, to)
		s.CF = cf
	case ir.IfCF:
		cf.Cond = renameExpr(cf.Cond, from, to)
		for i := range cf.Then {
			cf.Then[i] = renameStmt(cf.Then[i], from, to)
		}
		for i := range cf.Else {
			cf.Else[i] = renameStmt(cf.Else[i], from, to)
		}
		s.CF = cf
	case ir.ForCF:
		if cf.InitTarget == from {
			cf.InitTarget = to
		}
		if cf.PostTarget == from {
			cf.PostTarget = to
		}
		cf.InitValue = renameExpr(cf.InitValue, from, to)
		cf.Cond = renameExpr(cf.Cond, from, to)
		cf.PostValue = renameExpr(cf.PostValue, from, to)
		for i := range cf.Body {
			cf.Body[i] = renameStmt(cf.Body[i], from, to)
		}
		s.CF = cf
	}
	return s
}

func renameExpr(e ir.Expr, from, to string) ir.Expr {
	if e == nil {
		return nil
	}
	switch x := e.(type) {
	case ir.Ref:
		if x.Name == from {
			x.Name = to
		}
		return x
	case ir.Construct:
		x.Args = append([]ir.Expr(nil), x.Args...)
		for i := range x.Args {
			x.Args[i] = renameExpr(x.Args[i], from, to)
		}
		return x
	case ir.Call:
		x.Args = append([]ir.Expr(nil), x.Args...)
		for i := range x.Args {
			x.Args[i] = renameExpr(x.Args[i], from, to)
		}
		return x
	case ir.Binary:
		x.L = renameExpr(x.L, from, to)
		x.R = renameExpr(x.R, from, to)
		return x
	case ir.Unary:
		x.E = renameExpr(x.E, from, to)
		return x
	case ir.Swizzle:
		x.E = renameExpr(x.E, from, to)
		return x
	case ir.Sample:
		x.UV = renameExpr(x.UV, from, to)
		return x
	case ir.SampleLevel:
		x.UV = renameExpr(x.UV, from, to)
		x.LOD = renameExpr(x.LOD, from, to)
		return x
	case ir.SampleGrad:
		x.UV = renameExpr(x.UV, from, to)
		x.DX = renameExpr(x.DX, from, to)
		x.DY = renameExpr(x.DY, from, to)
		return x
	case ir.SampleDepth:
		x.UV = renameExpr(x.UV, from, to)
		x.Layer = renameExpr(x.Layer, from, to)
		return x
	case ir.SampleCube:
		x.Dir = renameExpr(x.Dir, from, to)
		return x
	case ir.SampleCubeLevel:
		x.Dir = renameExpr(x.Dir, from, to)
		x.LOD = renameExpr(x.LOD, from, to)
		return x
	case ir.SceneSample:
		x.UV = renameExpr(x.UV, from, to)
		return x
	case ir.SceneSampleLevel:
		x.UV = renameExpr(x.UV, from, to)
		x.LOD = renameExpr(x.LOD, from, to)
		return x
	case ir.Conditional:
		x.Cond = renameExpr(x.Cond, from, to)
		x.Then = renameExpr(x.Then, from, to)
		x.Alt = renameExpr(x.Alt, from, to)
		return x
	case ir.StateSampleUV:
		x.UV = renameExpr(x.UV, from, to)
		return x
	case ir.Index:
		x.Arr = renameExpr(x.Arr, from, to)
		x.Idx = renameExpr(x.Idx, from, to)
		return x
	case ir.Load:
		x.X = renameExpr(x.X, from, to)
		x.Y = renameExpr(x.Y, from, to)
		return x
	}
	return e
}

func cloneStatements(stmts []ir.Stmt) []ir.Stmt {
	out := make([]ir.Stmt, len(stmts))
	copy(out, stmts)
	for i, s := range out {
		if cf, ok := s.CF.(ir.IfCF); ok {
			cf.Then = cloneStatements(cf.Then)
			cf.Else = cloneStatements(cf.Else)
			s.CF = cf
		}
		if cf, ok := s.CF.(ir.ForCF); ok {
			cf.Body = cloneStatements(cf.Body)
			s.CF = cf
		}
		out[i] = s
	}
	return out
}

func substituteStmt(s ir.Stmt, name string, value int64) ir.Stmt {
	if s.CF == nil {
		s.Value = substituteExpr(s.Value, name, value)
		return s
	}
	switch cf := s.CF.(type) {
	case ir.AssignCF:
		cf.Value = substituteExpr(cf.Value, name, value)
		s.CF = cf
	case ir.IndexAssignCF:
		cf.Index = substituteExpr(cf.Index, name, value)
		cf.Value = substituteExpr(cf.Value, name, value)
		s.CF = cf
	case ir.ReturnCF:
		cf.Value = substituteExpr(cf.Value, name, value)
		s.CF = cf
	case ir.IfCF:
		cf.Cond = substituteExpr(cf.Cond, name, value)
		for i := range cf.Then {
			cf.Then[i] = substituteStmt(cf.Then[i], name, value)
		}
		for i := range cf.Else {
			cf.Else[i] = substituteStmt(cf.Else[i], name, value)
		}
		s.CF = cf
	case ir.ForCF:
		cf.InitValue = substituteExpr(cf.InitValue, name, value)
		cf.Cond = substituteExpr(cf.Cond, name, value)
		cf.PostValue = substituteExpr(cf.PostValue, name, value)
		for i := range cf.Body {
			cf.Body[i] = substituteStmt(cf.Body[i], name, value)
		}
		s.CF = cf
	}
	return s
}

func substituteExpr(e ir.Expr, name string, value int64) ir.Expr {
	if e == nil {
		return nil
	}
	switch x := e.(type) {
	case ir.Ref:
		if x.Name == name {
			return ir.IntLit{Value: value}
		}
	case ir.Construct:
		x.Args = append([]ir.Expr(nil), x.Args...)
		for i := range x.Args {
			x.Args[i] = substituteExpr(x.Args[i], name, value)
		}
		return x
	case ir.Call:
		x.Args = append([]ir.Expr(nil), x.Args...)
		for i := range x.Args {
			x.Args[i] = substituteExpr(x.Args[i], name, value)
		}
		return x
	case ir.Binary:
		x.L = substituteExpr(x.L, name, value)
		x.R = substituteExpr(x.R, name, value)
		return x
	case ir.Unary:
		x.E = substituteExpr(x.E, name, value)
		return x
	case ir.Swizzle:
		x.E = substituteExpr(x.E, name, value)
		return x
	case ir.Sample:
		x.UV = substituteExpr(x.UV, name, value)
		return x
	case ir.SampleLevel:
		x.UV = substituteExpr(x.UV, name, value)
		x.LOD = substituteExpr(x.LOD, name, value)
		return x
	case ir.SampleGrad:
		x.UV = substituteExpr(x.UV, name, value)
		x.DX = substituteExpr(x.DX, name, value)
		x.DY = substituteExpr(x.DY, name, value)
		return x
	case ir.SampleDepth:
		x.UV = substituteExpr(x.UV, name, value)
		x.Layer = substituteExpr(x.Layer, name, value)
		return x
	case ir.SampleCube:
		x.Dir = substituteExpr(x.Dir, name, value)
		return x
	case ir.SampleCubeLevel:
		x.Dir = substituteExpr(x.Dir, name, value)
		x.LOD = substituteExpr(x.LOD, name, value)
		return x
	case ir.SceneSample:
		x.UV = substituteExpr(x.UV, name, value)
		return x
	case ir.SceneSampleLevel:
		x.UV = substituteExpr(x.UV, name, value)
		x.LOD = substituteExpr(x.LOD, name, value)
		return x
	case ir.Conditional:
		x.Cond = substituteExpr(x.Cond, name, value)
		x.Then = substituteExpr(x.Then, name, value)
		x.Alt = substituteExpr(x.Alt, name, value)
		return x
	case ir.StateSampleUV:
		x.UV = substituteExpr(x.UV, name, value)
		return x
	case ir.Index:
		x.Arr = substituteExpr(x.Arr, name, value)
		x.Idx = substituteExpr(x.Idx, name, value)
		return x
	case ir.Load:
		x.X = substituteExpr(x.X, name, value)
		x.Y = substituteExpr(x.Y, name, value)
		return x
	}
	return e
}
