package opt

import (
	"math"

	"m31labs.dev/selena/ir"
)

const regPressureRematerializeThreshold = 16

// RegPressureStats summarizes the register-pressure pass. Pressure is measured
// in scalar lanes using the same weighting as AnalyzeLiveness.
type RegPressureStats struct {
	PeakLiveBefore     int
	PeakLiveAfter      int
	Rematerialized     int
	StrengthReduced    int
	BranchInvariantCSE int
}

// AnalyzePeakLive reports the peak number of live scalar lanes in stage.
func AnalyzePeakLive(stage ir.Stage) int {
	return analyzeStage("stage", stage).PeakRegisterPressure
}

// OptimizeRegPressure performs local algebraic simplification, pure common
// subexpression elimination across equivalent branch lets, and conservative
// rematerialization when a stage exceeds the register-pressure threshold.
func OptimizeRegPressure(stage ir.Stage, baseTypes map[string]ir.Type) (ir.Stage, RegPressureStats) {
	return optimizeRegPressure(stage, baseTypes, nil)
}

// optimizeRegPressure accepts names that must remain materialized because an
// outer consumer (such as a displacement expression) refers to them directly.
func optimizeRegPressure(stage ir.Stage, baseTypes map[string]ir.Type, protected map[string]bool) (ir.Stage, RegPressureStats) {
	stats := RegPressureStats{PeakLiveBefore: AnalyzePeakLive(stage)}
	if len(stage.Body) == 0 && stage.Output == nil {
		stats.PeakLiveAfter = stats.PeakLiveBefore
		return stage, stats
	}

	stage = regCloneStage(stage)
	stage = regReduceStage(stage, &stats.StrengthReduced)
	mutable := regMutableNames(stage.Body)
	env := newOptEnv()
	optCollectStageNames(stage, env.usedNames)
	for name := range baseTypes {
		env.usedNames[name] = true
	}
	stage.Body = regHoistBranchCSE(stage.Body, env, mutable, &stats.BranchInvariantCSE)
	stage.Body = regCSETopLevel(stage.Body)

	stats.Rematerialized = regRematerialize(&stage, protected)
	stats.PeakLiveAfter = AnalyzePeakLive(stage)
	return stage, stats
}

func regCloneStage(stage ir.Stage) ir.Stage {
	stage.Body = regCloneStmts(stage.Body)
	return stage
}

func regCloneStmts(stmts []ir.Stmt) []ir.Stmt {
	if len(stmts) == 0 {
		return stmts
	}
	out := append([]ir.Stmt(nil), stmts...)
	for i := range out {
		switch cf := out[i].CF.(type) {
		case ir.IfCF:
			cf.Then = regCloneStmts(cf.Then)
			cf.Else = regCloneStmts(cf.Else)
			out[i].CF = cf
		case ir.ForCF:
			cf.Body = regCloneStmts(cf.Body)
			out[i].CF = cf
		}
	}
	return out
}

func regReduceStage(stage ir.Stage, reductions *int) ir.Stage {
	for i := range stage.Body {
		stage.Body[i] = regReduceStmt(stage.Body[i], reductions)
	}
	stage.Output = regReduceExpr(stage.Output, reductions)
	return stage
}

func regReduceStmt(stmt ir.Stmt, reductions *int) ir.Stmt {
	if stmt.CF == nil {
		stmt.Value = regReduceExpr(stmt.Value, reductions)
		return stmt
	}
	switch cf := stmt.CF.(type) {
	case ir.AssignCF:
		cf.Value = regReduceExpr(cf.Value, reductions)
		stmt.CF = cf
	case ir.IfCF:
		cf.Cond = regReduceExpr(cf.Cond, reductions)
		for i := range cf.Then {
			cf.Then[i] = regReduceStmt(cf.Then[i], reductions)
		}
		for i := range cf.Else {
			cf.Else[i] = regReduceStmt(cf.Else[i], reductions)
		}
		stmt.CF = cf
	case ir.ForCF:
		cf.InitValue = regReduceExpr(cf.InitValue, reductions)
		cf.Cond = regReduceExpr(cf.Cond, reductions)
		cf.PostValue = regReduceExpr(cf.PostValue, reductions)
		for i := range cf.Body {
			cf.Body[i] = regReduceStmt(cf.Body[i], reductions)
		}
		stmt.CF = cf
	case ir.IndexAssignCF:
		cf.Index = regReduceExpr(cf.Index, reductions)
		cf.Value = regReduceExpr(cf.Value, reductions)
		stmt.CF = cf
	case ir.ReturnCF:
		cf.Value = regReduceExpr(cf.Value, reductions)
		stmt.CF = cf
	}
	return stmt
}

func regReduceExpr(expr ir.Expr, reductions *int) ir.Expr {
	if expr == nil || exprEffect(expr) != effectPure {
		return expr
	}
	switch x := expr.(type) {
	case ir.Construct:
		args, changed := regReduceExprs(x.Args, reductions)
		if changed {
			x.Args = args
		}
		return x
	case ir.Call:
		args, changed := regReduceExprs(x.Args, reductions)
		if changed {
			x.Args = args
		}
		if x.Func == "pow" && len(x.Args) == 2 {
			if exponent, ok := x.Args[1].(ir.Lit); ok {
				switch exponent.Value {
				case 1:
					(*reductions)++
					return x.Args[0]
				case 2:
					(*reductions)++
					return ir.Binary{Op: "*", L: x.Args[0], R: x.Args[0]}
				case 0.5:
					(*reductions)++
					argTypes := x.ArgTypes
					if len(argTypes) > 1 {
						argTypes = argTypes[:1]
					}
					return ir.Call{Func: "sqrt", Args: []ir.Expr{x.Args[0]}, ArgTypes: argTypes}
				}
			}
		}
		return x
	case ir.Binary:
		x.L = regReduceExpr(x.L, reductions)
		x.R = regReduceExpr(x.R, reductions)
		if right, ok := x.R.(ir.Lit); ok {
			switch x.Op {
			case "*":
				if right.Value == 1 {
					(*reductions)++
					return x.L
				}
			case "/":
				if right.Value == 1 {
					(*reductions)++
					return x.L
				}
				if reciprocal, ok := regPowerOfTwoReciprocal(right.Value); ok {
					(*reductions)++
					return ir.Binary{Op: "*", L: x.L, R: ir.Lit{Value: reciprocal}}
				}
			case "+":
				if right.Value == 0 {
					(*reductions)++
					return x.L
				}
			case "-":
				if right.Value == 0 {
					(*reductions)++
					return x.L
				}
			}
		}
		if left, ok := x.L.(ir.Lit); ok {
			switch x.Op {
			case "*", "+":
				if (left.Value == 1 && x.Op == "*") || (left.Value == 0 && x.Op == "+") {
					(*reductions)++
					return x.R
				}
			}
		}
		return x
	case ir.Unary:
		x.E = regReduceExpr(x.E, reductions)
		return x
	case ir.Swizzle:
		x.E = regReduceExpr(x.E, reductions)
		return x
	case ir.Index:
		x.Arr = regReduceExpr(x.Arr, reductions)
		x.Idx = regReduceExpr(x.Idx, reductions)
		return x
	case ir.Conditional:
		x.Cond = regReduceExpr(x.Cond, reductions)
		x.Then = regReduceExpr(x.Then, reductions)
		x.Alt = regReduceExpr(x.Alt, reductions)
		return x
	case ir.Load:
		x.X = regReduceExpr(x.X, reductions)
		x.Y = regReduceExpr(x.Y, reductions)
		return x
	case ir.TextureSize, ir.Ref, ir.Lit, ir.IntLit, ir.UintLit, ir.SceneSize, ir.CellUV,
		ir.StateSample:
		return expr
	case ir.StateSampleUV:
		x.UV = regReduceExpr(x.UV, reductions)
		return x
	}
	return expr
}

func regReduceExprs(exprs []ir.Expr, reductions *int) ([]ir.Expr, bool) {
	var out []ir.Expr
	for i, expr := range exprs {
		reduced := regReduceExpr(expr, reductions)
		if out == nil && !sameExpr(reduced, expr) {
			out = make([]ir.Expr, len(exprs))
			copy(out, exprs[:i])
		}
		if out != nil {
			out[i] = reduced
		}
	}
	if out == nil {
		return exprs, false
	}
	return out, true
}

func regPowerOfTwoReciprocal(value float64) (float64, bool) {
	if value == 0 || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, false
	}
	fraction, _ := math.Frexp(math.Abs(value))
	if fraction != 0.5 {
		return 0, false
	}
	reciprocal := 1 / value
	if reciprocal == 0 || math.IsNaN(reciprocal) || math.IsInf(reciprocal, 0) {
		return 0, false
	}
	return reciprocal, true
}

func regHoistBranchCSE(stmts []ir.Stmt, env *optEnv, mutable map[string]bool, count *int) []ir.Stmt {
	out := make([]ir.Stmt, 0, len(stmts))
	for _, stmt := range stmts {
		if stmt.CF == nil {
			out = append(out, stmt)
			continue
		}
		cf, ok := stmt.CF.(ir.IfCF)
		if !ok {
			out = append(out, stmt)
			continue
		}
		cf.Then = regHoistBranchCSE(cf.Then, env, mutable, count)
		cf.Else = regHoistBranchCSE(cf.Else, env, mutable, count)
		stmt.CF = cf
		hoisted := regHoistSiblingLets(&cf, env, mutable, count)
		out = append(out, hoisted...)
		stmt.CF = cf
		out = append(out, stmt)
	}
	return out
}

func regHoistSiblingLets(cf *ir.IfCF, env *optEnv, mutable map[string]bool, count *int) []ir.Stmt {
	if cf == nil || len(cf.Then) == 0 || len(cf.Else) == 0 {
		return nil
	}
	locals := make(map[string]bool)
	regCollectDeclaredNames(cf.Then, locals)
	regCollectDeclaredNames(cf.Else, locals)
	elseKeys := make(map[string]bool)
	for _, stmt := range cf.Else {
		if key, ok := regBranchLetKey(stmt, mutable, locals); ok {
			elseKeys[key] = true
		}
	}
	seen := make(map[string]bool)
	var hoisted []ir.Stmt
	for i := range cf.Then {
		stmt := cf.Then[i]
		key, ok := regBranchLetKey(stmt, mutable, locals)
		if !ok || !elseKeys[key] || seen[key] {
			continue
		}
		seen[key] = true
		name := env.fresh("regpressure")
		hoisted = append(hoisted, ir.Stmt{Target: name, Type: stmt.Type, Value: stmt.Value})
		ref := ir.Ref{Name: name}
		for j := range cf.Then {
			if candidate, matches := regBranchLetKey(cf.Then[j], mutable, locals); matches && candidate == key {
				cf.Then[j].Value = ref
			}
		}
		for j := range cf.Else {
			if candidate, matches := regBranchLetKey(cf.Else[j], mutable, locals); matches && candidate == key {
				cf.Else[j].Value = ref
			}
		}
		(*count)++
	}
	return hoisted
}

func regBranchLetKey(stmt ir.Stmt, mutable, branchLocals map[string]bool) (string, bool) {
	if stmt.CF != nil || stmt.Mutable || stmt.Target == "" || stmt.Value == nil || exprEffect(stmt.Value) != effectPure {
		return "", false
	}
	if _, isRef := stmt.Value.(ir.Ref); isRef {
		return "", false
	}
	unsafe := false
	walkExprRefs(stmt.Value, func(name string) {
		if mutable[name] || branchLocals[name] {
			unsafe = true
		}
	})
	if unsafe {
		return "", false
	}
	return cseKey(stmt.Type, stmt.Value, nil)
}

func regCollectDeclaredNames(stmts []ir.Stmt, out map[string]bool) {
	for _, stmt := range stmts {
		if stmt.CF == nil {
			if stmt.Target != "" {
				out[stmt.Target] = true
			}
			continue
		}
		switch cf := stmt.CF.(type) {
		case ir.IfCF:
			regCollectDeclaredNames(cf.Then, out)
			regCollectDeclaredNames(cf.Else, out)
		case ir.ForCF:
			if cf.InitTarget != "" {
				out[cf.InitTarget] = true
			}
			regCollectDeclaredNames(cf.Body, out)
		case ir.VarArrayCF:
			out[cf.Target] = true
		}
	}
}

func regCSETopLevel(stmts []ir.Stmt) []ir.Stmt {
	if len(stmts) < 2 {
		return stmts
	}
	env := newOptEnv()
	seen := make(map[string]string)
	out := append([]ir.Stmt(nil), stmts...)
	for i := range out {
		stmt := &out[i]
		if stmt.CF == nil && !stmt.Mutable && stmt.Target != "" && stmt.Value != nil && exprEffect(stmt.Value) == effectPure {
			if key, ok := cseKey(stmt.Type, stmt.Value, env); ok {
				if previous := seen[key]; previous != "" {
					stmt.Value = ir.Ref{Name: previous}
				} else {
					seen[key] = stmt.Target
				}
			}
			continue
		}
		clear(seen)
		if stmt.CF == nil && stmt.Mutable {
			optMarkMutated(env, stmt.Target)
			continue
		}
		if stmt.CF != nil {
			written := make(map[string]bool)
			collectWrittenVars([]ir.Stmt{*stmt}, written)
			for name := range written {
				optMarkMutated(env, name)
			}
		}
	}
	return out
}

func regMutableNames(stmts []ir.Stmt) map[string]bool {
	mutable := make(map[string]bool)
	var walk func([]ir.Stmt)
	walk = func(block []ir.Stmt) {
		for _, stmt := range block {
			if stmt.CF == nil {
				if stmt.Mutable && stmt.Target != "" {
					mutable[stmt.Target] = true
				}
				continue
			}
			switch cf := stmt.CF.(type) {
			case ir.AssignCF:
				mutable[cf.Target] = true
			case ir.IndexAssignCF:
				mutable[cf.Target] = true
			case ir.VarArrayCF:
				mutable[cf.Target] = true
			case ir.IfCF:
				walk(cf.Then)
				walk(cf.Else)
			case ir.ForCF:
				mutable[cf.InitTarget] = true
				mutable[cf.PostTarget] = true
				walk(cf.Body)
			}
		}
	}
	walk(stmts)
	return mutable
}

func regRematerialize(stage *ir.Stage, protected map[string]bool) int {
	if stage == nil || len(stage.Body) == 0 {
		return 0
	}
	mutable := regMutableNames(stage.Body)
	rematerialized := 0
	for {
		analysis := analyzeStage("stage", *stage)
		if analysis.PeakRegisterPressure <= regPressureRematerializeThreshold {
			break
		}
		candidates := make(map[string]LiveInterval, len(analysis.Intervals))
		for _, interval := range analysis.Intervals {
			candidates[interval.Name] = interval
		}
		chosenIndex := -1
		chosenWidth := -1
		chosenPeakSpan := false
		for i, stmt := range stage.Body {
			if stmt.CF != nil || stmt.Mutable || stmt.Target == "" || stmt.Value == nil || protected[stmt.Target] {
				continue
			}
			interval, ok := candidates[stmt.Target]
			if !ok || !regRematerializableExpr(stmt.Value, mutable) {
				continue
			}
			spanPeak := interval.DefIndex <= analysis.PeakStatement && analysis.PeakStatement <= interval.LastUseIndex
			width := registerLanes(stmt.Type)
			if chosenIndex < 0 || spanPeak && !chosenPeakSpan || spanPeak == chosenPeakSpan && width > chosenWidth {
				chosenIndex, chosenWidth, chosenPeakSpan = i, width, spanPeak
			}
		}
		if chosenIndex < 0 {
			break
		}
		name := stage.Body[chosenIndex].Target
		value := stage.Body[chosenIndex].Value
		stage.Body = regInlineAndRemove(stage.Body, chosenIndex, name, value)
		stage.Output = regRewriteExpr(stage.Output, map[string]ir.Expr{name: value})
		rematerialized++
	}
	return rematerialized
}

func regRematerializableExpr(expr ir.Expr, mutable map[string]bool) bool {
	if exprEffect(expr) != effectPure {
		return false
	}
	switch x := expr.(type) {
	case ir.Lit, ir.IntLit, ir.UintLit, ir.Ref:
	case ir.Unary:
		if x.Op != "-" {
			return false
		}
		switch x.E.(type) {
		case ir.Lit, ir.IntLit, ir.UintLit, ir.Ref:
		default:
			return false
		}
	case ir.Swizzle:
		if _, ok := x.E.(ir.Ref); !ok {
			return false
		}
	default:
		return false
	}
	eligible := true
	walkExprRefs(expr, func(name string) {
		if mutable[name] {
			eligible = false
		}
	})
	return eligible
}

func regInlineAndRemove(stmts []ir.Stmt, remove int, name string, value ir.Expr) []ir.Stmt {
	out := make([]ir.Stmt, 0, len(stmts)-1)
	for i, stmt := range stmts {
		if i == remove {
			continue
		}
		if i > remove {
			stmt = regRewriteStmt(stmt, map[string]ir.Expr{name: value})
		}
		out = append(out, stmt)
	}
	return out
}

func regRewriteStmt(stmt ir.Stmt, replacements map[string]ir.Expr) ir.Stmt {
	if stmt.CF == nil {
		stmt.Value = regRewriteExpr(stmt.Value, replacements)
		return stmt
	}
	switch cf := stmt.CF.(type) {
	case ir.AssignCF:
		cf.Value = regRewriteExpr(cf.Value, replacements)
		stmt.CF = cf
	case ir.IfCF:
		cf.Cond = regRewriteExpr(cf.Cond, replacements)
		for i := range cf.Then {
			cf.Then[i] = regRewriteStmt(cf.Then[i], replacements)
		}
		for i := range cf.Else {
			cf.Else[i] = regRewriteStmt(cf.Else[i], replacements)
		}
		stmt.CF = cf
	case ir.ForCF:
		cf.InitValue = regRewriteExpr(cf.InitValue, replacements)
		cf.Cond = regRewriteExpr(cf.Cond, replacements)
		cf.PostValue = regRewriteExpr(cf.PostValue, replacements)
		for i := range cf.Body {
			cf.Body[i] = regRewriteStmt(cf.Body[i], replacements)
		}
		stmt.CF = cf
	case ir.IndexAssignCF:
		cf.Index = regRewriteExpr(cf.Index, replacements)
		cf.Value = regRewriteExpr(cf.Value, replacements)
		stmt.CF = cf
	case ir.ReturnCF:
		cf.Value = regRewriteExpr(cf.Value, replacements)
		stmt.CF = cf
	}
	return stmt
}

func regRewriteExpr(expr ir.Expr, replacements map[string]ir.Expr) ir.Expr {
	if expr == nil {
		return nil
	}
	switch x := expr.(type) {
	case ir.Ref:
		if replacement, ok := replacements[x.Name]; ok {
			return replacement
		}
		return expr
	case ir.Construct:
		if args, changed := regRewriteExprList(x.Args, replacements); changed {
			x.Args = args
		}
		return x
	case ir.Call:
		if args, changed := regRewriteExprList(x.Args, replacements); changed {
			x.Args = args
		}
		return x
	case ir.Binary:
		x.L = regRewriteExpr(x.L, replacements)
		x.R = regRewriteExpr(x.R, replacements)
		return x
	case ir.Unary:
		x.E = regRewriteExpr(x.E, replacements)
		return x
	case ir.Swizzle:
		x.E = regRewriteExpr(x.E, replacements)
		return x
	case ir.Index:
		x.Arr = regRewriteExpr(x.Arr, replacements)
		x.Idx = regRewriteExpr(x.Idx, replacements)
		return x
	case ir.Sample:
		x.UV = regRewriteExpr(x.UV, replacements)
		return x
	case ir.SampleArray:
		x.Index = regRewriteExpr(x.Index, replacements)
		x.UV = regRewriteExpr(x.UV, replacements)
		x.LOD = regRewriteExpr(x.LOD, replacements)
		return x
	case ir.SubgroupOp:
		x.Value = regRewriteExpr(x.Value, replacements)
		x.Lane = regRewriteExpr(x.Lane, replacements)
		return x
	case ir.SampleLevel:
		x.UV = regRewriteExpr(x.UV, replacements)
		x.LOD = regRewriteExpr(x.LOD, replacements)
		return x
	case ir.Load:
		x.X = regRewriteExpr(x.X, replacements)
		x.Y = regRewriteExpr(x.Y, replacements)
		return x
	case ir.SampleDepth:
		x.UV = regRewriteExpr(x.UV, replacements)
		x.Layer = regRewriteExpr(x.Layer, replacements)
		return x
	case ir.SampleCube:
		x.Dir = regRewriteExpr(x.Dir, replacements)
		return x
	case ir.SampleCubeLevel:
		x.Dir = regRewriteExpr(x.Dir, replacements)
		x.LOD = regRewriteExpr(x.LOD, replacements)
		return x
	case ir.SampleGrad:
		x.UV = regRewriteExpr(x.UV, replacements)
		x.DX = regRewriteExpr(x.DX, replacements)
		x.DY = regRewriteExpr(x.DY, replacements)
		return x
	case ir.SceneSample:
		x.UV = regRewriteExpr(x.UV, replacements)
		return x
	case ir.SceneSampleLevel:
		x.UV = regRewriteExpr(x.UV, replacements)
		x.LOD = regRewriteExpr(x.LOD, replacements)
		return x
	case ir.Conditional:
		x.Cond = regRewriteExpr(x.Cond, replacements)
		x.Then = regRewriteExpr(x.Then, replacements)
		x.Alt = regRewriteExpr(x.Alt, replacements)
		return x
	case ir.StateSampleUV:
		x.UV = regRewriteExpr(x.UV, replacements)
		return x
	default:
		return expr
	}
}

func regRewriteExprList(exprs []ir.Expr, replacements map[string]ir.Expr) ([]ir.Expr, bool) {
	var out []ir.Expr
	for i, expr := range exprs {
		rewritten := regRewriteExpr(expr, replacements)
		if out == nil && !sameExpr(rewritten, expr) {
			out = make([]ir.Expr, len(exprs))
			copy(out, exprs[:i])
		}
		if out != nil {
			out[i] = rewritten
		}
	}
	if out == nil {
		return exprs, false
	}
	return out, true
}
