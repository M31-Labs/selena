package sim

import (
	"fmt"
	"strings"
)

// EmitMetal emits an MSL source file whose structures and buffer indices match
// those used by EmitWGSL.
func EmitMetal(spec EffectSpec) (string, error) {
	if err := spec.Validate(); err != nil {
		return "", err
	}
	return buildMetal(spec), nil
}

func buildMetal(spec EffectSpec) string {
	var b strings.Builder
	b.WriteString("#include <metal_stdlib>\nusing namespace metal;\n\n")
	b.WriteString("struct SimElement {\n")
	for _, field := range spec.Fields {
		fmt.Fprintf(&b, "  alignas(16) %s %s;\n", wgslTypeToMetal(field.Type), field.Name)
	}
	b.WriteString("};\n\nstruct SimParams {\n  alignas(16) uint element_count;\n")
	for _, param := range spec.Params {
		fmt.Fprintf(&b, "  alignas(16) %s %s;\n", wgslTypeToMetal(param.Type), param.Name)
	}
	b.WriteString("};\n\nstruct VertexOutput {\n  float4 clip_pos [[position]];\n  float4 tint [[user(locn0)]];\n};\n\n")

	b.WriteString("kernel void computeMain(constant SimParams& sim_params [[buffer(0)]], ")
	if spec.Storage.DoubleBuffered {
		b.WriteString("device const SimElement* source_data [[buffer(1)]], device SimElement* destination_data [[buffer(2)]], ")
	} else {
		b.WriteString("device SimElement* particle_data [[buffer(1)]], ")
	}
	b.WriteString("uint3 invocation_id [[thread_position_in_grid]]) {\n  uint index = invocation_id.x;\n  if (index < sim_params.element_count) {\n")
	body := strings.TrimSpace(spec.StepBody.Metal)
	if body == "" {
		if spec.Storage.DoubleBuffered {
			body = "destination_data[index] = source_data[index];"
		} else {
			body = "particle_data[index] = particle_data[index];"
		}
	}
	writeIndented(&b, body, "    ")
	b.WriteString("\n  }\n}\n\n")

	b.WriteString("vertex VertexOutput vertexMain(uint vertex_index [[vertex_id]], constant SimParams& sim_params [[buffer(0)]], ")
	writeMetalRenderBuffer(&b, spec)
	b.WriteString(") {\n  VertexOutput out;\n  out.clip_pos = float4(0.0f, 0.0f, 0.0f, 1.0f);\n  out.tint = float4(1.0f);\n")
	if body := strings.TrimSpace(spec.Render.VertexBody.Metal); body != "" {
		writeIndented(&b, body, "  ")
		b.WriteByte('\n')
	}
	b.WriteString("  return out;\n}\n\nfragment float4 fragmentMain(VertexOutput input [[stage_in]], constant SimParams& sim_params [[buffer(0)]], ")
	writeMetalRenderBuffer(&b, spec)
	b.WriteString(") {\n")
	if body := strings.TrimSpace(spec.Render.FragmentBody.Metal); body != "" {
		writeIndented(&b, body, "  ")
		b.WriteByte('\n')
	}
	b.WriteString("  return input.tint;\n}\n")
	return b.String()
}

func writeMetalRenderBuffer(b *strings.Builder, spec EffectSpec) {
	if spec.Storage.DoubleBuffered {
		b.WriteString("device const SimElement* destination_data [[buffer(2)]]")
	} else {
		b.WriteString("device const SimElement* particle_data [[buffer(1)]]")
	}
}
