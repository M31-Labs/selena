#include <metal_stdlib>
using namespace metal;

struct Uniforms {
  float4x4 mvp;
  float3x3 normalMatrix;
};

struct VertexIn {
  float3 position [[attribute(0)]];
  float2 uv [[attribute(1)]];
  float2 offset [[attribute(2)]];
};

struct VertexOut {
  float4 position [[position]];
  float2 spriteUV;
};

vertex VertexOut vertexMain(VertexIn in [[stage_in]], constant Uniforms& u [[buffer(0)]]) {
  VertexOut out;
  out.spriteUV = in.uv;
  out.position = (u.mvp * float4((in.position + float3(in.offset, 0.0)), 1.0));
  return out;
}

struct SelenaFragment {
  float4 albedo [[color(0)]];
  float pixelDepth [[depth(any)]];
};

SelenaFragment selenaFragmentResult(float4 value0, float value1) {
  return SelenaFragment{value0, value1};
}

fragment SelenaFragment fragmentMain(VertexOut in [[stage_in]], constant Uniforms& u [[buffer(0)]]) {
  float2 coords = in.spriteUV;
  for (int i = 0; (i < 2); i = (i + 1)) {
    if ((coords.x < (float(i) * 0.25))) {
      return selenaFragmentResult(float4(coords, 0.5, 1.0), 0.25);
    }
  }
  return selenaFragmentResult(float4(coords, 0.5, 1.0), 0.75);
}
