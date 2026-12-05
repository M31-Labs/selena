#include <metal_stdlib>
using namespace metal;

struct Uniforms {
  float4 weights[4];
  float4 offsets[3];
};

struct ScreenOut {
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

fragment float4 fragmentMain(ScreenOut in [[stage_in]], constant Uniforms& u [[buffer(0)]]) {
  float sum = 0.0;
  for (int i = 0; (i < 3); i = (i + 1)) {
    sum = (sum + (u.weights[i].x * u.offsets[i].xy.x));
  }
  return float4(float3(sum, u.offsets[2].xy.y, u.weights[3].x), 1.0);
}
