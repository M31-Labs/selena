@group(0) @binding(1) var atlas : texture_2d<f32>;
@group(0) @binding(2) var atlasSampler : sampler;

struct ScreenOutput {
  @builtin(position) position : vec4<f32>,
  @location(0) v_uv           : vec2<f32>,
};

const _screenPositions = array<vec2<f32>, 3>(
  vec2<f32>(-1.0, -1.0),
  vec2<f32>( 3.0, -1.0),
  vec2<f32>(-1.0,  3.0),
);
const _screenUVs = array<vec2<f32>, 3>(
  vec2<f32>(0.0, 1.0),
  vec2<f32>(2.0, 1.0),
  vec2<f32>(0.0, -1.0),
);

@vertex fn vertexMain(@builtin(vertex_index) vi : u32) -> ScreenOutput {
  var out : ScreenOutput;
  out.position = vec4<f32>(_screenPositions[vi], 0.0, 1.0);
  out.v_uv     = _screenUVs[vi];
  return out;
}

struct ScreenInput {
  @location(0) v_uv : vec2<f32>,
};

struct SelenaFragment {
  @location(0) albedo : vec4<f32>,
  @location(1) auxiliary : vec4<f32>,
  @location(2) materialData : vec2<f32>,
  @builtin(frag_depth) pixelDepth : f32,
};

fn selenaFragmentResult(value0 : vec4<f32>, value1 : vec4<f32>, value2 : vec2<f32>, value3 : f32) -> SelenaFragment {
  return SelenaFragment(value0, value1, value2, value3);
}

@fragment fn fragmentMain(in : ScreenInput) -> SelenaFragment {
  let pixel = textureSample(atlas, atlasSampler, in.v_uv);
  if ((pixel.a == 0.0)) {
    discard;
  }
  if ((pixel.a < 0.5)) {
    return selenaFragmentResult(pixel, pixel, in.v_uv, pixel.a);
  }
  return selenaFragmentResult(pixel, vec4<f32>(pixel.a, 0.0, 0.5, 0.5), in.v_uv, pixel.a);
}
