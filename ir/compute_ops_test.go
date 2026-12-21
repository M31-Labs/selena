package ir

import "testing"

func TestAtomicOpValidate(t *testing.T) {
	valid := []AtomicOp{
		{Op: "add", Target: Ref{Name: "counter"}, Value: UintLit{Value: 1}},
		{Op: "max", Target: Ref{Name: "counter"}, Value: UintLit{Value: 1}},
		{Op: "min", Target: Ref{Name: "counter"}, Value: UintLit{Value: 1}},
		{Op: "cas", Target: Ref{Name: "counter"}, Compare: UintLit{Value: 0}, Value: UintLit{Value: 1}},
	}
	for _, op := range valid {
		if err := op.Validate(); err != nil {
			t.Errorf("AtomicOp(%q).Validate(): %v", op.Op, err)
		}
	}

	invalid := []struct {
		name string
		op   AtomicOp
	}{
		{"missing target", AtomicOp{Op: "add", Value: UintLit{Value: 1}}},
		{"missing value", AtomicOp{Op: "add", Target: Ref{Name: "counter"}}},
		{"unknown operation", AtomicOp{Op: "swap", Target: Ref{Name: "counter"}, Value: UintLit{Value: 1}}},
		{"cas missing compare", AtomicOp{Op: "cas", Target: Ref{Name: "counter"}, Value: UintLit{Value: 1}}},
		{"compare on non-cas", AtomicOp{Op: "add", Target: Ref{Name: "counter"}, Value: UintLit{Value: 1}, Compare: UintLit{Value: 0}}},
	}
	for _, tt := range invalid {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.op.Validate(); err == nil {
				t.Fatal("Validate() unexpectedly succeeded")
			}
		})
	}
}

func TestSubgroupOpsValidate(t *testing.T) {
	if err := (SubgroupBallot{Predicate: Ref{Name: "active"}}).Validate(); err != nil {
		t.Fatalf("valid SubgroupBallot: %v", err)
	}
	if err := (SubgroupBallot{}).Validate(); err == nil {
		t.Fatal("SubgroupBallot without predicate unexpectedly validated")
	}
	if err := (SubgroupExclusiveAdd{Value: UintLit{Value: 1}}).Validate(); err != nil {
		t.Fatalf("valid SubgroupExclusiveAdd: %v", err)
	}
	if err := (SubgroupExclusiveAdd{}).Validate(); err == nil {
		t.Fatal("SubgroupExclusiveAdd without value unexpectedly validated")
	}
}

func TestWorkgroupBarrierValidate(t *testing.T) {
	for _, scope := range []string{"workgroup", "storage"} {
		if err := (WorkgroupBarrier{Scope: scope}).Validate(); err != nil {
			t.Errorf("WorkgroupBarrier(%q).Validate(): %v", scope, err)
		}
	}
	if err := (WorkgroupBarrier{Scope: "device"}).Validate(); err == nil {
		t.Fatal("unsupported barrier scope unexpectedly validated")
	}
}
