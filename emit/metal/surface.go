package metal

import (
	"fmt"
	"strings"

	"m31labs.dev/selena/bindings"
	"m31labs.dev/selena/emit/internal"
	"m31labs.dev/selena/ir"
)

const surfaceParamsBuffer = 2

// emitSurface writes the Metal form of the typed surface hook. A surface hook
// is a helper called by the host's fragment entry point, so its resources are
// ordinary MSL function arguments; the host binds selenaParams at buffer 2 and
// texture/sampler pair i at texture/sampler i when calling it.
func emitSurface(m ir.Module) (string, error) {
	if err := validateSurfaceModule(m); err != nil {
		return "", err
	}

	var b strings.Builder
	b.WriteString("#include <metal_stdlib>\nusing namespace metal;\n\n")
	b.WriteString(metalSurfaceRecords(m.ActiveSurfaceFields()))

	hasParams := len(m.Uniforms) > 0 || len(m.ArrayUniforms) > 0
	if hasParams {
		if err := writeUniformStruct(&b, "SelenaSurfaceParams", m); err != nil {
			return "", fmt.Errorf("surface material %q params: %w", m.Name, err)
		}
	}

	fs := surfaceResolver(m, true)
	fmt.Fprintf(&b, "// Host resource slots: params [[buffer(%d)]], texture/sampler pairs [[texture(i)]]/[[sampler(i)]].\n", surfaceParamsBuffer)
	fmt.Fprintf(&b, "SelenaSurface selenaSurface(SelenaSurfaceGeo selenaGeo%s) {\n", metalSurfaceResourceArgs(m, hasParams))
	internal.EmitStmtList(&b, m.Fragment.Body, fs, "  ", false)
	fmt.Fprintf(&b, "  return SelenaSurface{%s};\n}\n", strings.Join(m.SurfaceOutputs, ", "))

	if m.SurfaceHasDisplace {
		b.WriteString("\n")
		writeSurfaceDisplace(&b, m, hasParams)
	}
	return b.String(), nil
}

func validateSurfaceModule(m ir.Module) error {
	unsupported := func(feature string) error {
		return fmt.Errorf("surface material %q: Metal surface hooks do not support %s", m.Name, feature)
	}
	if m.SurfaceABIVersion < 0 || m.SurfaceABIVersion > 2 {
		return fmt.Errorf("surface material %q: unsupported surface ABI version %d", m.Name, m.SurfaceABIVersion)
	}
	if len(m.SurfaceOutputs) != len(m.ActiveSurfaceFields()) {
		return fmt.Errorf("surface material %q: got %d surface outputs for %d ABI fields", m.Name, len(m.SurfaceOutputs), len(m.ActiveSurfaceFields()))
	}
	for i, name := range m.SurfaceOutputs {
		if name == "" {
			return fmt.Errorf("surface material %q: output %d has an empty local name", m.Name, i)
		}
	}
	if len(m.Textures) > bindings.SurfaceMaxTextures {
		return fmt.Errorf("surface material %q: has %d textures; the surface ABI supports at most %d", m.Name, len(m.Textures), bindings.SurfaceMaxTextures)
	}
	if len(m.Attributes) > 0 || len(m.InstanceAttributes) > 0 {
		return unsupported("vertex attributes")
	}
	if m.StateField != "" {
		return unsupported("statefield reads")
	}
	if m.SpecularMRT || m.Specular != nil || len(m.FragmentOutputs) > 0 {
		return unsupported("MRT fragment outputs")
	}
	if m.VertexAuthored || m.UsesVertexIndex || m.UsesInstanceIndex {
		return unsupported("authored mesh vertex stages")
	}
	if !m.SurfaceHasDisplace && len(m.Vertex.Body) > 0 {
		return unsupported("a vertex body without surface displacement")
	}
	if m.SurfaceHasDisplace && m.SurfaceDisplacePos == nil {
		return fmt.Errorf("surface material %q: displacement is enabled but has no position result", m.Name)
	}
	if m.SurfaceDisplaceNormal && m.SurfaceDisplaceNorm == nil {
		return fmt.Errorf("surface material %q: normal displacement is enabled but has no normal result", m.Name)
	}
	geoFields := make(map[string]ir.Type, len(ir.SurfaceGeoFields))
	for _, f := range ir.SurfaceGeoFields {
		geoFields[f.Name] = f.Type
	}
	for _, v := range m.Varyings {
		name := strings.TrimPrefix(v.Name, "selenaGeo_")
		if name == v.Name {
			return fmt.Errorf("surface material %q: varying %q is not a surface geometry field", m.Name, v.Name)
		}
		if typ, ok := geoFields[name]; !ok || typ != v.Type {
			return fmt.Errorf("surface material %q: varying %q does not match the surface geometry ABI", m.Name, v.Name)
		}
	}
	return nil
}

func metalSurfaceRecords(fields []ir.SurfaceField) string {
	var b strings.Builder
	writeMetalSurfaceRecord(&b, "SelenaSurfaceGeo", ir.SurfaceGeoFields)
	writeMetalSurfaceRecord(&b, "SelenaSurface", fields)
	return b.String()
}

func writeMetalSurfaceRecord(b *strings.Builder, name string, fields []ir.SurfaceField) {
	fmt.Fprintf(b, "struct %s {\n", name)
	for _, f := range fields {
		fmt.Fprintf(b, "  %s %s;\n", typeName(f.Type), f.Name)
	}
	b.WriteString("};\n\n")
}

// metalSurfaceResourceArgs lists ordinary helper-function parameters in the
// same order as the Metal host binding slots: optional parameter block first,
// followed by each texture and its sampler.
func metalSurfaceResourceArgs(m ir.Module, hasParams bool) string {
	var args []string
	if hasParams {
		args = append(args, "constant SelenaSurfaceParams& selenaParams")
	}
	for i, t := range m.Textures {
		name := ir.SurfaceTextureName(i)
		args = append(args, metalTextureType(t)+" "+name, "sampler "+name+"Sampler")
	}
	if len(args) == 0 {
		return ""
	}
	return ", " + strings.Join(args, ", ")
}

func surfaceResolver(m ir.Module, fragment bool) internal.Resolver {
	r := internal.SurfaceResolver(qualified(m, fragment), m, "selenaParams.")
	r.Fragment = fragment
	// writeUniformStruct uses packed_float3 for std140 vec3 slots; convert the
	// value back to float3 when the hook reads such a scalar param.
	ref := r.RefFn
	packed := packedVec3Uniforms(m)
	r.RefFn = func(name string) (string, bool) {
		s, ok := ref(name)
		if ok && packed[name] {
			return "float3(" + s + ")", true
		}
		return s, ok
	}
	r.TypedUintLiterals = ir.NeedsTypedUintLiterals(m)
	return r
}

func writeSurfaceDisplace(b *strings.Builder, m ir.Module, hasParams bool) {
	mm := m
	mm.Varyings = nil
	vs := surfaceResolver(mm, false)
	if m.SurfaceDisplaceNormal {
		b.WriteString("struct SelenaDisplaceOut {\n  float3 position;\n  float3 normal;\n};\n\n")
		fmt.Fprintf(b, "SelenaDisplaceOut selenaDisplace(float3 selenaPos, float3 selenaNorm, float2 selenaUV, float selenaTime%s) {\n", metalSurfaceResourceArgs(m, hasParams))
	} else {
		fmt.Fprintf(b, "float3 selenaDisplace(float3 selenaPos, float3 selenaNorm, float2 selenaUV, float selenaTime%s) {\n", metalSurfaceResourceArgs(m, hasParams))
	}
	internal.EmitStmtList(b, m.Vertex.Body, vs, "  ", false)
	if m.SurfaceDisplaceNormal {
		fmt.Fprintf(b, "  return SelenaDisplaceOut{%s, %s};\n}\n", ir.Print(m.SurfaceDisplacePos, vs), ir.Print(m.SurfaceDisplaceNorm, vs))
	} else {
		fmt.Fprintf(b, "  return %s;\n}\n", ir.Print(m.SurfaceDisplacePos, vs))
	}
}
