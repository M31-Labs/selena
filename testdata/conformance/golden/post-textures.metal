#include <metal_stdlib>
using namespace metal;

struct UserUniforms {
  float intensity;
  char _selenaPad0[12];
};

struct PostOut {
  float4 pos [[position]];
  float2 v_uv;
};

vertex PostOut vertexMain(uint vid [[vertex_id]]) {
  const float2 pos[3] = { {-1,-1},{3,-1},{-1,3} };
  const float2 uvs[3] = { {0,1},{2,1},{0,-1} };
  PostOut out;
  out.pos  = float4(pos[vid], 0, 1);
  out.v_uv = uvs[vid];
  return out;
}

fragment float4 fragmentMain(PostOut in [[stage_in]], texture2d<float> _sceneColorTex [[texture(0)]], sampler _sceneColorSamp [[sampler(0)]], depth2d<float> _sceneDepthTex [[texture(2)]], sampler _sceneDepthSamp [[sampler(2)]], texture2d<float> glow [[texture(3)]], sampler glowSampler [[sampler(3)]], texture2d<float> mask [[texture(4)]], sampler maskSampler [[sampler(4)]], texture2d<float> gains [[texture(5)]], sampler gainsSampler [[sampler(5)]], constant UserUniforms& u [[buffer(1)]]) {
  float4 hdr = _sceneColorTex.sample(_sceneColorSamp, in.v_uv);
  float3 bloom = glow.sample(glowSampler, in.v_uv).rgb;
  float weight = (mask.sample(maskSampler, in.v_uv).r * u.intensity);
  float2 dims = float2(gains.get_width(), gains.get_height());
  int ix = int(min(floor((in.v_uv.x * dims.x)), (dims.x - 1.0)));
  float gain = gains.read(uint2(ix, 0), 0).r;
  return float4((hdr.rgb + ((bloom * weight) * gain)), hdr.a);
}
