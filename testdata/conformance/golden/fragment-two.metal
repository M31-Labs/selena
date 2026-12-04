#include <metal_stdlib>
using namespace metal;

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

struct SelenaFragment {
  float4 albedo [[color(0)]];
  float2 normal [[color(1)]];
};

SelenaFragment selenaFragmentResult(float4 value0, float2 value1) {
  return SelenaFragment{value0, value1};
}

fragment SelenaFragment fragmentMain(ScreenOut in [[stage_in]]) {
  float2 uv = in.v_uv;
  return selenaFragmentResult(float4(uv, 0.25, 1.0), uv);
}
