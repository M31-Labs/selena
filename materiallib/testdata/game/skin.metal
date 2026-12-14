#include <metal_stdlib>
using namespace metal;

struct Uniforms {
  float4x4 mvp;
  float3x3 normalMatrix;
  packed_float3 albedo;
  char _selenaPad0[4];
  packed_float3 scatter;
  float wrap;
  float thickness;
  char _selenaPad1[12];
  packed_float3 cameraPos;
  char _selenaPad2[4];
  packed_float3 ambient;
  char _selenaPad3[4];
  float4 fog;
  float lightCount;
  char _selenaPad4[12];
  float4 lights[32];
};

struct VertexIn {
  float3 position [[attribute(0)]];
  float3 normal [[attribute(1)]];
};

struct VertexOut {
  float4 position [[position]];
  float3 vWorldNormal;
  float3 vWorldPos;
};

vertex VertexOut vertexMain(VertexIn in [[stage_in]], constant Uniforms& u [[buffer(0)]]) {
  VertexOut out;
  out.vWorldNormal = normalize((u.normalMatrix * in.normal));
  out.vWorldPos = in.position;
  out.position = (u.mvp * float4(in.position, 1.0));
  return out;
}

fragment float4 fragmentMain(VertexOut in [[stage_in]], constant Uniforms& u [[buffer(0)]]) {
  float3 n = normalize(in.vWorldNormal);
  float3 v = normalize((float3(u.cameraPos) - in.vWorldPos));
  float3 lit = (float3(u.ambient) * float3(u.albedo));
  for (int i = 0; (i < 8); i = (i + 1)) {
    int selenaLib0 = i;
    float3 selenaLib1 = in.vWorldPos;
    float4 selenaLib2 = u.lights[(selenaLib0 * 4)];
    float4 selenaLib3 = u.lights[((selenaLib0 * 4) + 1)];
    float3 selenaLib4 = (selenaLib2.xyz - selenaLib1);
    bool selenaLib5 = ((selenaLib2.w == 2.0) || (selenaLib2.w == 3.0));
    float3 selenaLib6 = (selenaLib5 ? (selenaLib4 / max(length(selenaLib4), 0.0001)) : normalize(((-selenaLib3.xyz) + float3(0.0, 0.000001, 0.0))));
    float3 l = selenaLib6;
    int selenaLib7 = i;
    float3 selenaLib8 = n;
    float3 selenaLib9 = in.vWorldPos;
    float4 selenaLib10 = u.lights[(selenaLib7 * 4)];
    float4 selenaLib11 = u.lights[((selenaLib7 * 4) + 1)];
    float4 selenaLib12 = u.lights[((selenaLib7 * 4) + 2)];
    float4 selenaLib13 = u.lights[((selenaLib7 * 4) + 3)];
    float3 selenaLib14 = (selenaLib10.xyz - selenaLib9);
    float selenaLib15 = length(selenaLib14);
    float selenaLib16 = (selenaLib15 / max(selenaLib11.w, 0.0001));
    float selenaLib17 = (selenaLib16 * selenaLib16);
    float selenaLib18 = clamp((1.0 - (selenaLib17 * selenaLib17)), 0.0, 1.0);
    float selenaLib19 = ((selenaLib18 * selenaLib18) / max((selenaLib15 * selenaLib15), 0.0001));
    float selenaLib20 = (1.0 / max(pow(max(selenaLib15, 0.0001), selenaLib12.w), 0.0001));
    float selenaLib21 = (((selenaLib10.w == 2.0) || (selenaLib10.w == 3.0)) ? ((selenaLib11.w > 0.0) ? selenaLib19 : selenaLib20) : 1.0);
    float3 selenaLib22 = (((selenaLib10.w == 2.0) || (selenaLib10.w == 3.0)) ? (selenaLib14 / max(selenaLib15, 0.0001)) : normalize(((-selenaLib11.xyz) + float3(0.0, 0.000001, 0.0))));
    float selenaLib23 = dot((-selenaLib22), normalize((selenaLib11.xyz + float3(0.0, 0.000001, 0.0))));
    float selenaLib24 = ((selenaLib10.w == 3.0) ? smoothstep(selenaLib13.x, selenaLib13.y, selenaLib23) : 1.0);
    float3 selenaLib25 = ((selenaLib10.w == 4.0) ? mix(selenaLib13.xyz, selenaLib12.xyz, clamp(((selenaLib8.y * 0.5) + 0.5), 0.0, 1.0)) : selenaLib12.xyz);
    int selenaLib26 = selenaLib7;
    float selenaLib27 = ((float(selenaLib26) < u.lightCount) ? 1.0 : 0.0);
    float3 selenaLib28 = (((selenaLib25 * selenaLib21) * selenaLib24) * selenaLib27);
    float3 radiance = selenaLib28;
    float3 selenaLib29 = n;
    float3 selenaLib30 = l;
    float selenaLib31 = u.wrap;
    float selenaLib32 = clamp(((dot(selenaLib29, selenaLib30) + selenaLib31) / (1.0 + selenaLib31)), 0.0, 1.0);
    int selenaLib33 = i;
    float selenaLib34 = ((float(selenaLib33) < u.lightCount) ? 1.0 : 0.0);
    float soft = (selenaLib32 * selenaLib34);
    float3 selenaLib35 = n;
    float3 selenaLib36 = v;
    float3 selenaLib37 = l;
    float selenaLib38 = 0.3;
    float selenaLib39 = 3.0;
    float selenaLib40 = u.thickness;
    float3 selenaLib41 = normalize((selenaLib37 + (selenaLib35 * selenaLib38)));
    float selenaLib42 = (pow(clamp(dot(selenaLib36, (-selenaLib41)), 0.0, 1.0), max(selenaLib39, 1.0)) * (1.0 - clamp(selenaLib40, 0.0, 1.0)));
    int selenaLib43 = i;
    float selenaLib44 = ((float(selenaLib43) < u.lightCount) ? 1.0 : 0.0);
    float back = (selenaLib42 * selenaLib44);
    float3 selenaLib45 = n;
    float3 selenaLib46 = l;
    float3 selenaLib47 = float3(u.scatter);
    float selenaLib48 = 0.35;
    float selenaLib49 = clamp((1.0 - (abs(dot(selenaLib45, selenaLib46)) / max(selenaLib48, 0.0001))), 0.0, 1.0);
    float3 selenaLib50 = (selenaLib47 * selenaLib49);
    int selenaLib51 = i;
    float selenaLib52 = ((float(selenaLib51) < u.lightCount) ? 1.0 : 0.0);
    int selenaLib53 = i;
    float3 selenaLib54 = n;
    float3 selenaLib55 = v;
    float3 selenaLib56 = in.vWorldPos;
    float selenaLib57 = 24.0;
    int selenaLib58 = selenaLib53;
    float selenaLib59 = u.lights[(selenaLib58 * 4)].w;
    float selenaLib60 = selenaLib59;
    int selenaLib61 = selenaLib53;
    float3 selenaLib62 = selenaLib56;
    float4 selenaLib63 = u.lights[(selenaLib61 * 4)];
    float4 selenaLib64 = u.lights[((selenaLib61 * 4) + 1)];
    float3 selenaLib65 = (selenaLib63.xyz - selenaLib62);
    bool selenaLib66 = ((selenaLib63.w == 2.0) || (selenaLib63.w == 3.0));
    float3 selenaLib67 = (selenaLib66 ? (selenaLib65 / max(length(selenaLib65), 0.0001)) : normalize(((-selenaLib64.xyz) + float3(0.0, 0.000001, 0.0))));
    float3 selenaLib68 = selenaLib67;
    float3 selenaLib69 = (selenaLib68 + selenaLib55);
    float selenaLib70 = dot(selenaLib69, selenaLib69);
    float3 selenaLib71 = ((selenaLib70 > 0.00000001) ? (selenaLib69 / sqrt(selenaLib70)) : selenaLib54);
    float selenaLib72 = ((((dot(selenaLib54, selenaLib68) > 0.0) && (selenaLib60 != 0.0)) && (selenaLib60 != 4.0)) ? 1.0 : 0.0);
    float selenaLib73 = ((selenaLib57 + 8.0) / 25.1327412287);
    int selenaLib74 = selenaLib53;
    float3 selenaLib75 = selenaLib54;
    float3 selenaLib76 = selenaLib56;
    float4 selenaLib77 = u.lights[(selenaLib74 * 4)];
    float4 selenaLib78 = u.lights[((selenaLib74 * 4) + 1)];
    float4 selenaLib79 = u.lights[((selenaLib74 * 4) + 2)];
    float4 selenaLib80 = u.lights[((selenaLib74 * 4) + 3)];
    float3 selenaLib81 = (selenaLib77.xyz - selenaLib76);
    float selenaLib82 = length(selenaLib81);
    float selenaLib83 = (selenaLib82 / max(selenaLib78.w, 0.0001));
    float selenaLib84 = (selenaLib83 * selenaLib83);
    float selenaLib85 = clamp((1.0 - (selenaLib84 * selenaLib84)), 0.0, 1.0);
    float selenaLib86 = ((selenaLib85 * selenaLib85) / max((selenaLib82 * selenaLib82), 0.0001));
    float selenaLib87 = (1.0 / max(pow(max(selenaLib82, 0.0001), selenaLib79.w), 0.0001));
    float selenaLib88 = (((selenaLib77.w == 2.0) || (selenaLib77.w == 3.0)) ? ((selenaLib78.w > 0.0) ? selenaLib86 : selenaLib87) : 1.0);
    float3 selenaLib89 = (((selenaLib77.w == 2.0) || (selenaLib77.w == 3.0)) ? (selenaLib81 / max(selenaLib82, 0.0001)) : normalize(((-selenaLib78.xyz) + float3(0.0, 0.000001, 0.0))));
    float selenaLib90 = dot((-selenaLib89), normalize((selenaLib78.xyz + float3(0.0, 0.000001, 0.0))));
    float selenaLib91 = ((selenaLib77.w == 3.0) ? smoothstep(selenaLib80.x, selenaLib80.y, selenaLib90) : 1.0);
    float3 selenaLib92 = ((selenaLib77.w == 4.0) ? mix(selenaLib80.xyz, selenaLib79.xyz, clamp(((selenaLib75.y * 0.5) + 0.5), 0.0, 1.0)) : selenaLib79.xyz);
    int selenaLib93 = selenaLib74;
    float selenaLib94 = ((float(selenaLib93) < u.lightCount) ? 1.0 : 0.0);
    float3 selenaLib95 = (((selenaLib92 * selenaLib88) * selenaLib91) * selenaLib94);
    float3 selenaLib96 = (((selenaLib95 * pow(max(dot(selenaLib54, selenaLib71), 0.0), selenaLib57)) * selenaLib73) * selenaLib72);
    lit = ((lit + (radiance * (((float3(u.albedo) * soft) + (selenaLib50 * selenaLib52)) + (float3(u.scatter) * back)))) + (0.15 * selenaLib96));
  }
  float3 selenaLib97 = lit;
  float3 selenaLib98 = in.vWorldPos;
  float3 selenaLib99 = selenaLib98;
  float selenaLib100 = (length((selenaLib99 - float3(u.cameraPos))) * u.fog.w);
  float selenaLib101 = clamp(exp((-(selenaLib100 * selenaLib100))), 0.0, 1.0);
  float3 selenaLib102 = mix(u.fog.xyz, selenaLib97, selenaLib101);
  return float4(selenaLib102, 1.0);
}
