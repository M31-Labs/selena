package wgsl

import (
	"fmt"
	"strings"

	"m31labs.dev/selena/emit/internal"
	"m31labs.dev/selena/ir"
)

// SurfaceParamsGroup and SurfaceParamsBinding locate a surface hook's param
// uniform struct (selenaParams). The host binds group 0 and 1 itself.
const (
	SurfaceParamsGroup   = 2
	SurfaceParamsBinding = 0
)

// SurfaceRecords declares the SelenaSurfaceGeo and SelenaSurface records of
// the surface hook ABI (bindings.SurfaceABI).
func SurfaceRecords() string {
	return surfaceRecordsFor(ir.SurfaceFields)
}

// SurfaceV2Records declares SelenaSurfaceGeo and the 19-field SelenaSurface
// record of selena.surface.v2.
func SurfaceV2Records() string {
	return surfaceRecordsFor(ir.SurfaceV2Fields())
}

func surfaceRecordsFor(fields []ir.SurfaceField) string {
	var b strings.Builder
	writeRecord(&b, "SelenaSurfaceGeo", ir.SurfaceGeoFields)
	writeRecord(&b, "SelenaSurface", fields)
	return b.String()
}

func writeRecord(b *strings.Builder, name string, fields []ir.SurfaceField) {
	fmt.Fprintf(b, "struct %s {\n", name)
	for _, f := range fields {
		fmt.Fprintf(b, "  %s : %s,\n", f.Name, typeName(f.Type))
	}
	b.WriteString("};\n")
}

// emitSurface writes a surface hook: the ABI records, the param uniform
// struct, and fn selenaSurface(selenaGeo) -> SelenaSurface. Textures are not
// declared; the host declares selenaSurfaceTex<i> and its Sampler, or renames
// them to its own bindings.
func emitSurface(m ir.Module) (string, error) {
	var b strings.Builder
	b.WriteString(surfaceRecordsFor(m.ActiveSurfaceFields()))
	if len(m.Uniforms) > 0 || len(m.ArrayUniforms) > 0 {
		b.WriteString("struct SelenaSurfaceParams {\n")
		for _, u := range m.Uniforms {
			fmt.Fprintf(&b, "  %s : %s,\n", u.Name, typeName(u.Type))
		}
		for _, au := range m.ArrayUniforms {
			fmt.Fprintf(&b, "  %s : %s,\n", au.Name, arrayFieldType(au))
		}
		fmt.Fprintf(&b, "};\n@group(%d) @binding(%d) var<uniform> selenaParams : SelenaSurfaceParams;\n",
			SurfaceParamsGroup, SurfaceParamsBinding)
	}
	fs := internal.SurfaceResolver(qualified(m, true), m, "selenaParams.")
	b.WriteString("fn selenaSurface(selenaGeo : SelenaSurfaceGeo) -> SelenaSurface {\n")
	internal.EmitStmtList(&b, m.Fragment.Body, fs, "  ", true)
	fmt.Fprintf(&b, "  return SelenaSurface(%s);\n}\n", strings.Join(m.SurfaceOutputs, ", "))
	return b.String(), nil
}

// EmitSurfaceVertex emits selenaDisplace for a KindSurface module with a
// vertex displacement. The host/harness provides SelenaSurfaceParams.
func EmitSurfaceVertex(m ir.Module) (string, error) {
	return internal.Recover(func() (string, error) {
		if m.Kind != ir.KindSurface || !m.SurfaceHasDisplace {
			return "", nil
		}
		mm := m
		mm.Varyings = nil
		vs := internal.SurfaceResolver(qualified(mm, false), mm, "selenaParams.")
		vs.Fragment = false
		var b strings.Builder
		if m.SurfaceDisplaceNormal {
			b.WriteString("struct SelenaDisplaceOut {\n  position : vec3<f32>,\n  normal : vec3<f32>,\n};\n")
			b.WriteString("fn selenaDisplace(selenaPos : vec3<f32>, selenaNorm : vec3<f32>, selenaUV : vec2<f32>, selenaTime : f32) -> SelenaDisplaceOut {\n")
			internal.EmitStmtList(&b, m.Vertex.Body, vs, "  ", true)
			fmt.Fprintf(&b, "  return SelenaDisplaceOut(%s, %s);\n}\n", ir.Print(m.SurfaceDisplacePos, vs), ir.Print(m.SurfaceDisplaceNorm, vs))
		} else {
			b.WriteString("fn selenaDisplace(selenaPos : vec3<f32>, selenaNorm : vec3<f32>, selenaUV : vec2<f32>, selenaTime : f32) -> vec3<f32> {\n")
			internal.EmitStmtList(&b, m.Vertex.Body, vs, "  ", true)
			fmt.Fprintf(&b, "  return %s;\n}\n", ir.Print(m.SurfaceDisplacePos, vs))
		}
		return b.String(), nil
	})
}

// SurfaceVertexHarness wraps fragment+vertex surface hooks in a complete
// module validating both stages with naga.
func SurfaceVertexHarness(fragmentHook, vertexHook string, textures int) string {
	var b strings.Builder
	for i := 0; i < textures; i++ {
		name := ir.SurfaceTextureName(i)
		fmt.Fprintf(&b, "@group(1) @binding(%d) var %s : texture_2d<f32>;\n", 1+2*i, name)
		fmt.Fprintf(&b, "@group(1) @binding(%d) var %sSampler : sampler;\n", 2+2*i, name)
	}
	b.WriteString(fragmentHook)
	b.WriteString(vertexHook)
	pos := "selenaDisplace(position, normal, uv, 0.0)"
	if strings.Contains(vertexHook, "SelenaDisplaceOut") {
		pos += ".position"
	}
	fmt.Fprintf(&b, "\n@vertex\nfn vertexMain(@location(0) position : vec3<f32>, @location(1) normal : vec3<f32>, @location(2) uv : vec2<f32>) -> @builtin(position) vec4<f32> {\n  return vec4<f32>(%s, 1.0);\n}\n", pos)
	b.WriteString(`
@fragment
fn fragmentMain(@location(0) worldPos : vec3<f32>, @location(1) worldNormal : vec3<f32>, @location(2) uv : vec2<f32>) -> @location(0) vec4<f32> {
  let n = normalize(worldNormal);
  let s = selenaSurface(SelenaSurfaceGeo(worldPos, n, uv, vec3<f32>(1.0, 0.0, 0.0), vec3<f32>(0.0, 0.0, 1.0), vec3<f32>(0.0, 0.0, 1.0), vec4<f32>(1.0)));
  return vec4<f32>(s.baseColor * s.occlusion + s.emissive + s.normal * s.roughness * s.metallic + vec3<f32>(s.clearcoat + s.clearcoatRoughness + s.sheen + s.transmission), s.alpha);
}
`)
	return b.String()
}

// SurfaceHarness wraps a surface hook in a complete fragment module so a WGSL
// validator can check it: it declares textures textures (2D, at group 1) and a
// fragmentMain that calls the hook. Hosts splice the bare hook instead.
func SurfaceHarness(hook string, textures int) string {
	var b strings.Builder
	for i := 0; i < textures; i++ {
		name := ir.SurfaceTextureName(i)
		fmt.Fprintf(&b, "@group(1) @binding(%d) var %s : texture_2d<f32>;\n", 1+2*i, name)
		fmt.Fprintf(&b, "@group(1) @binding(%d) var %sSampler : sampler;\n", 2+2*i, name)
	}
	b.WriteString(hook)
	b.WriteString(`
@fragment
fn fragmentMain(@location(0) worldPos : vec3<f32>, @location(1) worldNormal : vec3<f32>, @location(2) uv : vec2<f32>) -> @location(0) vec4<f32> {
  let n = normalize(worldNormal);
  let s = selenaSurface(SelenaSurfaceGeo(worldPos, n, uv, vec3<f32>(1.0, 0.0, 0.0), vec3<f32>(0.0, 0.0, 1.0), vec3<f32>(0.0, 0.0, 1.0), vec4<f32>(1.0)));
  return vec4<f32>(s.baseColor * s.occlusion + s.emissive + s.normal * s.roughness * s.metallic + vec3<f32>(s.clearcoat + s.clearcoatRoughness + s.sheen + s.transmission), s.alpha);
}
`)
	return b.String()
}
