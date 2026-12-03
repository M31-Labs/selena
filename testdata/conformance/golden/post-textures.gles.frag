#version 300 es
precision highp float;
precision highp int;
in vec2 v_uv;

uniform sampler2D _sceneColor;
uniform sampler2D _sceneDepth;
uniform sampler2D glow;
uniform sampler2D mask;
uniform sampler2D gains;
uniform float intensity;
out vec4 fragColor;

void main() {
  vec4 hdr = texture(_sceneColor, v_uv);
  vec3 bloom = texture(glow, v_uv).rgb;
  float weight = (texture(mask, v_uv).r * intensity);
  vec2 dims = vec2(textureSize(gains, 0));
  int ix = int(min(floor((v_uv.x * dims.x)), (dims.x - 1.0)));
  float gain = texelFetch(gains, ivec2(ix, 0), 0).r;
  fragColor = vec4((hdr.rgb + ((bloom * weight) * gain)), hdr.a);
}
