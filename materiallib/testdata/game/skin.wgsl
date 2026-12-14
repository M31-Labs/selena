struct Uniforms {
  mvp : mat4x4<f32>,
  normalMatrix : mat3x3<f32>,
  albedo : vec3<f32>,
  scatter : vec3<f32>,
  wrap : f32,
  thickness : f32,
  cameraPos : vec3<f32>,
  ambient : vec3<f32>,
  fog : vec4<f32>,
  lightCount : f32,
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
  var lit : vec3<f32> = (u.ambient * u.albedo);
  for (var i : i32 = 0i; (i < 8i); i = (i + 1i)) {
    let selenaLib0 = i;
    let selenaLib1 = in.vWorldPos;
    let selenaLib2 = u.lights[(selenaLib0 * 4i)];
    let selenaLib3 = u.lights[((selenaLib0 * 4i) + 1i)];
    let selenaLib4 = (selenaLib2.xyz - selenaLib1);
    let selenaLib5 = ((selenaLib2.w == 2.0) || (selenaLib2.w == 3.0));
    let selenaLib6 = select(normalize(((-selenaLib3.xyz) + vec3<f32>(0.0, 0.000001, 0.0))), (selenaLib4 / max(length(selenaLib4), 0.0001)), selenaLib5);
    let l = selenaLib6;
    let selenaLib7 = i;
    let selenaLib8 = n;
    let selenaLib9 = in.vWorldPos;
    let selenaLib10 = u.lights[(selenaLib7 * 4i)];
    let selenaLib11 = u.lights[((selenaLib7 * 4i) + 1i)];
    let selenaLib12 = u.lights[((selenaLib7 * 4i) + 2i)];
    let selenaLib13 = u.lights[((selenaLib7 * 4i) + 3i)];
    let selenaLib14 = (selenaLib10.xyz - selenaLib9);
    let selenaLib15 = length(selenaLib14);
    let selenaLib16 = (selenaLib15 / max(selenaLib11.w, 0.0001));
    let selenaLib17 = (selenaLib16 * selenaLib16);
    let selenaLib18 = clamp((1.0 - (selenaLib17 * selenaLib17)), 0.0, 1.0);
    let selenaLib19 = ((selenaLib18 * selenaLib18) / max((selenaLib15 * selenaLib15), 0.0001));
    let selenaLib20 = (1.0 / max(pow(max(selenaLib15, 0.0001), selenaLib12.w), 0.0001));
    let selenaLib21 = select(1.0, select(selenaLib20, selenaLib19, (selenaLib11.w > 0.0)), ((selenaLib10.w == 2.0) || (selenaLib10.w == 3.0)));
    let selenaLib22 = select(normalize(((-selenaLib11.xyz) + vec3<f32>(0.0, 0.000001, 0.0))), (selenaLib14 / max(selenaLib15, 0.0001)), ((selenaLib10.w == 2.0) || (selenaLib10.w == 3.0)));
    let selenaLib23 = dot((-selenaLib22), normalize((selenaLib11.xyz + vec3<f32>(0.0, 0.000001, 0.0))));
    let selenaLib24 = select(1.0, smoothstep(selenaLib13.x, selenaLib13.y, selenaLib23), (selenaLib10.w == 3.0));
    let selenaLib25 = select(selenaLib12.xyz, mix(selenaLib13.xyz, selenaLib12.xyz, clamp(((selenaLib8.y * 0.5) + 0.5), 0.0, 1.0)), (selenaLib10.w == 4.0));
    let selenaLib26 = selenaLib7;
    let selenaLib27 = select(0.0, 1.0, (f32(selenaLib26) < u.lightCount));
    let selenaLib28 = (((selenaLib25 * selenaLib21) * selenaLib24) * selenaLib27);
    let radiance = selenaLib28;
    let selenaLib29 = n;
    let selenaLib30 = l;
    let selenaLib31 = u.wrap;
    let selenaLib32 = clamp(((dot(selenaLib29, selenaLib30) + selenaLib31) / (1.0 + selenaLib31)), 0.0, 1.0);
    let selenaLib33 = i;
    let selenaLib34 = select(0.0, 1.0, (f32(selenaLib33) < u.lightCount));
    let soft = (selenaLib32 * selenaLib34);
    let selenaLib35 = n;
    let selenaLib36 = v;
    let selenaLib37 = l;
    let selenaLib38 = 0.3;
    let selenaLib39 = 3.0;
    let selenaLib40 = u.thickness;
    let selenaLib41 = normalize((selenaLib37 + (selenaLib35 * selenaLib38)));
    let selenaLib42 = (pow(clamp(dot(selenaLib36, (-selenaLib41)), 0.0, 1.0), max(selenaLib39, 1.0)) * (1.0 - clamp(selenaLib40, 0.0, 1.0)));
    let selenaLib43 = i;
    let selenaLib44 = select(0.0, 1.0, (f32(selenaLib43) < u.lightCount));
    let back = (selenaLib42 * selenaLib44);
    let selenaLib45 = n;
    let selenaLib46 = l;
    let selenaLib47 = u.scatter;
    let selenaLib48 = 0.35;
    let selenaLib49 = clamp((1.0 - (abs(dot(selenaLib45, selenaLib46)) / max(selenaLib48, 0.0001))), 0.0, 1.0);
    let selenaLib50 = (selenaLib47 * selenaLib49);
    let selenaLib51 = i;
    let selenaLib52 = select(0.0, 1.0, (f32(selenaLib51) < u.lightCount));
    let selenaLib53 = i;
    let selenaLib54 = n;
    let selenaLib55 = v;
    let selenaLib56 = in.vWorldPos;
    let selenaLib57 = 24.0;
    let selenaLib58 = selenaLib53;
    let selenaLib59 = u.lights[(selenaLib58 * 4i)].w;
    let selenaLib60 = selenaLib59;
    let selenaLib61 = selenaLib53;
    let selenaLib62 = selenaLib56;
    let selenaLib63 = u.lights[(selenaLib61 * 4i)];
    let selenaLib64 = u.lights[((selenaLib61 * 4i) + 1i)];
    let selenaLib65 = (selenaLib63.xyz - selenaLib62);
    let selenaLib66 = ((selenaLib63.w == 2.0) || (selenaLib63.w == 3.0));
    let selenaLib67 = select(normalize(((-selenaLib64.xyz) + vec3<f32>(0.0, 0.000001, 0.0))), (selenaLib65 / max(length(selenaLib65), 0.0001)), selenaLib66);
    let selenaLib68 = selenaLib67;
    let selenaLib69 = (selenaLib68 + selenaLib55);
    let selenaLib70 = dot(selenaLib69, selenaLib69);
    let selenaLib71 = select(selenaLib54, (selenaLib69 / sqrt(selenaLib70)), (selenaLib70 > 0.00000001));
    let selenaLib72 = select(0.0, 1.0, (((dot(selenaLib54, selenaLib68) > 0.0) && (selenaLib60 != 0.0)) && (selenaLib60 != 4.0)));
    let selenaLib73 = ((selenaLib57 + 8.0) / 25.1327412287);
    let selenaLib74 = selenaLib53;
    let selenaLib75 = selenaLib54;
    let selenaLib76 = selenaLib56;
    let selenaLib77 = u.lights[(selenaLib74 * 4i)];
    let selenaLib78 = u.lights[((selenaLib74 * 4i) + 1i)];
    let selenaLib79 = u.lights[((selenaLib74 * 4i) + 2i)];
    let selenaLib80 = u.lights[((selenaLib74 * 4i) + 3i)];
    let selenaLib81 = (selenaLib77.xyz - selenaLib76);
    let selenaLib82 = length(selenaLib81);
    let selenaLib83 = (selenaLib82 / max(selenaLib78.w, 0.0001));
    let selenaLib84 = (selenaLib83 * selenaLib83);
    let selenaLib85 = clamp((1.0 - (selenaLib84 * selenaLib84)), 0.0, 1.0);
    let selenaLib86 = ((selenaLib85 * selenaLib85) / max((selenaLib82 * selenaLib82), 0.0001));
    let selenaLib87 = (1.0 / max(pow(max(selenaLib82, 0.0001), selenaLib79.w), 0.0001));
    let selenaLib88 = select(1.0, select(selenaLib87, selenaLib86, (selenaLib78.w > 0.0)), ((selenaLib77.w == 2.0) || (selenaLib77.w == 3.0)));
    let selenaLib89 = select(normalize(((-selenaLib78.xyz) + vec3<f32>(0.0, 0.000001, 0.0))), (selenaLib81 / max(selenaLib82, 0.0001)), ((selenaLib77.w == 2.0) || (selenaLib77.w == 3.0)));
    let selenaLib90 = dot((-selenaLib89), normalize((selenaLib78.xyz + vec3<f32>(0.0, 0.000001, 0.0))));
    let selenaLib91 = select(1.0, smoothstep(selenaLib80.x, selenaLib80.y, selenaLib90), (selenaLib77.w == 3.0));
    let selenaLib92 = select(selenaLib79.xyz, mix(selenaLib80.xyz, selenaLib79.xyz, clamp(((selenaLib75.y * 0.5) + 0.5), 0.0, 1.0)), (selenaLib77.w == 4.0));
    let selenaLib93 = selenaLib74;
    let selenaLib94 = select(0.0, 1.0, (f32(selenaLib93) < u.lightCount));
    let selenaLib95 = (((selenaLib92 * selenaLib88) * selenaLib91) * selenaLib94);
    let selenaLib96 = (((selenaLib95 * pow(max(dot(selenaLib54, selenaLib71), 0.0), selenaLib57)) * selenaLib73) * selenaLib72);
    lit = ((lit + (radiance * (((u.albedo * soft) + (selenaLib50 * selenaLib52)) + (u.scatter * back)))) + (0.15 * selenaLib96));
  }
  let selenaLib97 = lit;
  let selenaLib98 = in.vWorldPos;
  let selenaLib99 = selenaLib98;
  let selenaLib100 = (length((selenaLib99 - u.cameraPos)) * u.fog.w);
  let selenaLib101 = clamp(exp((-(selenaLib100 * selenaLib100))), 0.0, 1.0);
  let selenaLib102 = mix(u.fog.xyz, selenaLib97, selenaLib101);
  return vec4<f32>(selenaLib102, 1.0);
}
