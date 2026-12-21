package metal

import (
	"strings"
	"testing"

	"m31labs.dev/selena/ir"
	"m31labs.dev/selena/mslcheck"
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

func TestEmitVisBufferTileMetal(t *testing.T) {
	source, err := EmitVisBufferTileMetal(tileTestSurfaceModule(), VisBufferTileConfig{
		Width: 1280, Height: 720, MaterialID: 23,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"kernel void selenaVisBufferTile(",
		"device const uint2* selenaTileCoords [[buffer(4)]]",
		"device const SelenaVisPixel* selenaVisBuffer [[buffer(5)]]",
		"threadgroup_position_in_grid",
		"vis.visIDDepth.x != 23u",
		"selenaGBuffer[pixelIndex] = surface",
		"selenaHDR[pixelIndex] = float4(surface.emissive, surface.alpha)",
	} {
		if !strings.Contains(source, want) {
			t.Errorf("emitted MSL missing %q:\n%s", want, source)
		}
	}
	result, err := mslcheck.Compile(source)
	if err != nil {
		t.Fatalf("mslcheck rejected tile shader: %v\n%s", err, source)
	}
	if result.Skipped {
		t.Log("MSL compilation skipped: Apple Metal toolchain is unavailable")
	}
}

func TestEmitVisBufferTileMetalRejectsInvalidInput(t *testing.T) {
	module := tileTestSurfaceModule()
	if _, err := EmitVisBufferTileMetal(ir.Module{Kind: ir.KindMesh}, VisBufferTileConfig{Width: 8, Height: 8}); err == nil {
		t.Fatal("accepted a non-surface module")
	}
	if _, err := EmitVisBufferTileMetal(module, VisBufferTileConfig{Height: 8}); err == nil {
		t.Fatal("accepted a zero width")
	}
	if _, err := EmitVisBufferTileMetal(module, VisBufferTileConfig{Width: 8, Height: 8, TileCoordsBinding: 5, VisBufferBinding: 5}); err == nil {
		t.Fatal("accepted overlapping storage bindings")
	}
}
