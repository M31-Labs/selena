struct Uniforms {
  mvp : mat4x4<f32>,
  normalMatrix : mat3x3<f32>,
  leafColor : vec3<f32>,
  backColor : vec3<f32>,
  stiffness : f32,
  thickness : f32,
  cameraPos : vec3<f32>,
  ambient : vec3<f32>,
  fog : vec4<f32>,
  lightCount : f32,
  wind : vec4<f32>,
  windGust : vec4<f32>,
  lights : array<vec4<f32>, 32>,
};
@group(0) @binding(0) var<uniform> u : Uniforms;

struct VertexInput {
  @location(0) position : vec3<f32>,
  @location(1) normal : vec3<f32>,
  @location(2) uv : vec2<f32>,
};

struct VertexOutput {
  @builtin(position) position : vec4<f32>,
  @location(0) worldPos : vec3<f32>,
  @location(1) worldNormal : vec3<f32>,
  @location(2) leafUV : vec2<f32>,
};

@vertex
fn vertexMain(in : VertexInput) -> VertexOutput {
  var out : VertexOutput;
  let selenaLib91 = in.position;
  let selenaLib92 = in.uv.y;
  let selenaLib93 = u.stiffness;
  let selenaLib94 = u.wind;
  let selenaLib95 = u.windGust;
  let selenaLib96 = selenaLib91;
  let selenaLib97 = selenaLib94;
  let selenaLib98 = selenaLib95;
  let selenaLib99 = max(selenaLib98.y, 1.0);
  let selenaLib100 = ((selenaLib96.x * selenaLib97.x) + (selenaLib96.z * selenaLib97.y));
  let selenaLib101 = ((selenaLib96.x * selenaLib97.y) - (selenaLib96.z * selenaLib97.x));
  let selenaLib102 = (0.35 * sin(((selenaLib101 * 6.2831855) / (selenaLib99 * 1.7))));
  let selenaLib103 = ((((selenaLib100 - (selenaLib98.z * selenaLib97.w)) * 6.2831855) / selenaLib99) + selenaLib102);
  let selenaLib104 = (1.0 + (selenaLib98.x * sin(selenaLib103)));
  let selenaLib105 = ((clamp((selenaLib94.z / 10.0), 0.0, 1.5) * selenaLib104) / max(selenaLib93, 0.05));
  let selenaLib106 = (sin((((selenaLib94.w * selenaLib95.w) * 6.2831855) + dot(selenaLib91.xz, vec2<f32>(0.37, 0.61)))) * 0.25);
  let selenaLib107 = (((selenaLib92 * selenaLib92) * selenaLib105) * (1.0 + selenaLib106));
  let selenaLib108 = vec3<f32>(((selenaLib94.x * selenaLib107) * 0.3), ((-(selenaLib107 * selenaLib107)) * 0.03), ((selenaLib94.y * selenaLib107) * 0.3));
  let p = (in.position + selenaLib108);
  out.worldPos = p;
  out.worldNormal = (u.normalMatrix * in.normal);
  out.leafUV = in.uv;
  out.position = (u.mvp * vec4<f32>(p, 1.0));
  return out;
}

@fragment
fn fragmentMain(in : VertexOutput) -> @location(0) vec4<f32> {
  let v = normalize((u.cameraPos - in.worldPos));
  let selenaLib0 = normalize(in.worldNormal);
  let selenaLib1 = v;
  let selenaLib2 = select(selenaLib0, (-selenaLib0), (dot(selenaLib0, selenaLib1) < 0.0));
  let n = selenaLib2;
  var lit : vec3<f32> = ((u.ambient * u.leafColor) * (0.6 + (0.4 * in.leafUV.y)));
  for (var i : i32 = 0i; (i < 8i); i = (i + 1i)) {
    let selenaLib3 = i;
    let selenaLib4 = in.worldPos;
    let selenaLib5 = u.lights[(selenaLib3 * 4i)];
    let selenaLib6 = u.lights[((selenaLib3 * 4i) + 1i)];
    let selenaLib7 = (selenaLib5.xyz - selenaLib4);
    let selenaLib8 = ((selenaLib5.w == 2.0) || (selenaLib5.w == 3.0));
    let selenaLib9 = select(normalize(((-selenaLib6.xyz) + vec3<f32>(0.0, 0.000001, 0.0))), (selenaLib7 / max(length(selenaLib7), 0.0001)), selenaLib8);
    let l = selenaLib9;
    let selenaLib10 = n;
    let selenaLib11 = v;
    let selenaLib12 = l;
    let selenaLib13 = u.thickness;
    let selenaLib14 = selenaLib10;
    let selenaLib15 = selenaLib11;
    let selenaLib16 = selenaLib12;
    let selenaLib17 = 0.35;
    let selenaLib18 = 4.0;
    let selenaLib19 = selenaLib13;
    let selenaLib20 = normalize((selenaLib16 + (selenaLib14 * selenaLib17)));
    let selenaLib21 = (pow(clamp(dot(selenaLib15, (-selenaLib20)), 0.0, 1.0), max(selenaLib18, 1.0)) * (1.0 - clamp(selenaLib19, 0.0, 1.0)));
    let selenaLib22 = selenaLib21;
    let selenaLib23 = i;
    let selenaLib24 = select(0.0, 1.0, (f32(selenaLib23) < u.lightCount));
    let back = (selenaLib22 * selenaLib24);
    let selenaLib25 = i;
    let selenaLib26 = n;
    let selenaLib27 = in.worldPos;
    let selenaLib28 = selenaLib25;
    let selenaLib29 = u.lights[(selenaLib28 * 4i)].w;
    let selenaLib30 = selenaLib29;
    let selenaLib31 = ((selenaLib30 == 0.0) || (selenaLib30 == 4.0));
    let selenaLib32 = selenaLib25;
    let selenaLib33 = selenaLib27;
    let selenaLib34 = u.lights[(selenaLib32 * 4i)];
    let selenaLib35 = u.lights[((selenaLib32 * 4i) + 1i)];
    let selenaLib36 = (selenaLib34.xyz - selenaLib33);
    let selenaLib37 = ((selenaLib34.w == 2.0) || (selenaLib34.w == 3.0));
    let selenaLib38 = select(normalize(((-selenaLib35.xyz) + vec3<f32>(0.0, 0.000001, 0.0))), (selenaLib36 / max(length(selenaLib36), 0.0001)), selenaLib37);
    let selenaLib39 = select(max(dot(selenaLib26, selenaLib38), 0.0), 1.0, selenaLib31);
    let selenaLib40 = selenaLib25;
    let selenaLib41 = selenaLib26;
    let selenaLib42 = selenaLib27;
    let selenaLib43 = u.lights[(selenaLib40 * 4i)];
    let selenaLib44 = u.lights[((selenaLib40 * 4i) + 1i)];
    let selenaLib45 = u.lights[((selenaLib40 * 4i) + 2i)];
    let selenaLib46 = u.lights[((selenaLib40 * 4i) + 3i)];
    let selenaLib47 = (selenaLib43.xyz - selenaLib42);
    let selenaLib48 = length(selenaLib47);
    let selenaLib49 = (selenaLib48 / max(selenaLib44.w, 0.0001));
    let selenaLib50 = (selenaLib49 * selenaLib49);
    let selenaLib51 = clamp((1.0 - (selenaLib50 * selenaLib50)), 0.0, 1.0);
    let selenaLib52 = ((selenaLib51 * selenaLib51) / max((selenaLib48 * selenaLib48), 0.0001));
    let selenaLib53 = (1.0 / max(pow(max(selenaLib48, 0.0001), selenaLib45.w), 0.0001));
    let selenaLib54 = select(1.0, select(selenaLib53, selenaLib52, (selenaLib44.w > 0.0)), ((selenaLib43.w == 2.0) || (selenaLib43.w == 3.0)));
    let selenaLib55 = select(normalize(((-selenaLib44.xyz) + vec3<f32>(0.0, 0.000001, 0.0))), (selenaLib47 / max(selenaLib48, 0.0001)), ((selenaLib43.w == 2.0) || (selenaLib43.w == 3.0)));
    let selenaLib56 = dot((-selenaLib55), normalize((selenaLib44.xyz + vec3<f32>(0.0, 0.000001, 0.0))));
    let selenaLib57 = select(1.0, smoothstep(selenaLib46.x, selenaLib46.y, selenaLib56), (selenaLib43.w == 3.0));
    let selenaLib58 = select(selenaLib45.xyz, mix(selenaLib46.xyz, selenaLib45.xyz, clamp(((selenaLib41.y * 0.5) + 0.5), 0.0, 1.0)), (selenaLib43.w == 4.0));
    let selenaLib59 = selenaLib40;
    let selenaLib60 = select(0.0, 1.0, (f32(selenaLib59) < u.lightCount));
    let selenaLib61 = (((selenaLib58 * selenaLib54) * selenaLib57) * selenaLib60);
    let selenaLib62 = (selenaLib61 * selenaLib39);
    let selenaLib63 = i;
    let selenaLib64 = n;
    let selenaLib65 = in.worldPos;
    let selenaLib66 = u.lights[(selenaLib63 * 4i)];
    let selenaLib67 = u.lights[((selenaLib63 * 4i) + 1i)];
    let selenaLib68 = u.lights[((selenaLib63 * 4i) + 2i)];
    let selenaLib69 = u.lights[((selenaLib63 * 4i) + 3i)];
    let selenaLib70 = (selenaLib66.xyz - selenaLib65);
    let selenaLib71 = length(selenaLib70);
    let selenaLib72 = (selenaLib71 / max(selenaLib67.w, 0.0001));
    let selenaLib73 = (selenaLib72 * selenaLib72);
    let selenaLib74 = clamp((1.0 - (selenaLib73 * selenaLib73)), 0.0, 1.0);
    let selenaLib75 = ((selenaLib74 * selenaLib74) / max((selenaLib71 * selenaLib71), 0.0001));
    let selenaLib76 = (1.0 / max(pow(max(selenaLib71, 0.0001), selenaLib68.w), 0.0001));
    let selenaLib77 = select(1.0, select(selenaLib76, selenaLib75, (selenaLib67.w > 0.0)), ((selenaLib66.w == 2.0) || (selenaLib66.w == 3.0)));
    let selenaLib78 = select(normalize(((-selenaLib67.xyz) + vec3<f32>(0.0, 0.000001, 0.0))), (selenaLib70 / max(selenaLib71, 0.0001)), ((selenaLib66.w == 2.0) || (selenaLib66.w == 3.0)));
    let selenaLib79 = dot((-selenaLib78), normalize((selenaLib67.xyz + vec3<f32>(0.0, 0.000001, 0.0))));
    let selenaLib80 = select(1.0, smoothstep(selenaLib69.x, selenaLib69.y, selenaLib79), (selenaLib66.w == 3.0));
    let selenaLib81 = select(selenaLib68.xyz, mix(selenaLib69.xyz, selenaLib68.xyz, clamp(((selenaLib64.y * 0.5) + 0.5), 0.0, 1.0)), (selenaLib66.w == 4.0));
    let selenaLib82 = selenaLib63;
    let selenaLib83 = select(0.0, 1.0, (f32(selenaLib82) < u.lightCount));
    let selenaLib84 = (((selenaLib81 * selenaLib77) * selenaLib80) * selenaLib83);
    lit = ((lit + (u.leafColor * selenaLib62)) + ((u.backColor * selenaLib84) * back));
  }
  let selenaLib85 = lit;
  let selenaLib86 = in.worldPos;
  let selenaLib87 = selenaLib86;
  let selenaLib88 = (length((selenaLib87 - u.cameraPos)) * u.fog.w);
  let selenaLib89 = clamp(exp((-(selenaLib88 * selenaLib88))), 0.0, 1.0);
  let selenaLib90 = mix(u.fog.xyz, selenaLib85, selenaLib89);
  return vec4<f32>(selenaLib90, 1.0);
}
