#extension GL_EXT_draw_buffers : require
#extension GL_EXT_frag_depth : require
precision mediump float;
uniform mat4 mvp;
uniform mat3 normalMatrix;
varying vec2 spriteUV;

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
  gl_FragData[0] = selenaFragmentValue.albedo;
  gl_FragDepthEXT = selenaFragmentValue.pixelDepth;
}
