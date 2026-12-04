attribute vec3 position;
attribute vec2 uv;
attribute vec2 offset;
uniform mat4 mvp;
uniform mat3 normalMatrix;
varying vec2 spriteUV;

void main() {
  spriteUV = uv;
  gl_Position = (mvp * vec4((position + vec3(offset, 0.0)), 1.0));
}
