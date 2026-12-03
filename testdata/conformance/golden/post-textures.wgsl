@group(0) @binding(0) var _sceneColorTex  : texture_2d<f32>;
@group(0) @binding(1) var _sceneColorSamp : sampler;
@group(0) @binding(2) var _sceneDepthTex  : texture_depth_2d;
@group(0) @binding(3) var _sceneDepthSamp : sampler;

struct UserUniforms {
  intensity : f32,
};
@group(0) @binding(4) var<uniform> u : UserUniforms;
@group(0) @binding(5) var glow : texture_2d<f32>;
@group(0) @binding(6) var glowSampler : sampler;
@group(0) @binding(7) var mask : texture_2d<f32>;
@group(0) @binding(8) var maskSampler : sampler;
@group(0) @binding(9) var gains : texture_2d<f32>;
@group(0) @binding(10) var gainsSampler : sampler;

struct PostOutput {
  @builtin(position) pos : vec4<f32>,
  @location(0) v_uv      : vec2<f32>,
};

const _postPositions = array<vec2<f32>, 3>(
  vec2<f32>(-1.0, -1.0),
  vec2<f32>( 3.0, -1.0),
  vec2<f32>(-1.0,  3.0),
);
const _postUVs = array<vec2<f32>, 3>(
  vec2<f32>(0.0, 1.0),
  vec2<f32>(2.0, 1.0),
  vec2<f32>(0.0, -1.0),
);

@vertex fn vertexMain(@builtin(vertex_index) vi : u32) -> PostOutput {
  var out : PostOutput;
  out.pos  = vec4<f32>(_postPositions[vi], 0.0, 1.0);
  out.v_uv = _postUVs[vi];
  return out;
}

struct PostInput {
  @location(0) v_uv : vec2<f32>,
};

@fragment fn fragmentMain(in : PostInput) -> @location(0) vec4<f32> {
  let hdr = textureSample(_sceneColorTex, _sceneColorSamp, in.v_uv);
  let bloom = textureSample(glow, glowSampler, in.v_uv).rgb;
  let weight = (textureSample(mask, maskSampler, in.v_uv).r * u.intensity);
  let dims = vec2<f32>(textureDimensions(gains));
  let ix = i32(min(floor((in.v_uv.x * dims.x)), (dims.x - 1.0)));
  let gain = textureLoad(gains, vec2<i32>(ix, 0i), 0).r;
  return vec4<f32>((hdr.rgb + ((bloom * weight) * gain)), hdr.a);
}
