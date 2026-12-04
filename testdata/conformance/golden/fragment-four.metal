#include <metal_stdlib>
using namespace metal;

struct Uniforms {
  float4x4 mvp;
  float3x3 normalMatrix;
};

struct VertexIn {
  float3 position [[attribute(0)]];
  float2 uv [[attribute(1)]];
};

struct VertexOut {
  float4 position [[position]];
  float2 vUv;
};

vertex VertexOut vertexMain(VertexIn in [[stage_in]], constant Uniforms& u [[buffer(0)]]) {
  VertexOut out;
  out.vUv = in.uv;
  out.position = (u.mvp * float4(in.position, 1.0));
  return out;
}

struct SelenaFragment {
  float coverage [[color(3)]];
  float2 motion [[color(0)]];
  float3 radiance [[color(2)]];
  float4 metadata [[color(1)]];
};

SelenaFragment selenaFragmentResult(float value0, float2 value1, float3 value2, float4 value3) {
  return SelenaFragment{value0, value1, value2, value3};
}

fragment SelenaFragment fragmentMain(VertexOut in [[stage_in]], constant Uniforms& u [[buffer(0)]]) {
  float2 coords = in.vUv;
  if ((coords.x < 0.1)) {
    return selenaFragmentResult(0.0, coords, float3(0.0, 0.0, 0.0), float4(0.0, 0.0, 0.0, 0.0));
  }
  return selenaFragmentResult(1.0, coords, float3(coords.x, coords.y, 0.5), float4(0.2, 0.3, 0.4, 0.5));
}
