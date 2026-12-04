#extension GL_EXT_draw_buffers : require
#extension GL_EXT_frag_depth : require
#ifdef GL_FRAGMENT_PRECISION_HIGH
precision highp float;
precision highp int;
#else
precision mediump float;
precision mediump int;
#endif
varying vec2 v_uv;
uniform sampler2D atlas;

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
  vec4 pixel = texture2D(atlas, v_uv);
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
  gl_FragData[0] = selenaFragmentValue.albedo;
  gl_FragData[1] = selenaFragmentValue.auxiliary;
  gl_FragData[2] = vec4(selenaFragmentValue.materialData, 0.0, 1.0);
  gl_FragDepthEXT = selenaFragmentValue.pixelDepth;
}
