package metal

import (
	"strings"
	"testing"

	"m31labs.dev/selena/ir"
	"m31labs.dev/selena/mslcheck"
)

func TestMetalCapabilitiesAndResourceArrays(t *testing.T) {
	m := ir.DirectionalDiffuse()
	m.Capabilities = ir.CapabilityF16 | ir.CapabilitySubgroups
	m.ResourceArrays = []ir.ResourceArray{
		{Name: "images", Kind: ir.ResourceTexture2D, Count: 3, Binding: 7, DescriptorIndexing: true},
		{Name: "cubes", Kind: ir.ResourceTextureCube, Count: 2, Binding: 9, DescriptorIndexing: true},
	}

	uv := ir.Construct{Type: ir.Vec2, Args: []ir.Expr{ir.Lit{Value: 0.25}, ir.Lit{Value: 0.75}}}
	dir := ir.Construct{Type: ir.Vec3, Args: []ir.Expr{ir.Lit{Value: 0}, ir.Lit{Value: 0}, ir.Lit{Value: 1}}}
	m.Fragment.Output = ir.SampleArray{Array: "images", Index: ir.IntLit{Value: 1}, UV: uv, LOD: ir.Lit{Value: 2}}
	m.Fragment.Body = append(m.Fragment.Body, ir.Stmt{
		Target: "cubeColor",
		Type:   ir.Vec4,
		Value:  ir.SampleArray{Array: "cubes", Index: ir.UintLit{Value: 0}, UV: dir},
	})
	for _, op := range []struct {
		name string
		op   string
		lane ir.Expr
	}{
		{name: "sum", op: "add"},
		{name: "minimum", op: "min"},
		{name: "maximum", op: "max"},
		{name: "broadcast", op: "broadcast", lane: ir.UintLit{Value: 1}},
		{name: "shuffle", op: "shuffle", lane: ir.UintLit{Value: 2}},
	} {
		m.Fragment.Body = append(m.Fragment.Body, ir.Stmt{
			Target: op.name,
			Type:   ir.Float,
			Value:  ir.SubgroupOp{Op: op.op, Value: ir.Lit{Value: 1}, Lane: op.lane},
		})
	}
	for _, typ := range []ir.Type{ir.Half, ir.Half2, ir.Half3, ir.Half4} {
		args := []ir.Expr{ir.Lit{Value: 0.5}}
		for len(args) < halfComponents(typ) {
			args = append(args, ir.Lit{Value: 0.5})
		}
		name := "halfValue" + strings.TrimPrefix(string(typ), "half")
		m.Vertex.Body = append(m.Vertex.Body, ir.Stmt{
			Target: name,
			Type:   typ,
			Value:  ir.Construct{Type: typ, Args: args},
		})
	}

	src, err := Emit(m)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"array<texture2d<float>, 3> images [[texture(7)]]",
		"array<sampler, 3> imagesSampler [[sampler(7)]]",
		"array<texturecube<float>, 2> cubes [[texture(9)]]",
		"array<sampler, 2> cubesSampler [[sampler(9)]]",
		"images[1].sample(imagesSampler[1], float2(0.25, 0.75), level(",
		"cubes[0].sample(cubesSampler[0], float3(",
		"simd_sum(", "simd_min(", "simd_max(", "simd_broadcast(", "simd_shuffle(",
		"half halfValue = half(",
		"half2 halfValue2 = half2(",
		"half3 halfValue3 = half3(",
		"half4 halfValue4 = half4(",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("Metal output missing %q\n--- got ---\n%s", want, src)
		}
	}
	result, err := mslcheck.Compile(src)
	if err != nil {
		t.Fatalf("MSL validation failed: %v\n%s", err, result.Output)
	}
	if result.Skipped {
		t.Skip("MSL compilation skipped: no Metal compiler on this host")
	}
}

func halfComponents(t ir.Type) int {
	switch t {
	case ir.Half2:
		return 2
	case ir.Half3:
		return 3
	case ir.Half4:
		return 4
	default:
		return 1
	}
}

func TestMetalCapabilityTypesPreserveDefaultOutput(t *testing.T) {
	src, err := Emit(ir.DirectionalDiffuse())
	if err != nil {
		t.Fatal(err)
	}
	for _, unwanted := range []string{"array<texture", "simd_", "halfValue"} {
		if strings.Contains(src, unwanted) {
			t.Errorf("default Metal output unexpectedly contains %q", unwanted)
		}
	}
}

func TestMetalHalfTypeNames(t *testing.T) {
	for _, typ := range []ir.Type{ir.Half, ir.Half2, ir.Half3, ir.Half4} {
		if got, want := typeName(typ), string(typ); got != want {
			t.Errorf("typeName(%s) = %q, want %q", typ, got, want)
		}
	}
}

func TestMetalResourceArrayRejectsUnsupportedKind(t *testing.T) {
	m := ir.DirectionalDiffuse()
	m.ResourceArrays = []ir.ResourceArray{{Name: "storage", Kind: ir.ResourceStorageBuffer, Count: 2}}
	if _, err := Emit(m); err == nil || !strings.Contains(err.Error(), "does not support resource array") {
		t.Fatalf("Emit error = %v, want unsupported resource array error", err)
	}
}

func TestMetalResourceArrayRejectsEmptyCount(t *testing.T) {
	m := ir.DirectionalDiffuse()
	m.ResourceArrays = []ir.ResourceArray{{Name: "images", Kind: ir.ResourceTexture2D}}
	if _, err := Emit(m); err == nil || !strings.Contains(err.Error(), "positive count") {
		t.Fatalf("Emit error = %v, want positive-count error", err)
	}
}
