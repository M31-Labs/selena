#extension GL_EXT_draw_buffers : require
#ifdef GL_FRAGMENT_PRECISION_HIGH
precision highp float;
precision highp int;
#else
precision mediump float;
precision mediump int;
#endif
varying vec2 v_uv;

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
  gl_FragData[0] = selenaFragmentValue.albedo;
  gl_FragData[1] = vec4(selenaFragmentValue.normal, 0.0, 1.0);
}
