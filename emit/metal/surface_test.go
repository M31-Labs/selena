package metal

import (
	"strings"
	"testing"

	"m31labs.dev/selena/bindings"
	"m31labs.dev/selena/ir"
)

func baseSurfaceModule(abiVersion int) ir.Module {
	fields := ir.SurfaceFields
	if abiVersion >= 2 {
		fields = ir.SurfaceV2Fields()
	}
	body := make([]ir.Stmt, 0, len(fields))
	outs := make([]string, 0, len(fields))
	for _, f := range fields {
		name := "selenaOut_" + f.Name
		var val ir.Expr = ir.Lit{Value: 0.5}
		if f.Type == ir.Vec3 {
			val = ir.Construct{Type: ir.Vec3, Args: []ir.Expr{
				ir.Lit{Value: 0.1}, ir.Lit{Value: 0.2}, ir.Lit{Value: 0.3},
			}}
		}
		body = append(body, ir.Stmt{Target: name, Type: f.Type, Value: val})
		outs = append(outs, name)
	}
	return ir.Module{
		Name:              "TestSurface",
		Kind:              ir.KindSurface,
		SurfaceABIVersion: abiVersion,
		Varyings: []ir.Binding{
			{Name: "selenaGeo_worldPos", Type: ir.Vec3},
			{Name: "selenaGeo_worldNormal", Type: ir.Vec3},
			{Name: "selenaGeo_uv", Type: ir.Vec2},
		},
		Fragment:       ir.Stage{Body: body, Output: ir.Lit{Value: 0}},
		SurfaceOutputs: outs,
	}
}

func TestEmitSurfaceV1(t *testing.T) {
	m := baseSurfaceModule(0)
	src, err := Emit(m)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"#include <metal_stdlib>\nusing namespace metal;\n\n",
		"struct SelenaSurfaceGeo {\n  float3 worldPos;\n  float3 worldNormal;\n  float2 uv;\n  float3 tangent;\n  float3 bitangent;\n  float3 viewDir;\n  float4 color;\n};\n\n",
		"struct SelenaSurface {\n  float3 baseColor;\n  float alpha;\n  float3 normal;\n  float roughness;\n  float metallic;\n  float occlusion;\n  float3 emissive;\n  float clearcoat;\n  float clearcoatRoughness;\n  float sheen;\n  float transmission;\n};\n\n",
		"// Host resource slots: params [[buffer(2)]], texture/sampler pairs [[texture(i)]]/[[sampler(i)]].",
		"SelenaSurface selenaSurface(SelenaSurfaceGeo selenaGeo) {",
		"return SelenaSurface{selenaOut_baseColor, selenaOut_alpha, selenaOut_normal, selenaOut_roughness, selenaOut_metallic, selenaOut_occlusion, selenaOut_emissive, selenaOut_clearcoat, selenaOut_clearcoatRoughness, selenaOut_sheen, selenaOut_transmission};",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("v1 surface MSL missing %q\n--- got ---\n%s", want, src)
		}
	}
	for _, reject := range []string{"SelenaSurfaceParams", "sheenColor", "dispersion", "selenaDisplace"} {
		if strings.Contains(src, reject) {
			t.Errorf("v1 surface MSL unexpectedly contains %q\n--- got ---\n%s", reject, src)
		}
	}
}

func TestEmitSurfaceV2(t *testing.T) {
	m := baseSurfaceModule(2)
	src, err := Emit(m)
	if err != nil {
		t.Fatal(err)
	}
	wantStruct := "struct SelenaSurface {\n" +
		"  float3 baseColor;\n" +
		"  float alpha;\n" +
		"  float3 normal;\n" +
		"  float roughness;\n" +
		"  float metallic;\n" +
		"  float occlusion;\n" +
		"  float3 emissive;\n" +
		"  float clearcoat;\n" +
		"  float clearcoatRoughness;\n" +
		"  float sheen;\n" +
		"  float transmission;\n" +
		"  float3 sheenColor;\n" +
		"  float sheenRoughness;\n" +
		"  float iridescence;\n" +
		"  float iridescenceIOR;\n" +
		"  float iridescenceThickness;\n" +
		"  float anisotropy;\n" +
		"  float anisotropyRotation;\n" +
		"  float dispersion;\n" +
		"};\n\n"
	if !strings.Contains(src, wantStruct) {
		t.Errorf("v2 surface MSL missing 19-field SelenaSurface struct:\nwant:\n%s\ngot:\n%s", wantStruct, src)
	}
	for _, want := range []string{
		"selenaOut_sheenColor",
		"selenaOut_sheenRoughness",
		"selenaOut_iridescence",
		"selenaOut_iridescenceIOR",
		"selenaOut_iridescenceThickness",
		"selenaOut_anisotropy",
		"selenaOut_anisotropyRotation",
		"selenaOut_dispersion",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("v2 surface MSL missing %q\n--- got ---\n%s", want, src)
		}
	}
	if len(ir.SurfaceV2Fields()) != 19 {
		t.Fatalf("expected 19 v2 fields, got %d", len(ir.SurfaceV2Fields()))
	}
}

func TestEmitSurfaceTextured(t *testing.T) {
	m := baseSurfaceModule(1)
	m.Textures = []ir.Texture{
		{Name: "albedo"},
		{Name: "roughMap"},
	}
	m.Fragment.Body[0] = ir.Stmt{
		Target: "selenaOut_baseColor",
		Type:   ir.Vec3,
		Value: ir.Swizzle{
			E:     ir.Sample{Texture: "albedo", UV: ir.Ref{Name: "selenaGeo_uv"}},
			Field: "rgb",
		},
	}
	m.Fragment.Body = append([]ir.Stmt{
		{Target: "texDim", Type: ir.Vec2, Value: ir.TextureSize{Texture: "roughMap"}},
	}, m.Fragment.Body...)
	m.Fragment.Body[4] = ir.Stmt{
		Target: "selenaOut_roughness",
		Type:   ir.Float,
		Value: ir.Swizzle{
			E: ir.Load{
				Texture: "roughMap",
				X:       ir.IntLit{Value: 0},
				Y:       ir.IntLit{Value: 0},
			},
			Field: "r",
		},
	}

	src, err := Emit(m)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"SelenaSurface selenaSurface(SelenaSurfaceGeo selenaGeo, texture2d<float> selenaSurfaceTex0, sampler selenaSurfaceTex0Sampler, texture2d<float> selenaSurfaceTex1, sampler selenaSurfaceTex1Sampler) {",
		"selenaSurfaceTex0.sample(selenaSurfaceTex0Sampler, selenaGeo.uv).rgb",
		"float2 texDim = float2(selenaSurfaceTex1.get_width(), selenaSurfaceTex1.get_height());",
		"selenaSurfaceTex1.read(uint2(0, 0), 0).r",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("textured surface MSL missing %q\n--- got ---\n%s", want, src)
		}
	}
	for _, reject := range []string{"albedo.", "roughMap."} {
		if strings.Contains(src, reject) {
			t.Errorf("textured surface MSL leaked authored texture name %q\n--- got ---\n%s", reject, src)
		}
	}
}

func TestEmitSurfaceCustomParams(t *testing.T) {
	m := baseSurfaceModule(1)
	m.Uniforms = []ir.Binding{
		{Name: "wet", Type: ir.Float},
		{Name: "tint", Type: ir.Vec3},
	}
	m.ArrayUniforms = []ir.ArrayBinding{
		{Name: "weights", ElemType: ir.Float, Count: 2},
		{Name: "offsets", ElemType: ir.Vec2, Count: 2},
	}
	m.Textures = []ir.Texture{{Name: "albedo"}}
	m.Fragment.Body[0] = ir.Stmt{
		Target: "selenaOut_baseColor",
		Type:   ir.Vec3,
		Value: ir.Binary{
			Op: "*",
			L:  ir.Swizzle{E: ir.Sample{Texture: "albedo", UV: ir.Binary{Op: "+", L: ir.Ref{Name: "selenaGeo_uv"}, R: ir.Index{Arr: ir.Ref{Name: "offsets"}, Idx: ir.IntLit{Value: 0}}}}, Field: "rgb"},
			R:  ir.Ref{Name: "tint"},
		},
	}
	m.Fragment.Body[3] = ir.Stmt{
		Target: "selenaOut_roughness",
		Type:   ir.Float,
		Value: ir.Binary{
			Op: "*",
			L:  ir.Ref{Name: "wet"},
			R:  ir.Index{Arr: ir.Ref{Name: "weights"}, Idx: ir.IntLit{Value: 1}},
		},
	}

	src, err := Emit(m)
	if err != nil {
		t.Fatal(err)
	}
	wantStruct := "struct SelenaSurfaceParams {\n" +
		"  float wet;\n" +
		"  char _selenaPad0[12];\n" +
		"  packed_float3 tint;\n" +
		"  char _selenaPad1[4];\n" +
		"  float4 weights[2];\n" +
		"  float4 offsets[2];\n" +
		"};\n\n"
	if !strings.Contains(src, wantStruct) {
		t.Errorf("params struct mismatch:\nwant:\n%s\ngot:\n%s", wantStruct, src)
	}
	for _, want := range []string{
		"SelenaSurface selenaSurface(SelenaSurfaceGeo selenaGeo, constant SelenaSurfaceParams& selenaParams, texture2d<float> selenaSurfaceTex0, sampler selenaSurfaceTex0Sampler) {",
		"selenaSurfaceTex0.sample(selenaSurfaceTex0Sampler, (selenaGeo.uv + selenaParams.offsets[0].xy)).rgb * float3(selenaParams.tint)",
		"float selenaOut_roughness = (selenaParams.wet * selenaParams.weights[1].x);",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("custom params surface MSL missing %q\n--- got ---\n%s", want, src)
		}
	}
}

func TestEmitSurfaceDisplacePositionOnly(t *testing.T) {
	m := baseSurfaceModule(2)
	m.Uniforms = []ir.Binding{{Name: "amp", Type: ir.Vec3}}
	m.Textures = []ir.Texture{{Name: "height"}}
	m.SurfaceHasDisplace = true
	m.SurfaceDisplaceNormal = false
	m.Vertex = ir.Stage{
		Body: []ir.Stmt{
			// A target matching a fragment varying must stay a local variable in
			// selenaDisplace rather than being rewritten to out.<name>.
			{Target: "selenaGeo_worldPos", Type: ir.Vec3, Value: ir.Binary{Op: "*", L: ir.Ref{Name: "selenaNorm"}, R: ir.Ref{Name: "amp"}}},
			{Target: "h", Type: ir.Float, Value: ir.Swizzle{E: ir.SampleLevel{Texture: "height", UV: ir.Ref{Name: "selenaUV"}, LOD: ir.Lit{Value: 0}}, Field: "r"}},
		},
	}
	m.SurfaceDisplacePos = ir.Binary{
		Op: "+",
		L:  ir.Ref{Name: "selenaPos"},
		R:  ir.Binary{Op: "*", L: ir.Ref{Name: "selenaGeo_worldPos"}, R: ir.Binary{Op: "+", L: ir.Ref{Name: "h"}, R: ir.Ref{Name: "selenaTime"}}},
	}

	src, err := Emit(m)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"float3 selenaDisplace(float3 selenaPos, float3 selenaNorm, float2 selenaUV, float selenaTime, constant SelenaSurfaceParams& selenaParams, texture2d<float> selenaSurfaceTex0, sampler selenaSurfaceTex0Sampler) {",
		"float3 selenaGeo_worldPos = (selenaNorm * float3(selenaParams.amp));",
		"float h = selenaSurfaceTex0.sample(selenaSurfaceTex0Sampler, selenaUV, level(0.0)).r;",
		"return (selenaPos + (selenaGeo_worldPos * (h + selenaTime)));",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("position displace MSL missing %q\n--- got ---\n%s", want, src)
		}
	}
	for _, reject := range []string{"SelenaDisplaceOut", "out.selenaGeo_worldPos"} {
		if strings.Contains(src, reject) {
			t.Errorf("position displace MSL unexpectedly contains %q\n--- got ---\n%s", reject, src)
		}
	}
}

func TestEmitSurfaceDisplacePositionAndNormal(t *testing.T) {
	m := baseSurfaceModule(2)
	m.SurfaceHasDisplace = true
	m.SurfaceDisplaceNormal = true
	m.Vertex = ir.Stage{
		Body: []ir.Stmt{
			{Target: "pos", Type: ir.Vec3, Value: ir.Binary{Op: "+", L: ir.Ref{Name: "selenaPos"}, R: ir.Binary{Op: "*", L: ir.Ref{Name: "selenaNorm"}, R: ir.Call{Func: "sin", Args: []ir.Expr{ir.Ref{Name: "selenaTime"}}}}}},
			{Target: "nrm", Type: ir.Vec3, Value: ir.Call{Func: "normalize", Args: []ir.Expr{ir.Ref{Name: "selenaNorm"}}}},
		},
	}
	m.SurfaceDisplacePos = ir.Ref{Name: "pos"}
	m.SurfaceDisplaceNorm = ir.Ref{Name: "nrm"}

	src, err := Emit(m)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"struct SelenaDisplaceOut {\n  float3 position;\n  float3 normal;\n};\n\n",
		"SelenaDisplaceOut selenaDisplace(float3 selenaPos, float3 selenaNorm, float2 selenaUV, float selenaTime) {",
		"return SelenaDisplaceOut{pos, nrm};",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("position+normal displace MSL missing %q\n--- got ---\n%s", want, src)
		}
	}
}

func TestEmitSurfaceErrors(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*ir.Module)
		want   string
	}{
		{
			name:   "negative abi version",
			mutate: func(m *ir.Module) { m.SurfaceABIVersion = -1 },
			want:   "unsupported surface ABI version -1",
		},
		{
			name:   "future abi version",
			mutate: func(m *ir.Module) { m.SurfaceABIVersion = 3 },
			want:   "unsupported surface ABI version 3",
		},
		{
			name:   "wrong output count",
			mutate: func(m *ir.Module) { m.SurfaceOutputs = m.SurfaceOutputs[:len(m.SurfaceOutputs)-1] },
			want:   "got 10 surface outputs for 11 ABI fields",
		},
		{
			name:   "empty output name",
			mutate: func(m *ir.Module) { m.SurfaceOutputs[2] = "" },
			want:   "output 2 has an empty local name",
		},
		{
			name: "too many textures",
			mutate: func(m *ir.Module) {
				m.Textures = make([]ir.Texture, bindings.SurfaceMaxTextures+1)
				for i := range m.Textures {
					m.Textures[i] = ir.Texture{Name: "t" + string(rune('a'+i))}
				}
			},
			want: "supports at most 6",
		},
		{
			name:   "vertex attributes",
			mutate: func(m *ir.Module) { m.Attributes = []ir.Binding{{Name: "pos", Type: ir.Vec3}} },
			want:   "vertex attributes",
		},
		{
			name:   "instance attributes",
			mutate: func(m *ir.Module) { m.InstanceAttributes = []ir.Binding{{Name: "ofs", Type: ir.Vec3}} },
			want:   "vertex attributes",
		},
		{
			name:   "statefield",
			mutate: func(m *ir.Module) { m.StateField = "grid" },
			want:   "statefield reads",
		},
		{
			name:   "specular mrt",
			mutate: func(m *ir.Module) { m.SpecularMRT = true },
			want:   "MRT fragment outputs",
		},
		{
			name:   "fragment outputs",
			mutate: func(m *ir.Module) { m.FragmentOutputs = []ir.FragmentOutput{{Name: "a", Type: ir.Vec4}} },
			want:   "MRT fragment outputs",
		},
		{
			name:   "authored vertex",
			mutate: func(m *ir.Module) { m.VertexAuthored = true },
			want:   "authored mesh vertex stages",
		},
		{
			name:   "vertex index",
			mutate: func(m *ir.Module) { m.UsesVertexIndex = true },
			want:   "authored mesh vertex stages",
		},
		{
			name:   "instance index",
			mutate: func(m *ir.Module) { m.UsesInstanceIndex = true },
			want:   "authored mesh vertex stages",
		},
		{
			name:   "vertex body without displace",
			mutate: func(m *ir.Module) { m.Vertex.Body = []ir.Stmt{{Target: "x", Type: ir.Float, Value: ir.Lit{Value: 1}}} },
			want:   "vertex body without surface displacement",
		},
		{
			name:   "displace missing pos",
			mutate: func(m *ir.Module) { m.SurfaceHasDisplace = true },
			want:   "displacement is enabled but has no position result",
		},
		{
			name: "displace normal missing norm",
			mutate: func(m *ir.Module) {
				m.SurfaceHasDisplace = true
				m.SurfaceDisplacePos = ir.Ref{Name: "selenaPos"}
				m.SurfaceDisplaceNormal = true
			},
			want: "normal displacement is enabled but has no normal result",
		},
		{
			name:   "varying missing prefix",
			mutate: func(m *ir.Module) { m.Varyings = []ir.Binding{{Name: "worldPos", Type: ir.Vec3}} },
			want:   "is not a surface geometry field",
		},
		{
			name:   "varying unknown field",
			mutate: func(m *ir.Module) { m.Varyings = []ir.Binding{{Name: "selenaGeo_nope", Type: ir.Vec3}} },
			want:   "does not match the surface geometry ABI",
		},
		{
			name:   "varying wrong type",
			mutate: func(m *ir.Module) { m.Varyings = []ir.Binding{{Name: "selenaGeo_uv", Type: ir.Vec3}} },
			want:   "does not match the surface geometry ABI",
		},
		{
			name:   "unsupported param mat4 array",
			mutate: func(m *ir.Module) { m.ArrayUniforms = []ir.ArrayBinding{{Name: "bones", ElemType: ir.Mat4, Count: 2}} },
			want:   `params: uniform "bones": uniform arrays of mat3 or mat4 are not supported`,
		},
		{
			name:   "reserved pad prefix param",
			mutate: func(m *ir.Module) { m.Uniforms = []ir.Binding{{Name: "_selenaPad0", Type: ir.Float}} },
			want:   "reserved for Metal layout padding",
		},
		{
			name:   "unsupported bool param",
			mutate: func(m *ir.Module) { m.Uniforms = []ir.Binding{{Name: "flag", Type: ir.Bool}} },
			want:   "no Metal buffer layout",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := baseSurfaceModule(1)
			tc.mutate(&m)
			_, err := Emit(m)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want substring %q", err, tc.want)
			}
		})
	}
}
