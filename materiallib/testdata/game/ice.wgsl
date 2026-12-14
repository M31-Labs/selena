struct Uniforms {
  mvp : mat4x4<f32>,
  normalMatrix : mat3x3<f32>,
  surfaceColor : vec3<f32>,
  deepColor : vec3<f32>,
  sparkle : f32,
  cameraPos : vec3<f32>,
  ambient : vec3<f32>,
  fog : vec4<f32>,
  lightCount : f32,
  sunDir : vec3<f32>,
  sunColor : vec3<f32>,
  lights : array<vec4<f32>, 32>,
};
@group(0) @binding(0) var<uniform> u : Uniforms;

struct VertexInput {
  @location(0) position : vec3<f32>,
  @location(1) normal : vec3<f32>,
};

struct VertexOutput {
  @builtin(position) position : vec4<f32>,
  @location(0) vWorldNormal : vec3<f32>,
  @location(1) vWorldPos : vec3<f32>,
};

@vertex
fn vertexMain(in : VertexInput) -> VertexOutput {
  var out : VertexOutput;
  out.vWorldNormal = normalize((u.normalMatrix * in.normal));
  out.vWorldPos = in.position;
  out.position = (u.mvp * vec4<f32>(in.position, 1.0));
  return out;
}

@fragment
fn fragmentMain(in : VertexOutput) -> @location(0) vec4<f32> {
  let n = normalize(in.vWorldNormal);
  let v = normalize((u.cameraPos - in.vWorldPos));
  let selenaLib0 = u.surfaceColor;
  let selenaLib1 = u.deepColor;
  let selenaLib2 = n;
  let selenaLib3 = v;
  let selenaLib4 = mix(selenaLib0, selenaLib1, clamp(dot(selenaLib2, selenaLib3), 0.0, 1.0));
  let body = selenaLib4;
  var lit : vec3<f32> = (u.ambient * body);
  for (var i : i32 = 0i; (i < 8i); i = (i + 1i)) {
    let selenaLib5 = i;
    let selenaLib6 = n;
    let selenaLib7 = in.vWorldPos;
    let selenaLib8 = selenaLib5;
    let selenaLib9 = u.lights[(selenaLib8 * 4i)].w;
    let selenaLib10 = selenaLib9;
    let selenaLib11 = ((selenaLib10 == 0.0) || (selenaLib10 == 4.0));
    let selenaLib12 = selenaLib5;
    let selenaLib13 = selenaLib7;
    let selenaLib14 = u.lights[(selenaLib12 * 4i)];
    let selenaLib15 = u.lights[((selenaLib12 * 4i) + 1i)];
    let selenaLib16 = (selenaLib14.xyz - selenaLib13);
    let selenaLib17 = ((selenaLib14.w == 2.0) || (selenaLib14.w == 3.0));
    let selenaLib18 = select(normalize(((-selenaLib15.xyz) + vec3<f32>(0.0, 0.000001, 0.0))), (selenaLib16 / max(length(selenaLib16), 0.0001)), selenaLib17);
    let selenaLib19 = select(max(dot(selenaLib6, selenaLib18), 0.0), 1.0, selenaLib11);
    let selenaLib20 = selenaLib5;
    let selenaLib21 = selenaLib6;
    let selenaLib22 = selenaLib7;
    let selenaLib23 = u.lights[(selenaLib20 * 4i)];
    let selenaLib24 = u.lights[((selenaLib20 * 4i) + 1i)];
    let selenaLib25 = u.lights[((selenaLib20 * 4i) + 2i)];
    let selenaLib26 = u.lights[((selenaLib20 * 4i) + 3i)];
    let selenaLib27 = (selenaLib23.xyz - selenaLib22);
    let selenaLib28 = length(selenaLib27);
    let selenaLib29 = (selenaLib28 / max(selenaLib24.w, 0.0001));
    let selenaLib30 = (selenaLib29 * selenaLib29);
    let selenaLib31 = clamp((1.0 - (selenaLib30 * selenaLib30)), 0.0, 1.0);
    let selenaLib32 = ((selenaLib31 * selenaLib31) / max((selenaLib28 * selenaLib28), 0.0001));
    let selenaLib33 = (1.0 / max(pow(max(selenaLib28, 0.0001), selenaLib25.w), 0.0001));
    let selenaLib34 = select(1.0, select(selenaLib33, selenaLib32, (selenaLib24.w > 0.0)), ((selenaLib23.w == 2.0) || (selenaLib23.w == 3.0)));
    let selenaLib35 = select(normalize(((-selenaLib24.xyz) + vec3<f32>(0.0, 0.000001, 0.0))), (selenaLib27 / max(selenaLib28, 0.0001)), ((selenaLib23.w == 2.0) || (selenaLib23.w == 3.0)));
    let selenaLib36 = dot((-selenaLib35), normalize((selenaLib24.xyz + vec3<f32>(0.0, 0.000001, 0.0))));
    let selenaLib37 = select(1.0, smoothstep(selenaLib26.x, selenaLib26.y, selenaLib36), (selenaLib23.w == 3.0));
    let selenaLib38 = select(selenaLib25.xyz, mix(selenaLib26.xyz, selenaLib25.xyz, clamp(((selenaLib21.y * 0.5) + 0.5), 0.0, 1.0)), (selenaLib23.w == 4.0));
    let selenaLib39 = selenaLib20;
    let selenaLib40 = select(0.0, 1.0, (f32(selenaLib39) < u.lightCount));
    let selenaLib41 = (((selenaLib38 * selenaLib34) * selenaLib37) * selenaLib40);
    let selenaLib42 = (selenaLib41 * selenaLib19);
    let selenaLib43 = i;
    let selenaLib44 = n;
    let selenaLib45 = v;
    let selenaLib46 = in.vWorldPos;
    let selenaLib47 = 96.0;
    let selenaLib48 = selenaLib43;
    let selenaLib49 = u.lights[(selenaLib48 * 4i)].w;
    let selenaLib50 = selenaLib49;
    let selenaLib51 = selenaLib43;
    let selenaLib52 = selenaLib46;
    let selenaLib53 = u.lights[(selenaLib51 * 4i)];
    let selenaLib54 = u.lights[((selenaLib51 * 4i) + 1i)];
    let selenaLib55 = (selenaLib53.xyz - selenaLib52);
    let selenaLib56 = ((selenaLib53.w == 2.0) || (selenaLib53.w == 3.0));
    let selenaLib57 = select(normalize(((-selenaLib54.xyz) + vec3<f32>(0.0, 0.000001, 0.0))), (selenaLib55 / max(length(selenaLib55), 0.0001)), selenaLib56);
    let selenaLib58 = selenaLib57;
    let selenaLib59 = (selenaLib58 + selenaLib45);
    let selenaLib60 = dot(selenaLib59, selenaLib59);
    let selenaLib61 = select(selenaLib44, (selenaLib59 / sqrt(selenaLib60)), (selenaLib60 > 0.00000001));
    let selenaLib62 = select(0.0, 1.0, (((dot(selenaLib44, selenaLib58) > 0.0) && (selenaLib50 != 0.0)) && (selenaLib50 != 4.0)));
    let selenaLib63 = ((selenaLib47 + 8.0) / 25.1327412287);
    let selenaLib64 = selenaLib43;
    let selenaLib65 = selenaLib44;
    let selenaLib66 = selenaLib46;
    let selenaLib67 = u.lights[(selenaLib64 * 4i)];
    let selenaLib68 = u.lights[((selenaLib64 * 4i) + 1i)];
    let selenaLib69 = u.lights[((selenaLib64 * 4i) + 2i)];
    let selenaLib70 = u.lights[((selenaLib64 * 4i) + 3i)];
    let selenaLib71 = (selenaLib67.xyz - selenaLib66);
    let selenaLib72 = length(selenaLib71);
    let selenaLib73 = (selenaLib72 / max(selenaLib68.w, 0.0001));
    let selenaLib74 = (selenaLib73 * selenaLib73);
    let selenaLib75 = clamp((1.0 - (selenaLib74 * selenaLib74)), 0.0, 1.0);
    let selenaLib76 = ((selenaLib75 * selenaLib75) / max((selenaLib72 * selenaLib72), 0.0001));
    let selenaLib77 = (1.0 / max(pow(max(selenaLib72, 0.0001), selenaLib69.w), 0.0001));
    let selenaLib78 = select(1.0, select(selenaLib77, selenaLib76, (selenaLib68.w > 0.0)), ((selenaLib67.w == 2.0) || (selenaLib67.w == 3.0)));
    let selenaLib79 = select(normalize(((-selenaLib68.xyz) + vec3<f32>(0.0, 0.000001, 0.0))), (selenaLib71 / max(selenaLib72, 0.0001)), ((selenaLib67.w == 2.0) || (selenaLib67.w == 3.0)));
    let selenaLib80 = dot((-selenaLib79), normalize((selenaLib68.xyz + vec3<f32>(0.0, 0.000001, 0.0))));
    let selenaLib81 = select(1.0, smoothstep(selenaLib70.x, selenaLib70.y, selenaLib80), (selenaLib67.w == 3.0));
    let selenaLib82 = select(selenaLib69.xyz, mix(selenaLib70.xyz, selenaLib69.xyz, clamp(((selenaLib65.y * 0.5) + 0.5), 0.0, 1.0)), (selenaLib67.w == 4.0));
    let selenaLib83 = selenaLib64;
    let selenaLib84 = select(0.0, 1.0, (f32(selenaLib83) < u.lightCount));
    let selenaLib85 = (((selenaLib82 * selenaLib78) * selenaLib81) * selenaLib84);
    let selenaLib86 = (((selenaLib85 * pow(max(dot(selenaLib44, selenaLib61), 0.0), selenaLib47)) * selenaLib63) * selenaLib62);
    lit = ((lit + (body * selenaLib42)) + (0.6 * selenaLib86));
  }
  let selenaLib87 = in.vWorldPos;
  let selenaLib88 = n;
  let selenaLib89 = v;
  let selenaLib90 = normalize(u.sunDir);
  let selenaLib91 = u.sparkle;
  let selenaLib92 = floor((selenaLib87 * selenaLib91));
  let selenaLib93 = (selenaLib92.xy + vec2<f32>((selenaLib92.z * 13.1), (selenaLib92.z * 7.7)));
  let selenaLib94 = fract((sin(dot(selenaLib93, vec2<f32>(127.1, 311.7))) * 43758.5453));
  let selenaLib95 = selenaLib94;
  let selenaLib96 = selenaLib92.xz;
  let selenaLib97 = fract((sin(dot(selenaLib96, vec2<f32>(127.1, 311.7))) * 43758.5453));
  let selenaLib98 = (selenaLib92.yz + vec2<f32>(3.7, 1.3));
  let selenaLib99 = fract((sin(dot(selenaLib98, vec2<f32>(127.1, 311.7))) * 43758.5453));
  let selenaLib100 = vec3<f32>((selenaLib97 - 0.5), (selenaLib99 - 0.5), (selenaLib95 - 0.5));
  let selenaLib101 = normalize((selenaLib88 + (selenaLib100 * 0.6)));
  let selenaLib102 = (pow(clamp(dot(selenaLib101, normalize((selenaLib90 + selenaLib89))), 0.0, 1.0), 200.0) * step(0.7, selenaLib95));
  let glint = ((selenaLib102 * u.sunColor) * 4.0);
  let selenaLib103 = n;
  let selenaLib104 = v;
  let selenaLib105 = 4.0;
  let selenaLib106 = pow((1.0 - clamp(dot(selenaLib103, selenaLib104), 0.0, 1.0)), selenaLib105);
  let rim = ((selenaLib106 * u.surfaceColor) * 0.5);
  let selenaLib107 = ((lit + glint) + rim);
  let selenaLib108 = in.vWorldPos;
  let selenaLib109 = selenaLib108;
  let selenaLib110 = (length((selenaLib109 - u.cameraPos)) * u.fog.w);
  let selenaLib111 = clamp(exp((-(selenaLib110 * selenaLib110))), 0.0, 1.0);
  let selenaLib112 = mix(u.fog.xyz, selenaLib107, selenaLib111);
  return vec4<f32>(selenaLib112, 1.0);
}
