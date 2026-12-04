#version 300 es
precision highp float;
precision highp int;
in vec2 v_uv;
uniform sampler2D atlas;
layout(location = 0) out vec4 selenaTarget0;
layout(location = 1) out vec4 selenaTarget1;
layout(location = 2) out vec2 selenaTarget2;

struct SelenaFragment {
  vec4 albedo;
  vec4 auxiliary;
  vec2 materialData;
  float pixelDepth;
};

SelenaFragment selenaFragmentResult(vec4 value0, vec4 value1, vec2 value2, float value3) {
  return SelenaFragment(value0, value1, value2, value3);
}

SelenaFragment selenaFragmentBody() {
  vec4 pixel = texture(atlas, v_uv);
  if ((pixel.a == 0.0)) {
    discard;
  }
  if ((pixel.a < 0.5)) {
    return selenaFragmentResult(pixel, pixel, v_uv, pixel.a);
  }
  return selenaFragmentResult(pixel, vec4(pixel.a, 0.0, 0.5, 0.5), v_uv, pixel.a);
}

void main() {
  SelenaFragment selenaFragmentValue = selenaFragmentBody();
  selenaTarget0 = selenaFragmentValue.albedo;
  selenaTarget1 = selenaFragmentValue.auxiliary;
  selenaTarget2 = selenaFragmentValue.materialData;
  gl_FragDepth = selenaFragmentValue.pixelDepth;
}
