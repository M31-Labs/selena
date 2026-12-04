#extension GL_EXT_draw_buffers : require
precision mediump float;
uniform mat4 mvp;
uniform mat3 normalMatrix;
varying vec2 vUv;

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
  gl_FragData[3] = vec4(selenaFragmentValue.coverage, 0.0, 0.0, 1.0);
  gl_FragData[0] = vec4(selenaFragmentValue.motion, 0.0, 1.0);
  gl_FragData[2] = vec4(selenaFragmentValue.radiance, 1.0);
  gl_FragData[1] = selenaFragmentValue.metadata;
}
