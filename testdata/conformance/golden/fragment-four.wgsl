struct Uniforms {
  mvp : mat4x4<f32>,
  normalMatrix : mat3x3<f32>,
};
@group(0) @binding(0) var<uniform> u : Uniforms;

struct VertexInput {
  @location(0) position : vec3<f32>,
  @location(1) uv : vec2<f32>,
};

struct VertexOutput {
  @builtin(position) position : vec4<f32>,
  @location(0) vUv : vec2<f32>,
};

@vertex
fn vertexMain(in : VertexInput) -> VertexOutput {
  var out : VertexOutput;
  out.vUv = in.uv;
  out.position = (u.mvp * vec4<f32>(in.position, 1.0));
  return out;
}

struct SelenaFragment {
  @location(3) coverage : f32,
  @location(0) motion : vec2<f32>,
  @location(2) radiance : vec3<f32>,
  @location(1) metadata : vec4<f32>,
};

fn selenaFragmentResult(value0 : f32, value1 : vec2<f32>, value2 : vec3<f32>, value3 : vec4<f32>) -> SelenaFragment {
  return SelenaFragment(value0, value1, value2, value3);
}

@fragment
fn fragmentMain(in : VertexOutput) -> SelenaFragment {
  let coords = in.vUv;
  if ((coords.x < 0.1)) {
    return selenaFragmentResult(0.0, coords, vec3<f32>(0.0, 0.0, 0.0), vec4<f32>(0.0, 0.0, 0.0, 0.0));
  }
  return selenaFragmentResult(1.0, coords, vec3<f32>(coords.x, coords.y, 0.5), vec4<f32>(0.2, 0.3, 0.4, 0.5));
}
