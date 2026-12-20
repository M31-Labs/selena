package metal

import (
	"fmt"
	"strings"

	"m31labs.dev/selena/emit/internal"
	"m31labs.dev/selena/ir"
)

// NormalizeClipZForMetal maps a GL normalized-device-coordinate clip-space z
// value from [-1, 1] to Metal's [0, 1] depth range. Apply it to z / w (NDC),
// or equivalently transform clip-space coordinates as z' = (z + w) / 2.
// It is an opt-in helper: emitScreen's default vertex output is unchanged.
func NormalizeClipZForMetal(z float32) float32 {
	return (z + 1) * 0.5
}

// Buffer and texture indices follow a mesh material: Uniforms at [[buffer(0)]]
// (only when the material has uniforms), texture i at [[texture(i)]] with its
// sampler at [[sampler(i)]]. The vertex stage is a fullscreen triangle drawn
// with drawPrimitives(.triangle, 0, 3) and no vertex buffers. v_uv is 0..1
// across the viewport the host sets, origin at the top left.
func emitScreen(m ir.Module) (string, error) {
	var b strings.Builder
	b.WriteString("#include <metal_stdlib>\nusing namespace metal;\n\n")

	hasUniforms := len(m.Uniforms) > 0 || len(m.ArrayUniforms) > 0
	if hasUniforms {
		if err := writeUniformStruct(&b, "Uniforms", m); err != nil {
			return "", err
		}
	}

	b.WriteString(`struct ScreenOut {
  float4 position [[position]];
  float2 v_uv;
};

vertex ScreenOut vertexMain(uint vid [[vertex_id]]) {
  const float2 pos[3] = { {-1,-1},{3,-1},{-1,3} };
  const float2 uvs[3] = { {0,1},{2,1},{0,-1} };
  ScreenOut out;
  out.position = float4(pos[vid], 0, 1);
  out.v_uv     = uvs[vid];
  return out;
}

`)

	fs := qualified(m, true)
	fs.TypedUintLiterals = ir.NeedsTypedUintLiterals(m)
	fragType := "float4"
	if len(m.FragmentOutputs) > 0 {
		internal.WriteFragmentResult(&b, m, fs, "metal")
		fragType = "SelenaFragment"
	}
	fragSig := "fragment " + fragType + " fragmentMain(ScreenOut in [[stage_in]]"
	if hasUniforms {
		fragSig += ", constant Uniforms& u [[buffer(0)]]"
	}
	for i, t := range m.Textures {
		fragSig += fmt.Sprintf(", %s %s [[texture(%d)]], sampler %sSampler [[sampler(%d)]]", metalTextureType(t), t.Name, i, t.Name, i)
	}
	b.WriteString(fragSig + ") {\n")
	internal.EmitStmtList(&b, m.Fragment.Body, fs, "  ", false)
	fmt.Fprintf(&b, "  return %s;\n}\n", ir.Print(m.Fragment.Output, fs))
	return b.String(), nil
}
