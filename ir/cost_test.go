package ir

import "testing"

func TestAnalyzeCostCountsStaticOperationsAndBindings(t *testing.T) {
	module := Module{
		Uniforms:      []Binding{{Name: "color", Type: "vec4"}},
		ArrayUniforms: []ArrayBinding{{Name: "weights", ElemType: "float", Count: 4}},
		Textures:      []Texture{{Name: "albedo"}},
		ResourceArrays: []ResourceArray{{
			Name: "images", Kind: ResourceTexture2D, Count: 3,
		}},
		Vertex: Stage{
			Body: []Stmt{
				{Target: "x", Value: Binary{Op: "+", L: Lit{Value: 1}, R: Call{Func: "sin", Args: []Expr{Lit{Value: 0}}}}},
				{CF: IfCF{
					Cond: Call{Func: "isFinite", Args: []Expr{Ref{Name: "x"}}},
					Then: []Stmt{{CF: ForCF{
						InitTarget: "i", InitValue: IntLit{Value: 0},
						Cond:      Binary{Op: "<", L: Ref{Name: "i"}, R: IntLit{Value: 4}},
						PostValue: Binary{Op: "+", L: Ref{Name: "i"}, R: IntLit{Value: 1}},
						Body: []Stmt{{Target: "texel", Value: Sample{
							Texture: "albedo", UV: Construct{Type: "vec2", Args: []Expr{Lit{}, Lit{}}},
						}}},
					}}},
					Else: []Stmt{{CF: ReturnCF{Value: Binary{Op: "*", L: Ref{Name: "x"}, R: Ref{Name: "x"}}}}},
				}},
			},
			Output: Ref{Name: "x"},
		},
		Fragment: Stage{Output: Construct{Type: "vec4", Args: []Expr{
			Sample{Texture: "albedo", UV: Lit{}},
			SampleLevel{Texture: "albedo", UV: Lit{}, LOD: Lit{}},
			SampleDepth{Texture: "depth", UV: Lit{}},
			SampleCube{Texture: "cube", Dir: Lit{}},
			SampleCubeLevel{Texture: "cube", Dir: Lit{}, LOD: Lit{}},
			SampleGrad{Texture: "albedo", UV: Lit{}, DX: Lit{}, DY: Lit{}},
			SceneSample{Name: "sceneColor", UV: Lit{}},
			SceneSampleLevel{Name: "sceneColor", UV: Lit{}, LOD: Lit{}},
			StateSample{}, StateSampleUV{UV: Lit{}},
			Load{Texture: "albedo", X: Lit{}, Y: Lit{}},
			TextureSize{Texture: "albedo"}, SceneSize{},
		}}},
		Specular: &Stage{Output: Conditional{
			Cond: Call{Func: "max", Args: []Expr{Lit{}, Lit{}}},
			Then: Binary{Op: "+", L: Lit{}, R: Lit{}},
			Alt:  Ref{Name: "specular"},
		}},
	}

	got := AnalyzeCost(module)
	if got.UniformBindings != 1 || got.ArrayUniformBindings != 1 || got.TextureBindings != 1 || got.ResourceArrayBindings != 1 || got.ResourceBindings != 2 {
		t.Fatalf("unexpected binding counts: %+v", got)
	}
	if got.Vertex.ALUOps != 4 || got.Vertex.BuiltinCalls != 2 || got.Vertex.TextureFetches != 1 || got.Vertex.Branches != 1 || got.Vertex.Loops != 1 {
		t.Fatalf("unexpected vertex cost: %+v", got.Vertex)
	}
	if got.Vertex.EstimatedPeakLiveValues < 1 {
		t.Fatalf("missing vertex live-value estimate: %+v", got.Vertex)
	}
	if got.Fragment.TextureFetches != 11 {
		t.Fatalf("fragment texture fetches = %d, want 11", got.Fragment.TextureFetches)
	}
	if got.Specular == nil || got.Specular.BuiltinCalls != 1 || got.Specular.ALUOps != 1 || got.Specular.Branches != 1 {
		t.Fatalf("unexpected specular cost: %+v", got.Specular)
	}
}

func TestAnalyzeCostEmptyModule(t *testing.T) {
	got := AnalyzeCost(Module{})
	if got.Vertex != (StageCost{}) || got.Fragment != (StageCost{}) || got.Specular != nil {
		t.Fatalf("empty module cost = %+v", got)
	}
}
