precision mediump float;
uniform mat4 mvp;
uniform mat3 normalMatrix;
uniform vec4 tint;
uniform float weights[4];
uniform vec2 offsets[3];

void main() {
  vec4 acc = tint;
  for (int i = 0; (i < 3); i = (i + 1)) {
    vec2 o = offsets[i];
    acc = (acc + vec4(o.x, o.y, weights[i], 0.0));
  }
  gl_FragColor = vec4(acc.rgb, 1.0);
}
