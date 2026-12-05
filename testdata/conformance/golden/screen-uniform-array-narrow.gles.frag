#version 300 es
precision highp float;
precision highp int;
uniform float weights[4];
uniform vec2 offsets[3];
in vec2 v_uv;
out vec4 fragColor;

void main() {
  float sum = 0.0;
  for (int i = 0; (i < 3); i = (i + 1)) {
    sum = (sum + (weights[i] * offsets[i].x));
  }
  fragColor = vec4(vec3(sum, offsets[2].y, weights[3]), 1.0);
}
