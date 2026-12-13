package gles

import (
	"fmt"
	"strings"

	"m31labs.dev/selena/emit/internal"
	"m31labs.dev/selena/ir"
)

// SurfaceUniformPrefix is prepended to every param uniform in a GLES surface
// hook (bindings.SurfaceHook.GLUniformPrefix).
const SurfaceUniformPrefix = "selena_"

// SurfaceRecords declares the SelenaSurfaceGeo and SelenaSurface records of
// the surface hook ABI (bindings.SurfaceABI) in GLSL ES 3.00.
func SurfaceRecords() string {
	return surfaceRecordsFor(ir.SurfaceFields)
}

// SurfaceV2Records declares SelenaSurfaceGeo and the 19-field SelenaSurface
// record of selena.surface.v2 in GLSL ES 3.00.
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
		fmt.Fprintf(b, "  %s %s;\n", typeName(f.Type), f.Name)
	}
	b.WriteString("};\n")
}

// emitSurface writes a GLSL ES 3.00 surface hook for splicing into a host
// fragment shader after its precision statement: the ABI records, the param
// uniforms (prefixed with SurfaceUniformPrefix), and
// SelenaSurface selenaSurface(SelenaSurfaceGeo selenaGeo). The sampler2D
// uniforms selenaSurfaceTex<i> are not declared; the host declares them or
// #defines them to its own samplers.
func emitSurface(m ir.Module) string {
	var b strings.Builder
	b.WriteString(surfaceRecordsFor(m.ActiveSurfaceFields()))
	for _, u := range m.Uniforms {
		fmt.Fprintf(&b, "uniform %s %s%s;\n", typeName(u.Type), SurfaceUniformPrefix, u.Name)
	}
	for _, au := range m.ArrayUniforms {
		fmt.Fprintf(&b, "uniform %s %s%s[%d];\n", typeName(au.ElemType), SurfaceUniformPrefix, au.Name, au.Count)
	}
	fs := internal.SurfaceResolver(internal.NewBare(prismDialect), m, SurfaceUniformPrefix)
	fs.TypedUintLiterals = ir.NeedsTypedUintLiterals(m)
	b.WriteString("SelenaSurface selenaSurface(SelenaSurfaceGeo selenaGeo) {\n")
	internal.EmitStmtList(&b, m.Fragment.Body, fs, "  ", false)
	fmt.Fprintf(&b, "  return SelenaSurface(%s);\n}\n", strings.Join(m.SurfaceOutputs, ", "))
	return b.String()
}

func emitSurfaceVertex(m ir.Module) string {
	if m.Kind != ir.KindSurface || !m.SurfaceHasDisplace {
		return ""
	}
	mm := m
	mm.Varyings = nil
	vs := internal.SurfaceResolver(internal.NewBare(prismDialect), mm, SurfaceUniformPrefix)
	vs.Fragment = false
	vs.TypedUintLiterals = ir.NeedsTypedUintLiterals(m)
	var b strings.Builder
	if m.SurfaceDisplaceNormal {
		b.WriteString("struct SelenaDisplaceOut { vec3 position; vec3 normal; };\n")
		b.WriteString("SelenaDisplaceOut selenaDisplace(vec3 selenaPos, vec3 selenaNorm, vec2 selenaUV, float selenaTime) {\n")
		internal.EmitStmtList(&b, m.Vertex.Body, vs, "  ", false)
		fmt.Fprintf(&b, "  return SelenaDisplaceOut(%s, %s);\n}\n", ir.Print(m.SurfaceDisplacePos, vs), ir.Print(m.SurfaceDisplaceNorm, vs))
	} else {
		b.WriteString("vec3 selenaDisplace(vec3 selenaPos, vec3 selenaNorm, vec2 selenaUV, float selenaTime) {\n")
		internal.EmitStmtList(&b, m.Vertex.Body, vs, "  ", false)
		fmt.Fprintf(&b, "  return %s;\n}\n", ir.Print(m.SurfaceDisplacePos, vs))
	}
	return b.String()
}

// SurfaceVertexHarness wraps a GLES surface vertex hook in a complete vertex shader.
func SurfaceVertexHarness(fragmentHook, vertexHook string) string {
	var b strings.Builder
	b.WriteString("#version 300 es\nprecision highp float;\nprecision highp int;\n")
	for _, line := range strings.Split(fragmentHook, "\n") {
		if strings.HasPrefix(line, "uniform ") && !strings.Contains(line, "sampler2D") {
			b.WriteString(line + "\n")
		}
	}
	b.WriteString("in vec3 aPos;\nin vec3 aNorm;\nin vec2 aUV;\nuniform float uTime;\n")
	b.WriteString(vertexHook)
	pos := "selenaDisplace(aPos, aNorm, aUV, uTime)"
	if strings.Contains(vertexHook, "SelenaDisplaceOut selenaDisplace") {
		pos += ".position"
	}
	fmt.Fprintf(&b, "void main() { gl_Position = vec4(%s, 1.0); }\n", pos)
	return b.String()
}

// SurfaceHarness wraps a GLES surface hook in a complete GLSL ES 3.00
// fragment shader so glslangValidator can check it: it declares textures
// sampler2D uniforms and a main that calls the hook.
func SurfaceHarness(hook string, textures int) string {
	var b strings.Builder
	b.WriteString("#version 300 es\nprecision highp float;\nprecision highp int;\n")
	for i := 0; i < textures; i++ {
		fmt.Fprintf(&b, "uniform sampler2D %s;\n", ir.SurfaceTextureName(i))
	}
	b.WriteString("in vec3 vWorldPos;\nin vec3 vWorldNormal;\nin vec2 vUv;\nout vec4 fragColor;\n")
	b.WriteString(hook)
	b.WriteString(`void main() {
  vec3 n = normalize(vWorldNormal);
  SelenaSurface s = selenaSurface(SelenaSurfaceGeo(vWorldPos, n, vUv, vec3(1.0, 0.0, 0.0), vec3(0.0, 0.0, 1.0), vec3(0.0, 0.0, 1.0), vec4(1.0)));
  fragColor = vec4(s.baseColor * s.occlusion + s.emissive + s.normal * s.roughness * s.metallic + vec3(s.clearcoat + s.clearcoatRoughness + s.sheen + s.transmission), s.alpha);
}
`)
	return b.String()
}
