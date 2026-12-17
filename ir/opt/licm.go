package opt

import "m31labs.dev/selena/ir"

// hoistLoopInvariants removes loop-invariant let declarations from the top
// level of cf.Body and returns them in source order so the caller can place
// them immediately before the loop. Pure expressions and explicit-LOD/read-only
// resource reads whose inputs do not depend on loop-written or not-yet-hoisted
// loop-body variables are hoisted; implicit-derivative operations stay in-loop.
// Hoisted statements are removed from cf.Body.
func hoistLoopInvariants(cf *ir.ForCF) []ir.Stmt {
	if cf == nil || len(cf.Body) == 0 {
		return nil
	}

	written := make(map[string]bool)
	if cf.InitTarget != "" {
		written[cf.InitTarget] = true
	}
	if cf.PostTarget != "" {
		written[cf.PostTarget] = true
	}
	collectWrittenVars(cf.Body, written)

	blocked := make(map[string]bool)
	collectDeclaredVars(cf.Body, blocked)
	for name := range written {
		blocked[name] = true
	}

	var hoisted []ir.Stmt
	kept := make([]ir.Stmt, 0, len(cf.Body))
	hoistedNames := make(map[string]bool)

	for _, s := range cf.Body {
		if ifCF, ok := s.CF.(ir.IfCF); ok {
			// Pure invariant declarations in nested branches are safe to
			// execute once before the loop. Keep the branch structure and all
			// declarations whose values depend on branch/loop-local state.
			nested := hoistNestedIf(&ifCF, blocked, written, hoistedNames)
			hoisted = append(hoisted, nested...)
			s.CF = ifCF
		}
		canHoist := s.CF == nil &&
			!s.Mutable &&
			s.Target != "" &&
			s.Value != nil &&
			!written[s.Target] &&
			!hoistedNames[s.Target] &&
			exprEffect(s.Value) <= effectReadOnlyResource &&
			!exprReadsAny(s.Value, blocked)
		if s.CF != nil {
			// Preserve a rewritten nested branch when it contains declarations
			// that could not be hoisted.
		}
		if !canHoist {
			kept = append(kept, s)
			continue
		}
		hoisted = append(hoisted, s)
		hoistedNames[s.Target] = true
		// Allow later statements to hoist once they depend only on already
		// hoisted invariants. Loop-written names stay blocked permanently.
		if !written[s.Target] {
			delete(blocked, s.Target)
		}
	}

	cf.Body = kept
	return hoisted
}

// hoistNestedIf removes invariant declarations from both arms of an if. The
// declarations are returned in source order and remain valid at the enclosing
// loop-body scope; branch-local and effectful values are left untouched.
func hoistNestedIf(cf *ir.IfCF, blocked, written, hoistedNames map[string]bool) []ir.Stmt {
	if cf == nil {
		return nil
	}
	var hoisted []ir.Stmt
	for _, arm := range []*[]ir.Stmt{&cf.Then, &cf.Else} {
		kept := make([]ir.Stmt, 0, len(*arm))
		for _, s := range *arm {
			if nested, ok := s.CF.(ir.IfCF); ok {
				hoisted = append(hoisted, hoistNestedIf(&nested, blocked, written, hoistedNames)...)
				s.CF = nested
			}
			if s.CF != nil || s.Mutable || s.Target == "" || s.Value == nil ||
				written[s.Target] || hoistedNames[s.Target] ||
				exprEffect(s.Value) != effectPure {
				kept = append(kept, s)
				continue
			}
			if exprReadsAny(s.Value, blocked) {
				kept = append(kept, s)
				continue
			}
			delete(blocked, s.Target)
			hoisted = append(hoisted, s)
			hoistedNames[s.Target] = true
		}
		*arm = kept
	}
	return hoisted
}
