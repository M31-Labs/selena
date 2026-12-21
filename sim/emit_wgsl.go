package sim

import (
	"fmt"
	"strings"

	"m31labs.dev/selena/wgslcheck"
)

// EmitWGSL emits one WGSL module containing compute, vertex, and fragment entry
// points. All stages share the same explicitly aligned structures and group-0
// resource bindings.
func EmitWGSL(spec EffectSpec) (string, error) {
	if err := spec.Validate(); err != nil {
		return "", err
	}
	source := buildWGSL(spec)
	if result := wgslcheck.Validate(source); !result.OK() {
		return "", fmt.Errorf("sim: emitted WGSL failed validation: %w", result.Err())
	}
	return source, nil
}

func buildWGSL(spec EffectSpec) string {
	var b strings.Builder
	b.WriteString("struct SimElement {\n")
	for _, field := range spec.Fields {
		fmt.Fprintf(&b, "  @align(16) %s : %s,\n", field.Name, field.Type)
	}
	b.WriteString("};\n\nstruct SimParams {\n  @align(16) element_count : u32,\n")
	for _, param := range spec.Params {
		fmt.Fprintf(&b, "  @align(16) %s : %s,\n", param.Name, param.Type)
	}
	b.WriteString("};\n\n")
	b.WriteString("struct VertexOutput {\n  @builtin(position) clip_pos : vec4<f32>,\n  @location(0) tint : vec4<f32>,\n};\n\n")
	b.WriteString("@group(0) @binding(0) var<uniform> sim_params : SimParams;\n")
	if spec.Storage.DoubleBuffered {
		b.WriteString("@group(0) @binding(1) var<storage, read> source_data : array<SimElement>;\n")
		b.WriteString("@group(0) @binding(2) var<storage, read_write> destination_data : array<SimElement>;\n")
	} else {
		b.WriteString("@group(0) @binding(1) var<storage, read_write> particle_data : array<SimElement>;\n")
	}
	b.WriteString("\n@compute @workgroup_size(")
	fmt.Fprintf(&b, "%d, 1, 1)\nfn computeMain(@builtin(global_invocation_id) invocation_id : vec3<u32>) {\n", spec.WorkgroupSize)
	b.WriteString("  let index = invocation_id.x;\n  if (index < sim_params.element_count) {\n")
	body := strings.TrimSpace(spec.StepBody.WGSL)
	if body == "" {
		if spec.Storage.DoubleBuffered {
			body = "destination_data[index] = source_data[index];"
		} else {
			body = "particle_data[index] = particle_data[index];"
		}
	}
	writeIndented(&b, body, "    ")
	b.WriteString("\n  }\n}\n\n")

	b.WriteString("@vertex\nfn vertexMain(@builtin(vertex_index) vertex_index : u32) -> VertexOutput {\n")
	b.WriteString("  var output : VertexOutput;\n  output.clip_pos = vec4<f32>(0.0, 0.0, 0.0, 1.0);\n  output.tint = vec4<f32>(1.0, 1.0, 1.0, 1.0);\n")
	if body := strings.TrimSpace(spec.Render.VertexBody.WGSL); body != "" {
		writeIndented(&b, body, "  ")
		b.WriteByte('\n')
	}
	b.WriteString("  return output;\n}\n\n@fragment\nfn fragmentMain(input : VertexOutput) -> @location(0) vec4<f32> {\n")
	if body := strings.TrimSpace(spec.Render.FragmentBody.WGSL); body != "" {
		writeIndented(&b, body, "  ")
		b.WriteByte('\n')
	}
	b.WriteString("  return input.tint;\n}\n")
	return b.String()
}

func writeIndented(b *strings.Builder, text, prefix string) {
	for i, line := range strings.Split(text, "\n") {
		if i != 0 {
			b.WriteByte('\n')
		}
		b.WriteString(prefix)
		b.WriteString(line)
	}
}

func wgslTypeToMetal(t ShaderType) string {
	switch t {
	case TypeF32:
		return "float"
	case TypeU32:
		return "uint"
	case TypeI32:
		return "int"
	case TypeVec2F32:
		return "float2"
	case TypeVec3F32:
		return "float3"
	case TypeVec4F32:
		return "float4"
	default:
		return ""
	}
}
