package ir

import (
	"testing"
)

func TestHalfTypeConstantsAndIsHalf(t *testing.T) {
	tests := []struct {
		typ  Type
		name string
	}{
		{Half, "half"},
		{Half2, "half2"},
		{Half3, "half3"},
		{Half4, "half4"},
	}
	for _, tt := range tests {
		if string(tt.typ) != tt.name {
			t.Errorf("%s constant = %q, want %q", tt.name, tt.typ, tt.name)
		}
		if !tt.typ.IsHalf() {
			t.Errorf("%s.IsHalf() = false, want true", tt.name)
		}
	}
	for _, typ := range []Type{Bool, Float, Int, Uint, Vec2, Vec3, Vec4, Mat3, Mat4} {
		if typ.IsHalf() {
			t.Errorf("%s.IsHalf() = true, want false", typ)
		}
	}
}

type capabilityOpsTestDialect struct {
	testDialect
}

func (capabilityOpsTestDialect) SampleArray(array, index, uv, lod string) string {
	if lod == "" {
		return "sampleArray(" + array + "[" + index + "], " + uv + ")"
	}
	return "sampleArrayLevel(" + array + "[" + index + "], " + uv + ", " + lod + ")"
}

func (capabilityOpsTestDialect) SubgroupOp(op, value, lane string) string {
	if lane == "" {
		return op + "(" + value + ")"
	}
	return op + "(" + value + ", " + lane + ")"
}

func TestPrintSampleArrayWithAndWithoutLOD(t *testing.T) {
	d := capabilityOpsTestDialect{}
	base := SampleArray{Array: "images", Index: UintLit{Value: 3}, UV: Ref{Name: "uv"}}
	if got, want := Print(base, d), "sampleArray(images[3], uv)"; got != want {
		t.Fatalf("SampleArray without LOD = %q, want %q", got, want)
	}
	base.LOD = Lit{Value: 0.5}
	if got, want := Print(base, d), "sampleArrayLevel(images[3], uv, 0.5)"; got != want {
		t.Fatalf("SampleArray with LOD = %q, want %q", got, want)
	}
}

func TestPrintSubgroupOps(t *testing.T) {
	d := capabilityOpsTestDialect{}
	tests := []struct {
		op   string
		lane Expr
		want string
	}{
		{op: "add", want: "add(value)"},
		{op: "min", want: "min(value)"},
		{op: "max", want: "max(value)"},
		{op: "broadcast", lane: UintLit{Value: 2}, want: "broadcast(value, 2)"},
		{op: "shuffle", lane: UintLit{Value: 2}, want: "shuffle(value, 2)"},
	}
	for _, tt := range tests {
		t.Run(tt.op, func(t *testing.T) {
			got := Print(SubgroupOp{Op: tt.op, Value: Ref{Name: "value"}, Lane: tt.lane}, d)
			if got != tt.want {
				t.Fatalf("SubgroupOp(%s) = %q, want %q", tt.op, got, tt.want)
			}
		})
	}
}
