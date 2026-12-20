package opt_test

import (
	"math"
	"testing"

	"m31labs.dev/selena/ir"
	"m31labs.dev/selena/ir/opt"
)

func sampleExpr() ir.Expr {
	return ir.Sample{Texture: "albedo", UV: ir.Ref{Name: "uv"}}
}

func TestUniformityTracksBranchesAndDerivativeQueries(t *testing.T) {
	t.Run("uniform branch permits implicit sample", func(t *testing.T) {
		m := ir.Module{
			Uniforms: []ir.Binding{{Name: "enabled", Type: ir.Bool}},
			Fragment: ir.Stage{Body: []ir.Stmt{{CF: ir.IfCF{
				Cond: ir.Ref{Name: "enabled"},
				Then: []ir.Stmt{{Target: "color", Type: ir.Vec4, Value: sampleExpr()}},
			}}}},
		}
		if got := opt.CheckNonUniformImplicitSampling(m); len(got) != 0 {
			t.Fatalf("uniform branch diagnostics = %+v", got)
		}
	})

	t.Run("divergent branch catches sampling and derivatives", func(t *testing.T) {
		m := ir.Module{Fragment: ir.Stage{Body: []ir.Stmt{{CF: ir.IfCF{
			Cond: ir.Ref{Name: "varyingCondition"},
			Then: []ir.Stmt{
				{Target: "color", Type: ir.Vec4, Value: sampleExpr()},
				{Target: "slope", Type: ir.Float, Value: ir.Call{Func: "dpdx", Args: []ir.Expr{ir.Ref{Name: "uv"}}}},
				{Target: "width", Type: ir.Float, Value: ir.Call{Func: "fwidth", Args: []ir.Expr{ir.Ref{Name: "uv"}}}},
			},
		}}}}}
		got := opt.CheckNonUniformImplicitSampling(m)
		if len(got) != 3 {
			t.Fatalf("diagnostics = %+v, want one per affected statement", got)
		}
		for _, d := range got {
			if d.Code != "SELW001" || d.Stage != "fragment" {
				t.Errorf("diagnostic = %+v", d)
			}
		}
	})

	t.Run("branch join propagates differing values", func(t *testing.T) {
		m := ir.Module{Fragment: ir.Stage{Body: []ir.Stmt{
			{Target: "gate", Type: ir.Bool, Mutable: true, Value: ir.Lit{Value: 0}},
			{CF: ir.IfCF{
				Cond: ir.Ref{Name: "varying"},
				Then: []ir.Stmt{{CF: ir.AssignCF{Target: "gate", Value: ir.Lit{Value: 1}}}},
				Else: []ir.Stmt{{CF: ir.AssignCF{Target: "gate", Value: ir.Lit{Value: 0}}}},
			}},
			{CF: ir.IfCF{
				Cond: ir.Ref{Name: "gate"},
				Then: []ir.Stmt{{Target: "slope", Type: ir.Float, Value: ir.Call{Func: "dFdy", Args: []ir.Expr{ir.Ref{Name: "uv"}}}}},
			}},
		}}}
		if got := opt.CheckNonUniformImplicitSampling(m); len(got) != 1 {
			t.Fatalf("branch-join diagnostics = %+v, want derivative warning", got)
		}
	})

	t.Run("identical branch assignments remain uniform", func(t *testing.T) {
		m := ir.Module{
			Uniforms: []ir.Binding{{Name: "global", Type: ir.Float}},
			Fragment: ir.Stage{Body: []ir.Stmt{
				{Target: "gate", Type: ir.Float, Mutable: true, Value: ir.Ref{Name: "global"}},
				{CF: ir.IfCF{
					Cond: ir.Ref{Name: "varying"},
					Then: []ir.Stmt{{CF: ir.AssignCF{Target: "gate", Value: ir.Ref{Name: "global"}}}},
					Else: []ir.Stmt{{CF: ir.AssignCF{Target: "gate", Value: ir.Ref{Name: "global"}}}},
				}},
				{CF: ir.IfCF{
					Cond: ir.Ref{Name: "gate"},
					Then: []ir.Stmt{{Target: "slope", Type: ir.Float, Value: ir.Call{Func: "dpdy", Args: []ir.Expr{ir.Ref{Name: "uv"}}}}},
				}},
			}},
		}
		if got := opt.CheckNonUniformImplicitSampling(m); len(got) != 0 {
			t.Fatalf("identical branch assignments diagnostics = %+v", got)
		}
	})
}

func TestUniformityTracksLoopControl(t *testing.T) {
	loop := func(cond ir.Expr, body []ir.Stmt) ir.ForCF {
		return ir.ForCF{
			InitTarget: "i", InitType: ir.Int, InitValue: ir.IntLit{Value: 0},
			Cond: cond, PostTarget: "i",
			PostValue: ir.Binary{Op: "+", L: ir.Ref{Name: "i"}, R: ir.IntLit{Value: 1}},
			Body:      body,
		}
	}
	t.Run("uniform loop", func(t *testing.T) {
		m := ir.Module{
			Uniforms: []ir.Binding{{Name: "keepGoing", Type: ir.Bool}},
			Fragment: ir.Stage{Body: []ir.Stmt{{CF: loop(ir.Ref{Name: "keepGoing"}, []ir.Stmt{{Target: "x", Type: ir.Vec4, Value: sampleExpr()}})}}},
		}
		if got := opt.CheckNonUniformImplicitSampling(m); len(got) != 0 {
			t.Fatalf("uniform-loop diagnostics = %+v", got)
		}
	})
	t.Run("divergent loop condition", func(t *testing.T) {
		m := ir.Module{Fragment: ir.Stage{Body: []ir.Stmt{{CF: loop(ir.Ref{Name: "keepGoing"}, []ir.Stmt{{Target: "x", Type: ir.Vec4, Value: sampleExpr()}})}}}}
		if got := opt.CheckNonUniformImplicitSampling(m); len(got) != 1 {
			t.Fatalf("divergent-loop diagnostics = %+v", got)
		}
	})
	t.Run("body can make subsequent iterations divergent", func(t *testing.T) {
		body := []ir.Stmt{
			{Target: "slope", Type: ir.Float, Value: ir.Call{Func: "dpdx", Args: []ir.Expr{ir.Ref{Name: "uv"}}}},
			{CF: ir.AssignCF{Target: "i", Value: ir.Ref{Name: "varyingStep"}}},
		}
		cf := loop(ir.Binary{Op: "<", L: ir.Ref{Name: "i"}, R: ir.IntLit{Value: 3}}, body)
		m := ir.Module{Fragment: ir.Stage{Body: []ir.Stmt{{CF: cf}}}}
		if got := opt.CheckNonUniformImplicitSampling(m); len(got) != 1 {
			t.Fatalf("loop-carried divergence diagnostics = %+v", got)
		}
	})
}

func TestMatrixProductsFoldOnlyKnownFinitePureValues(t *testing.T) {
	optimize := func(expr ir.Expr) ir.Expr {
		return opt.Optimize(ir.Module{Fragment: ir.Stage{Output: expr}}).Fragment.Output
	}
	lit := func(value float64) ir.Expr { return ir.Lit{Value: value} }
	matIdentity := ir.Construct{Type: ir.Mat3, Args: []ir.Expr{lit(1)}}

	t.Run("identity matrix vector", func(t *testing.T) {
		got := optimize(ir.Binary{Op: "*", L: matIdentity, R: ir.Construct{Type: ir.Vec3, Args: []ir.Expr{lit(2), lit(3), lit(4)}}})
		want := ir.Construct{Type: ir.Vec3, Args: []ir.Expr{lit(2), lit(3), lit(4)}}
		if !sameExprForTest(got, want) {
			t.Fatalf("identity product = %#v, want %#v", got, want)
		}
	})

	t.Run("zero matrix vector", func(t *testing.T) {
		got := optimize(ir.Binary{Op: "*", L: ir.Construct{Type: ir.Mat3, Args: []ir.Expr{lit(0)}}, R: ir.Construct{Type: ir.Vec3, Args: []ir.Expr{lit(2), lit(3), lit(4)}}})
		out, ok := got.(ir.Construct)
		if !ok || out.Type != ir.Vec3 || len(out.Args) != 3 {
			t.Fatalf("zero product = %#v", got)
		}
		for _, arg := range out.Args {
			value, ok := arg.(ir.Lit)
			if !ok || value.Value != 0 || math.Signbit(value.Value) {
				t.Fatalf("zero product lane = %#v, want +0", arg)
			}
		}
	})

	t.Run("matrix matrix identity", func(t *testing.T) {
		rhs := ir.Construct{Type: ir.Mat3, Args: []ir.Expr{lit(1), lit(2), lit(3), lit(4), lit(5), lit(6), lit(7), lit(8), lit(9)}}
		got := optimize(ir.Binary{Op: "*", L: matIdentity, R: rhs})
		if !sameExprForTest(got, rhs) {
			t.Fatalf("identity matrix product = %#v, want %#v", got, rhs)
		}
	})

	t.Run("signed zero is evaluated rather than erased", func(t *testing.T) {
		negativeZero := math.Copysign(0, -1)
		got := optimize(ir.Binary{Op: "*", L: matIdentity, R: ir.Construct{Type: ir.Vec3, Args: []ir.Expr{lit(negativeZero), lit(2), lit(3)}}})
		out, ok := got.(ir.Construct)
		if !ok {
			t.Fatalf("signed-zero product = %#v, want folded constant", got)
		}
		first, ok := out.Args[0].(ir.Lit)
		if !ok || math.Signbit(first.Value) {
			t.Fatalf("signed-zero lane = %#v, want the +0 result of the full dot product", out.Args[0])
		}
	})

	t.Run("NaN operand stays an operation", func(t *testing.T) {
		got := optimize(ir.Binary{Op: "*", L: matIdentity, R: ir.Construct{Type: ir.Vec3, Args: []ir.Expr{lit(math.NaN()), lit(2), lit(3)}}})
		if _, ok := got.(ir.Binary); !ok {
			t.Fatalf("NaN matrix product was rewritten: %#v", got)
		}
	})

	t.Run("unknown values stay an operation", func(t *testing.T) {
		got := optimize(ir.Binary{Op: "*", L: matIdentity, R: ir.Ref{Name: "vector"}})
		if _, ok := got.(ir.Binary); !ok {
			t.Fatalf("unknown vector product was rewritten: %#v", got)
		}
	})

	t.Run("effectful values stay an operation", func(t *testing.T) {
		call := ir.Call{Func: "userFunction"}
		got := optimize(ir.Binary{Op: "*", L: matIdentity, R: ir.Construct{Type: ir.Vec3, Args: []ir.Expr{call, lit(2), lit(3)}}})
		if _, ok := got.(ir.Binary); !ok {
			t.Fatalf("effectful vector product was rewritten: %#v", got)
		}
	})
}

func sameExprForTest(a, b ir.Expr) bool {
	// These test cases compare simple constant constructors with exact float bits,
	// including the signed-zero distinction.
	x, ok := a.(ir.Construct)
	if !ok {
		return false
	}
	y, ok := b.(ir.Construct)
	if !ok || x.Type != y.Type || len(x.Args) != len(y.Args) {
		return false
	}
	for i := range x.Args {
		xl, xok := x.Args[i].(ir.Lit)
		yl, yok := y.Args[i].(ir.Lit)
		if !xok || !yok || math.Float64bits(xl.Value) != math.Float64bits(yl.Value) {
			return false
		}
	}
	return true
}
