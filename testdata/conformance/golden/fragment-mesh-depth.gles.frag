#version 300 es
precision highp float;
precision highp int;
uniform mat4 mvp;
uniform mat3 normalMatrix;
in vec2 spriteUV;
layout(location = 0) out vec4 selenaTarget0;

struct SelenaFragment {
  vec4 albedo;
  float pixelDepth;
};

SelenaFragment selenaFragmentResult(vec4 value0, float value1) {
  return SelenaFragment(value0, value1);
}

SelenaFragment selenaFragmentBody() {
  vec2 coords = spriteUV;
  for (int i = 0; (i < 2); i = (i + 1)) {
    if ((coords.x < (float(i) * 0.25))) {
      return selenaFragmentResult(vec4(coords, 0.5, 1.0), 0.25);
    }
  }
  return selenaFragmentResult(vec4(coords, 0.5, 1.0), 0.75);
}

void main() {
  SelenaFragment selenaFragmentValue = selenaFragmentBody();
  selenaTarget0 = selenaFragmentValue.albedo;
  gl_FragDepth = selenaFragmentValue.pixelDepth;
}
