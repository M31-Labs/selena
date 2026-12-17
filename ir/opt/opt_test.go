package opt_test

import (
	"reflect"
	"strings"
	"testing"

	"m31labs.dev/selena"
	"m31labs.dev/selena/ir"
	"m31labs.dev/selena/ir/opt"
)

func TestOptimizeEliminatesCSEAndDeadLocalsPreservingEffectsAndDisplace(t *testing.T) {
	a := ir.Binary{Op: "*", L: ir.Ref{Name: "x"}, R: ir.Ref{Name: "x"}}
	m := ir.Module{
		FragmentOutputs:       []ir.FragmentOutput{{Name: "out", Type: ir.Vec4, Location: 0}},
		SurfaceHasDisplace:    true,
		SurfaceDisplaceNormal: true,
		SurfaceDisplacePos:    ir.Ref{Name: "dispPos"},
		SurfaceDisplaceNorm:   ir.Ref{Name: "dispNorm"},
		Vertex: ir.Stage{
			Body: []ir.Stmt{
				{Target: "deadV", Type: ir.Float, Value: ir.Lit{Value: 1}},
				{Target: "dispPos", Type: ir.Vec3, Value: ir.Construct{Type: ir.Vec3, Args: []ir.Expr{ir.Lit{Value: 1}, ir.Lit{Value: 2}, ir.Lit{Value: 3}}}},
				{Target: "dispNorm", Type: ir.Vec3, Value: ir.Construct{Type: ir.Vec3, Args: []ir.Expr{ir.Lit{Value: 0}, ir.Lit{Value: 1}, ir.Lit{Value: 0}}}},
			},
		},
		Fragment: ir.Stage{
			Body: []ir.Stmt{
				{Target: "unused", Type: ir.Float, Value: ir.Lit{Value: 42}},
				{Target: "t1", Type: ir.Float, Value: a},
				{Target: "t2", Type: ir.Float, Value: a},
				// Implicit-derivative sample: no result is used, but it must
				// survive because its evaluation order and LOD are observable.
				{Target: "texImp", Type: ir.Vec4, Value: ir.Sample{Texture: "albedo", UV: ir.Ref{Name: "uv"}}},
				// Explicit-gradient sample: a dead read-only resource read, so it is dropped.
				{Target: "tex", Type: ir.Vec4, Value: ir.SampleGrad{Texture: "albedo", UV: ir.Ref{Name: "uv"}, DX: ir.Ref{Name: "dx"}, DY: ir.Ref{Name: "dy"}}},
			},
			Output: ir.Binary{Op: "+", L: ir.Ref{Name: "t1"}, R: ir.Ref{Name: "t2"}},
		},
	}
	got := opt.Optimize(m)
	if len(got.Vertex.Body) != 2 {
		t.Fatalf("vertex stmts = %d, want 2 (deadV dropped, dispPos/dispNorm kept)", len(got.Vertex.Body))
	}
	if len(got.Fragment.Body) != 2 {
		t.Fatalf("fragment stmts = %d, want 2 (t1 and the implicit-derivative Sample kept; unused, CSE dup t2 and dead SampleGrad dropped)", len(got.Fragment.Body))
	}
	if got.Fragment.Body[0].Target != "t1" {
		t.Fatalf("fragment stmt 0 = %q, want t1", got.Fragment.Body[0].Target)
	}
	if got.Fragment.Body[1].Target != "texImp" {
		t.Fatalf("fragment stmt 1 = %q, want the preserved implicit-derivative sample texSample", got.Fragment.Body[1].Target)
	}
	src := []byte(`material OptProbe {
param a : float = 1.5
surface(geo) -> color {
	let s1 = a * a + 1.0
	let s2 = a * a + 1.0
	let dead = sin(a) * cos(a)
	return rgb(s1 + s2, 0.0, 0.0)
}}`)
	res, err := selena.Compile(src, selena.CompileOptions{Optimize: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Artifacts) != 4 {
		t.Fatalf("artifacts = %d, want 4", len(res.Artifacts))
	}
}

// Two identical explicit-gradient samples are a read-only resource read, so the
// second one is commoned out into a reference to the first.
func TestOptimizeCSEsIdenticalSampleGrad(t *testing.T) {
	sg := ir.SampleGrad{Texture: "albedo", UV: ir.Ref{Name: "uv"}, DX: ir.Ref{Name: "dx"}, DY: ir.Ref{Name: "dy"}}
	m := ir.Module{
		FragmentOutputs: []ir.FragmentOutput{{Name: "out", Type: ir.Vec4, Location: 0}},
		Fragment: ir.Stage{
			Body: []ir.Stmt{
				{Target: "g1", Type: ir.Vec4, Value: sg},
				{Target: "g2", Type: ir.Vec4, Value: sg},
			},
			Output: ir.Binary{Op: "+", L: ir.Ref{Name: "g1"}, R: ir.Ref{Name: "g2"}},
		},
	}
	got := opt.Optimize(m)
	if len(got.Fragment.Body) != 1 {
		t.Fatalf("fragment stmts = %d, want 1 (identical SampleGrad CSE'd into g1)", len(got.Fragment.Body))
	}
	if _, ok := got.Fragment.Body[0].Value.(ir.SampleGrad); !ok {
		t.Fatalf("kept statement value = %T, want ir.SampleGrad", got.Fragment.Body[0].Value)
	}
}

// A pure loop-invariant declaration is hoisted out of the loop body, while the
// loop-carried assignment that consumes it stays inside.
func TestOptimizeHoistsLoopInvariantsKeepingCarriedAssignments(t *testing.T) {
	loop := ir.ForCF{
		InitTarget: "i", InitType: ir.Int, InitValue: ir.IntLit{Value: 0},
		Cond:       ir.Binary{Op: "<", L: ir.Ref{Name: "i"}, R: ir.IntLit{Value: 4}},
		PostTarget: "i", PostValue: ir.Binary{Op: "+", L: ir.Ref{Name: "i"}, R: ir.IntLit{Value: 1}},
		Body: []ir.Stmt{
			{Target: "inv", Type: ir.Float, Value: ir.Binary{Op: "*", L: ir.Ref{Name: "u"}, R: ir.Lit{Value: 2}}},
			{CF: ir.AssignCF{Target: "sum", Value: ir.Binary{Op: "+", L: ir.Ref{Name: "sum"}, R: ir.Ref{Name: "inv"}}}},
		},
	}
	m := ir.Module{
		FragmentOutputs: []ir.FragmentOutput{{Name: "out", Type: ir.Vec4, Location: 0}},
		Fragment: ir.Stage{
			Body: []ir.Stmt{
				{Target: "sum", Type: ir.Float, Mutable: true, Value: ir.Lit{Value: 0}},
				{CF: loop},
			},
			Output: ir.Ref{Name: "sum"},
		},
	}
	got := opt.Optimize(m)

	loopIdx := -1
	var forCF ir.ForCF
	for i, s := range got.Fragment.Body {
		if cf, ok := s.CF.(ir.ForCF); ok {
			loopIdx = i
			forCF = cf
		}
	}
	if loopIdx < 0 {
		t.Fatalf("loop statement was dropped from %d fragment stmts", len(got.Fragment.Body))
	}
	if len(forCF.Body) != 1 {
		t.Fatalf("loop body stmts = %d, want 1 (only the loop-carried assignment)", len(forCF.Body))
	}
	if _, ok := forCF.Body[0].CF.(ir.AssignCF); !ok {
		t.Fatalf("loop body stmt 0 = %T, want ir.AssignCF", forCF.Body[0].CF)
	}
	// The invariant must never remain inside the loop; if it survived it sits
	// before the loop (simplifyExpr may have inlined it into its only use).
	for i, s := range got.Fragment.Body {
		if s.CF == nil && s.Target == "inv" && i > loopIdx {
			t.Fatalf("loop-invariant %q emitted at %d, after the loop at %d", s.Target, i, loopIdx)
		}
	}
	for _, s := range forCF.Body {
		if s.CF == nil && s.Target == "inv" {
			t.Fatalf("loop-invariant %q still inside the loop body", s.Target)
		}
	}
}

// Strength reductions rewrite pow / inverse sqrt, and a swizzle that only takes
// a constructed component drops the derivative calls feeding the unused lanes,
// so the module no longer reports screen-space derivatives at all.
func TestOptimizeStrengthReductionsAndDerivativeStripping(t *testing.T) {
	t.Run("powSquare", func(t *testing.T) {
		m := ir.Module{
			Fragment: ir.Stage{
				Body: []ir.Stmt{
					{Target: "p", Type: ir.Float, Value: ir.Call{Func: "pow", Args: []ir.Expr{ir.Ref{Name: "x"}, ir.Lit{Value: 2}}}},
				},
				Output: ir.Ref{Name: "p"},
			},
		}
		got := opt.Optimize(m)
		if ir.StageCalls(got.Fragment, map[string]bool{"pow": true}) {
			t.Fatalf("pow call survived: %#v", got.Fragment.Body)
		}
		if len(got.Fragment.Body) != 1 {
			t.Fatalf("fragment stmts = %d, want 1", len(got.Fragment.Body))
		}
		b, ok := got.Fragment.Body[0].Value.(ir.Binary)
		if !ok || b.Op != "*" {
			t.Fatalf("pow(x, 2.0) -> %#v, want x * x", got.Fragment.Body[0].Value)
		}
		if b.L != (ir.Ref{Name: "x"}) || b.R != (ir.Ref{Name: "x"}) {
			t.Fatalf("pow(x, 2.0) -> %#v, want x * x", b)
		}
	})

	t.Run("powFiveSingleEval", func(t *testing.T) {
		arg := ir.Binary{
			Op: "+",
			L:  ir.Call{Func: "sin", Args: []ir.Expr{ir.Ref{Name: "u"}}},
			R:  ir.Call{Func: "cos", Args: []ir.Expr{ir.Ref{Name: "u"}}},
		}
		m := ir.Module{
			Fragment: ir.Stage{
				Body: []ir.Stmt{
					{Target: "p", Type: ir.Float, Value: ir.Call{Func: "pow", Args: []ir.Expr{arg, ir.Lit{Value: 5}}}},
				},
				Output: ir.Ref{Name: "p"},
			},
		}
		got := opt.Optimize(m)
		if ir.StageCalls(got.Fragment, map[string]bool{"pow": true}) {
			t.Fatalf("pow call survived: %#v", got.Fragment.Body)
		}
		if n := stageCallCount(got.Fragment, "sin"); n != 1 {
			t.Fatalf("sin(u) evaluated %d times, want 1 (complex pow base must not be duplicated)", n)
		}
	})

	t.Run("inverseSqrt", func(t *testing.T) {
		m := ir.Module{
			Fragment: ir.Stage{
				Body: []ir.Stmt{
					{Target: "r", Type: ir.Float, Value: ir.Binary{
						Op: "/",
						L:  ir.Lit{Value: 1},
						R:  ir.Call{Func: "sqrt", Args: []ir.Expr{ir.Ref{Name: "x"}}},
					}},
				},
				Output: ir.Ref{Name: "r"},
			},
		}
		got := opt.Optimize(m)
		if ir.StageCalls(got.Fragment, map[string]bool{"sqrt": true}) {
			t.Fatalf("sqrt call survived: %#v", got.Fragment.Body)
		}
		call, ok := got.Fragment.Body[0].Value.(ir.Call)
		if !ok || !strings.EqualFold(call.Func, "inversesqrt") {
			t.Fatalf("1.0 / sqrt(x) -> %#v, want inverseSqrt(x)", got.Fragment.Body[0].Value)
		}
	})

	t.Run("derivativeStripping", func(t *testing.T) {
		m := ir.Module{
			Fragment: ir.Stage{
				Body: []ir.Stmt{
					{Target: "d", Type: ir.Float, Value: ir.Swizzle{
						E: ir.Construct{Type: ir.Vec3, Args: []ir.Expr{
							ir.Ref{Name: "val"},
							ir.Swizzle{E: ir.Call{Func: "dpdx", Args: []ir.Expr{ir.Ref{Name: "uv"}}}, Field: "x"},
							ir.Swizzle{E: ir.Call{Func: "dpdy", Args: []ir.Expr{ir.Ref{Name: "uv"}}}, Field: "y"},
						}},
						Field: "x",
					}},
				},
				Output: ir.Ref{Name: "d"},
			},
		}
		if !ir.UsesDerivatives(m) {
			t.Fatal("test fixture must use derivatives before optimization")
		}
		got := opt.Optimize(m)
		if ir.UsesDerivatives(got) {
			t.Fatalf("derivatives survived optimization: %#v", got.Fragment.Body)
		}
		if ir.StageCalls(got.Fragment, map[string]bool{"dpdx": true, "dpdy": true, "fwidth": true}) {
			t.Fatalf("derivative call survived optimization: %#v", got.Fragment.Body)
		}
	})
}

// Two identical explicit-gradient samples deduplicate to a single SampleGrad.
func TestOptimizeSampleGradCSE(t *testing.T) {
	sg := ir.SampleGrad{Texture: "albedo", UV: ir.Ref{Name: "uv"}, DX: ir.Ref{Name: "dx"}, DY: ir.Ref{Name: "dy"}}
	m := ir.Module{
		FragmentOutputs: []ir.FragmentOutput{{Name: "out", Type: ir.Vec4, Location: 0}},
		Fragment: ir.Stage{
			Body: []ir.Stmt{
				{Target: "g1", Type: ir.Vec4, Value: sg},
				{Target: "g2", Type: ir.Vec4, Value: sg},
			},
			Output: ir.Binary{Op: "+", L: ir.Ref{Name: "g1"}, R: ir.Ref{Name: "g2"}},
		},
	}
	got := opt.Optimize(m)
	if len(got.Fragment.Body) != 1 {
		t.Fatalf("fragment stmts = %d, want 1 (identical SampleGrad statements CSE'd)", len(got.Fragment.Body))
	}
	if _, ok := got.Fragment.Body[0].Value.(ir.SampleGrad); !ok {
		t.Fatalf("kept statement value = %T, want ir.SampleGrad", got.Fragment.Body[0].Value)
	}
}

// A pure loop-invariant let is hoisted before the loop, while the loop-carried
// mutable update consuming it stays inside the loop body.
func TestOptimizeLoopLICM(t *testing.T) {
	loop := ir.ForCF{
		InitTarget: "i", InitType: ir.Int, InitValue: ir.IntLit{Value: 0},
		Cond:       ir.Binary{Op: "<", L: ir.Ref{Name: "i"}, R: ir.IntLit{Value: 4}},
		PostTarget: "i", PostValue: ir.Binary{Op: "+", L: ir.Ref{Name: "i"}, R: ir.IntLit{Value: 1}},
		Body: []ir.Stmt{
			{Target: "k", Type: ir.Float, Value: ir.Call{Func: "cos", Args: []ir.Expr{ir.Ref{Name: "u"}}}},
			{CF: ir.AssignCF{Target: "acc", Value: ir.Binary{Op: "+", L: ir.Ref{Name: "acc"}, R: ir.Binary{Op: "*", L: ir.Ref{Name: "k"}, R: ir.Ref{Name: "k"}}}}},
		},
	}
	m := ir.Module{
		FragmentOutputs: []ir.FragmentOutput{{Name: "out", Type: ir.Vec4, Location: 0}},
		Fragment: ir.Stage{
			Body: []ir.Stmt{
				{Target: "acc", Type: ir.Float, Mutable: true, Value: ir.Lit{Value: 0}},
				{CF: loop},
			},
			Output: ir.Ref{Name: "acc"},
		},
	}
	got := opt.Optimize(m)

	loopIdx := -1
	var forCF ir.ForCF
	for i, s := range got.Fragment.Body {
		if cf, ok := s.CF.(ir.ForCF); ok {
			loopIdx = i
			forCF = cf
		}
	}
	if loopIdx < 0 {
		t.Fatalf("loop statement was dropped from %d fragment stmts", len(got.Fragment.Body))
	}
	hoisted := false
	for _, s := range got.Fragment.Body[:loopIdx] {
		if s.CF == nil && s.Target == "k" {
			hoisted = true
		}
	}
	if !hoisted {
		t.Fatalf("loop-invariant k = cos(u) was not hoisted before the ForCF: %#v", got.Fragment.Body)
	}
	foundAssign := false
	for _, s := range forCF.Body {
		if s.CF == nil && s.Target == "k" {
			t.Fatalf("loop-invariant k still inside the loop body")
		}
		if assign, ok := s.CF.(ir.AssignCF); ok && assign.Target == "acc" {
			foundAssign = true
		}
	}
	if !foundAssign {
		t.Fatalf("loop-carried AssignCF to acc was not kept inside the loop body: %#v", forCF.Body)
	}
}

func TestOptimizePrunesUnusedVertexVaryings(t *testing.T) {
	m := ir.Module{
		Varyings: []ir.Binding{{Name: "used", Type: ir.Vec2}, {Name: "unused", Type: ir.Float}},
		Vertex: ir.Stage{
			Body: []ir.Stmt{
				{Target: "used", Type: ir.Vec2, Value: ir.Ref{Name: "uv"}},
				{Target: "unused", Type: ir.Float, Value: ir.Lit{Value: 3}},
			},
			Output: ir.Ref{Name: "position"},
		},
		Fragment: ir.Stage{Output: ir.Ref{Name: "used"}},
	}
	got := opt.Optimize(m)
	if len(got.Varyings) != 1 || got.Varyings[0].Name != "used" {
		t.Fatalf("varyings = %#v, want only fragment-read varying used", got.Varyings)
	}
	if len(got.Vertex.Body) != 1 || got.Vertex.Body[0].Target != "used" {
		t.Fatalf("vertex body = %#v, want unused varying computation pruned", got.Vertex.Body)
	}
}

func TestOptimizeJoinCSEsCommonBranchExpression(t *testing.T) {
	expr := ir.Call{Func: "sin", Args: []ir.Expr{ir.Ref{Name: "x"}}}
	branch := ir.IfCF{Cond: ir.Ref{Name: "condition"}}
	branch.Then = []ir.Stmt{{Target: "left", Type: ir.Float, Value: expr}}
	branch.Else = []ir.Stmt{{Target: "right", Type: ir.Float, Value: expr}}
	stage := ir.Stage{Output: ir.Ref{Name: "after"}}
	stage.Body = []ir.Stmt{
		{CF: branch},
		{Target: "after", Type: ir.Float, Value: expr},
	}
	got := opt.Optimize(ir.Module{Fragment: stage})
	if len(got.Fragment.Body) != 1 || !strings.HasPrefix(got.Fragment.Body[0].Target, "join_opt") {
		t.Fatalf("common branch expression was not materialized at join: %#v", got.Fragment.Body)
	}
	if _, ok := got.Fragment.Body[0].Value.(ir.Call); !ok {
		t.Fatalf("join declaration value = %T, want pure call", got.Fragment.Body[0].Value)
	}
}

func TestOptimizeBranchJoinRetainsCommonCSEFacts(t *testing.T) {
	expr := ir.Binary{Op: "+", L: ir.Ref{Name: "x"}, R: ir.Ref{Name: "y"}}
	branch := ir.IfCF{
		Cond: ir.Ref{Name: "condition"},
		Then: []ir.Stmt{{Target: "left", Type: ir.Float, Value: ir.Call{Func: "sin", Args: []ir.Expr{ir.Ref{Name: "x"}}}}},
		Else: []ir.Stmt{{Target: "right", Type: ir.Float, Value: ir.Call{Func: "cos", Args: []ir.Expr{ir.Ref{Name: "y"}}}}},
	}
	m := ir.Module{Fragment: ir.Stage{
		Body: []ir.Stmt{
			{Target: "before", Type: ir.Float, Value: expr},
			{CF: branch},
			{Target: "after", Type: ir.Float, Value: expr},
		},
		Output: ir.Ref{Name: "after"},
	}}
	got := opt.Optimize(m)
	if len(got.Fragment.Body) != 1 || got.Fragment.Body[0].Target != "before" {
		t.Fatalf("common incoming CSE fact lost across branch join: %#v", got.Fragment.Body)
	}
}

func TestOptimizeLICMNestedPureBranch(t *testing.T) {
	loop := ir.ForCF{InitTarget: "i", InitType: ir.Int, InitValue: ir.IntLit{Value: 0}, Cond: ir.Binary{Op: "<", L: ir.Ref{Name: "i"}, R: ir.IntLit{Value: 2}}, PostTarget: "i", PostValue: ir.Binary{Op: "+", L: ir.Ref{Name: "i"}, R: ir.IntLit{Value: 1}}, Body: []ir.Stmt{
		{CF: ir.IfCF{Cond: ir.Ref{Name: "flag"}, Then: []ir.Stmt{
			{Target: "nestedInv", Type: ir.Float, Value: ir.Call{Func: "cos", Args: []ir.Expr{ir.Ref{Name: "u"}}}},
			{CF: ir.AssignCF{Target: "acc", Value: ir.Ref{Name: "nestedInv"}}},
		}}},
	}}
	got := opt.Optimize(ir.Module{Fragment: ir.Stage{Body: []ir.Stmt{{Target: "acc", Type: ir.Float, Mutable: true, Value: ir.Lit{Value: 0}}, {CF: loop}}, Output: ir.Ref{Name: "acc"}}})
	found := false
	for _, s := range got.Fragment.Body {
		if s.CF == nil && s.Target == "nestedInv" {
			found = true
		}
	}
	if !found {
		t.Fatalf("nested pure invariant was not hoisted: %#v", got.Fragment.Body)
	}
}

func TestNonUniformImplicitSamplingDiagnostic(t *testing.T) {
	m := ir.Module{Fragment: ir.Stage{Body: []ir.Stmt{{CF: ir.IfCF{Cond: ir.Ref{Name: "varyingCondition"}, Then: []ir.Stmt{{Target: "color", Type: ir.Vec4, Value: ir.Sample{Texture: "albedo", UV: ir.Ref{Name: "uv"}}}}}}}}}
	diags := opt.CheckNonUniformImplicitSampling(m)
	if len(diags) != 1 || diags[0].Code != "SELW001" || diags[0].Stage != "fragment" {
		t.Fatalf("diagnostics = %+v", diags)
	}
	m.Fragment.Body[0].CF = ir.IfCF{Cond: ir.Ref{Name: "condition"}, Then: []ir.Stmt{{Target: "color", Type: ir.Vec4, Value: ir.SampleLevel{Texture: "albedo", UV: ir.Ref{Name: "uv"}, LOD: ir.Lit{Value: 0}}}}}
}

func TestOptimizeStrengthReductionsAndDerivativeStrippingExtra(t *testing.T) {
	t.Run("powSquare", func(t *testing.T) {
		m := ir.Module{
			Fragment: ir.Stage{
				Body: []ir.Stmt{
					{Target: "p", Type: ir.Float, Value: ir.Call{Func: "pow", Args: []ir.Expr{ir.Ref{Name: "x"}, ir.Lit{Value: 2}}}},
				},
				Output: ir.Ref{Name: "p"},
			},
		}
		got := opt.Optimize(m)
		if ir.StageCalls(got.Fragment, map[string]bool{"pow": true}) {
			t.Fatalf("pow call survived: %#v", got.Fragment.Body)
		}
		if len(got.Fragment.Body) != 1 {
			t.Fatalf("fragment stmts = %d, want 1", len(got.Fragment.Body))
		}
		b, ok := got.Fragment.Body[0].Value.(ir.Binary)
		if !ok || b.Op != "*" {
			t.Fatalf("pow(x, 2.0) -> %#v, want x * x", got.Fragment.Body[0].Value)
		}
		if b.L != (ir.Ref{Name: "x"}) || b.R != (ir.Ref{Name: "x"}) {
			t.Fatalf("pow(x, 2.0) -> %#v, want x * x", b)
		}
	})

	t.Run("powFiveWithoutDuplicatingBase", func(t *testing.T) {
		arg := ir.Binary{Op: "+", L: ir.Ref{Name: "x"}, R: ir.Lit{Value: 1}}
		m := ir.Module{
			Fragment: ir.Stage{
				Body: []ir.Stmt{
					{Target: "p", Type: ir.Float, Value: ir.Call{Func: "pow", Args: []ir.Expr{arg, ir.Lit{Value: 5}}}},
				},
				Output: ir.Ref{Name: "p"},
			},
		}
		got := opt.Optimize(m)
		if ir.StageCalls(got.Fragment, map[string]bool{"pow": true}) {
			t.Fatalf("pow call survived: %#v", got.Fragment.Body)
		}
		if n := countStageRefs(got.Fragment, "x"); n != 1 {
			t.Fatalf("x referenced %d times expanding pow(x + 1.0, 5.0), want 1 (base x + 1.0 must not be duplicated)", n)
		}
	})

	t.Run("inverseSqrt", func(t *testing.T) {
		m := ir.Module{
			Fragment: ir.Stage{
				Body: []ir.Stmt{
					{Target: "r", Type: ir.Float, Value: ir.Binary{
						Op: "/",
						L:  ir.Lit{Value: 1},
						R:  ir.Call{Func: "sqrt", Args: []ir.Expr{ir.Ref{Name: "x"}}},
					}},
				},
				Output: ir.Ref{Name: "r"},
			},
		}
		got := opt.Optimize(m)
		if ir.StageCalls(got.Fragment, map[string]bool{"sqrt": true}) {
			t.Fatalf("sqrt call survived: %#v", got.Fragment.Body)
		}
		if len(got.Fragment.Body) != 1 {
			t.Fatalf("fragment stmts = %d, want 1", len(got.Fragment.Body))
		}
		call, ok := got.Fragment.Body[0].Value.(ir.Call)
		if !ok || !strings.EqualFold(call.Func, "inversesqrt") {
			t.Fatalf("1.0 / sqrt(x) -> %#v, want inverseSqrt(x)", got.Fragment.Body[0].Value)
		}
		if len(call.Args) != 1 || call.Args[0] != (ir.Ref{Name: "x"}) {
			t.Fatalf("inverseSqrt argument = %#v, want x", call.Args)
		}
	})
}

// A swizzle that only takes a constructed component drops the derivative calls
// feeding the unused lanes, end to end through compilation: the optimized
// module no longer uses derivatives, the WGSL output has no dpdx/dpdy, and the
// GLES layout (layout.Requires.GLExtensions) does not require
// OES_standard_derivatives.
func TestOptimizeDerivativeSwizzleStrippingEndToEnd(t *testing.T) {
	src := []byte(`material DerivativeProbe {
surface(geo) -> color {
let v = vec3f(geo.uv.x, dpdx(geo.uv).x, dpdy(geo.uv).y)
return rgb(v.x, 0.0, 0.0)
}}`)
	res, err := selena.Compile(src, selena.CompileOptions{Optimize: true})
	if err != nil {
		t.Fatal(err)
	}
	mod, found, texts, glextensions := inspectCompileResult(res)
	if !found {
		t.Fatal("compile result does not expose an ir.Module")
	}
	if ir.UsesDerivatives(mod) {
		t.Fatalf("derivatives survived optimization: %#v", mod.Fragment.Body)
	}
	wgslChecked := false
	for _, s := range texts {
		if strings.Contains(s, "@fragment") || strings.Contains(s, "fn main") || strings.Contains(s, "textureSample") {
			wgslChecked = true
			if strings.Contains(s, "dpdx") || strings.Contains(s, "dpdy") {
				t.Fatalf("WGSL output still contains dpdx/dpdy:\n%s", s)
			}
		}
	}
	if !wgslChecked {
		for _, s := range texts {
			if len(s) < 40 {
				continue
			}
			wgslChecked = true
			if strings.Contains(s, "dpdx") || strings.Contains(s, "dpdy") {
				t.Fatalf("artifact source still contains dpdx/dpdy:\n%s", s)
			}
		}
	}
	if !wgslChecked {
		t.Fatal("no WGSL artifact source found in compile result")
	}
	for _, list := range glextensions {
		for _, ext := range list {
			if strings.Contains(ext, "OES_standard_derivatives") {
				t.Fatalf("GLES layout requires OES_standard_derivatives: %v", list)
			}
		}
	}
	for _, s := range texts {
		if strings.Contains(s, "GL_OES_standard_derivatives") {
			t.Fatalf("GLES output still requires GL_OES_standard_derivatives:\n%s", s)
		}
	}
}

// Wave 7 regressions: constant propagation, commutative CSE, power reductions,
// branch folding, and read-only explicit-LOD LICM.
func TestOptimizeWave7Regressions(t *testing.T) {
	t.Run("constantScalarAndVector", func(t *testing.T) {
		m := ir.Module{Fragment: ir.Stage{
			Body: []ir.Stmt{
				{Target: "scalar", Type: ir.Float, Value: ir.Lit{Value: 3.5}},
				{Target: "splat", Type: ir.Vec3, Value: ir.Construct{Type: ir.Vec3, Args: []ir.Expr{ir.Lit{Value: 2}}}},
			},
			Output: ir.Construct{Type: ir.Vec4, Args: []ir.Expr{ir.Ref{Name: "scalar"}, ir.Ref{Name: "splat"}}},
		}}
		got := opt.Optimize(m)
		out, ok := got.Fragment.Output.(ir.Construct)
		if !ok || len(out.Args) != 2 {
			t.Fatalf("constant output = %#v", got.Fragment.Output)
		}
		if out.Args[0] != (ir.Lit{Value: 3.5}) {
			t.Fatalf("scalar constant not propagated: %#v", out.Args[0])
		}
		vec, ok := out.Args[1].(ir.Construct)
		if !ok || len(vec.Args) != 1 || vec.Args[0] != (ir.Lit{Value: 2}) {
			t.Fatalf("vector splat not propagated: %#v", out.Args[1])
		}
	})

	t.Run("commutativeCSE", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			typ  ir.Type
			a, b ir.Expr
		}{
			{"multiply", ir.Float, ir.Binary{Op: "*", L: ir.Ref{Name: "a"}, R: ir.Ref{Name: "b"}}, ir.Binary{Op: "*", L: ir.Ref{Name: "b"}, R: ir.Ref{Name: "a"}}},
			{"dot", ir.Float, ir.Call{Func: "dot", Args: []ir.Expr{ir.Ref{Name: "n"}, ir.Ref{Name: "l"}}}, ir.Call{Func: "dot", Args: []ir.Expr{ir.Ref{Name: "l"}, ir.Ref{Name: "n"}}}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				m := ir.Module{Fragment: ir.Stage{Body: []ir.Stmt{{Target: "first", Type: tc.typ, Value: tc.a}, {Target: "second", Type: tc.typ, Value: tc.b}}, Output: ir.Binary{Op: "+", L: ir.Ref{Name: "first"}, R: ir.Ref{Name: "second"}}}}
				got := opt.Optimize(m)
				if len(got.Fragment.Body) != 1 {
					t.Fatalf("CSE retained %d declarations: %#v", len(got.Fragment.Body), got.Fragment.Body)
				}
			})
		}
	})

	t.Run("largeAndNegativePowers", func(t *testing.T) {
		for _, exponent := range []float64{6, 7, 8} {
			m := ir.Module{Fragment: ir.Stage{Body: []ir.Stmt{{Target: "p", Type: ir.Float, Value: ir.Call{Func: "pow", Args: []ir.Expr{ir.Ref{Name: "x"}, ir.Lit{Value: exponent}}}}}, Output: ir.Ref{Name: "p"}}}
			got := opt.Optimize(m)
			if ir.StageCalls(got.Fragment, map[string]bool{"pow": true}) {
				t.Fatalf("pow(x, %v) survived", exponent)
			}
		}
		for _, tc := range []struct {
			exponent float64
			want     string
		}{{-0.5, "inverseSqrt"}, {-1, ""}} {
			m := ir.Module{Fragment: ir.Stage{Body: []ir.Stmt{{Target: "p", Type: ir.Float, Value: ir.Call{Func: "pow", Args: []ir.Expr{ir.Ref{Name: "x"}, ir.Lit{Value: tc.exponent}}}}}, Output: ir.Ref{Name: "p"}}}
			got := opt.Optimize(m)
			if tc.want != "" && !ir.StageCalls(got.Fragment, map[string]bool{tc.want: true}) {
				t.Fatalf("pow exponent %v did not reduce: %#v", tc.exponent, got.Fragment)
			}
			if tc.want == "" {
				if len(got.Fragment.Body) == 0 {
					t.Fatalf("pow exponent -1 declaration was eliminated: %#v", got.Fragment)
				}
				if _, ok := got.Fragment.Body[len(got.Fragment.Body)-1].Value.(ir.Binary); !ok {
					t.Fatalf("pow exponent -1 did not become reciprocal: %#v", got.Fragment.Body)
				}
			}
		}
	})

	t.Run("comparisonAndConstantBranch", func(t *testing.T) {
		m := ir.Module{Fragment: ir.Stage{Body: []ir.Stmt{
			{Target: "value", Type: ir.Float, Mutable: true, Value: ir.Lit{Value: 0}},
			{CF: ir.IfCF{Cond: ir.Binary{Op: ">", L: ir.Lit{Value: 4}, R: ir.Lit{Value: 2}}, Then: []ir.Stmt{{CF: ir.AssignCF{Target: "value", Value: ir.Lit{Value: 9}}}}, Else: []ir.Stmt{{CF: ir.AssignCF{Target: "value", Value: ir.Lit{Value: 1}}}}}},
		}, Output: ir.Ref{Name: "value"}}}
		got := opt.Optimize(m)
		if len(got.Fragment.Body) != 2 {
			t.Fatalf("constant if did not fold to declaration plus assignment: %#v", got.Fragment.Body)
		}
		assign, ok := got.Fragment.Body[1].CF.(ir.AssignCF)
		if !ok {
			t.Fatalf("folded branch statement = %#v", got.Fragment.Body[1])
		}
		if v, ok := assign.Value.(ir.Lit); !ok || v.Value != 9 {
			t.Fatalf("constant branch chose %#v, want assignment of 9", assign.Value)
		}
	})

	t.Run("explicitLODLICM", func(t *testing.T) {
		loop := ir.ForCF{InitTarget: "i", InitType: ir.Int, InitValue: ir.IntLit{Value: 0}, Cond: ir.Binary{Op: "<", L: ir.Ref{Name: "i"}, R: ir.IntLit{Value: 2}}, PostTarget: "i", PostValue: ir.Binary{Op: "+", L: ir.Ref{Name: "i"}, R: ir.IntLit{Value: 1}}, Body: []ir.Stmt{
			{Target: "sample", Type: ir.Vec4, Value: ir.SampleLevel{Texture: "tex", UV: ir.Ref{Name: "uv"}, LOD: ir.Lit{Value: 0}}},
			{CF: ir.AssignCF{Target: "acc", Value: ir.Ref{Name: "sample"}}},
		}}
		got := opt.Optimize(ir.Module{Fragment: ir.Stage{Body: []ir.Stmt{{Target: "acc", Type: ir.Vec4, Mutable: true, Value: ir.Construct{Type: ir.Vec4, Args: []ir.Expr{ir.Lit{Value: 0}}}}, {CF: loop}}, Output: ir.Ref{Name: "acc"}}})
		var optimizedLoop ir.ForCF
		foundLoop, hoisted := false, false
		for _, s := range got.Fragment.Body {
			if s.CF == nil && s.Target == "sample" {
				hoisted = true
			}
			if cf, ok := s.CF.(ir.ForCF); ok {
				optimizedLoop, foundLoop = cf, true
			}
		}
		if !foundLoop || !hoisted {
			t.Fatalf("explicit LOD sample not hoisted: %#v", got.Fragment.Body)
		}
		for _, s := range optimizedLoop.Body {
			if s.CF == nil && s.Target == "sample" {
				t.Fatal("sample remained in loop")
			}
		}
	})
}

func inspectCompileResult(res any) (mod ir.Module, found bool, texts []string, glextensions [][]string) {
	visited := map[uintptr]bool{}
	var walk func(reflect.Value)
	walk = func(rv reflect.Value) {
		if !rv.IsValid() {
			return
		}
		if rv.Type() == reflect.TypeOf(ir.Module{}) && rv.CanInterface() {
			mod = rv.Interface().(ir.Module)
			found = true
		}
		if rv.Type() == reflect.TypeOf([]byte(nil)) {
			if rv.CanInterface() && !rv.IsNil() {
				texts = append(texts, string(rv.Bytes()))
			}
			return
		}
		switch rv.Kind() {
		case reflect.Pointer, reflect.Interface:
			if rv.IsNil() {
				return
			}
			if rv.Kind() == reflect.Pointer {
				p := rv.Pointer()
				if visited[p] {
					return
				}
				visited[p] = true
			}
			walk(rv.Elem())
		case reflect.Struct:
			rt := rv.Type()
			for i := 0; i < rv.NumField(); i++ {
				field := rt.Field(i)
				if field.PkgPath != "" {
					continue
				}
				fv := rv.Field(i)
				if field.Name == "GLExtensions" && fv.Kind() == reflect.Slice {
					extsForField := []string{}
					for j := 0; j < fv.Len(); j++ {
						if fv.Index(j).Kind() == reflect.String {
							extsForField = append(extsForField, fv.Index(j).String())
						}
					}
					glextensions = append(glextensions, extsForField)
					continue
				}
				walk(fv)
			}
		case reflect.Slice, reflect.Array:
			for i := 0; i < rv.Len(); i++ {
				walk(rv.Index(i))
			}
		case reflect.Map:
			if rv.IsNil() {
				return
			}
			if p := rv.Pointer(); visited[p] {
				return
			} else {
				visited[p] = true
			}
			iter := rv.MapRange()
			for iter.Next() {
				walk(iter.Key())
				walk(iter.Value())
			}
		case reflect.String:
			texts = append(texts, rv.String())
		}
	}
	walk(reflect.ValueOf(res))
	return mod, found, texts, glextensions
}

// countStageRefs counts references to name in the stage's top-level declarations
// and output. The tests only build flat stages, so control flow is not walked.
func countStageRefs(st ir.Stage, name string) int {
	n := countRefs(st.Output, name)
	for _, s := range st.Body {
		if s.CF == nil {
			n += countRefs(s.Value, name)
		}
	}
	return n
}

func countRefs(e ir.Expr, name string) int {
	switch x := e.(type) {
	case ir.Ref:
		if x.Name == name {
			return 1
		}
		return 0
	case ir.Call:
		n := 0
		for _, a := range x.Args {
			n += countRefs(a, name)
		}
		return n
	case ir.Construct:
		n := 0
		for _, a := range x.Args {
			n += countRefs(a, name)
		}
		return n
	case ir.Binary:
		return countRefs(x.L, name) + countRefs(x.R, name)
	case ir.Unary:
		return countRefs(x.E, name)
	case ir.Swizzle:
		return countRefs(x.E, name)
	case ir.Conditional:
		return countRefs(x.Cond, name) + countRefs(x.Then, name) + countRefs(x.Alt, name)
	case ir.Index:
		return countRefs(x.Arr, name) + countRefs(x.Idx, name)
	}
	return 0
}

// stageCallCount counts calls to name in the stage's top-level declarations and
// output. The tests only build flat stages, so control flow is not walked.
func stageCallCount(st ir.Stage, name string) int {
	n := countCalls(st.Output, name)
	for _, s := range st.Body {
		if s.CF == nil {
			n += countCalls(s.Value, name)
		}
	}
	return n
}

func countCalls(e ir.Expr, name string) int {
	switch x := e.(type) {
	case ir.Call:
		n := 0
		if x.Func == name {
			n++
		}
		for _, a := range x.Args {
			n += countCalls(a, name)
		}
		return n
	case ir.Construct:
		n := 0
		for _, a := range x.Args {
			n += countCalls(a, name)
		}
		return n
	case ir.Binary:
		return countCalls(x.L, name) + countCalls(x.R, name)
	case ir.Unary:
		return countCalls(x.E, name)
	case ir.Swizzle:
		return countCalls(x.E, name)
	case ir.Conditional:
		return countCalls(x.Cond, name) + countCalls(x.Then, name) + countCalls(x.Alt, name)
	case ir.Index:
		return countCalls(x.Arr, name) + countCalls(x.Idx, name)
	}
	return 0
}

func TestOptimizeFMAContractsMatchingFloatTypesOnly(t *testing.T) {
	m := ir.Module{
		Uniforms: []ir.Binding{
			{Name: "a", Type: ir.Float},
			{Name: "b", Type: ir.Float},
			{Name: "c", Type: ir.Float},
			{Name: "v", Type: ir.Vec3},
			{Name: "w", Type: ir.Vec3},
		},
		FragmentOutputs: []ir.FragmentOutput{
			{Name: "floatFMA", Type: ir.Float, Location: 0},
			{Name: "vecFMA", Type: ir.Vec3, Location: 1},
			{Name: "mixedVecScalar", Type: ir.Vec3, Location: 2},
			{Name: "intArith", Type: ir.Int, Location: 3},
		},
		Fragment: ir.Stage{
			Body: []ir.Stmt{
				{
					Target: "floatFMA",
					Type:   ir.Float,
					Value: ir.Binary{
						Op: "+",
						L:  ir.Binary{Op: "*", L: ir.Ref{Name: "a"}, R: ir.Ref{Name: "b"}},
						R:  ir.Ref{Name: "c"},
					},
				},
				{
					Target: "vecFMA",
					Type:   ir.Vec3,
					Value: ir.Binary{
						Op: "+",
						L:  ir.Binary{Op: "*", L: ir.Ref{Name: "v"}, R: ir.Ref{Name: "w"}},
						R:  ir.Ref{Name: "v"},
					},
				},
				{
					Target: "mixedVecScalar",
					Type:   ir.Vec3,
					Value: ir.Binary{
						Op: "+",
						L:  ir.Binary{Op: "*", L: ir.Ref{Name: "v"}, R: ir.Ref{Name: "a"}},
						R:  ir.Ref{Name: "w"},
					},
				},
				{
					Target: "intArith",
					Type:   ir.Int,
					Value: ir.Binary{
						Op: "+",
						L:  ir.Binary{Op: "*", L: ir.IntLit{Value: 0}, R: ir.IntLit{Value: 4}},
						R:  ir.IntLit{Value: 1},
					},
				},
			},
			Output: ir.Construct{
				Type: ir.Vec4,
				Args: []ir.Expr{ir.Ref{Name: "floatFMA"}, ir.Ref{Name: "vecFMA"}},
			},
		},
	}
	got := opt.Optimize(m)
	byTarget := make(map[string]ir.Expr)
	for _, s := range got.Fragment.Body {
		if s.CF == nil {
			byTarget[s.Target] = s.Value
		}
	}
	if countCalls(byTarget["floatFMA"], "fma") != 1 {
		t.Fatalf("expected scalar float FMA contraction, got %#v", byTarget["floatFMA"])
	}
	if countCalls(byTarget["vecFMA"], "fma") != 1 {
		t.Fatalf("expected matching vec3 FMA contraction, got %#v", byTarget["vecFMA"])
	}
	if gotExpr, ok := byTarget["mixedVecScalar"]; !ok || countCalls(gotExpr, "fma") != 0 {
		t.Fatalf("unexpected/missing mixed vec3*float+vec3: ok=%v expr=%#v", ok, gotExpr)
	}
	if gotExpr, ok := byTarget["intArith"]; !ok || countCalls(gotExpr, "fma") != 0 {
		t.Fatalf("unexpected/missing integer arith: ok=%v expr=%#v", ok, gotExpr)
	}
}
