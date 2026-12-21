package ir

import "fmt"

// AtomicOp is an atomic operation on Target. Op is one of add, max, min, or
// cas. Compare is the expected value for cas and must be nil for other ops.
type AtomicOp struct {
	Op      string
	Target  Expr
	Value   Expr
	Compare Expr
}

// Validate checks the operands and operation kind before backend emission.
func (x AtomicOp) Validate() error {
	if x.Target == nil {
		return fmt.Errorf("atomic %q requires a target", x.Op)
	}
	if x.Value == nil {
		return fmt.Errorf("atomic %q requires a value", x.Op)
	}
	switch x.Op {
	case "add", "max", "min":
		if x.Compare != nil {
			return fmt.Errorf("atomic %q does not accept a compare value", x.Op)
		}
	case "cas":
		if x.Compare == nil {
			return fmt.Errorf("atomic cas requires a compare value")
		}
	default:
		return fmt.Errorf("unsupported atomic operation %q", x.Op)
	}
	return nil
}

// SubgroupBallot returns the active-lane mask for Predicate.
type SubgroupBallot struct {
	Predicate Expr
}

// Validate checks that the ballot predicate is present.
func (x SubgroupBallot) Validate() error {
	if x.Predicate == nil {
		return fmt.Errorf("subgroup ballot requires a predicate")
	}
	return nil
}

// SubgroupExclusiveAdd computes the exclusive subgroup prefix sum of Value.
type SubgroupExclusiveAdd struct {
	Value Expr
}

// Validate checks that the prefix-sum value is present.
func (x SubgroupExclusiveAdd) Validate() error {
	if x.Value == nil {
		return fmt.Errorf("subgroup exclusive add requires a value")
	}
	return nil
}

// WorkgroupBarrier synchronizes invocations for workgroup or storage memory.
type WorkgroupBarrier struct {
	Scope string
}

// Validate checks that the barrier scope is supported by both backends.
func (x WorkgroupBarrier) Validate() error {
	switch x.Scope {
	case "workgroup", "storage":
		return nil
	default:
		return fmt.Errorf("unsupported workgroup barrier scope %q", x.Scope)
	}
}
