package wgsl

import (
	"strings"
	"testing"

	"m31labs.dev/selena/ir"
	"m31labs.dev/selena/wgslcheck"
)

func tileTestSurfaceModule() ir.Module {
	body := make([]ir.Stmt, 0, len(ir.SurfaceFields))
	outputs := make([]string, 0, len(ir.SurfaceFields))
	for _, field := range ir.SurfaceFields {
		name := "out_" + field.Name
		var value ir.Expr = ir.Lit{Value: 0.5}
		if field.Type == ir.Vec3 {
			value = ir.Construct{Type: ir.Vec3, Args: []ir.Expr{
				ir.Lit{Value: 0.2}, ir.Lit{Value: 0.4}, ir.Lit{Value: 0.6},
			}}
		}
		body = append(body, ir.Stmt{Target: name, Type: field.Type, Value: value})
		outputs = append(outputs, name)
	}
	return ir.Module{Kind: ir.KindSurface, SurfaceOutputs: outputs, Fragment: ir.Stage{Body: body}}
}

func TestEmitVisBufferTileWGSL(t *testing.T) {
	module := tileTestSurfaceModule()
	module.Capabilities = ir.CapabilityF16
	module.Uniforms = []ir.Binding{{Name: "halfParam", Type: ir.Half}}
	module.ResourceArrays = []ir.ResourceArray{{
		Name: "textures", Kind: ir.ResourceTexture2D, Count: 4, Binding: 9, DescriptorIndexing: true,
	}}

	source, err := EmitVisBufferTileWGSL(module, VisBufferTileConfig{Width: 1280, Height: 720, MaterialID: 23})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"@compute @workgroup_size(8, 8, 1)",
		"@group(3) @binding(4) var<storage, read> selenaTileCoords",
		"vis.visIDDepth.x != 23u",
		"selenaGBuffer.pixels[pixelIndex] = surface",
		"selenaHDR.pixels[pixelIndex] = vec4<f32>(surface.emissive, surface.alpha)",
		"enable f16;",
		"enable chromium_experimental_binding_array;",
		"binding_array<texture_2d<f32>, 4>",
	} {
		if !strings.Contains(source, want) {
			t.Errorf("emitted WGSL missing %q:\n%s", want, source)
		}
	}
	if result := wgslcheck.Validate(source); !result.OK() {
		t.Fatalf("wgslcheck rejected tile shader: %v\n%s", result.Err(), source)
	}
}

func TestEmitVisBufferTileWGSLRejectsInvalidInput(t *testing.T) {
	module := tileTestSurfaceModule()
	if _, err := EmitVisBufferTileWGSL(ir.Module{Kind: ir.KindMesh}, VisBufferTileConfig{Width: 8, Height: 8}); err == nil {
		t.Fatal("accepted a non-surface module")
	}
	if _, err := EmitVisBufferTileWGSL(module, VisBufferTileConfig{Height: 8}); err == nil {
		t.Fatal("accepted a zero width")
	}
	if _, err := EmitVisBufferTileWGSL(module, VisBufferTileConfig{Width: 8, Height: 8, TileCoordsBinding: 5, VisBufferBinding: 5}); err == nil {
		t.Fatal("accepted overlapping storage bindings")
	}
}

func TestWGSLComputeSurfaceSamplesUseLevelZero(t *testing.T) {
	hook := "let c = textureSample(tex, texSampler, vec2<f32>(0.0));"
	got := wgslComputeTextureSamples(hook)
	if !strings.Contains(got, "textureSampleLevel(tex, texSampler, vec2<f32>(0.0), 0.0)") {
		t.Fatalf("compute sample was not made explicit-LOD: %s", got)
	}
}
