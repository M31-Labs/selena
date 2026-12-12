struct Uniforms {
  weights : array<vec4<f32>, 4>,
  offsets : array<vec4<f32>, 3>,
};
@group(0) @binding(0) var<uniform> u : Uniforms;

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

@fragment fn fragmentMain(in : ScreenInput) -> @location(0) vec4<f32> {
  var sum : f32 = 0.0;
  for (var i : i32 = 0i; (i < 3i); i = (i + 1i)) {
    sum = (sum + (u.weights[i].x * u.offsets[i].xy.x));
  }
  return vec4<f32>(vec3<f32>(sum, u.offsets[2i].xy.y, u.weights[3i].x), 1.0);
}
