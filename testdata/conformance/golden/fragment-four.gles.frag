#version 300 es
precision highp float;
precision highp int;
uniform mat4 mvp;
uniform mat3 normalMatrix;
in vec2 vUv;
layout(location = 3) out float selenaTarget3;
layout(location = 0) out vec2 selenaTarget0;
layout(location = 2) out vec3 selenaTarget2;
layout(location = 1) out vec4 selenaTarget1;

struct SelenaFragment {
  float coverage;
  vec2 motion;
  vec3 radiance;
  vec4 metadata;
};

SelenaFragment selenaFragmentResult(float value0, vec2 value1, vec3 value2, vec4 value3) {
  return SelenaFragment(value0, value1, value2, value3);
}

SelenaFragment selenaFragmentBody() {
  vec2 coords = vUv;
  if ((coords.x < 0.1)) {
    return selenaFragmentResult(0.0, coords, vec3(0.0, 0.0, 0.0), vec4(0.0, 0.0, 0.0, 0.0));
  }
  return selenaFragmentResult(1.0, coords, vec3(coords.x, coords.y, 0.5), vec4(0.2, 0.3, 0.4, 0.5));
}

void main() {
  SelenaFragment selenaFragmentValue = selenaFragmentBody();
  selenaTarget3 = selenaFragmentValue.coverage;
  selenaTarget0 = selenaFragmentValue.motion;
  selenaTarget2 = selenaFragmentValue.radiance;
  selenaTarget1 = selenaFragmentValue.metadata;
}
