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
    let selenaLib59 = normalize((selenaLib58 + selenaLib45));
    let selenaLib60 = select(0.0, 1.0, (((dot(selenaLib44, selenaLib58) > 0.0) && (selenaLib50 != 0.0)) && (selenaLib50 != 4.0)));
    let selenaLib61 = ((selenaLib47 + 8.0) / 25.1327412287);
    let selenaLib62 = selenaLib43;
    let selenaLib63 = selenaLib44;
    let selenaLib64 = selenaLib46;
    let selenaLib65 = u.lights[(selenaLib62 * 4i)];
    let selenaLib66 = u.lights[((selenaLib62 * 4i) + 1i)];
    let selenaLib67 = u.lights[((selenaLib62 * 4i) + 2i)];
    let selenaLib68 = u.lights[((selenaLib62 * 4i) + 3i)];
    let selenaLib69 = (selenaLib65.xyz - selenaLib64);
    let selenaLib70 = length(selenaLib69);
    let selenaLib71 = (selenaLib70 / max(selenaLib66.w, 0.0001));
    let selenaLib72 = (selenaLib71 * selenaLib71);
    let selenaLib73 = clamp((1.0 - (selenaLib72 * selenaLib72)), 0.0, 1.0);
    let selenaLib74 = ((selenaLib73 * selenaLib73) / max((selenaLib70 * selenaLib70), 0.0001));
    let selenaLib75 = (1.0 / max(pow(max(selenaLib70, 0.0001), selenaLib67.w), 0.0001));
    let selenaLib76 = select(1.0, select(selenaLib75, selenaLib74, (selenaLib66.w > 0.0)), ((selenaLib65.w == 2.0) || (selenaLib65.w == 3.0)));
    let selenaLib77 = select(normalize(((-selenaLib66.xyz) + vec3<f32>(0.0, 0.000001, 0.0))), (selenaLib69 / max(selenaLib70, 0.0001)), ((selenaLib65.w == 2.0) || (selenaLib65.w == 3.0)));
    let selenaLib78 = dot((-selenaLib77), normalize((selenaLib66.xyz + vec3<f32>(0.0, 0.000001, 0.0))));
    let selenaLib79 = select(1.0, smoothstep(selenaLib68.x, selenaLib68.y, selenaLib78), (selenaLib65.w == 3.0));
    let selenaLib80 = select(selenaLib67.xyz, mix(selenaLib68.xyz, selenaLib67.xyz, clamp(((selenaLib63.y * 0.5) + 0.5), 0.0, 1.0)), (selenaLib65.w == 4.0));
    let selenaLib81 = selenaLib62;
    let selenaLib82 = select(0.0, 1.0, (f32(selenaLib81) < u.lightCount));
    let selenaLib83 = (((selenaLib80 * selenaLib76) * selenaLib79) * selenaLib82);
    let selenaLib84 = (((selenaLib83 * pow(max(dot(selenaLib44, selenaLib59), 0.0), selenaLib47)) * selenaLib61) * selenaLib60);
    lit = ((lit + (body * selenaLib42)) + (0.6 * selenaLib84));
  }
  let selenaLib85 = in.vWorldPos;
  let selenaLib86 = n;
  let selenaLib87 = v;
  let selenaLib88 = normalize(u.sunDir);
  let selenaLib89 = u.sparkle;
  let selenaLib90 = floor((selenaLib85 * selenaLib89));
  let selenaLib91 = (selenaLib90.xy + vec2<f32>((selenaLib90.z * 13.1), (selenaLib90.z * 7.7)));
  let selenaLib92 = fract((sin(dot(selenaLib91, vec2<f32>(127.1, 311.7))) * 43758.5453));
  let selenaLib93 = selenaLib92;
  let selenaLib94 = selenaLib90.xz;
  let selenaLib95 = fract((sin(dot(selenaLib94, vec2<f32>(127.1, 311.7))) * 43758.5453));
  let selenaLib96 = (selenaLib90.yz + vec2<f32>(3.7, 1.3));
  let selenaLib97 = fract((sin(dot(selenaLib96, vec2<f32>(127.1, 311.7))) * 43758.5453));
  let selenaLib98 = vec3<f32>((selenaLib95 - 0.5), (selenaLib97 - 0.5), (selenaLib93 - 0.5));
  let selenaLib99 = normalize((selenaLib86 + (selenaLib98 * 0.6)));
  let selenaLib100 = (pow(clamp(dot(selenaLib99, normalize((selenaLib88 + selenaLib87))), 0.0, 1.0), 200.0) * step(0.7, selenaLib93));
  let glint = ((selenaLib100 * u.sunColor) * 4.0);
  let selenaLib101 = n;
  let selenaLib102 = v;
  let selenaLib103 = 4.0;
  let selenaLib104 = pow((1.0 - clamp(dot(selenaLib101, selenaLib102), 0.0, 1.0)), selenaLib103);
  let rim = ((selenaLib104 * u.surfaceColor) * 0.5);
  let selenaLib105 = ((lit + glint) + rim);
  let selenaLib106 = in.vWorldPos;
  let selenaLib107 = selenaLib106;
  let selenaLib108 = (length((selenaLib107 - u.cameraPos)) * u.fog.w);
  let selenaLib109 = clamp(exp((-(selenaLib108 * selenaLib108))), 0.0, 1.0);
  let selenaLib110 = mix(u.fog.xyz, selenaLib105, selenaLib109);
  return vec4<f32>(selenaLib110, 1.0);
}
