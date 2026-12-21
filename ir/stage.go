package ir

import (
	"fmt"
	"unicode"
)

// KindCompute, KindTask, and KindMeshShader identify standalone programmable
// GPU stages, alongside the material-oriented kinds declared in ir.go.
const (
	KindCompute    Kind = "compute"
	KindTask       Kind = "task"
	KindMeshShader Kind = "mesh_shader"
)

// StorageAccess describes the operations permitted on a storage buffer.
type StorageAccess string

const (
	StorageRead      StorageAccess = "read"
	StorageReadWrite StorageAccess = "read_write"
)

// StorageBuffer is a storage resource binding. Type is the runtime array's
// element type; Group and Binding are its resource binding coordinates.
type StorageBuffer struct {
	Name    string
	Group   uint32
	Binding uint32
	Type    Type
	Access  StorageAccess
}

// WorkgroupShared is workgroup-local storage. Count == 1 declares one value.
type WorkgroupShared struct {
	Name  string
	Type  Type
	Count uint32
}

// PayloadField declares one field in a task payload record.
type PayloadField struct {
	Name string
	Type Type
}

// TaskPayload describes data shared by task and mesh shader invocations.
type TaskPayload struct {
	Type   Type
	Fields []PayloadField
}

// MeshTopology is the primitive topology emitted by a mesh shader.
type MeshTopology string

const (
	MeshTopologyPoints    MeshTopology = "points"
	MeshTopologyLines     MeshTopology = "lines"
	MeshTopologyTriangles MeshTopology = "triangles"
)

// MeshOutput contains mesh output topology and per-workgroup upper bounds.
type MeshOutput struct {
	Topology      MeshTopology
	MaxVertices   uint32
	MaxPrimitives uint32
}

// StageModule is the backend-neutral IR representation of a compute, task, or
// mesh shader stage. Body contains lowered statements and an optional result.
type StageModule struct {
	Name            string
	Kind            Kind
	WorkgroupSize   [3]uint32
	StorageBuffers  []StorageBuffer
	WorkgroupShared []WorkgroupShared
	TaskPayload     *TaskPayload
	MeshOutput      *MeshOutput
	Body            Stage
}

// ValidateStageModule validates the descriptor and resource declarations.
func ValidateStageModule(module StageModule) error { return module.Validate() }

// Validate rejects zero workgroup dimensions, conflicting/invalid bindings,
// and invalid mesh output declarations.
func (m StageModule) Validate() error {
	switch m.Kind {
	case KindCompute, KindTask, KindMeshShader:
	default:
		return fmt.Errorf("unknown programmable stage kind %q", m.Kind)
	}
	for i, size := range m.WorkgroupSize {
		if size == 0 {
			return fmt.Errorf("workgroup size dimension %d must be non-zero", i)
		}
	}

	names := make(map[string]string, len(m.StorageBuffers)+len(m.WorkgroupShared))
	bindings := make(map[[2]uint32]string, len(m.StorageBuffers))
	for _, b := range m.StorageBuffers {
		if !validStageIdentifier(b.Name) {
			return fmt.Errorf("invalid storage buffer name %q", b.Name)
		}
		if prev, exists := names[b.Name]; exists {
			return fmt.Errorf("resource name %q is used by both %s and storage buffer", b.Name, prev)
		}
		if !validStageType(b.Type) {
			return fmt.Errorf("storage buffer %q has invalid element type %q", b.Name, b.Type)
		}
		if b.Access != "" && b.Access != StorageRead && b.Access != StorageReadWrite {
			return fmt.Errorf("storage buffer %q has invalid access %q", b.Name, b.Access)
		}
		key := [2]uint32{b.Group, b.Binding}
		if prev, exists := bindings[key]; exists {
			return fmt.Errorf("storage buffers %q and %q use the same group %d binding %d", prev, b.Name, b.Group, b.Binding)
		}
		bindings[key] = b.Name
		names[b.Name] = "storage buffer"
	}
	for _, shared := range m.WorkgroupShared {
		if !validStageIdentifier(shared.Name) {
			return fmt.Errorf("invalid workgroup shared name %q", shared.Name)
		}
		if prev, exists := names[shared.Name]; exists {
			return fmt.Errorf("resource name %q is used by both %s and workgroup shared storage", shared.Name, prev)
		}
		if !validStageType(shared.Type) {
			return fmt.Errorf("workgroup shared %q has invalid type %q", shared.Name, shared.Type)
		}
		if shared.Count == 0 {
			return fmt.Errorf("workgroup shared %q count must be non-zero", shared.Name)
		}
		names[shared.Name] = "workgroup shared storage"
	}
	if m.TaskPayload != nil {
		if m.TaskPayload.Type != "" && !validStageType(m.TaskPayload.Type) {
			return fmt.Errorf("task payload has invalid type %q", m.TaskPayload.Type)
		}
		payloadNames := map[string]bool{}
		for _, field := range m.TaskPayload.Fields {
			if !validStageIdentifier(field.Name) {
				return fmt.Errorf("invalid task payload field name %q", field.Name)
			}
			if payloadNames[field.Name] {
				return fmt.Errorf("duplicate task payload field %q", field.Name)
			}
			if !validStageType(field.Type) {
				return fmt.Errorf("task payload field %q has invalid type %q", field.Name, field.Type)
			}
			payloadNames[field.Name] = true
		}
	}
	if m.Kind == KindMeshShader {
		if m.MeshOutput == nil {
			return fmt.Errorf("mesh shader stage requires mesh output limits")
		}
		if !validMeshTopology(m.MeshOutput.Topology) {
			return fmt.Errorf("invalid mesh output topology %q", m.MeshOutput.Topology)
		}
		if m.MeshOutput.MaxVertices == 0 || m.MeshOutput.MaxPrimitives == 0 {
			return fmt.Errorf("mesh output maxVertices and maxPrimitives must be non-zero")
		}
	}
	return nil
}

func validStageIdentifier(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		if r == '_' || unicode.IsLetter(r) || (i > 0 && unicode.IsDigit(r)) {
			continue
		}
		return false
	}
	return true
}

func validStageType(t Type) bool {
	switch t {
	case Float, Int, Uint, Bool, Vec2, Vec3, Vec4, Mat3, Mat4:
		return true
	default:
		return false
	}
}

func validMeshTopology(t MeshTopology) bool {
	switch t {
	case MeshTopologyPoints, MeshTopologyLines, MeshTopologyTriangles, "point", "line", "triangle":
		return true
	default:
		return false
	}
}
