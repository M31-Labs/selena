package opt_test

import (
	"testing"

	"m31labs.dev/selena"
	"m31labs.dev/selena/ir"
	"m31labs.dev/selena/ir/opt"
)

func TestOptimizeEliminatesCSEAndDeadLocalsPreservingEffectsAndDisplace(t *testing.T) {
	a := ir.Binary{Op: "*", L: ir.Ref{Name: "x"}, R: ir.Ref{Name: "x"}}
	m := ir.Module{
		FragmentOutputs: []ir.FragmentOutput{{Name: "out", Type: ir.Vec4, Location: 0}},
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
		t.Fatalf("fragment stmts = %d, want 2 (t1 and SampleGrad kept, unused and CSE dup t2 dropped)", len(got.Fragment.Body))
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
