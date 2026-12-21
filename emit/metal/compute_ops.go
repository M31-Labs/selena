package metal

import (
	"fmt"

	"m31labs.dev/selena/emit/internal"
	"m31labs.dev/selena/ir"
)

// EmitAtomicOp renders an atomic operation as an MSL expression. The target is
// treated as an atomic lvalue; the compare operand for cas must be an lvalue as
// required by Metal's compare-exchange API.
func EmitAtomicOp(op ir.AtomicOp) (string, error) {
	if err := op.Validate(); err != nil {
		return "", err
	}
	name := ""
	switch op.Op {
	case "add":
		name = "atomic_fetch_add_explicit"
	case "max":
		name = "atomic_fetch_max_explicit"
	case "min":
		name = "atomic_fetch_min_explicit"
	case "cas":
		name = "atomic_compare_exchange_weak_explicit"
	}
	args := "&" + ir.Print(op.Target, internal.Resolver{Dialect: prismDialect}) + ", "
	if op.Op == "cas" {
		args += "&" + ir.Print(op.Compare, internal.Resolver{Dialect: prismDialect}) + ", "
	}
	args += ir.Print(op.Value, internal.Resolver{Dialect: prismDialect}) + ", memory_order_relaxed"
	if op.Op == "cas" {
		args += ", memory_order_relaxed"
	}
	return fmt.Sprintf("%s(%s)", name, args), nil
}

// EmitSubgroupBallot renders the SIMD ballot expression.
func EmitSubgroupBallot(op ir.SubgroupBallot) (string, error) {
	if err := op.Validate(); err != nil {
		return "", err
	}
	return fmt.Sprintf("simd_ballot(%s)", ir.Print(op.Predicate, internal.Resolver{Dialect: prismDialect})), nil
}

// EmitSubgroupExclusiveAdd renders an exclusive SIMD prefix-sum expression.
func EmitSubgroupExclusiveAdd(op ir.SubgroupExclusiveAdd) (string, error) {
	if err := op.Validate(); err != nil {
		return "", err
	}
	return fmt.Sprintf("simd_prefix_exclusive_sum(%s)", ir.Print(op.Value, internal.Resolver{Dialect: prismDialect})), nil
}

// EmitWorkgroupBarrier renders the Metal barrier for the requested memory
// scope, without a trailing semicolon.
func EmitWorkgroupBarrier(op ir.WorkgroupBarrier) (string, error) {
	if err := op.Validate(); err != nil {
		return "", err
	}
	flag := "mem_flags::mem_threadgroup"
	if op.Scope == "storage" {
		flag = "mem_flags::mem_device"
	}
	return fmt.Sprintf("threadgroup_barrier(%s)", flag), nil
}
