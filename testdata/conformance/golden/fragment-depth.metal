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
  float4 auxiliary [[color(1)]];
  float2 materialData [[color(2)]];
  float pixelDepth [[depth(any)]];
};

SelenaFragment selenaFragmentResult(float4 value0, float4 value1, float2 value2, float value3) {
  return SelenaFragment{value0, value1, value2, value3};
}

fragment SelenaFragment fragmentMain(ScreenOut in [[stage_in]], texture2d<float> atlas [[texture(0)]], sampler atlasSampler [[sampler(0)]]) {
  float4 pixel = atlas.sample(atlasSampler, in.v_uv);
  if ((pixel.a == 0.0)) {
    discard_fragment();
  }
  if ((pixel.a < 0.5)) {
    return selenaFragmentResult(pixel, pixel, in.v_uv, pixel.a);
  }
  return selenaFragmentResult(pixel, float4(pixel.a, 0.0, 0.5, 0.5), in.v_uv, pixel.a);
}
