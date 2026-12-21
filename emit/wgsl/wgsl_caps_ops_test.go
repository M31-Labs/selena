package wgsl

import (
	"strings"
	"testing"

	"m31labs.dev/selena/ir"
	"m31labs.dev/selena/wgslcheck"
)

func TestEmitInfersF16AndSubgroupCapabilities(t *testing.T) {
	mod := ir.DirectionalDiffuse()
	mod.Uniforms = append(mod.Uniforms, ir.Binding{Name: "halfValue", Type: ir.Half})
	mod.Uniforms = append(mod.Uniforms, ir.Binding{Name: "value", Type: ir.Float})

	ops := []struct {
		name string
		op   string
		lane ir.Expr
		want string
	}{
		{name: "add", op: "add", want: "subgroupAdd(u.value)"},
		{name: "min", op: "min", want: "subgroupMin(u.value)"},
		{name: "max", op: "max", want: "subgroupMax(u.value)"},
		{name: "broadcast", op: "broadcast", lane: ir.UintLit{Value: 2}, want: "subgroupBroadcast(u.value, 2u)"},
		{name: "shuffle", op: "shuffle", lane: ir.UintLit{Value: 2}, want: "subgroupShuffle(u.value, 2u)"},
	}
	mod.Fragment.Body = nil
	for _, op := range ops {
		mod.Fragment.Body = append(mod.Fragment.Body, ir.Stmt{
			Target: op.name + "Result",
			Type:   ir.Float,
			Value:  ir.SubgroupOp{Op: op.op, Value: ir.Ref{Name: "value"}, Lane: op.lane},
		})
	}
	mod.Fragment.Output = ir.Ref{Name: "color"}

	src, err := Emit(mod)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(src, "enable f16;\nenable subgroups;\n") {
		t.Fatalf("missing inferred WGSL feature directives:\n%s", src)
	}
	if mod.Capabilities != 0 {
		t.Fatalf("test module explicitly requested capabilities: %#x", mod.Capabilities)
	}
	for _, op := range ops {
		if !strings.Contains(src, op.want) {
			t.Errorf("WGSL missing %s operation %q:\n%s", op.name, op.want, src)
		}
	}
	if err := wgslcheck.Validate(src).Err(); err != nil {
		t.Fatalf("wgslcheck rejected inferred-capability WGSL: %v\n%s", err, src)
	}
}

func TestEmitSampleArrayWithAndWithoutLOD(t *testing.T) {
	tests := []struct {
		name string
		lod  ir.Expr
		want string
	}{
		{name: "implicit LOD", want: "textureSample(images[1u], imagesSampler, vec2<f32>(0.0, 0.0))"},
		{name: "explicit LOD", lod: ir.Lit{Value: 2}, want: "textureSampleLevel(images[1u], imagesSampler, vec2<f32>(0.0, 0.0), 2.0)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mod := ir.DirectionalDiffuse()
			mod.ResourceArrays = []ir.ResourceArray{{
				Name: "images", Kind: ir.ResourceTexture2D, Count: 4, Binding: 7, DescriptorIndexing: true,
			}}
			mod.Fragment.Output = ir.SampleArray{
				Array: "images",
				Index: ir.UintLit{Value: 1},
				UV:    ir.Construct{Type: ir.Vec2, Args: []ir.Expr{ir.Lit{Value: 0}, ir.Lit{Value: 0}}},
				LOD:   tt.lod,
			}
			src, err := Emit(mod)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(src, tt.want) {
				t.Errorf("WGSL missing sample expression %q:\n%s", tt.want, src)
			}
			if !strings.Contains(src, "var images : binding_array<texture_2d<f32>, 4>;") {
				t.Errorf("WGSL missing indexed resource binding array:\n%s", src)
			}
			if err := wgslcheck.Validate(src).Err(); err != nil {
				t.Fatalf("wgslcheck rejected %s WGSL: %v\n%s", tt.name, err, src)
			}
		})
	}
}

func TestEmitLegacyModulePreservesWGSLWithoutPrelude(t *testing.T) {
	mod := ir.DirectionalDiffuse()
	legacy, err := emitMesh(mod)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Emit(mod)
	if err != nil {
		t.Fatal(err)
	}
	if got != legacy {
		t.Fatalf("legacy Emit output differs from direct mesh output\n--- Emit ---\n%s\n--- mesh ---\n%s", got, legacy)
	}
	if strings.Contains(got, "enable ") {
		t.Fatalf("legacy WGSL unexpectedly contains capability directives:\n%s", got)
	}
}
