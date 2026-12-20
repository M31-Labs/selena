package glsl

import (
	"strings"
	"testing"

	"m31labs.dev/selena/ir"
)

func capsParityModule(output ir.Expr) ir.Module {
	return ir.Module{
		Name: "capability-parity",
		Uniforms: []ir.Binding{
			{Name: "h", Type: ir.Half},
			{Name: "h2", Type: ir.Half2},
			{Name: "h3", Type: ir.Half3},
			{Name: "h4", Type: ir.Half4},
		},
		Vertex: ir.Stage{Output: ir.Construct{Type: ir.Vec4, Args: []ir.Expr{
			ir.Lit{Value: 0}, ir.Lit{Value: 0}, ir.Lit{Value: 0}, ir.Lit{Value: 1},
		}}},
		Fragment: ir.Stage{Output: output},
	}
}

func TestCapsParityRejectsUnsupportedCapabilities(t *testing.T) {
	uv := ir.Construct{Type: ir.Vec2, Args: []ir.Expr{ir.Lit{Value: 0.5}, ir.Lit{Value: 0.5}}}
	tests := []struct {
		name string
		out  ir.Expr
		want string
	}{
		{
			name: "resource array sampling",
			out:  ir.SampleArray{Array: "textures", Index: ir.IntLit{Value: 0}, UV: uv},
			want: "GLSL ES 1.00 does not support resource array sampling",
		},
		{
			name: "subgroup operation",
			out: ir.Construct{Type: ir.Vec4, Args: []ir.Expr{
				ir.SubgroupOp{Op: "add", Value: ir.Lit{Value: 1}},
				ir.Lit{Value: 0}, ir.Lit{Value: 0}, ir.Lit{Value: 1},
			}},
			want: "GLSL ES 1.00 does not support subgroup operations",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, _, err := Emit(capsParityModule(tt.out)); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Emit error = %v, want substring %q", err, tt.want)
			}
		})
	}
}

func TestCapsParityHalfTypesUseFloatFallback(t *testing.T) {
	vert, frag, err := Emit(capsParityModule(ir.Construct{Type: ir.Vec4, Args: []ir.Expr{
		ir.Lit{Value: 0}, ir.Lit{Value: 0}, ir.Lit{Value: 0}, ir.Lit{Value: 1},
	}}))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"uniform float h;", "uniform vec2 h2;", "uniform vec3 h3;", "uniform vec4 h4;",
	} {
		if !strings.Contains(vert, want) || !strings.Contains(frag, want) {
			t.Errorf("half fallback declaration %q missing from both stages", want)
		}
	}
	if !strings.Contains(frag, "precision mediump float;") {
		t.Fatalf("GLSL ES 1.00 fragment should declare its mediump fallback:\n%s", frag)
	}
}

func TestCapsParityFMAAndFloatPrecisionBoundaries(t *testing.T) {
	// This classic cancellation case distinguishes fused evaluation from a
	// rounded multiply followed by an add in binary32. WebGL 1 GLSL has no
	// native fma, so the generated compatibility macro must preserve the call
	// as the explicit multiply/add fallback.
	fma := ir.Call{Func: "fma", Args: []ir.Expr{
		ir.Lit{Value: 1.00000011920928955078125},
		ir.Lit{Value: 0.99999988079071044921875},
		ir.Lit{Value: -1},
	}}
	out := ir.Construct{Type: ir.Vec4, Args: []ir.Expr{
		ir.Lit{Value: 1},
		ir.Lit{Value: 16777216},         // largest binary32 integer boundary
		ir.Lit{Value: 16777217},         // adjacent source value rounds at binary32 precision
		ir.Lit{Value: 0.00006103515625}, // minimum normal mediump magnitude
	}}
	mod := capsParityModule(out)
	mod.Vertex.Output = ir.Construct{Type: ir.Vec4, Args: []ir.Expr{
		fma, ir.Lit{Value: 0}, ir.Lit{Value: 0}, ir.Lit{Value: 1},
	}}
	vert, frag, err := Emit(mod)
	if err != nil {
		t.Fatal(err)
	}
	macro := "#define fma(a, b, c) ((a) * (b) + (c))\n"
	if !strings.HasPrefix(vert, macro) || strings.Contains(frag, macro) {
		t.Fatalf("GLSL fma fallback macro must precede declarations only in the stage that uses fma:\nvertex:\n%s\nfragment:\n%s", vert, frag)
	}
	if !strings.Contains(vert, "fma(1.0000001192092896, 0.9999998807907104, -1.0)") {
		t.Fatalf("GLSL vertex lacks the binary32 FMA cancellation case:\n%s", vert)
	}
	for _, want := range []string{
		"16777216.0", "16777217.0", "0.00006103515625",
	} {
		if !strings.Contains(frag, want) {
			t.Errorf("GLSL fragment missing boundary value %q:\n%s", want, frag)
		}
	}
	if !strings.Contains(frag, "precision mediump float;") {
		t.Fatalf("GLSL precision boundary test lost mediump precision declaration:\n%s", frag)
	}
}
