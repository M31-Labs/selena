struct Uniforms {
  mvp : mat4x4<f32>,
  normalMatrix : mat3x3<f32>,
};
@group(0) @binding(0) var<uniform> u : Uniforms;

struct VertexInput {
  @location(0) position : vec3<f32>,
  @location(1) uv : vec2<f32>,
  @location(2) offset : vec2<f32>,
};

struct VertexOutput {
  @builtin(position) position : vec4<f32>,
  @location(0) spriteUV : vec2<f32>,
};

@vertex
fn vertexMain(in : VertexInput) -> VertexOutput {
  var out : VertexOutput;
  out.spriteUV = in.uv;
  out.position = (u.mvp * vec4<f32>((in.position + vec3<f32>(in.offset, 0.0)), 1.0));
  return out;
}

struct SelenaFragment {
  @location(0) albedo : vec4<f32>,
  @builtin(frag_depth) pixelDepth : f32,
};

fn selenaFragmentResult(value0 : vec4<f32>, value1 : f32) -> SelenaFragment {
  return SelenaFragment(value0, value1);
}

@fragment
fn fragmentMain(in : VertexOutput) -> SelenaFragment {
  let coords = in.spriteUV;
  for (var i : i32 = 0i; (i < 2i); i = (i + 1i)) {
    if ((coords.x < (f32(i) * 0.25))) {
      return selenaFragmentResult(vec4<f32>(coords, 0.5, 1.0), 0.25);
    }
  }
  return selenaFragmentResult(vec4<f32>(coords, 0.5, 1.0), 0.75);
}
