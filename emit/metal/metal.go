package metal

import (
	"fmt"
	"strings"

	"m31labs.dev/prism/dialect"
	"m31labs.dev/selena/emit/internal"
	"m31labs.dev/selena/ir"
)

var prismDialect = dialect.Metal{}

// Emit renders m as a single Metal Shading Language source with vertexMain and
// fragmentMain, for the iOS SceneKit backend consumed by gosx-native. The
// internal.Recover wrapper converts a structured emission failure
// (ir.EmitError, raised by ir.Print or emit/internal's shared statement
// emitter — see their doc comments) into this function's normal error return.
func Emit(m ir.Module) (string, error) {
	src, err := internal.Recover(func() (string, error) {
		switch m.Kind {
		case ir.KindPoints:
			return emitPoints(m)
		case ir.KindScreen:
			return emitScreen(m)
		case ir.KindPost:
			return emitPost(m)
		case ir.KindFeedback:
			return emitFeedback(m)
		case ir.KindSurface:
			return emitSurface(m)
		default:
			return emitMesh(m)
		}
	})
	if err != nil {
		return "", err
	}
	return withCapabilityPrelude(m, src), nil
}

// withCapabilityPrelude emits opt-in MSL feature markers and descriptor metadata.
// With no capabilities or resource arrays, the generated source is unchanged.
func withCapabilityPrelude(m ir.Module, src string) string {
	var b strings.Builder
	if m.Capabilities.Has(ir.CapabilityF16) {
		b.WriteString("#define SELENA_CAPABILITY_F16 1\n")
	}
	if m.Capabilities.Has(ir.CapabilitySubgroups) {
		b.WriteString("#define SELENA_CAPABILITY_SUBGROUPS 1\n")
	}
	if m.Capabilities.Has(ir.CapabilityRayQueries) {
		b.WriteString("#define SELENA_CAPABILITY_RAY_QUERIES 1\n")
	}
	if m.Capabilities.Has(ir.CapabilityMeshStages) {
		b.WriteString("#define SELENA_CAPABILITY_MESH_STAGES 1\n")
	}
	for _, resource := range m.ResourceArrays {
		if resource.Count <= 0 {
			continue
		}
		fmt.Fprintf(&b, "// Selena resource array %s: kind=%s count=%d binding=%d descriptor_indexing=%t\n", resource.Name, resource.Kind, resource.Count, resource.Binding, resource.DescriptorIndexing)
	}
	if b.Len() == 0 {
		return src
	}
	return b.String() + src
}

// emitFeedback emits a Metal compute kernel for a feedback-kind simulation step,
// analogous to the WGSL compute path (parity). state(dx, dy) reads gather from
// the inState buffer; the result is written to outState[cellIndex].
//
// Buffer contract: inState [[buffer(0)]], outState [[buffer(1)]],
// GridUniforms [[buffer(2)]], UserUniforms [[buffer(3)]] (if any).
func emitFeedback(m ir.Module) (string, error) {
	var b strings.Builder
	b.WriteString("#include <metal_stdlib>\nusing namespace metal;\n\n")
	b.WriteString("struct GridUniforms {\n  uint gridWidth;\n  uint gridLen;\n};\n\n")

	if len(m.Uniforms) > 0 || len(m.ArrayUniforms) > 0 {
		if err := writeUniformStruct(&b, "UserUniforms", m); err != nil {
			return "", err
		}
	}

	allUniforms := internal.NameSet(m.Uniforms)
	for _, au := range m.ArrayUniforms {
		allUniforms[au.Name] = true
	}
	fs := internal.Resolver{
		TypedUintLiterals: ir.NeedsTypedUintLiterals(m),
		Dialect:           prismDialect,
		Uniforms:          allUniforms,
		Fragment:          true,
		Qualified:         true,
		PackedVec3:        packedVec3Uniforms(m),
		WideArrays:        wideArrayUniforms(m),
		StateSampleFn: func(dx, dy int64) string {
			return fmt.Sprintf(
				"inState[clamp(int(cellIndex) + (%d) + (%d) * int(_grid.gridWidth), 0, int(_grid.gridLen) - 1)]",
				dx, dy)
		},
		CellUVFn: func() string {
			return "(float2(float(cellIndex % _grid.gridWidth), float(cellIndex / _grid.gridWidth)) + float2(0.5, 0.5)) / float(_grid.gridWidth)"
		},
		// computeMain returns void — an early ir.ReturnCF writes outState then
		// bare-returns, matching the final unconditional write below it.
		ReturnFn: func(val string) string {
			return "outState[cellIndex] = " + val + "; return;"
		},
	}
	setMetalCapabilityOps(&fs)
	resourceParams, err := metalResourceArrayParams(m)
	if err != nil {
		return "", err
	}

	b.WriteString("kernel void computeMain(\n")
	b.WriteString("  uint3 gid [[thread_position_in_grid]],\n")
	b.WriteString("  const device float4* inState [[buffer(0)]],\n")
	b.WriteString("  device float4* outState [[buffer(1)]],\n")
	b.WriteString("  constant GridUniforms& _grid [[buffer(2)]]")
	if len(m.Uniforms) > 0 || len(m.ArrayUniforms) > 0 {
		b.WriteString(",\n  constant UserUniforms& u [[buffer(3)]]")
	}
	for _, param := range resourceParams {
		fmt.Fprintf(&b, ",\n  %s", param)
	}
	b.WriteString("\n) {\n")
	b.WriteString("  uint cellIndex = gid.x;\n")
	b.WriteString("  if (cellIndex >= _grid.gridLen) { return; }\n")
	internal.EmitStmtList(&b, m.Fragment.Body, fs, "  ", false)
	fmt.Fprintf(&b, "  outState[cellIndex] = %s;\n}\n", ir.Print(m.Fragment.Output, fs))
	return b.String(), nil
}

// emitMesh is the original mesh pipeline emitter.
// NOTE: this emits standalone MSL functions. The SceneKit binding strategy
// (SCNProgram semantic uniforms vs. a packed argument buffer) is the binding-
// model design decision the slice is meant to expose; for now uniforms are a
// single constant buffer at [[buffer(0)]].
func emitMesh(m ir.Module) (string, error) {
	if m.VertexAuthored {
		return emitMeshAuthored(m)
	}
	resourceParams, err := metalResourceArrayParams(m)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("#include <metal_stdlib>\nusing namespace metal;\n\n")

	if len(m.Uniforms) > 0 || len(m.ArrayUniforms) > 0 {
		if err := writeUniformStruct(&b, "Uniforms", m); err != nil {
			return "", err
		}
	}

	b.WriteString("struct VertexIn {\n")
	for i, a := range m.Attributes {
		fmt.Fprintf(&b, "  %s %s [[attribute(%d)]];\n", typeName(a.Type), a.Name, i)
	}
	b.WriteString("};\n\n")

	b.WriteString("struct VertexOut {\n  float4 position [[position]];\n")
	for _, v := range m.Varyings {
		fmt.Fprintf(&b, "  %s %s;\n", typeName(v.Type), v.Name)
	}
	b.WriteString("};\n\n")

	vs := qualified(m, false)
	vs.TypedUintLiterals = ir.NeedsTypedUintLiterals(m)
	setMetalCapabilityOps(&vs)
	vparams := []string{"VertexIn in [[stage_in]]", "constant Uniforms& u [[buffer(0)]]"}
	vparams = append(vparams, resourceParams...)
	fmt.Fprintf(&b, "vertex VertexOut vertexMain(%s) {\n  VertexOut out;\n", strings.Join(vparams, ", "))
	for _, s := range m.Vertex.Body {
		if vs.Varyings[s.Target] {
			fmt.Fprintf(&b, "  out.%s = %s;\n", s.Target, ir.Print(s.Value, vs))
		} else {
			fmt.Fprintf(&b, "  %s %s = %s;\n", typeName(s.Type), s.Target, ir.Print(s.Value, vs))
		}
	}
	fmt.Fprintf(&b, "  out.position = %s;\n  return out;\n}\n\n", ir.Print(m.Vertex.Output, vs))

	fs := qualified(m, true)
	fs.TypedUintLiterals = ir.NeedsTypedUintLiterals(m)
	setMetalCapabilityOps(&fs)
	if m.SpecularMRT {
		writeSpecularFragment(&b, m, fs)
		return b.String(), nil
	}
	fragType := "float4"
	if len(m.FragmentOutputs) > 0 {
		internal.WriteFragmentResult(&b, m, fs, "metal")
		fragType = "SelenaFragment"
	}
	fragSig := "fragment " + fragType + " fragmentMain(VertexOut in [[stage_in]], constant Uniforms& u [[buffer(0)]]"
	for i, t := range m.Textures {
		fragSig += fmt.Sprintf(", %s %s [[texture(%d)]], sampler %sSampler [[sampler(%d)]]", metalTextureType(t), t.Name, i, t.Name, i)
	}
	if len(resourceParams) > 0 {
		fragSig += ", " + strings.Join(resourceParams, ", ")
	}
	b.WriteString(fragSig + ") {\n")
	internal.EmitStmtList(&b, m.Fragment.Body, fs, "  ", false)
	fmt.Fprintf(&b, "  return %s;\n}\n", ir.Print(m.Fragment.Output, fs))

	return b.String(), nil
}

// emitMeshAuthored emits a mesh material that authors its own vertex() stage (B4).
//
// The vertex function takes its index source from [[vertex_id]] (procedural
// geometry) and/or per-vertex [[stage_in]] attributes, computes the clip-space
// position from the author body, and writes author varyings into VertexOut. The
// fragment function reads them. An optional statefield adds a read-only inState
// buffer + a StateGrid uniform addressed by stateAt(uv). Legacy mesh materials go
// through emitMesh and stay byte-identical.
func emitMeshAuthored(m ir.Module) (string, error) {
	resourceParams, err := metalResourceArrayParams(m)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("#include <metal_stdlib>\nusing namespace metal;\n\n")

	// Mesh always has the mvp/normalMatrix transform uniforms, so Uniforms exists.
	if err := writeUniformStruct(&b, "Uniforms", m); err != nil {
		return "", err
	}

	if m.StateField != "" {
		b.WriteString("struct StateGrid {\n  uint gridWidth;\n  uint gridHeight;\n};\n\n")
	}

	// Instance attributes take the attribute indices after the vertex
	// attributes. The host's vertex descriptor gives their buffer layout the
	// per-instance step function.
	hasInput := len(m.Attributes) > 0 || len(m.InstanceAttributes) > 0
	if hasInput {
		b.WriteString("struct VertexIn {\n")
		for i, a := range m.Attributes {
			fmt.Fprintf(&b, "  %s %s [[attribute(%d)]];\n", typeName(a.Type), a.Name, i)
		}
		for i, a := range m.InstanceAttributes {
			fmt.Fprintf(&b, "  %s %s [[attribute(%d)]];\n", typeName(a.Type), a.Name, m.InstanceLocation(i))
		}
		b.WriteString("};\n\n")
	}

	b.WriteString("struct VertexOut {\n  float4 position [[position]];\n")
	for _, v := range m.Varyings {
		if internal.IsIntegral(v.Type) {
			fmt.Fprintf(&b, "  %s %s [[flat]];\n", typeName(v.Type), v.Name)
			continue
		}
		fmt.Fprintf(&b, "  %s %s;\n", typeName(v.Type), v.Name)
	}
	b.WriteString("};\n\n")

	// Vertex stage.
	vs := qualified(m, false)
	vs.TypedUintLiterals = ir.NeedsTypedUintLiterals(m)
	vs.StateSampleUVFn = metalStateSampleUV
	setMetalCapabilityOps(&vs)
	var vparams []string
	if m.UsesVertexIndex {
		vparams = append(vparams, "uint vertexIndex [[vertex_id]]")
	}
	if m.UsesInstanceIndex {
		vparams = append(vparams, "uint instanceIndex [[instance_id]]")
	}
	if hasInput {
		vparams = append(vparams, "VertexIn in [[stage_in]]")
	}
	vparams = append(vparams, "constant Uniforms& u [[buffer(0)]]")
	// Textures the authored vertex() samples with sampleLevel, at the same
	// [[texture(i)]] / [[sampler(i)]] indices fragmentMain uses.
	sampledInVertex := map[string]bool{}
	for _, name := range ir.VertexSampledTextures(m) {
		sampledInVertex[name] = true
	}
	for i, t := range m.Textures {
		if sampledInVertex[t.Name] {
			vparams = append(vparams, fmt.Sprintf("%s %s [[texture(%d)]]", metalTextureType(t), t.Name, i), fmt.Sprintf("sampler %sSampler [[sampler(%d)]]", t.Name, i))
		}
	}
	vparams = append(vparams, resourceParams...)
	if m.StateField != "" {
		vparams = append(vparams, "constant StateGrid& _stateGrid [[buffer(1)]]", "const device float4* _inState [[buffer(2)]]")
	}
	fmt.Fprintf(&b, "vertex VertexOut vertexMain(%s) {\n  VertexOut out;\n", strings.Join(vparams, ", "))
	internal.EmitStmtList(&b, m.Vertex.Body, vs, "  ", false)
	fmt.Fprintf(&b, "  out.position = %s;\n  return out;\n}\n\n", ir.Print(m.Vertex.Output, vs))

	// Fragment stage.
	fs := qualified(m, true)
	fs.TypedUintLiterals = ir.NeedsTypedUintLiterals(m)
	fs.StateSampleUVFn = metalStateSampleUV
	setMetalCapabilityOps(&fs)
	if m.SpecularMRT {
		writeSpecularFragment(&b, m, fs)
		return b.String(), nil
	}
	fragType := "float4"
	if len(m.FragmentOutputs) > 0 {
		internal.WriteFragmentResult(&b, m, fs, "metal")
		fragType = "SelenaFragment"
	}
	fragSig := "fragment " + fragType + " fragmentMain(VertexOut in [[stage_in]], constant Uniforms& u [[buffer(0)]]"
	for i, t := range m.Textures {
		fragSig += fmt.Sprintf(", %s %s [[texture(%d)]], sampler %sSampler [[sampler(%d)]]", metalTextureType(t), t.Name, i, t.Name, i)
	}
	if len(resourceParams) > 0 {
		fragSig += ", " + strings.Join(resourceParams, ", ")
	}
	if m.StateField != "" {
		fragSig += ", constant StateGrid& _stateGrid [[buffer(1)]], const device float4* _inState [[buffer(2)]]"
	}
	b.WriteString(fragSig + ") {\n")
	internal.EmitStmtList(&b, m.Fragment.Body, fs, "  ", false)
	fmt.Fprintf(&b, "  return %s;\n}\n", ir.Print(m.Fragment.Output, fs))

	return b.String(), nil
}

// metalStateSampleUV renders a stateAt(uv) read against the inState buffer,
// addressing the grid by a uv -> linear cell index using the StateGrid dims. B4.
func metalStateSampleUV(uv string) string {
	return fmt.Sprintf(
		"_inState[min(uint((%s).x * float(_stateGrid.gridWidth)) + uint((%s).y * float(_stateGrid.gridHeight)) * _stateGrid.gridWidth, _stateGrid.gridWidth * _stateGrid.gridHeight - 1u)]",
		uv, uv)
}

func setMetalCapabilityOps(r *internal.Resolver) {
	r.SampleArrayFn = func(array, index, uv, lod string) string {
		call := fmt.Sprintf("%s[%s].sample(%sSampler[%s], %s", array, index, array, index, uv)
		if lod != "" {
			call += fmt.Sprintf(", level(%s)", lod)
		}
		return call + ")"
	}
	r.SubgroupOpFn = func(op, value, lane string) string {
		switch op {
		case "add":
			return fmt.Sprintf("simd_sum(%s)", value)
		case "min":
			return fmt.Sprintf("simd_min(%s)", value)
		case "max":
			return fmt.Sprintf("simd_max(%s)", value)
		case "broadcast":
			return fmt.Sprintf("simd_broadcast(%s, %s)", value, lane)
		case "shuffle":
			return fmt.Sprintf("simd_shuffle(%s, %s)", value, lane)
		default:
			return value // ir.Print rejects unsupported operations before invoking this hook.
		}
	}
}

func metalResourceArrayParams(m ir.Module) ([]string, error) {
	var params []string
	for _, resource := range m.ResourceArrays {
		if resource.Count <= 0 {
			return nil, fmt.Errorf("Metal resource array %q must have a positive count", resource.Name)
		}
		var textureType string
		switch resource.Kind {
		case ir.ResourceTexture2D:
			textureType = "texture2d<float>"
		case ir.ResourceTextureCube:
			textureType = "texturecube<float>"
		default:
			return nil, fmt.Errorf("Metal does not support resource array %q of kind %q", resource.Name, resource.Kind)
		}
		params = append(params,
			fmt.Sprintf("array<%s, %d> %s [[texture(%d)]]", textureType, resource.Count, resource.Name, resource.Binding),
			fmt.Sprintf("array<sampler, %d> %sSampler [[sampler(%d)]]", resource.Count, resource.Name, resource.Binding),
		)
	}
	return params, nil
}

// emitPoints emits a Metal points/particle surface.
// User uniforms are at [[buffer(1)]]; engine structs are at [[buffer(2)]].
func emitPoints(m ir.Module) (string, error) {
	resourceParams, err := metalResourceArrayParams(m)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("#include <metal_stdlib>\nusing namespace metal;\n\n")

	// Engine structs.
	b.WriteString(`struct FrameUniforms {
  float4x4 viewMatrix;
  float4x4 projMatrix;
  float viewportWidth;
  float viewportHeight;
};

struct PointsUniforms {
  float4x4 modelMatrix;
  float4 defaultColorAndSize;
  uint4 flags;
  float4 params;
  float4 fogColor;
};

struct ParticleInstance {
  float3 position;
  float size;
  float4 color;
};

`)

	if len(m.Uniforms) > 0 {
		if err := writeUniformStruct(&b, "UserUniforms", m); err != nil {
			return "", err
		}
	}

	b.WriteString(`struct PointsOut {
  float4 clipPos [[position]];
  float3 v_color;
  float  v_fogFactor;
  float  v_alpha;
  float2 v_pointCoord;
  float  v_pointSize;
};

constant float2 _quadPos[6] = {
  {-0.5, -0.5}, {0.5, -0.5}, {-0.5, 0.5},
  { 0.5, -0.5}, {0.5,  0.5}, {-0.5, 0.5},
};

vertex PointsOut vertexMain(
  uint vertexIndex   [[vertex_id]],
  uint instanceIndex [[instance_id]],
  constant FrameUniforms&  frame     [[buffer(0)]],
  constant PointsUniforms& pts       [[buffer(2)]],
  const device ParticleInstance* particles [[buffer(3)]]
`)
	if len(m.Uniforms) > 0 {
		b.WriteString(", constant UserUniforms& u [[buffer(1)]]")
	}
	b.WriteString(`) {
  float2 quad = _quadPos[vertexIndex];
  ParticleInstance p = particles[instanceIndex];
  float3 worldPos = (pts.modelMatrix * float4(p.position, 1.0)).xyz;
  float4 viewPos  = frame.viewMatrix * float4(worldPos, 1.0);
  float rawSize = (pts.flags.y == 0u) ? pts.defaultColorAndSize.w : p.size;
  float pixelSize;
  if (pts.flags.z != 0u) {
    pixelSize = max(rawSize * (frame.viewportHeight * 0.5) / max(-viewPos.z, 0.001), 1.0);
  } else {
    pixelSize = max(rawSize, 1.0);
  }
  float minPx = max(pts.fogColor.w, 0.0);
  if (minPx > 0.0) pixelSize = max(pixelSize, minPx);
  if (pts.params.w > 0.0) pixelSize = min(pixelSize, pts.params.w);
  float4 clipPos = frame.projMatrix * viewPos;
  float2 viewport = max(float2(frame.viewportWidth, frame.viewportHeight), float2(1.0));
  float ndcX = quad.x * pixelSize / viewport.x * clipPos.w * 2.0;
  float ndcY = quad.y * pixelSize / viewport.y * clipPos.w * 2.0;
  PointsOut out;
  out.clipPos = float4(clipPos.x + ndcX, clipPos.y + ndcY, clipPos.z, clipPos.w);
  out.v_color = (pts.flags.x != 0u) ? p.color.rgb : pts.defaultColorAndSize.rgb;
  out.v_alpha = p.color.a * pts.params.x;
  out.v_pointCoord = quad + float2(0.5, 0.5);
  out.v_pointSize = pixelSize;
  if (pts.params.y != 0.0) {
    float dist = length(viewPos.xyz);
    out.v_fogFactor = clamp(exp(-pts.params.z * pts.params.z * dist * dist), 0.0, 1.0);
  } else {
    out.v_fogFactor = 1.0;
  }
  return out;
}

`)

	// Fragment stage.
	varyingSet := map[string]bool{
		"v_color": true, "v_fogFactor": true, "v_alpha": true,
		"v_pointCoord": true, "v_pointSize": true,
	}
	fs := internal.Resolver{
		TypedUintLiterals: ir.NeedsTypedUintLiterals(m),
		Dialect:           prismDialect,
		Uniforms:          internal.NameSet(m.Uniforms),
		Varyings:          varyingSet,
		Fragment:          true,
		Qualified:         true,
		PackedVec3:        packedVec3Uniforms(m),
		WideArrays:        wideArrayUniforms(m),
	}
	setMetalCapabilityOps(&fs)
	fragSig := "fragment float4 fragmentMain(PointsOut in [[stage_in]]"
	if len(m.Uniforms) > 0 {
		fragSig += ", constant UserUniforms& u [[buffer(1)]]"
	}
	if len(resourceParams) > 0 {
		fragSig += ", " + strings.Join(resourceParams, ", ")
	}
	b.WriteString(fragSig + ") {\n")
	internal.EmitStmtList(&b, m.Fragment.Body, fs, "  ", false)
	fmt.Fprintf(&b, "  return %s;\n}\n", ir.Print(m.Fragment.Output, fs))
	return b.String(), nil
}

// emitPost emits a Metal post-process pass surface.
// Engine textures: sceneColor at [[texture(0)]], sceneDepth at [[texture(2)]].
// User uniforms at [[buffer(1)]].
// Author textures and samplers start at index 3.
func emitPost(m ir.Module) (string, error) {
	resourceParams, err := metalResourceArrayParams(m)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("#include <metal_stdlib>\nusing namespace metal;\n\n")

	if len(m.Uniforms) > 0 || len(m.ArrayUniforms) > 0 {
		if err := writeUniformStruct(&b, "UserUniforms", m); err != nil {
			return "", err
		}
	}

	b.WriteString(`struct PostOut {
  float4 pos [[position]];
  float2 v_uv;
};

vertex PostOut vertexMain(uint vid [[vertex_id]]) {
  const float2 pos[3] = { {-1,-1},{3,-1},{-1,3} };
  const float2 uvs[3] = { {0,1},{2,1},{0,-1} };
  PostOut out;
  out.pos  = float4(pos[vid], 0, 1);
  out.v_uv = uvs[vid];
  return out;
}

`)

	// Array uniforms must join the uniform name set so refs like spheres[i]
	// resolve through the u. struct accessor (u.spheres[i]).
	varyingSet := map[string]bool{"v_uv": true}
	uniformSet := internal.NameSet(m.Uniforms)
	for _, au := range m.ArrayUniforms {
		uniformSet[au.Name] = true
	}
	fs := internal.Resolver{
		TypedUintLiterals: ir.NeedsTypedUintLiterals(m),
		Dialect:           prismDialect,
		Uniforms:          uniformSet,
		Varyings:          varyingSet,
		Fragment:          true,
		Qualified:         true,
		PackedVec3:        packedVec3Uniforms(m),
		WideArrays:        wideArrayUniforms(m),
		SceneSampleFn: func(name, uv string) string {
			switch name {
			case "sceneColor":
				return fmt.Sprintf("_sceneColorTex.sample(_sceneColorSamp, %s)", uv)
			case "sceneDepth":
				return fmt.Sprintf("_sceneDepthTex.sample(_sceneDepthSamp, %s)", uv)
			default:
				return "float4(0)"
			}
		},
		SceneSampleLevelFn: func(name, uv, lod string) string {
			switch name {
			case "sceneColor":
				return fmt.Sprintf("_sceneColorTex.sample(_sceneColorSamp, %s, level(%s))", uv, lod)
			case "sceneDepth":
				return fmt.Sprintf("_sceneDepthTex.sample(_sceneDepthSamp, %s, level(%s))", uv, lod)
			default:
				return "float4(0)"
			}
		},
		SceneSizeFn: func() string {
			return "float2(_sceneColorTex.get_width(), _sceneColorTex.get_height())"
		},
	}
	setMetalCapabilityOps(&fs)

	fragSig := "fragment float4 fragmentMain(PostOut in [[stage_in]], texture2d<float> _sceneColorTex [[texture(0)]], sampler _sceneColorSamp [[sampler(0)]], depth2d<float> _sceneDepthTex [[texture(2)]], sampler _sceneDepthSamp [[sampler(2)]]"
	for i, t := range m.Textures {
		fragSig += fmt.Sprintf(", %s %s [[texture(%d)]], sampler %sSampler [[sampler(%d)]]", metalTextureType(t), t.Name, 3+i, t.Name, 3+i)
	}
	if len(resourceParams) > 0 {
		fragSig += ", " + strings.Join(resourceParams, ", ")
	}
	if len(m.Uniforms) > 0 || len(m.ArrayUniforms) > 0 {
		fragSig += ", constant UserUniforms& u [[buffer(1)]]"
	}
	b.WriteString(fragSig + ") {\n")
	internal.EmitStmtList(&b, m.Fragment.Body, fs, "  ", false)
	fmt.Fprintf(&b, "  return %s;\n}\n", ir.Print(m.Fragment.Output, fs))
	return b.String(), nil
}

// typeName spells an ir.Type in Metal, delegating to prism/dialect.
func typeName(t ir.Type) string { return internal.NewBare(prismDialect).TypeName(t) }

// metalTextureType is the MSL type of a texture binding.
func metalTextureType(t ir.Texture) string {
	switch {
	case t.Cube:
		return "texturecube<float>"
	case t.Depth && t.Layered:
		return "depth2d_array<float>"
	case t.Depth:
		return "depth2d<float>"
	}
	return "texture2d<float>"
}
