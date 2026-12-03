precision mediump float;
varying vec2 v_uv;

uniform sampler2D _sceneColor;
uniform sampler2D _sceneDepth;
uniform sampler2D glow;
uniform sampler2D mask;
uniform sampler2D gains;
uniform highp vec2 _texSize_gains;
uniform float intensity;

void main() {
  vec4 hdr = texture2D(_sceneColor, v_uv);
  vec3 bloom = texture2D(glow, v_uv).rgb;
  float weight = (texture2D(mask, v_uv).r * intensity);
  vec2 dims = _texSize_gains;
  int ix = int(min(floor((v_uv.x * dims.x)), (dims.x - 1.0)));
  float gain = texture2D(gains, (vec2(ix, 0) + 0.5) / _texSize_gains).r;
  gl_FragColor = vec4((hdr.rgb + ((bloom * weight) * gain)), hdr.a);
}
