#version 300 es
in vec3 position;
in vec3 normal;
in vec2 uv;
uniform mat4 mvp;
uniform mat3 normalMatrix;
uniform vec3 leafColor;
uniform vec3 backColor;
uniform float stiffness;
uniform float thickness;
uniform vec3 cameraPos;
uniform vec3 ambient;
uniform vec4 fog;
uniform float lightCount;
uniform vec4 wind;
uniform vec4 windGust;
uniform vec4 lights[32];
out vec3 worldPos;
out vec3 worldNormal;
out vec2 leafUV;

void main() {
  vec3 selenaLib91 = position;
  float selenaLib92 = uv.y;
  float selenaLib93 = stiffness;
  vec4 selenaLib94 = wind;
  vec4 selenaLib95 = windGust;
  vec3 selenaLib96 = selenaLib91;
  vec4 selenaLib97 = selenaLib94;
  vec4 selenaLib98 = selenaLib95;
  float selenaLib99 = max(selenaLib98.y, 1.0);
  float selenaLib100 = ((selenaLib96.x * selenaLib97.x) + (selenaLib96.z * selenaLib97.y));
  float selenaLib101 = ((selenaLib96.x * selenaLib97.y) - (selenaLib96.z * selenaLib97.x));
  float selenaLib102 = (0.35 * sin(((selenaLib101 * 6.2831855) / (selenaLib99 * 1.7))));
  float selenaLib103 = ((((selenaLib100 - (selenaLib98.z * selenaLib97.w)) * 6.2831855) / selenaLib99) + selenaLib102);
  float selenaLib104 = (1.0 + (selenaLib98.x * sin(selenaLib103)));
  float selenaLib105 = ((clamp((selenaLib94.z / 10.0), 0.0, 1.5) * selenaLib104) / max(selenaLib93, 0.05));
  float selenaLib106 = (sin((((selenaLib94.w * selenaLib95.w) * 6.2831855) + dot(selenaLib91.xz, vec2(0.37, 0.61)))) * 0.25);
  float selenaLib107 = (((selenaLib92 * selenaLib92) * selenaLib105) * (1.0 + selenaLib106));
  vec3 selenaLib108 = vec3(((selenaLib94.x * selenaLib107) * 0.3), ((-(selenaLib107 * selenaLib107)) * 0.03), ((selenaLib94.y * selenaLib107) * 0.3));
  vec3 p = (position + selenaLib108);
  worldPos = p;
  worldNormal = (normalMatrix * normal);
  leafUV = uv;
  gl_Position = (mvp * vec4(p, 1.0));
}
