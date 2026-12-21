package metal

import (
	"strings"
	"testing"

	"m31labs.dev/selena/ir"
	"m31labs.dev/selena/mslcheck"
)

func TestEmitComputeOpsMetal(t *testing.T) {
	counter := ir.Ref{Name: "counter"}
	compare := ir.Ref{Name: "expected"}
	ops := []struct {
		got  string
		want string
	}{
		{mustEmit(t, ir.AtomicOp{Op: "add", Target: counter, Value: ir.UintLit{Value: 1}}, EmitAtomicOp), "atomic_fetch_add_explicit(&counter, 1, memory_order_relaxed)"},
		{mustEmit(t, ir.AtomicOp{Op: "max", Target: counter, Value: ir.UintLit{Value: 2}}, EmitAtomicOp), "atomic_fetch_max_explicit(&counter, 2, memory_order_relaxed)"},
		{mustEmit(t, ir.AtomicOp{Op: "min", Target: counter, Value: ir.UintLit{Value: 3}}, EmitAtomicOp), "atomic_fetch_min_explicit(&counter, 3, memory_order_relaxed)"},
		{mustEmit(t, ir.AtomicOp{Op: "cas", Target: counter, Compare: compare, Value: ir.UintLit{Value: 4}}, EmitAtomicOp), "atomic_compare_exchange_weak_explicit(&counter, &expected, 4, memory_order_relaxed, memory_order_relaxed)"},
		{mustEmit(t, ir.SubgroupBallot{Predicate: ir.Ref{Name: "active"}}, EmitSubgroupBallot), "simd_ballot(active)"},
		{mustEmit(t, ir.SubgroupExclusiveAdd{Value: ir.UintLit{Value: 1}}, EmitSubgroupExclusiveAdd), "simd_prefix_exclusive_sum(1)"},
		{mustEmit(t, ir.WorkgroupBarrier{Scope: "workgroup"}, EmitWorkgroupBarrier), "threadgroup_barrier(mem_flags::mem_threadgroup)"},
		{mustEmit(t, ir.WorkgroupBarrier{Scope: "storage"}, EmitWorkgroupBarrier), "threadgroup_barrier(mem_flags::mem_device)"},
	}
	var body strings.Builder
	for _, op := range ops {
		if op.got != op.want {
			t.Errorf("emitted %q, want %q", op.got, op.want)
		}
		body.WriteString(op.got)
		body.WriteString(";\n")
	}
	source := "#include <metal_stdlib>\nusing namespace metal;\n" +
		"kernel void compute() {\n" +
		"  threadgroup atomic_uint counter;\n  uint expected = 0u;\n" + body.String() + "}\n"
	result, err := mslcheck.Compile(source)
	if err != nil {
		t.Fatalf("mslcheck rejected emitted MSL snippets: %v\n%s", err, source)
	}
	if result.Skipped {
		t.Log("MSL compilation skipped: Apple Metal toolchain is unavailable")
	}
}

func TestEmitComputeOpsRejectInvalidIRMetal(t *testing.T) {
	if _, err := EmitAtomicOp(ir.AtomicOp{Op: "add"}); err == nil {
		t.Fatal("EmitAtomicOp accepted an incomplete operation")
	}
	if _, err := EmitSubgroupBallot(ir.SubgroupBallot{}); err == nil {
		t.Fatal("EmitSubgroupBallot accepted a missing predicate")
	}
	if _, err := EmitSubgroupExclusiveAdd(ir.SubgroupExclusiveAdd{}); err == nil {
		t.Fatal("EmitSubgroupExclusiveAdd accepted a missing value")
	}
	if _, err := EmitWorkgroupBarrier(ir.WorkgroupBarrier{Scope: "device"}); err == nil {
		t.Fatal("EmitWorkgroupBarrier accepted an unsupported scope")
	}
}

func mustEmit[T any](t *testing.T, op T, emit func(T) (string, error)) string {
	t.Helper()
	got, err := emit(op)
	if err != nil {
		t.Fatal(err)
	}
	return got
}
