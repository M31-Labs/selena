package wgsl

import (
	"fmt"
	"strings"

	"m31labs.dev/selena/emit/internal"
	"m31labs.dev/selena/ir"
)

// EmitStage emits a standalone programmable stage as WGSL. WGSL currently has
// no task- or mesh-shader entry point, so those stage kinds are rejected.
func EmitStage(m ir.StageModule) (string, error) {
	if err := m.Validate(); err != nil {
		return "", err
	}
	if m.Kind != ir.KindCompute {
		return "", fmt.Errorf("WGSL does not support %s stages", m.Kind)
	}
	if m.Body.Output != nil {
		return "", fmt.Errorf("WGSL compute stages cannot return a value")
	}

	var b strings.Builder
	for _, buffer := range m.StorageBuffers {
		access := buffer.Access
		if access == "" {
			access = ir.StorageReadWrite
		}
		fmt.Fprintf(&b, "@group(%d) @binding(%d) var<storage, %s> %s : array<%s>;\n",
			buffer.Group, buffer.Binding, access, buffer.Name, typeName(buffer.Type))
	}
	for _, shared := range m.WorkgroupShared {
		if shared.Count == 1 {
			fmt.Fprintf(&b, "var<workgroup> %s : %s;\n", shared.Name, typeName(shared.Type))
		} else {
			fmt.Fprintf(&b, "var<workgroup> %s : array<%s, %d>;\n", shared.Name, typeName(shared.Type), shared.Count)
		}
	}
	if b.Len() > 0 {
		b.WriteByte('\n')
	}
	name := m.Name
	if name == "" {
		name = "main"
	}
	fmt.Fprintf(&b, "@compute @workgroup_size(%d, %d, %d)\nfn %s() {\n",
		m.WorkgroupSize[0], m.WorkgroupSize[1], m.WorkgroupSize[2], name)
	internal.EmitStmtList(&b, m.Body.Body, internal.Resolver{Dialect: prismDialect}, "  ", true)
	b.WriteString("}\n")
	return b.String(), nil
}
