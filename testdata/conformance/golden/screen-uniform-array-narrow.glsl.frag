#ifdef GL_FRAGMENT_PRECISION_HIGH
precision highp float;
precision highp int;
#else
precision mediump float;
precision mediump int;
#endif
uniform float weights[4];
uniform vec2 offsets[3];
varying vec2 v_uv;

void main() {
  float sum = 0.0;
  for (int i = 0; (i < 3); i = (i + 1)) {
    sum = (sum + (weights[i] * offsets[i].x));
  }
  gl_FragColor = vec4(vec3(sum, offsets[2].y, weights[3]), 1.0);
}
