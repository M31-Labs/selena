package wgsl

import (
	"strings"
	"testing"

	"m31labs.dev/selena/ir"
	"m31labs.dev/selena/wgslcheck"
)

func TestEmitComputeOpsWGSL(t *testing.T) {
	counter := ir.Ref{Name: "counter"}
	ops := []struct {
		got  string
		want string
	}{
		{mustEmit(t, ir.AtomicOp{Op: "add", Target: counter, Value: ir.UintLit{Value: 1}}, EmitAtomicOp), "atomicAdd(&counter, 1u)"},
		{mustEmit(t, ir.AtomicOp{Op: "max", Target: counter, Value: ir.UintLit{Value: 2}}, EmitAtomicOp), "atomicMax(&counter, 2u)"},
		{mustEmit(t, ir.AtomicOp{Op: "min", Target: counter, Value: ir.UintLit{Value: 3}}, EmitAtomicOp), "atomicMin(&counter, 3u)"},
		{mustEmit(t, ir.AtomicOp{Op: "cas", Target: counter, Compare: ir.UintLit{Value: 0}, Value: ir.UintLit{Value: 4}}, EmitAtomicOp), "atomicCompareExchangeWeak(&counter, 0u, 4u)"},
		{mustEmit(t, ir.SubgroupBallot{Predicate: ir.Ref{Name: "active"}}, EmitSubgroupBallot), "subgroupBallot(active)"},
		{mustEmit(t, ir.SubgroupExclusiveAdd{Value: ir.UintLit{Value: 1}}, EmitSubgroupExclusiveAdd), "subgroupExclusiveAdd(1u)"},
		{mustEmit(t, ir.WorkgroupBarrier{Scope: "workgroup"}, EmitWorkgroupBarrier), "workgroupBarrier()"},
		{mustEmit(t, ir.WorkgroupBarrier{Scope: "storage"}, EmitWorkgroupBarrier), "storageBarrier()"},
	}
	var body strings.Builder
	for _, op := range ops {
		if op.got != op.want {
			t.Errorf("emitted %q, want %q", op.got, op.want)
		}
		body.WriteString(op.got)
		body.WriteString(";\n")
	}
	source := "enable subgroups;\n" +
		"var<storage, read_write> counter: atomic<u32>;\n" +
		"@compute @workgroup_size(1) fn main() {\n" + body.String() + "}\n"
	if result := wgslcheck.Validate(source); !result.OK() {
		t.Fatalf("wgslcheck rejected emitted WGSL snippets: %v\n%s", result.Err(), source)
	}
}

func TestEmitComputeOpsRejectInvalidIR(t *testing.T) {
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
