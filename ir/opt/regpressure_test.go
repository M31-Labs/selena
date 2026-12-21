package opt

import (
	"fmt"
	"math"
	"reflect"
	"sync"
	"testing"

	"m31labs.dev/selena/ir"
)

func TestOptimizeRegPressureStrengthReduction(t *testing.T) {
	effectful := ir.Call{Func: "userFunction", Args: []ir.Expr{ir.Ref{Name: "x"}}}
	stage := ir.Stage{
		Body: []ir.Stmt{
			{Target: "square", Type: ir.Float, Value: ir.Call{Func: "pow", Args: []ir.Expr{ir.Ref{Name: "x"}, ir.Lit{Value: 2}}}},
			{Target: "root", Type: ir.Float, Value: ir.Call{Func: "pow", Args: []ir.Expr{ir.Ref{Name: "x"}, ir.Lit{Value: 0.5}}}},
			{Target: "same", Type: ir.Float, Value: ir.Call{Func: "pow", Args: []ir.Expr{ir.Ref{Name: "x"}, ir.Lit{Value: 1}}}},
			{Target: "half", Type: ir.Float, Value: ir.Binary{Op: "/", L: ir.Ref{Name: "x"}, R: ir.Lit{Value: 2}}},
			{Target: "quarter", Type: ir.Float, Value: ir.Binary{Op: "/", L: ir.Ref{Name: "x"}, R: ir.Lit{Value: 4}}},
			{Target: "nonPower", Type: ir.Float, Value: ir.Binary{Op: "/", L: ir.Ref{Name: "x"}, R: ir.Lit{Value: 3}}},
			{Target: "sum", Type: ir.Float, Value: ir.Binary{Op: "+", L: ir.Lit{Value: 0}, R: ir.Ref{Name: "z"}}},
			{Target: "difference", Type: ir.Float, Value: ir.Binary{Op: "-", L: ir.Ref{Name: "w"}, R: ir.Lit{Value: 0}}},
			{Target: "unitMultiply", Type: ir.Float, Value: ir.Binary{Op: "*", L: ir.Ref{Name: "u"}, R: ir.Lit{Value: 1}}},
			{Target: "unitDivide", Type: ir.Float, Value: ir.Binary{Op: "/", L: ir.Ref{Name: "v"}, R: ir.Lit{Value: 1}}},
			{Target: "clamped", Type: ir.Float, Value: ir.Call{Func: "clamp", Args: []ir.Expr{ir.Ref{Name: "x"}, ir.Lit{Value: 0}, ir.Lit{Value: 1}}}},
			{Target: "effectful", Type: ir.Float, Value: ir.Binary{Op: "/", L: effectful, R: ir.Lit{Value: 2}}},
			{Target: "effectfulPow", Type: ir.Float, Value: ir.Call{Func: "pow", Args: []ir.Expr{effectful, ir.Lit{Value: 2}}}},
			{Target: "badReciprocal", Type: ir.Float, Value: ir.Binary{Op: "/", L: ir.Ref{Name: "x"}, R: ir.Lit{Value: math.SmallestNonzeroFloat64}}},
			{Target: "infiniteDivisor", Type: ir.Float, Value: ir.Binary{Op: "/", L: ir.Ref{Name: "x"}, R: ir.Lit{Value: math.Inf(1)}}},
			{Target: "nanDivisor", Type: ir.Float, Value: ir.Binary{Op: "/", L: ir.Ref{Name: "x"}, R: ir.Lit{Value: math.NaN()}}},
			{Target: "nanExponent", Type: ir.Float, Value: ir.Call{Func: "pow", Args: []ir.Expr{ir.Ref{Name: "x"}, ir.Lit{Value: math.NaN()}}}},
		},
		Output: ir.Construct{Type: ir.Vec4, Args: []ir.Expr{
			ir.Ref{Name: "square"}, ir.Ref{Name: "root"}, ir.Ref{Name: "same"}, ir.Ref{Name: "half"},
		}},
	}
	got, stats := OptimizeRegPressure(stage, nil)
	if stats.StrengthReduced < 7 {
		t.Fatalf("strength reductions = %d, want at least 7", stats.StrengthReduced)
	}
	want := map[string]ir.Expr{
		"square":          ir.Binary{Op: "*", L: ir.Ref{Name: "x"}, R: ir.Ref{Name: "x"}},
		"root":            ir.Call{Func: "sqrt", Args: []ir.Expr{ir.Ref{Name: "x"}}},
		"same":            ir.Ref{Name: "x"},
		"half":            ir.Binary{Op: "*", L: ir.Ref{Name: "x"}, R: ir.Lit{Value: 0.5}},
		"quarter":         ir.Binary{Op: "*", L: ir.Ref{Name: "x"}, R: ir.Lit{Value: 0.25}},
		"nonPower":        ir.Binary{Op: "/", L: ir.Ref{Name: "x"}, R: ir.Lit{Value: 3}},
		"sum":             ir.Ref{Name: "z"},
		"difference":      ir.Ref{Name: "w"},
		"unitMultiply":    ir.Ref{Name: "u"},
		"unitDivide":      ir.Ref{Name: "v"},
		"clamped":         ir.Call{Func: "clamp", Args: []ir.Expr{ir.Ref{Name: "x"}, ir.Lit{Value: 0}, ir.Lit{Value: 1}}},
		"effectful":       ir.Binary{Op: "/", L: effectful, R: ir.Lit{Value: 2}},
		"effectfulPow":    ir.Call{Func: "pow", Args: []ir.Expr{effectful, ir.Lit{Value: 2}}},
		"badReciprocal":   ir.Binary{Op: "/", L: ir.Ref{Name: "x"}, R: ir.Lit{Value: math.SmallestNonzeroFloat64}},
		"infiniteDivisor": ir.Binary{Op: "/", L: ir.Ref{Name: "x"}, R: ir.Lit{Value: math.Inf(1)}},
	}
	for _, stmt := range got.Body {
		if stmt.Target == "nanDivisor" {
			binary, ok := stmt.Value.(ir.Binary)
			if !ok || binary.Op != "/" {
				t.Errorf("NaN divisor expression changed: %#v", stmt.Value)
			} else if divisor, ok := binary.R.(ir.Lit); !ok || !math.IsNaN(divisor.Value) {
				t.Errorf("NaN divisor was not preserved: %#v", binary.R)
			}
			continue
		}
		if stmt.Target == "nanExponent" {
			call, ok := stmt.Value.(ir.Call)
			if !ok || call.Func != "pow" || len(call.Args) != 2 {
				t.Errorf("NaN exponent expression changed: %#v", stmt.Value)
			} else if exponent, ok := call.Args[1].(ir.Lit); !ok || !math.IsNaN(exponent.Value) {
				t.Errorf("NaN exponent was not preserved: %#v", call.Args[1])
			}
			continue
		}
		if expected, ok := want[stmt.Target]; ok && !sameExpr(stmt.Value, expected) {
			t.Errorf("%s = %#v, want %#v", stmt.Target, stmt.Value, expected)
		}
	}
}

func TestOptimizeRegPressureRematerializesHighPressureTemps(t *testing.T) {
	const count = 24
	stage := ir.Stage{Body: make([]ir.Stmt, 0, count)}
	args := make([]ir.Expr, 0, count)
	for i := 0; i < count; i++ {
		name := fmt.Sprintf("temp%d", i)
		stage.Body = append(stage.Body, ir.Stmt{
			Target: name,
			Type:   ir.Float,
			Value:  ir.Unary{Op: "-", E: ir.Lit{Value: float64(i)}},
		})
		args = append(args, ir.Ref{Name: name})
	}
	stage.Output = ir.Construct{Type: ir.Vec4, Args: args}
	before := AnalyzePeakLive(stage)
	got, stats := OptimizeRegPressure(stage, nil)
	after := AnalyzePeakLive(got)
	if before < count {
		t.Fatalf("synthetic peak = %d, want at least %d", before, count)
	}
	if stats.Rematerialized == 0 || after >= before {
		t.Fatalf("rematerialization stats=%+v, peak changed %d -> %d", stats, before, after)
	}
}

func TestOptimizeRegPressureBranchInvariantCSEPreservesEffects(t *testing.T) {
	pure := ir.Binary{Op: "*", L: ir.Ref{Name: "x"}, R: ir.Ref{Name: "y"}}
	effect := ir.Call{Func: "userFunction", Args: []ir.Expr{ir.Ref{Name: "x"}}}
	stage := ir.Stage{Body: []ir.Stmt{{CF: ir.IfCF{
		Cond: ir.Ref{Name: "condition"},
		Then: []ir.Stmt{
			{Target: "thenValue", Type: ir.Float, Value: pure},
			{Target: "thenEffect", Type: ir.Float, Value: effect},
		},
		Else: []ir.Stmt{
			{Target: "elseValue", Type: ir.Float, Value: pure},
			{Target: "elseEffect", Type: ir.Float, Value: effect},
		},
	}}}}
	got, stats := OptimizeRegPressure(stage, nil)
	if stats.BranchInvariantCSE != 1 {
		t.Fatalf("BranchInvariantCSE = %d, want 1", stats.BranchInvariantCSE)
	}
	if len(got.Body) != 2 {
		t.Fatalf("top-level statements = %d, want hoisted let and if", len(got.Body))
	}
	shared, ok := got.Body[0].Value.(ir.Binary)
	if !ok || !sameExpr(shared, pure) {
		t.Fatalf("hoisted expression = %#v, want %#v", got.Body[0].Value, pure)
	}
	branch := got.Body[1].CF.(ir.IfCF)
	if _, ok := branch.Then[0].Value.(ir.Ref); !ok {
		t.Fatalf("then value not redirected to common let: %#v", branch.Then[0].Value)
	}
	if _, ok := branch.Else[0].Value.(ir.Ref); !ok {
		t.Fatalf("else value not redirected to common let: %#v", branch.Else[0].Value)
	}
	if !sameExpr(branch.Then[1].Value, effect) || !sameExpr(branch.Else[1].Value, effect) {
		t.Fatalf("observable calls were changed: then=%#v else=%#v", branch.Then[1].Value, branch.Else[1].Value)
	}
}

func TestOptimizeRegPressureIdempotent(t *testing.T) {
	stage := ir.Stage{
		Body: []ir.Stmt{
			{Target: "a", Type: ir.Float, Value: ir.Call{Func: "pow", Args: []ir.Expr{ir.Ref{Name: "x"}, ir.Lit{Value: 2}}}},
			{Target: "b", Type: ir.Float, Value: ir.Call{Func: "pow", Args: []ir.Expr{ir.Ref{Name: "x"}, ir.Lit{Value: 2}}}},
			{CF: ir.IfCF{
				Cond: ir.Ref{Name: "condition"},
				Then: []ir.Stmt{{Target: "left", Type: ir.Float, Value: ir.Binary{Op: "+", L: ir.Ref{Name: "x"}, R: ir.Lit{Value: 0}}}},
				Else: []ir.Stmt{{Target: "right", Type: ir.Float, Value: ir.Binary{Op: "+", L: ir.Ref{Name: "x"}, R: ir.Lit{Value: 0}}}},
			}},
		},
		Output: ir.Binary{Op: "+", L: ir.Ref{Name: "a"}, R: ir.Ref{Name: "b"}},
	}
	first, _ := OptimizeRegPressure(stage, nil)
	second, stats := OptimizeRegPressure(first, nil)
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("pass is not idempotent:\nfirst:  %#v\nsecond: %#v", first, second)
	}
	if stats.StrengthReduced != 0 || stats.Rematerialized != 0 || stats.BranchInvariantCSE != 0 {
		t.Fatalf("second pass still changed stage: %+v", stats)
	}
}

func TestOptimizeRegPressureConcurrent(t *testing.T) {
	stage := ir.Stage{
		Body:   []ir.Stmt{{Target: "a", Type: ir.Float, Value: ir.Call{Func: "pow", Args: []ir.Expr{ir.Ref{Name: "x"}, ir.Lit{Value: 2}}}}},
		Output: ir.Ref{Name: "a"},
	}
	want, _ := OptimizeRegPressure(stage, nil)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := 0; n < 100; n++ {
				got, _ := OptimizeRegPressure(stage, nil)
				if !reflect.DeepEqual(got, want) {
					t.Errorf("concurrent optimizer result differs")
					return
				}
			}
		}()
	}
	wg.Wait()
}

func BenchmarkOptimizeRegPressure(b *testing.B) {
	stage := ir.Stage{}
	args := make([]ir.Expr, 0, 32)
	for i := 0; i < 32; i++ {
		name := fmt.Sprintf("temp%d", i)
		stage.Body = append(stage.Body, ir.Stmt{Target: name, Type: ir.Float, Value: ir.Unary{Op: "-", E: ir.Lit{Value: float64(i)}}})
		args = append(args, ir.Ref{Name: name})
	}
	stage.Output = ir.Construct{Type: ir.Vec4, Args: args}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		OptimizeRegPressure(stage, nil)
	}
}
