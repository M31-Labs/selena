package opt

import (
	"math"
	"reflect"
	"strconv"
	"strings"

	"m31labs.dev/selena/ir"
)

// Optimize runs semantics-preserving optimizations on m: immutable alias copy
// propagation, pure / explicit-LOD structural CSE, strength reduction and
// derivative stripping (simplifyExpr / expandSmallPows), loop-invariant code
// motion, and structured dead-code elimination.
//
// The pass never changes a Stage's shape: every if/for keeps its structure and
// every statement whose expression carries an observable effect (implicit-LOD
// sampling, derivative builtins, statefield gathers, unknown calls) survives
// even when its result is unused. Explicit-LOD / explicit-gradient reads are
// treated as read-only resources, so a dead one is eliminated and two identical
// ones collapse into one.
func optimizeModule(m ir.Module) ir.Module {
	baseTypes := moduleBaseTypes(m)
	var fragRoots []string
	for _, fo := range m.FragmentOutputs {
		fragRoots = append(fragRoots, fo.Name)
	}
	for _, so := range m.SurfaceOutputs {
		fragRoots = append(fragRoots, so)
	}
	m.Fragment, _ = optimizeStage(m.Fragment, baseTypes, fragRoots...)

	fragmentPresent := len(m.Fragment.Body) > 0 || m.Fragment.Output != nil
	fragmentRefs := make(map[string]bool)
	if fragmentPresent {
		optCollectStageRefs(m.Fragment, fragmentRefs)
	}
	var vertexRoots []string
	liveVaryings := make([]ir.Binding, 0, len(m.Varyings))
	for _, v := range m.Varyings {
		if !fragmentPresent || fragmentRefs[v.Name] {
			vertexRoots = append(vertexRoots, v.Name)
			liveVaryings = append(liveVaryings, v)
		}
	}
	if fragmentPresent {
		m.Varyings = liveVaryings
	}
	displaceRefs := make(map[string]bool)
	if m.SurfaceHasDisplace {
		markRefs(m.SurfaceDisplacePos, displaceRefs)
		if m.SurfaceDisplaceNormal {
			markRefs(m.SurfaceDisplaceNorm, displaceRefs)
		}
		for name := range displaceRefs {
			vertexRoots = append(vertexRoots, name)
		}
	}
	// The vertex stage is optimized after fragment varying liveness is known;
	// displacement roots are also seeded live for host-side consumers.
	var vertexAlias map[string]string
	m.Vertex, vertexAlias = optimizeStage(m.Vertex, baseTypes, vertexRoots...)
	if m.SurfaceHasDisplace {
		m.SurfaceDisplacePos = rewriteAliases(m.SurfaceDisplacePos, vertexAlias)
		if m.SurfaceDisplaceNormal {
			m.SurfaceDisplaceNorm = rewriteAliases(m.SurfaceDisplaceNorm, vertexAlias)
		}
	}
	if m.Specular != nil {
		sp, _ := optimizeStage(*m.Specular, baseTypes)
		m.Specular = &sp
	}
	return m
}

func moduleBaseTypes(m ir.Module) map[string]ir.Type {
	types := make(map[string]ir.Type, len(m.Uniforms)+len(m.Attributes)+len(m.InstanceAttributes)+len(m.Varyings))
	for _, b := range m.Uniforms {
		types[b.Name] = b.Type
	}
	for _, b := range m.Attributes {
		types[b.Name] = b.Type
	}
	for _, b := range m.InstanceAttributes {
		types[b.Name] = b.Type
	}
	for _, b := range m.Varyings {
		types[b.Name] = b.Type
	}
	return types
}

// optEnv is the forward-pass environment shared by optimizeBlock and its
// mutually recursive branch/loop bodies. Every map is per-scope: a branch or
// loop body works on a clone so nothing it learns leaks outward.
type optEnv struct {
	// alias maps an immutable local to the immutable name holding its value.
	// Aliases are only ever created for immutable bindings, so a rewrite stays
	// valid for the rest of the scope.
	alias map[string]string
	// defs maps an immutable local to its defining expression for simplifyExpr.
	defs map[string]ir.Expr
	// varTypes is the IR type of every local seen so far.
	varTypes map[string]ir.Type
	// exprTable maps a CSE key to the immutable local holding that value.
	exprTable map[string]string
	// mutVer is bumped every time a mutable variable is written; the version
	// participates in CSE keys so a read before a write never aliases a read
	// after it.
	mutVer map[string]int
	// mutVars marks names that are mutable (var declarations, assignment and
	// index-assignment targets, local arrays, loop induction variables).
	mutVars map[string]bool
	// freshSeq and usedNames are shared across clones so generated temporaries
	// stay unique in the whole stage.
	freshSeq  *int
	usedNames map[string]bool
	cseBuf    strings.Builder
}

func newOptEnv() *optEnv {
	seq := 0
	return &optEnv{
		alias:     make(map[string]string),
		defs:      make(map[string]ir.Expr),
		varTypes:  make(map[string]ir.Type),
		exprTable: make(map[string]string),
		mutVer:    make(map[string]int),
		mutVars:   make(map[string]bool),
		freshSeq:  &seq,
		usedNames: make(map[string]bool),
	}
}

// clone copies every scope-local map so a branch or loop body can register
// aliases, definitions and CSE entries without leaking them outward. freshSeq
// and usedNames are deliberately shared: temporaries must be unique stage-wide.
func (e *optEnv) clone() *optEnv {
	clone := &optEnv{
		alias:     make(map[string]string, len(e.alias)),
		defs:      make(map[string]ir.Expr, len(e.defs)),
		varTypes:  make(map[string]ir.Type, len(e.varTypes)),
		exprTable: make(map[string]string, len(e.exprTable)),
		mutVer:    make(map[string]int, len(e.mutVer)),
		mutVars:   make(map[string]bool, len(e.mutVars)),
		freshSeq:  e.freshSeq,
		usedNames: e.usedNames,
	}
	for k, v := range e.alias {
		clone.alias[k] = v
	}
	for k, v := range e.defs {
		clone.defs[k] = v
	}
	for k, v := range e.varTypes {
		clone.varTypes[k] = v
	}
	for k, v := range e.exprTable {
		clone.exprTable[k] = v
	}
	for k, v := range e.mutVer {
		clone.mutVer[k] = v
	}
	for k, v := range e.mutVars {
		clone.mutVars[k] = v
	}
	return clone
}

// fresh returns an unused identifier of the form prefix_optN and reserves it.
func (e *optEnv) fresh(prefix string) string {
	for {
		*e.freshSeq = *e.freshSeq + 1
		name := prefix + "_opt" + strconv.Itoa(*e.freshSeq)
		if !e.usedNames[name] {
			e.usedNames[name] = true
			return name
		}
	}
}

// optimizeStage runs the forward pass over st, then the backward DCE seeded
// with the stage output and extraLiveNames. It returns the stage and the
// top-level immutable alias map so callers can rewrite ABI roots that name a
// stage local (the displacement expressions).
func optimizeStage(st ir.Stage, baseTypes map[string]ir.Type, extraLiveNames ...string) (ir.Stage, map[string]string) {
	if len(st.Body) == 0 && st.Output == nil {
		return st, map[string]string{}
	}
	topEnv := newOptEnv()
	for name, typ := range baseTypes {
		topEnv.varTypes[name] = typ
	}
	optCollectStageNames(st, topEnv.usedNames)
	body := optimizeBlock(st.Body, topEnv)

	outExpr := optSimplifyAt(st.Output, topEnv)

	live := make(map[string]bool, len(st.Body)+len(extraLiveNames))
	markRefs(outExpr, live)
	for _, name := range extraLiveNames {
		if name != "" {
			live[name] = true
		}
	}
	st.Body = dceStmts(body, live)
	st.Output = outExpr
	protected := make(map[string]bool, len(extraLiveNames)+len(topEnv.alias))
	for _, name := range extraLiveNames {
		if name != "" {
			protected[name] = true
		}
	}
	for _, name := range topEnv.alias {
		if name != "" {
			protected[name] = true
		}
	}
	st, _ = optimizeRegPressure(st, baseTypes, protected)

	// The pressure pass can introduce aliases while factoring sibling branch
	// expressions. Run the ordinary forward simplifier and DCE once more so
	// those aliases do not inflate emitted shader source.
	cleanupEnv := newOptEnv()
	for name, typ := range baseTypes {
		cleanupEnv.varTypes[name] = typ
	}
	optCollectStageNames(st, cleanupEnv.usedNames)
	cleanupBody := optimizeBlock(st.Body, cleanupEnv)
	cleanupOutput := optSimplifyAt(st.Output, cleanupEnv)
	cleanupLive := make(map[string]bool, len(cleanupBody)+len(extraLiveNames))
	markRefs(cleanupOutput, cleanupLive)
	for _, name := range extraLiveNames {
		if name != "" {
			cleanupLive[name] = true
		}
	}
	st.Body = dceStmts(cleanupBody, cleanupLive)
	st.Output = cleanupOutput
	for name, target := range topEnv.alias {
		if ref, ok := rewriteAliases(ir.Ref{Name: target}, cleanupEnv.alias).(ir.Ref); ok {
			topEnv.alias[name] = ref.Name
		}
	}
	for name, target := range cleanupEnv.alias {
		if _, exists := topEnv.alias[name]; !exists {
			topEnv.alias[name] = target
		}
	}
	return st, topEnv.alias
}

// optCollectStageRefs collects only reads from a stage, excluding declaration
// targets so a name that happens to match an unused varying does not keep it.
func optCollectStageRefs(st ir.Stage, out map[string]bool) {
	markRefs(st.Output, out)
	var collect func([]ir.Stmt)
	collect = func(stmts []ir.Stmt) {
		for _, s := range stmts {
			if s.CF == nil {
				markRefs(s.Value, out)
				continue
			}
			switch cf := s.CF.(type) {
			case ir.AssignCF:
				markRefs(cf.Value, out)
			case ir.IndexAssignCF:
				markRefs(cf.Index, out)
				markRefs(cf.Value, out)
			case ir.ReturnCF:
				markRefs(cf.Value, out)
			case ir.IfCF:
				markRefs(cf.Cond, out)
				collect(cf.Then)
				collect(cf.Else)
			case ir.ForCF:
				markRefs(cf.InitValue, out)
				markRefs(cf.Cond, out)
				markRefs(cf.PostValue, out)
				collect(cf.Body)
			}
		}
	}
	collect(st.Body)
}
func optSimplifyAt(e ir.Expr, env *optEnv) ir.Expr {
	if e == nil {
		return nil
	}
	return simplifyExpr(rewriteAliases(e, env.alias), env.defs, env.varTypes)
}

// mergeBranchValues intersects optimizer facts at a control-flow join. Only
// names that existed before the branch are exported: branch-local declarations
// do not dominate the join even if both branches happen to use the same name.
func mergeBranchValues(dst, a, b *optEnv) {
	for name, alias := range dst.alias {
		if a.alias[name] != alias || b.alias[name] != alias {
			delete(dst.alias, name)
		}
	}
	for name, def := range dst.defs {
		if !reflect.DeepEqual(a.defs[name], def) || !reflect.DeepEqual(b.defs[name], def) {
			delete(dst.defs, name)
		}
	}
	for key, target := range dst.exprTable {
		if a.exprTable[key] != target || b.exprTable[key] != target || dst.varTypes[target] == "" {
			delete(dst.exprTable, key)
		}
	}
}

// branchWrites reports whether either branch mutates a name. A pure common
// expression can only be moved out of the branches when no writes occur.
func branchWrites(a, b []ir.Stmt) bool {
	written := make(map[string]bool)
	collectWrittenVars(a, written)
	collectWrittenVars(b, written)
	return len(written) != 0
}

// topLevelLets indexes declarations that may be candidates for join CSE.
func topLevelLets(stmts []ir.Stmt) map[string]ir.Stmt {
	lets := make(map[string]ir.Stmt)
	for _, s := range stmts {
		if s.CF == nil && !s.Mutable && s.Target != "" {
			lets[s.Target] = s
		}
	}
	return lets
}

// propagation, structural CSE, strength reduction, and recursion into nested
// control flow. The returned block is the input block's statements with their
// expressions rewritten; nothing is removed here (dceStmts does that).
func optimizeBlock(stmts []ir.Stmt, env *optEnv) []ir.Stmt {
	if len(stmts) == 0 {
		return stmts
	}
	out := make([]ir.Stmt, 0, len(stmts))
	for _, s := range stmts {
		if s.CF == nil {
			if s.Mutable {
				// A mutable declaration reads its initial value before the
				// variable becomes writable, then joins the mutable set.
				s.Value = optSimplifyAt(s.Value, env)
				optMarkMutated(env, s.Target)
				if s.Target != "" {
					env.varTypes[s.Target] = s.Type
				}
				out = append(out, s)
				continue
			}
			if s.Target == "" {
				s.Value = optSimplifyAt(s.Value, env)
				out = append(out, s)
				continue
			}
			s.Value = optSimplifyAt(s.Value, env)
			// Strength reduction may split one declaration into a fresh
			// temporary plus the original binding; each resulting statement is
			// registered so later reads can still be CSE'd.
			for _, ex := range expandSmallPows(s, env.fresh) {
				out = optEmitLet(ex, env, out)
			}
			continue
		}
		switch cf := s.CF.(type) {
		case ir.AssignCF:
			cf.Value = optSimplifyAt(cf.Value, env)
			optMarkMutated(env, cf.Target)
			if cf.Target != "" {
				if _, ok := env.varTypes[cf.Target]; !ok {
					env.varTypes[cf.Target] = optExprType(cf.Value)
				}
			}
			s.CF = cf
			out = append(out, s)
		case ir.IndexAssignCF:
			cf.Index = optSimplifyAt(cf.Index, env)
			cf.Value = optSimplifyAt(cf.Value, env)
			optMarkMutated(env, cf.Target)
			s.CF = cf
			out = append(out, s)
		case ir.VarArrayCF:
			optMarkMutated(env, cf.Target)
			s.CF = cf
			out = append(out, s)
		case ir.ReturnCF:
			cf.Value = optSimplifyAt(cf.Value, env)
			s.CF = cf
			out = append(out, s)
		case ir.DiscardCF, ir.BreakCF, ir.ContinueCF:
			out = append(out, s)
		case ir.IfCF:
			cf.Cond = optSimplifyAt(cf.Cond, env)
			thenEnv := env.clone()
			elseEnv := env.clone()
			cf.Then = optimizeBlock(cf.Then, thenEnv)
			if len(cf.Else) > 0 {
				cf.Else = optimizeBlock(cf.Else, elseEnv)
			}
			if take, known := constantBool(cf.Cond); known {
				chosen := cf.Else
				if take {
					chosen = cf.Then
				}
				out = append(out, chosen...)
				written := make(map[string]bool)
				collectWrittenVars(chosen, written)
				for w := range written {
					optMarkMutated(env, w)
				}
				continue
			}
			// Retain only value facts that agree on every reaching path. In
			// particular, a branch-local definition is never made available
			// after the join; the target must already exist in the incoming
			// scope. Writes are invalidated below after the intersection.
			if len(cf.Else) == 0 {
				mergeBranchValues(env, thenEnv, env.clone())
			} else {
				mergeBranchValues(env, thenEnv, elseEnv)
			}
			// Materialize expressions computed on both paths at the join, but
			// only when the branches have no writes. This keeps mutable-read and
			// aliasing guards conservative; branch-local values are not exported.
			var joined []ir.Stmt
			if len(cf.Else) > 0 && !branchWrites(cf.Then, cf.Else) {
				thenLets := topLevelLets(cf.Then)
				elseLets := topLevelLets(cf.Else)
				for key, thenTarget := range thenEnv.exprTable {
					elseTarget, common := elseEnv.exprTable[key]
					if !common || env.exprTable[key] != "" {
						continue
					}
					left, lok := thenLets[thenTarget]
					right, rok := elseLets[elseTarget]
					if !lok || !rok || left.Type != right.Type || !reflect.DeepEqual(left.Value, right.Value) || exprEffect(left.Value) != effectPure {
						continue
					}
					joined = append(joined, ir.Stmt{Target: env.fresh("join"), Type: left.Type, Value: left.Value})
					break
				}
			}
			// Whatever either branch may write is mutable from here on.
			written := make(map[string]bool)
			collectWrittenVars(cf.Then, written)
			collectWrittenVars(cf.Else, written)
			for w := range written {
				optMarkMutated(env, w)
			}
			s.CF = cf
			out = append(out, s)
			for _, let := range joined {
				out = optEmitLet(let, env, out)
			}
			continue
		case ir.ForCF:
			cf.InitValue = optSimplifyAt(cf.InitValue, env)
			written := make(map[string]bool)
			if cf.InitTarget != "" {
				written[cf.InitTarget] = true
			}
			if cf.PostTarget != "" {
				written[cf.PostTarget] = true
			}
			collectWrittenVars(cf.Body, written)

			// Inside the loop every written name is mutable and its version is
			// bumped, so nothing hoisted or cached outside can be matched
			// against a loop-body read.
			loopEnv := env.clone()
			for w := range written {
				loopEnv.mutVars[w] = true
				loopEnv.mutVer[w] = loopEnv.mutVer[w] + 1
				delete(loopEnv.alias, w)
				delete(loopEnv.defs, w)
			}
			for k, v := range loopEnv.alias {
				if written[v] {
					delete(loopEnv.alias, k)
				}
			}
			if cf.InitTarget != "" {
				loopEnv.varTypes[cf.InitTarget] = cf.InitType
			}
			cf.Cond = optSimplifyAt(cf.Cond, loopEnv)
			cf.PostValue = optSimplifyAt(cf.PostValue, loopEnv)
			cf.Body = optimizeBlock(cf.Body, loopEnv)

			hoisted := hoistLoopInvariants(&cf)
			for _, h := range hoisted {
				out = optEmitLet(h, env, out)
			}
			s.CF = cf
			out = append(out, s)
			for w := range written {
				optMarkMutated(env, w)
			}
		default:
			out = append(out, s)
		}
	}
	return out
}

func constantBool(e ir.Expr) (bool, bool) {
	if u, ok := e.(ir.Unary); ok && u.Op == "!" {
		v, known := constantBool(u.E)
		return !v, known
	}
	if b, ok := e.(ir.Binary); ok && (b.Op == "&&" || b.Op == "||") {
		l, lok := constantBool(b.L)
		r, rok := constantBool(b.R)
		if !lok || !rok {
			return false, false
		}
		if b.Op == "&&" {
			return l && r, true
		}
		return l || r, true
	}
	b, ok := e.(ir.Binary)
	if !ok {
		return false, false
	}
	l, lok := simpFiniteLit(b.L)
	r, rok := simpFiniteLit(b.R)
	if !lok || !rok {
		return false, false
	}
	switch b.Op {
	case "==":
		return l == r, true
	case "!=":
		return l != r, true
	case "<":
		return l < r, true
	case "<=":
		return l <= r, true
	case ">":
		return l > r, true
	case ">=":
		return l >= r, true
	}
	return false, false
}

// optEmitLet registers one immutable declaration in env and appends it to out.
// A declaration whose value is already a plain immutable name becomes an alias;
// one whose value matches a previously registered expression is CSE'd into a
// reference to that earlier target.
func optEmitLet(s ir.Stmt, env *optEnv, out []ir.Stmt) []ir.Stmt {
	if s.CF != nil {
		return append(out, s)
	}
	if s.Mutable || s.Target == "" {
		return append(out, s)
	}
	env.varTypes[s.Target] = s.Type
	if ref, ok := s.Value.(ir.Ref); ok && !env.mutVars[ref.Name] {
		env.alias[s.Target] = ref.Name
		delete(env.defs, s.Target)
		return append(out, s)
	}
	delete(env.alias, s.Target)
	if key, ok := cseKey(s.Type, s.Value, env); ok {
		if prev, exists := env.exprTable[key]; exists {
			env.alias[s.Target] = prev
			s.Value = ir.Ref{Name: prev}
			delete(env.defs, s.Target)
			return append(out, s)
		}
		env.exprTable[key] = s.Target
	}
	if s.Value != nil && exprEffect(s.Value) <= effectDerivQuery {
		env.defs[s.Target] = s.Value
	} else {
		delete(env.defs, s.Target)
	}
	return append(out, s)
}

// optMarkMutated records that name is (now) writable: every outstanding alias and
// definition for it is dropped and its version is bumped so CSE keys computed
// before the write can never match one computed after.
func optMarkMutated(env *optEnv, name string) {
	if name == "" {
		return
	}
	env.mutVars[name] = true
	env.mutVer[name] = env.mutVer[name] + 1
	delete(env.alias, name)
	delete(env.defs, name)
	for k, v := range env.alias {
		if v == name {
			delete(env.alias, k)
		}
	}
}

// dceStmts eliminates dead declarations and dead pure assignments from stmts,
// propagating liveness backward. live carries the names live after the block;
// names needed inside the block (branches and loop bodies) are unioned back
// into it, so callers see everything the block reads from outside.
func dceStmts(stmts []ir.Stmt, live map[string]bool) []ir.Stmt {
	if len(stmts) == 0 {
		return stmts
	}
	kept := make([]ir.Stmt, len(stmts))
	keep := make([]bool, len(stmts))
	for i := len(stmts) - 1; i >= 0; i-- {
		s := stmts[i]
		if s.CF == nil {
			// Both let and var: a write to a dead variable is droppable, since
			// nothing reads it and a declaration has no observable effect.
			if (s.Target != "" && live[s.Target]) || hasObservableSideEffect(s.Value) {
				keep[i] = true
				kept[i] = s
				markRefs(s.Value, live)
			}
			continue
		}
		switch cf := s.CF.(type) {
		case ir.AssignCF:
			if (cf.Target != "" && live[cf.Target]) || hasObservableSideEffect(cf.Value) {
				keep[i] = true
				s.CF = cf
				kept[i] = s
				markRefs(cf.Value, live)
			}
		case ir.IndexAssignCF:
			if (cf.Target != "" && live[cf.Target]) ||
				hasObservableSideEffect(cf.Index) || hasObservableSideEffect(cf.Value) {
				keep[i] = true
				s.CF = cf
				kept[i] = s
				markRefs(cf.Index, live)
				markRefs(cf.Value, live)
				if cf.Target != "" {
					live[cf.Target] = true
				}
			}
		case ir.VarArrayCF:
			if cf.Target != "" && live[cf.Target] {
				keep[i] = true
				kept[i] = s
			}
		case ir.ReturnCF:
			// An early return is an observable transfer of control.
			keep[i] = true
			s.CF = cf
			kept[i] = s
			markRefs(cf.Value, live)
		case ir.DiscardCF, ir.BreakCF, ir.ContinueCF:
			keep[i] = true
			kept[i] = s
		case ir.IfCF:
			// Names live after the if are live at the end of both branches;
			// whatever a branch needs is live before the if.
			liveThen := optCopyBoolMap(live)
			liveElse := optCopyBoolMap(live)
			cf.Then = dceStmts(cf.Then, liveThen)
			cf.Else = dceStmts(cf.Else, liveElse)
			for name := range liveThen {
				live[name] = true
			}
			for name := range liveElse {
				live[name] = true
			}
			if len(cf.Then) > 0 || len(cf.Else) > 0 || hasObservableSideEffect(cf.Cond) {
				keep[i] = true
				s.CF = cf
				kept[i] = s
				markRefs(cf.Cond, live)
			}
		case ir.ForCF:
			// The body runs an unknown number of times: anything live after the
			// loop may be produced by the body, the condition and the update run
			// every iteration, and what the body reads from an iteration before
			// must stay live at the loop entry. Iterate to a fixed point; the
			// live set only grows, so it terminates.
			loopLive := optCopyBoolMap(live)
			body := cf.Body
			for {
				markRefs(cf.Cond, loopLive)
				markRefs(cf.PostValue, loopLive)
				next := optCopyBoolMap(loopLive)
				body = dceStmts(cf.Body, next)
				changed := false
				for name := range next {
					if !loopLive[name] {
						loopLive[name] = true
						changed = true
					}
				}
				if !changed {
					break
				}
			}
			cf.Body = body
			if len(cf.Body) > 0 || hasObservableSideEffect(cf.Cond) ||
				hasObservableSideEffect(cf.InitValue) || hasObservableSideEffect(cf.PostValue) {
				keep[i] = true
				s.CF = cf
				kept[i] = s
				for name := range loopLive {
					live[name] = true
				}
				markRefs(cf.InitValue, live)
			}
		default:
			keep[i] = true
			kept[i] = s
		}
	}
	out := make([]ir.Stmt, 0, len(stmts))
	for i := range kept {
		if keep[i] {
			out = append(out, kept[i])
		}
	}
	return out
}

// cseKey returns a structural key for e when e may be commoned out: pure
// expressions and explicitly addressed resource reads (explicit-LOD /
// explicit-gradient samples, texel loads, texture sizes). Implicit-derivative
// expressions (implicit-LOD samples, derivative builtins, statefield gathers)
// and unknown calls are never keyed, so they are never merged or dropped.
func cseKey(typ ir.Type, e ir.Expr, env *optEnv) (string, bool) {
	if e == nil || exprEffect(e) > effectReadOnlyResource {
		return "", false
	}
	var local strings.Builder
	b := &local
	if env != nil {
		b = &env.cseBuf
		b.Reset()
	}
	b.WriteString(string(typ))
	b.WriteByte('=')
	if !writeCSEKey(b, e, env) {
		return "", false
	}
	return b.String(), true
}

// writeCSEKey encodes e into b. Reads of a mutable variable carry that
// variable's current version, so `let t = m + 1` before `m = m + 1` never
// shares a key with the same expression after the write.
func writeCSEKey(b *strings.Builder, e ir.Expr, env *optEnv) bool {
	switch x := e.(type) {
	case ir.Ref:
		b.WriteString("r:")
		b.WriteString(x.Name)
		if env != nil && env.mutVars[x.Name] {
			b.WriteByte('@')
			b.WriteString(strconv.Itoa(env.mutVer[x.Name]))
		}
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
	case ir.SceneSize:
		b.WriteString("sz;")
		return true
	case ir.CellUV:
		b.WriteString("cu;")
		return true
	case ir.TextureSize:
		b.WriteString("ts:")
		b.WriteString(x.Texture)
		b.WriteByte(';')
		return true
	case ir.Construct:
		b.WriteString("co:")
		b.WriteString(string(x.Type))
		b.WriteByte('(')
		for _, a := range x.Args {
			if !writeCSEKey(b, a, env) {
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
		if len(x.ArgTypes) > 0 {
			b.WriteByte('[')
			for _, t := range x.ArgTypes {
				b.WriteString(string(t))
				b.WriteByte(',')
			}
			b.WriteByte(']')
		}
		b.WriteByte('(')
		if (x.Func == "min" || x.Func == "max" || x.Func == "dot") && len(x.Args) == 2 {
			var left, right strings.Builder
			if !writeCSEKey(&left, x.Args[0], env) || !writeCSEKey(&right, x.Args[1], env) {
				return false
			}
			leftKey, rightKey := left.String(), right.String()
			if leftKey > rightKey {
				leftKey, rightKey = rightKey, leftKey
			}
			b.WriteString(leftKey)
			b.WriteString(rightKey)
		} else {
			for _, a := range x.Args {
				if !writeCSEKey(b, a, env) {
					return false
				}
			}
		}
		b.WriteByte(')')
		return true
	case ir.Binary:
		b.WriteString("bi:")
		b.WriteString(x.Op)
		b.WriteByte('(')
		if x.Op == "+" || x.Op == "*" || x.Op == "==" || x.Op == "!=" {
			var left, right strings.Builder
			if !writeCSEKey(&left, x.L, env) || !writeCSEKey(&right, x.R, env) {
				return false
			}
			leftKey, rightKey := left.String(), right.String()
			if leftKey > rightKey {
				leftKey, rightKey = rightKey, leftKey
			}
			b.WriteString(leftKey)
			b.WriteString(rightKey)
			b.WriteByte(')')
			return true
		}
		ok := writeCSEKey(b, x.L, env) && writeCSEKey(b, x.R, env)
		b.WriteByte(')')
		return ok
	case ir.Unary:
		b.WriteString("un:")
		b.WriteString(x.Op)
		b.WriteByte('(')
		ok := writeCSEKey(b, x.E, env)
		b.WriteByte(')')
		return ok
	case ir.Swizzle:
		b.WriteString("sw:")
		b.WriteString(x.Field)
		b.WriteByte('(')
		ok := writeCSEKey(b, x.E, env)
		b.WriteByte(')')
		return ok
	case ir.Conditional:
		b.WriteString("cd(")
		ok := writeCSEKey(b, x.Cond, env) && writeCSEKey(b, x.Then, env) && writeCSEKey(b, x.Alt, env)
		b.WriteByte(')')
		return ok
	case ir.Index:
		b.WriteString("ix(")
		ok := writeCSEKey(b, x.Arr, env) && writeCSEKey(b, x.Idx, env)
		b.WriteByte(')')
		return ok
	case ir.SampleLevel:
		b.WriteString("sl:")
		b.WriteString(x.Texture)
		b.WriteByte('(')
		ok := writeCSEKey(b, x.UV, env) && writeCSEKey(b, x.LOD, env)
		b.WriteByte(')')
		return ok
	case ir.SampleGrad:
		b.WriteString("sg:")
		b.WriteString(x.Texture)
		b.WriteByte('(')
		ok := writeCSEKey(b, x.UV, env) && writeCSEKey(b, x.DX, env) && writeCSEKey(b, x.DY, env)
		b.WriteByte(')')
		return ok
	case ir.SampleDepth:
		b.WriteString("sd:")
		b.WriteString(x.Texture)
		b.WriteByte('(')
		ok := writeCSEKey(b, x.UV, env)
		if x.Layer != nil {
			b.WriteByte('/')
			ok = ok && writeCSEKey(b, x.Layer, env)
		}
		b.WriteByte(')')
		return ok
	case ir.SampleCubeLevel:
		b.WriteString("scl:")
		b.WriteString(x.Texture)
		b.WriteByte('(')
		ok := writeCSEKey(b, x.Dir, env) && writeCSEKey(b, x.LOD, env)
		b.WriteByte(')')
		return ok
	case ir.SceneSampleLevel:
		b.WriteString("ssl:")
		b.WriteString(x.Name)
		b.WriteByte('(')
		ok := writeCSEKey(b, x.UV, env) && writeCSEKey(b, x.LOD, env)
		b.WriteByte(')')
		return ok
	case ir.Load:
		b.WriteString("ld:")
		b.WriteString(x.Texture)
		b.WriteByte('(')
		ok := writeCSEKey(b, x.X, env) && writeCSEKey(b, x.Y, env)
		b.WriteByte(')')
		return ok
	case ir.Sample, ir.SampleCube, ir.SceneSample, ir.StateSample, ir.StateSampleUV:
		// Implicit-derivative / statefield gathers keep their evaluation order.
		return false
	default:
		return false
	}
}

// optExprType is a best-effort type lookup for an assignment whose target was
// never declared in this stage (a stage-level mutable), used only to seed
// varTypes for simplifyExpr.
func optExprType(e ir.Expr) ir.Type {
	switch x := e.(type) {
	case ir.Lit, ir.Binary, ir.Unary, ir.Call:
		return ir.Float
	case ir.IntLit:
		return ir.Int
	case ir.UintLit:
		return ir.Uint
	case ir.Construct:
		return x.Type
	default:
		return ""
	}
}

// rewriteAliases replaces every immutable alias reference in e with the name
// holding its value.
func rewriteAliases(e ir.Expr, alias map[string]string) ir.Expr {
	if e == nil || len(alias) == 0 {
		return e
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
		var out []ir.Expr
		for i, a := range x.Args {
			na := rewriteAliases(a, alias)
			if out == nil && !sameExpr(a, na) {
				out = make([]ir.Expr, len(x.Args))
				copy(out, x.Args[:i])
			}
			if out != nil {
				out[i] = na
			}
		}
		if out != nil {
			x.Args = out
		}
		return x
	case ir.Call:
		var out []ir.Expr
		for i, a := range x.Args {
			na := rewriteAliases(a, alias)
			if out == nil && !sameExpr(a, na) {
				out = make([]ir.Expr, len(x.Args))
				copy(out, x.Args[:i])
			}
			if out != nil {
				out[i] = na
			}
		}
		if out != nil {
			x.Args = out
		}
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

// sameExpr compares IR expression structure without comparing slice-backed
// interface values directly.
func sameExpr(a, b ir.Expr) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	switch x := a.(type) {
	case ir.Ref:
		y, ok := b.(ir.Ref)
		return ok && x == y
	case ir.Lit:
		y, ok := b.(ir.Lit)
		return ok && x == y
	case ir.IntLit:
		y, ok := b.(ir.IntLit)
		return ok && x == y
	case ir.UintLit:
		y, ok := b.(ir.UintLit)
		return ok && x == y
	case ir.Construct:
		y, ok := b.(ir.Construct)
		if !ok || x.Type != y.Type || len(x.Args) != len(y.Args) {
			return false
		}
		for i := range x.Args {
			if !sameExpr(x.Args[i], y.Args[i]) {
				return false
			}
		}
		return true
	case ir.Call:
		y, ok := b.(ir.Call)
		if !ok || x.Func != y.Func || len(x.Args) != len(y.Args) || len(x.ArgTypes) != len(y.ArgTypes) {
			return false
		}
		for i := range x.Args {
			if !sameExpr(x.Args[i], y.Args[i]) {
				return false
			}
		}
		for i := range x.ArgTypes {
			if x.ArgTypes[i] != y.ArgTypes[i] {
				return false
			}
		}
		return true
	case ir.Binary:
		y, ok := b.(ir.Binary)
		return ok && x.Op == y.Op && sameExpr(x.L, y.L) && sameExpr(x.R, y.R)
	case ir.Unary:
		y, ok := b.(ir.Unary)
		return ok && x.Op == y.Op && sameExpr(x.E, y.E)
	case ir.Swizzle:
		y, ok := b.(ir.Swizzle)
		return ok && x.Field == y.Field && sameExpr(x.E, y.E)
	default:
		return false
	}
}

// optCollectStageNames records every identifier the stage mentions, so generated
// temporaries never collide with an author name.
func optCollectStageNames(st ir.Stage, out map[string]bool) {
	for _, s := range st.Body {
		optCollectStmtNames(s, out)
	}
	markRefs(st.Output, out)
}

func optCollectStmtNames(s ir.Stmt, out map[string]bool) {
	if s.Target != "" {
		out[s.Target] = true
	}
	if s.CF == nil {
		markRefs(s.Value, out)
		return
	}
	switch cf := s.CF.(type) {
	case ir.AssignCF:
		out[cf.Target] = true
		markRefs(cf.Value, out)
	case ir.IndexAssignCF:
		out[cf.Target] = true
		markRefs(cf.Index, out)
		markRefs(cf.Value, out)
	case ir.VarArrayCF:
		out[cf.Target] = true
	case ir.ReturnCF:
		markRefs(cf.Value, out)
	case ir.IfCF:
		markRefs(cf.Cond, out)
		for _, b := range cf.Then {
			optCollectStmtNames(b, out)
		}
		for _, b := range cf.Else {
			optCollectStmtNames(b, out)
		}
	case ir.ForCF:
		out[cf.InitTarget] = true
		out[cf.PostTarget] = true
		markRefs(cf.InitValue, out)
		markRefs(cf.Cond, out)
		markRefs(cf.PostValue, out)
		for _, b := range cf.Body {
			optCollectStmtNames(b, out)
		}
	}
}

func optCopyBoolMap(in map[string]bool) map[string]bool {
	out := make(map[string]bool, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func optCopyStrMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func optCopyIntMap(in map[string]int) map[string]int {
	out := make(map[string]int, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func optCopyTypeMap(in map[string]ir.Type) map[string]ir.Type {
	out := make(map[string]ir.Type, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func optCopyExprMap(in map[string]ir.Expr) map[string]ir.Expr {
	out := make(map[string]ir.Expr, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
