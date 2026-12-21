package wgsl

import (
	"fmt"

	"m31labs.dev/selena/emit/internal"
	"m31labs.dev/selena/ir"
)

// EmitAtomicOp renders an atomic operation as a WGSL expression.
func EmitAtomicOp(op ir.AtomicOp) (string, error) {
	if err := op.Validate(); err != nil {
		return "", err
	}
	name := ""
	switch op.Op {
	case "add":
		name = "atomicAdd"
	case "max":
		name = "atomicMax"
	case "min":
		name = "atomicMin"
	case "cas":
		name = "atomicCompareExchangeWeak"
	}
	args := "&" + ir.Print(op.Target, internal.Resolver{Dialect: prismDialect}) + ", "
	if op.Op == "cas" {
		args += ir.Print(op.Compare, internal.Resolver{Dialect: prismDialect}) + ", "
	}
	args += ir.Print(op.Value, internal.Resolver{Dialect: prismDialect})
	return fmt.Sprintf("%s(%s)", name, args), nil
}

// EmitSubgroupBallot renders the active-lane ballot expression.
func EmitSubgroupBallot(op ir.SubgroupBallot) (string, error) {
	if err := op.Validate(); err != nil {
		return "", err
	}
	return fmt.Sprintf("subgroupBallot(%s)", ir.Print(op.Predicate, internal.Resolver{Dialect: prismDialect})), nil
}

// EmitSubgroupExclusiveAdd renders an exclusive subgroup prefix-sum expression.
func EmitSubgroupExclusiveAdd(op ir.SubgroupExclusiveAdd) (string, error) {
	if err := op.Validate(); err != nil {
		return "", err
	}
	return fmt.Sprintf("subgroupExclusiveAdd(%s)", ir.Print(op.Value, internal.Resolver{Dialect: prismDialect})), nil
}

// EmitWorkgroupBarrier renders a WGSL memory barrier statement, without a
// trailing semicolon so it can be composed with other emitted statements.
func EmitWorkgroupBarrier(op ir.WorkgroupBarrier) (string, error) {
	if err := op.Validate(); err != nil {
		return "", err
	}
	if op.Scope == "storage" {
		return "storageBarrier()", nil
	}
	return "workgroupBarrier()", nil
}
