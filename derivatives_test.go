package selena

import (
	"fmt"
	"strings"
	"testing"

	"m31labs.dev/selena/emit/gles"
	"m31labs.dev/selena/emit/glsl"
	"m31labs.dev/selena/emit/metal"
	"m31labs.dev/selena/emit/wgsl"
	"m31labs.dev/selena/ir"
	"m31labs.dev/selena/mslcheck"
	"m31labs.dev/selena/wgslcheck"
)

func TestDerivativeOpsValidateAndEmitNames(t *testing.T) {
	ops := []struct {
		op                ir.DerivativeOp
		wgsl, metal, glsl string
	}{
		{ir.DPDX, "dpdx", "dfdx", "dFdx"},
		{ir.DPDY, "dpdy", "dfdy", "dFdy"},
		{ir.FWidth, "fwidth", "fwidth", "fwidth"},
		{ir.NormalFromHeight, "normalFromHeight", "normalFromHeight", "normalFromHeight"},
		{ir.DisplaceNormal, "displaceNormal", "displaceNormal", "displaceNormal"},
	}
	for _, tc := range ops {
		if err := ir.ValidateDerivativeOp(tc.op); err != nil {
			t.Errorf("ValidateDerivativeOp(%q): %v", tc.op, err)
		}
		for _, emit := range []struct {
			name string
			fn   func(ir.DerivativeOp) (string, error)
			want string
		}{
			{"WGSL", wgsl.EmitDerivativeOp, tc.wgsl},
			{"Metal", metal.EmitDerivativeOp, tc.metal},
			{"GLSL", glsl.EmitDerivativeOp, tc.glsl},
			{"GLES", gles.EmitDerivativeOp, tc.glsl},
		} {
			got, err := emit.fn(tc.op)
			if err != nil || got != emit.want {
				t.Errorf("%s EmitDerivativeOp(%q) = %q, %v; want %q", emit.name, tc.op, got, err, emit.want)
			}
		}
	}
	if err := ir.ValidateDerivativeOp("unknown"); err == nil {
		t.Fatal("ValidateDerivativeOp accepted an unknown operation")
	}
	if _, err := wgsl.EmitDerivativeOp("unknown"); err == nil {
		t.Fatal("WGSL emitter accepted an unknown operation")
	}
}

func TestDerivativeWGSLHelpersValidate(t *testing.T) {
	helperSources := []string{wgsl.EmitNormalFromHeight(), wgsl.EmitDisplaceNormal()}
	for _, source := range helperSources {
		if result := wgslcheck.Validate(source); !result.OK() {
			t.Errorf("WGSL helper failed validation: %v\n%s", result.Errors(), source)
		}
	}

	for _, tc := range []struct {
		op   ir.DerivativeOp
		name string
	}{
		{ir.DPDX, "dpdx"},
		{ir.DPDY, "dpdy"},
		{ir.FWidth, "fwidth"},
	} {
		name, err := wgsl.EmitDerivativeOp(tc.op)
		if err != nil {
			t.Fatal(err)
		}
		snippet := fmt.Sprintf("@fragment fn derivativeCheck(@location(0) value: f32) -> @location(0) f32 { return %s(value); }", name)
		if result := wgslcheck.Validate(snippet); !result.OK() {
			t.Errorf("WGSL %s snippet failed validation: %v", tc.name, result.Errors())
		}
	}

	fullModule := strings.Join(helperSources, "\n\n") + `
@fragment fn normalCheck(@location(0) pos: vec3<f32>, @location(1) n: vec3<f32>, @location(2) h: f32) -> @location(0) vec4<f32> {
  return vec4<f32>(normalFromHeight(pos, n, h, 1.0), 1.0);
}
@fragment fn displacementCheck(@location(0) p: vec3<f32>, @location(1) t: vec3<f32>, @location(2) b: vec3<f32>) -> @location(0) vec4<f32> {
  return vec4<f32>(displaceNormal(p, t, b, 0.0, 0.1, 0.2, 0.01), 1.0);
}`
	if result := wgslcheck.Validate(fullModule); !result.OK() {
		t.Fatalf("WGSL derivative module failed validation: %v", result.Errors())
	}
}

func TestDerivativeMetalSnippetsValidate(t *testing.T) {
	header := "#include <metal_stdlib>\nusing namespace metal;\n\n"
	ops := []struct {
		op   ir.DerivativeOp
		name string
	}{
		{ir.DPDX, "dfdx"},
		{ir.DPDY, "dfdy"},
		{ir.FWidth, "fwidth"},
	}
	for i, tc := range ops {
		name, err := metal.EmitDerivativeOp(tc.op)
		if err != nil {
			t.Fatal(err)
		}
		snippet := fmt.Sprintf("fragment float4 derivativeCheck%d(float value [[user(locn0)]]) { return float4(%s(value)); }", i, name)
		compileMetalSnippet(t, header+snippet)
	}

	for _, tc := range []struct {
		helper, entry string
	}{
		{metal.EmitNormalFromHeight(), "fragment float4 normalHeightCheck(float4 position [[position]], float3 normal [[user(locn0)]], float height [[user(locn1)]]) { return float4(normalFromHeight(position.xyz, normal, height, 1.0), 1.0); }"},
		{metal.EmitDisplaceNormal(), "fragment float4 displacementCheck(float4 position [[position]], float3 tangent [[user(locn0)]], float3 bitangent [[user(locn1)]]) { return float4(displaceNormal(position.xyz, tangent, bitangent, 0.0, 0.1, 0.2, 0.01), 1.0); }"},
	} {
		compileMetalSnippet(t, header+tc.helper+"\n"+tc.entry)
	}
}

func compileMetalSnippet(t *testing.T, source string) {
	t.Helper()
	if result, err := mslcheck.Compile(source); err != nil {
		t.Fatalf("Metal snippet failed validation (skipped=%v): %v\n%s\n%s", result.Skipped, err, result.Output, source)
	}
}

func TestDerivativeGLSLAndGLESStructure(t *testing.T) {
	targets := []struct {
		name             string
		dx, dy           string
		normal, displace func() string
	}{
		{"GLSL", "dFdx", "dFdy", glsl.EmitNormalFromHeight, glsl.EmitDisplaceNormal},
		{"GLES", "dFdx", "dFdy", gles.EmitNormalFromHeight, gles.EmitDisplaceNormal},
	}
	for _, target := range targets {
		helpers := target.normal() + "\n" + target.displace()
		for _, want := range []string{
			"vec3 normalFromHeight(vec3 worldPos, vec3 worldNormal, float height, float strength)",
			"vec3 displaceNormal(vec3 p, vec3 tangent, vec3 bitangent, float h0, float hU, float hV, float eps)",
			target.dx + "(worldPos)", target.dy + "(worldPos)",
			"normalize(cross(pU - p0, pV - p0))",
		} {
			if !strings.Contains(helpers, want) {
				t.Errorf("%s derivative helpers missing %q", target.name, want)
			}
		}
		if strings.Contains(helpers, "float3 ") || strings.Contains(helpers, "let ") {
			t.Errorf("%s helpers are not GLSL ES syntax", target.name)
		}
	}
}
