package hir

import "testing"

func TestSpecializeFoldsBranchesAndDropsUnusedHelpers(t *testing.T) {
	m := Material{
		Surface: Func{
			Body: []Stmt{
				Let{Name: "sum", Value: Binary{Op: "+", L: Lit{Value: 1.25}, R: Binary{Op: "*", L: Lit{Value: 2}, R: Lit{Value: 3}}}},
				If{
					Cond: Ref{Name: "enabled"},
					Then: []Stmt{Let{Name: "selected", Value: Ref{Name: "sum"}}},
					Else: []Stmt{Let{Name: "unreachable", Value: Lit{Value: 99}}},
				},
			},
			Result: Call{Func: "usedHelper", Args: []Expr{Ref{Name: "sum"}}},
		},
	}
	funcs := []FuncDecl{
		{Name: "usedHelper", Params: []Param{{Name: "x", Type: Float}}, Result: Ref{Name: "x"}},
		{Name: "unusedHelper", Result: Lit{Value: 42}},
	}
	got, helpers := Specialize(m, funcs, map[string]SpecValue{"enabled": SpecBool(true)})
	if len(got.Surface.Body) != 2 {
		t.Fatalf("specialized body has %d statements, want let plus selected branch", len(got.Surface.Body))
	}
	if _, ok := got.Surface.Body[1].(Let); !ok {
		t.Fatalf("selected branch was not retained: %T", got.Surface.Body[1])
	}
	if got.Surface.Result.(Call).Args[0] != (Lit{Value: 7.25}) {
		t.Fatalf("constant expression was not folded: %#v", got.Surface.Result)
	}
	if len(helpers) != 1 || helpers[0].Name != "usedHelper" {
		t.Fatalf("reachable helpers = %#v, want only usedHelper", helpers)
	}
}

func TestSpecializeUsesExplicitTypedFloatConstants(t *testing.T) {
	m := Material{Surface: Func{Result: Binary{Op: "+", L: Ref{Name: "amount"}, R: Lit{Value: 0.25}}}, Params: []Param{{Name: "amount", Type: Float}}}
	got, _ := Specialize(m, nil, map[string]SpecValue{"amount": SpecFloat(0.5)})
	lit, ok := got.Surface.Result.(Lit)
	if !ok || lit.Value != 0.75 {
		t.Fatalf("float constant result = %#v, want typed float literal 0.75", got.Surface.Result)
	}
	if len(got.Params) != 0 {
		t.Fatalf("specialized parameter remains in bindings: %#v", got.Params)
	}
}
