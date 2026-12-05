#include <metal_stdlib>
using namespace metal;

struct Uniforms {
  float4x4 mvp;
  float3x3 normalMatrix;
  float4 tint;
  float4 weights[4];
  float4 offsets[3];
};

struct VertexIn {
  float3 position [[attribute(0)]];
};

struct VertexOut {
  float4 position [[position]];
};

vertex VertexOut vertexMain(VertexIn in [[stage_in]], constant Uniforms& u [[buffer(0)]]) {
  VertexOut out;
  out.position = (u.mvp * float4(in.position, 1.0));
  return out;
}

fragment float4 fragmentMain(VertexOut in [[stage_in]], constant Uniforms& u [[buffer(0)]]) {
  float4 acc = u.tint;
  for (int i = 0; (i < 3); i = (i + 1)) {
    float2 o = u.offsets[i].xy;
    acc = (acc + float4(o.x, o.y, u.weights[i].x, 0.0));
  }
  return float4(acc.rgb, 1.0);
}
