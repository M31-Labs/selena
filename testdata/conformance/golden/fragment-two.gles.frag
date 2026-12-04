#version 300 es
precision highp float;
precision highp int;
in vec2 v_uv;
layout(location = 0) out vec4 selenaTarget0;
layout(location = 1) out vec2 selenaTarget1;

struct SelenaFragment {
  vec4 albedo;
  vec2 normal;
};

SelenaFragment selenaFragmentResult(vec4 value0, vec2 value1) {
  return SelenaFragment(value0, value1);
}

SelenaFragment selenaFragmentBody() {
  vec2 uv = v_uv;
  return selenaFragmentResult(vec4(uv, 0.25, 1.0), uv);
}

void main() {
  SelenaFragment selenaFragmentValue = selenaFragmentBody();
  selenaTarget0 = selenaFragmentValue.albedo;
  selenaTarget1 = selenaFragmentValue.normal;
}
