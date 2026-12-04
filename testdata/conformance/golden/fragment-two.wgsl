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
  @location(1) normal : vec2<f32>,
};

fn selenaFragmentResult(value0 : vec4<f32>, value1 : vec2<f32>) -> SelenaFragment {
  return SelenaFragment(value0, value1);
}

@fragment fn fragmentMain(in : ScreenInput) -> SelenaFragment {
  let uv = in.v_uv;
  return selenaFragmentResult(vec4<f32>(uv, 0.25, 1.0), uv);
}
