package hir

import (
	"fmt"
	"unicode"
)

// KindCompute, KindTask, and KindMeshShader identify standalone programmable
// GPU stages. They extend Kind without changing the material-stage enum in hir.go.
const (
	KindCompute    Kind = "compute"
	KindTask       Kind = "task"
	KindMeshShader Kind = "mesh_shader"
)

const Bool Type = "bool"

// StorageAccess describes the operations permitted on a storage buffer.
type StorageAccess string

const (
	StorageRead      StorageAccess = "read"
	StorageReadWrite StorageAccess = "read_write"
)

// StorageBuffer declares a bound storage buffer. Type is the element type of
// its runtime-sized array. Group and Binding are the shader resource binding
// coordinates; the zero value of Group is the usual default group.
type StorageBuffer struct {
	Name    string
	Group   uint32
	Binding uint32
	Type    Type
	Access  StorageAccess
}

// WorkgroupShared declares workgroup-local storage. Count == 1 declares a
// scalar value; larger counts declare an array of that many elements.
type WorkgroupShared struct {
	Name  string
	Type  Type
	Count uint32
}

// PayloadField declares one named member of a task payload record.
type PayloadField struct {
	Name string
	Type Type
}

// TaskPayload describes the data shared by task and mesh shader invocations.
// Type may describe an opaque/predeclared payload; Fields can instead describe
// its record layout directly.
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

// MeshOutput contains the output topology and the declared upper bounds for a
// mesh workgroup's vertices and primitives.
type MeshOutput struct {
	Topology      MeshTopology
	MaxVertices   uint32
	MaxPrimitives uint32
}

// StageSpec is the HIR description of one compute, task, or mesh shader stage.
// Body contains its imperative code and optional result expression.
type StageSpec struct {
	Name            string
	Kind            Kind
	WorkgroupSize   [3]uint32
	StorageBuffers  []StorageBuffer
	WorkgroupShared []WorkgroupShared
	TaskPayload     *TaskPayload
	MeshOutput      *MeshOutput
	Body            Func
}

// ValidateStageSpec validates stage resources and stage-specific limits.
func ValidateStageSpec(spec StageSpec) error { return spec.Validate() }

// Validate rejects incomplete workgroups, invalid resource declarations, and
// mesh output limits that cannot describe a valid mesh stage.
func (s StageSpec) Validate() error {
	switch s.Kind {
	case KindCompute, KindTask, KindMeshShader:
	default:
		return fmt.Errorf("unknown programmable stage kind %q", s.Kind)
	}
	for i, size := range s.WorkgroupSize {
		if size == 0 {
			return fmt.Errorf("workgroup size dimension %d must be non-zero", i)
		}
	}

	names := make(map[string]string, len(s.StorageBuffers)+len(s.WorkgroupShared))
	bindings := make(map[[2]uint32]string, len(s.StorageBuffers))
	for _, b := range s.StorageBuffers {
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
	for _, shared := range s.WorkgroupShared {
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
	if s.TaskPayload != nil {
		if s.TaskPayload.Type != "" && !validStageType(s.TaskPayload.Type) {
			return fmt.Errorf("task payload has invalid type %q", s.TaskPayload.Type)
		}
		payloadNames := map[string]bool{}
		for _, field := range s.TaskPayload.Fields {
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
	if s.Kind == KindMeshShader {
		if s.MeshOutput == nil {
			return fmt.Errorf("mesh shader stage requires mesh output limits")
		}
		if !validMeshTopology(s.MeshOutput.Topology) {
			return fmt.Errorf("invalid mesh output topology %q", s.MeshOutput.Topology)
		}
		if s.MeshOutput.MaxVertices == 0 || s.MeshOutput.MaxPrimitives == 0 {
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
		if (r == '_' || unicode.IsLetter(r)) || (i > 0 && unicode.IsDigit(r)) {
			continue
		}
		return false
	}
	return true
}

func validStageType(t Type) bool {
	switch t {
	case Bool, Float, Int, Uint, Color, Vec2, Vec3, Vec4, Mat3, Mat4:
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
