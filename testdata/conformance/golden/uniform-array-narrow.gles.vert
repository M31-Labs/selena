#version 300 es
in vec3 position;
uniform mat4 mvp;
uniform mat3 normalMatrix;
uniform vec4 tint;
uniform float weights[4];
uniform vec2 offsets[3];

void main() {
  gl_Position = (mvp * vec4(position, 1.0));
}
