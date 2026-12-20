package opt

import (
	"testing"

	"m31labs.dev/selena/ir"
)

func TestOptimizeWithOptionsUnrollsBoundedIntegerLoops(t *testing.T) {
	loop := ir.ForCF{
		InitTarget: "i", InitType: ir.Int, InitValue: ir.IntLit{Value: 0},
		Cond:       ir.Binary{Op: "<", L: ir.Ref{Name: "i"}, R: ir.IntLit{Value: 3}},
		PostTarget: "i", PostValue: ir.Binary{Op: "+", L: ir.Ref{Name: "i"}, R: ir.IntLit{Value: 1}},
		Body: []ir.Stmt{{CF: ir.AssignCF{Target: "sum", Value: ir.Binary{
			Op: "+", L: ir.Ref{Name: "sum"}, R: ir.Ref{Name: "i"},
		}}}},
	}
	m := ir.Module{Fragment: ir.Stage{
		Body: []ir.Stmt{
			{Target: "sum", Type: ir.Int, Mutable: true, Value: ir.IntLit{Value: 0}},
			{CF: loop},
		},
		Output: ir.Ref{Name: "sum"},
	}}

	defaultResult := Optimize(m)
	if _, ok := defaultResult.Fragment.Body[1].CF.(ir.ForCF); !ok {
		t.Fatalf("Optimize default changed loop shape: %T", defaultResult.Fragment.Body[1].CF)
	}
	got := OptimizeWithOptions(m, Options{UnrollMaxTrips: 3})
	for _, s := range got.Fragment.Body {
		if _, ok := s.CF.(ir.ForCF); ok {
			t.Fatalf("bounded loop remained after unrolling: %#v", s)
		}
	}
	assignments := 0
	for _, s := range got.Fragment.Body {
		if cf, ok := s.CF.(ir.AssignCF); ok && cf.Target == "sum" {
			assignments++
			if b, ok := cf.Value.(ir.Binary); ok {
				if ref, ok := b.R.(ir.IntLit); !ok || ref.Value != int64(assignments-1) {
					t.Fatalf("unrolled iteration %d uses %#v, want matching constant", assignments-1, b.R)
				}
			}
		}
	}
	if assignments != 3 {
		t.Fatalf("expanded assignments = %d, want 3; body=%#v", assignments, got.Fragment.Body)
	}
}

func TestUnrollRespectsTripLimitAndEarlyExit(t *testing.T) {
	base := ir.ForCF{
		InitTarget: "i", InitType: ir.Int, InitValue: ir.IntLit{Value: 0},
		Cond:       ir.Binary{Op: "<", L: ir.Ref{Name: "i"}, R: ir.IntLit{Value: 4}},
		PostTarget: "i", PostValue: ir.Binary{Op: "+", L: ir.Ref{Name: "i"}, R: ir.IntLit{Value: 1}},
		Body: []ir.Stmt{{CF: ir.AssignCF{Target: "x", Value: ir.Call{Func: "sideEffect"}}}},
	}
	for name, cf := range map[string]ir.ForCF{
		"over-limit": base,
		"break":      func() ir.ForCF { c := base; c.Body = []ir.Stmt{{CF: ir.BreakCF{}}}; return c }(),
	} {
		m := ir.Module{Fragment: ir.Stage{Body: []ir.Stmt{{CF: cf}}}}
		got := OptimizeWithOptions(m, Options{UnrollMaxTrips: 3})
		if len(got.Fragment.Body) != 1 {
			t.Fatalf("%s loop changed to %d statements, want original loop", name, len(got.Fragment.Body))
		}
		if _, ok := got.Fragment.Body[0].CF.(ir.ForCF); !ok {
			t.Fatalf("%s loop unrolled unexpectedly: %T", name, got.Fragment.Body[0].CF)
		}
	}
}

func TestPruneDeadBindings(t *testing.T) {
	m := ir.Module{
		Uniforms: []ir.Binding{{Name: "used"}, {Name: "unused"}},
		ArrayUniforms: []ir.ArrayBinding{
			{Name: "usedArray", Count: 4},
			{Name: "unusedArray", Count: 2},
		},
		Textures: []ir.Texture{{Name: "kept"}, {Name: "unusedTexture"}},
		Fragment: ir.Stage{Output: ir.Index{Arr: ir.Ref{Name: "usedArray"}, Idx: ir.IntLit{Value: 1}}},
		Vertex:   ir.Stage{Output: ir.Ref{Name: "used"}},
	}
	m.Fragment.Output = ir.Binary{Op: "+", L: ir.Ref{Name: "used"}, R: ir.Binary{Op: "+", L: ir.Index{Arr: ir.Ref{Name: "usedArray"}, Idx: ir.IntLit{Value: 1}}, R: ir.SampleGrad{
		Texture: "kept", UV: ir.Ref{Name: "uv"}, DX: ir.Ref{Name: "dx"}, DY: ir.Ref{Name: "dy"},
	}}}
	got := PruneDeadBindings(m)
	if len(got.Uniforms) != 1 || got.Uniforms[0].Name != "used" {
		t.Fatalf("uniforms = %#v, want only used", got.Uniforms)
	}
	if len(got.ArrayUniforms) != 1 || got.ArrayUniforms[0].Name != "usedArray" {
		t.Fatalf("array uniforms = %#v, want only usedArray", got.ArrayUniforms)
	}
	if len(got.Textures) != 1 || got.Textures[0].Name != "kept" {
		t.Fatalf("textures = %#v, want only kept", got.Textures)
	}
}

func TestOptimizeWithOptionsPrunesBindingsAfterDCE(t *testing.T) {
	m := ir.Module{
		Uniforms: []ir.Binding{{Name: "live"}, {Name: "dead"}},
		Fragment: ir.Stage{
			Body:   []ir.Stmt{{Target: "deadLocal", Type: ir.Float, Value: ir.Ref{Name: "dead"}}},
			Output: ir.Ref{Name: "live"},
		},
	}
	got := OptimizeWithOptions(m, Options{PruneDeadBindings: true})
	if len(got.Uniforms) != 1 || got.Uniforms[0].Name != "live" {
		t.Fatalf("uniforms after optimized prune = %#v, want only live", got.Uniforms)
	}
	if len(got.Fragment.Body) != 0 {
		t.Fatalf("dead local survived optimizer DCE: %#v", got.Fragment.Body)
	}
}

func TestUnrollSubstitutionDoesNotMutateInput(t *testing.T) {
	arg := ir.Ref{Name: "i"}
	body := []ir.Stmt{{Target: "v", Type: ir.Vec2, Value: ir.Construct{Type: ir.Vec2, Args: []ir.Expr{arg, ir.Lit{Value: 1}}}}}
	cf := ir.ForCF{
		InitTarget: "i", InitType: ir.Int, InitValue: ir.IntLit{Value: 0},
		Cond:       ir.Binary{Op: "<", L: ir.Ref{Name: "i"}, R: ir.IntLit{Value: 1}},
		PostTarget: "i", PostValue: ir.Binary{Op: "+", L: ir.Ref{Name: "i"}, R: ir.IntLit{Value: 1}}, Body: body,
	}
	m := ir.Module{Fragment: ir.Stage{Body: []ir.Stmt{{CF: cf}}}}
	_ = OptimizeWithOptions(m, Options{UnrollMaxTrips: 1})
	original := m.Fragment.Body[0].CF.(ir.ForCF).Body[0].Value.(ir.Construct).Args[0].(ir.Ref)
	if original.Name != "i" {
		t.Fatalf("optimizer mutated input loop expression to %#v", original)
	}
}
