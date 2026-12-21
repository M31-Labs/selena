package metal

import (
	"fmt"
	"strings"

	"m31labs.dev/selena/emit/internal"
	"m31labs.dev/selena/ir"
)

// EmitStage emits a standalone compute, task, or mesh shader in MSL.
func EmitStage(m ir.StageModule) (string, error) {
	if err := m.Validate(); err != nil {
		return "", err
	}
	if m.Body.Output != nil {
		return "", fmt.Errorf("Metal stage entrypoints cannot return a value")
	}

	var b strings.Builder
	b.WriteString("#include <metal_stdlib>\nusing namespace metal;\n\n")
	if m.TaskPayload != nil && (m.Kind == ir.KindTask || m.Kind == ir.KindMeshShader) {
		writeStagePayload(&b, m.TaskPayload)
	}
	if m.Kind == ir.KindMeshShader {
		b.WriteString("struct SelenaMeshVertex { float4 position [[position]]; };\n")
		b.WriteString("struct SelenaMeshPrimitive { uint value; };\n\n")
	}

	name := m.Name
	if name == "" {
		name = "main"
	}
	switch m.Kind {
	case ir.KindCompute:
		fmt.Fprintf(&b, "kernel void %s(", name)
		first := false
		writeMetalStorageParameters(&b, m, &first)
		b.WriteString(") {\n")
		writeMetalBody(&b, m)
		b.WriteString("}\n")
	case ir.KindTask:
		fmt.Fprintf(&b, "[[object]] void %s(", name)
		first := false
		writeMetalStorageParameters(&b, m, &first)
		writeMetalTaskPayloadParameter(&b, m.TaskPayload, &first, false)
		fmt.Fprintf(&b, ") [[max_total_threads_per_threadgroup(%d)]] {\n", workgroupInvocations(m.WorkgroupSize))
		writeMetalBody(&b, m)
		b.WriteString("}\n")
	case ir.KindMeshShader:
		fmt.Fprintf(&b, "[[mesh]] void %s(mesh<SelenaMeshVertex, SelenaMeshPrimitive, topology::%s> output [[mesh]]", name, metalTopology(m.MeshOutput.Topology))
		first := true
		writeMetalStorageParameters(&b, m, &first)
		writeMetalTaskPayloadParameter(&b, m.TaskPayload, &first, true)
		fmt.Fprintf(&b, ") [[max_vertex_count(%d)]] [[max_primitive_count(%d)]] [[topology(\"%s\")]] [[max_total_threads_per_threadgroup(%d)]] {\n",
			m.MeshOutput.MaxVertices, m.MeshOutput.MaxPrimitives, metalTopology(m.MeshOutput.Topology), workgroupInvocations(m.WorkgroupSize))
		writeMetalBody(&b, m)
		b.WriteString("}\n")
	}
	return b.String(), nil
}

func writeMetalStorageParameters(b *strings.Builder, m ir.StageModule, first *bool) {
	for _, buffer := range m.StorageBuffers {
		if *first {
			b.WriteString(", ")
		}
		constQualifier := ""
		if buffer.Access == ir.StorageRead {
			constQualifier = "const "
		}
		fmt.Fprintf(b, "device %s%s* %s [[buffer(%d)]]", constQualifier, typeName(buffer.Type), buffer.Name, metalBufferIndex(buffer.Group, buffer.Binding))
		*first = true
	}
}

func writeMetalBody(b *strings.Builder, m ir.StageModule) {
	for _, shared := range m.WorkgroupShared {
		if shared.Count == 1 {
			fmt.Fprintf(b, "  threadgroup %s %s;\n", typeName(shared.Type), shared.Name)
		} else {
			fmt.Fprintf(b, "  threadgroup %s %s[%d];\n", typeName(shared.Type), shared.Name, shared.Count)
		}
	}
	internal.EmitStmtList(b, m.Body.Body, internal.Resolver{Dialect: prismDialect}, "  ", false)
}

func writeStagePayload(b *strings.Builder, payload *ir.TaskPayload) {
	b.WriteString("struct SelenaTaskPayload {\n")
	if len(payload.Fields) > 0 {
		for _, field := range payload.Fields {
			fmt.Fprintf(b, "  %s %s;\n", typeName(field.Type), field.Name)
		}
	} else if payload.Type != "" {
		fmt.Fprintf(b, "  %s value;\n", typeName(payload.Type))
	} else {
		b.WriteString("  uint value;\n")
	}
	b.WriteString("};\n\n")
}

func writeMetalTaskPayloadParameter(b *strings.Builder, payload *ir.TaskPayload, first *bool, readOnly bool) {
	if payload == nil {
		return
	}
	if *first {
		b.WriteString(", ")
	}
	if readOnly {
		b.WriteString("const ")
	}
	b.WriteString("SelenaTaskPayload& payload [[object_data]]")
	*first = true
}

func metalTopology(topology ir.MeshTopology) string {
	switch topology {
	case ir.MeshTopologyPoints, "point":
		return "point"
	case ir.MeshTopologyLines, "line":
		return "line"
	default:
		return "triangle"
	}
}

func workgroupInvocations(size [3]uint32) uint64 {
	return uint64(size[0]) * uint64(size[1]) * uint64(size[2])
}

func metalBufferIndex(group, binding uint32) uint64 {
	// MSL has a flat buffer namespace. Reserve 32 slots per WGSL group so
	// group-zero bindings retain their original indices.
	return uint64(group)*32 + uint64(binding)
}
