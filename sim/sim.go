// Package sim describes single-file compute-and-render effects and emits them
// as matching WGSL and Metal shader modules.
package sim

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"

	"m31labs.dev/selena/wgslcheck"
)

// ShaderType is a scalar or vector type supported by the portable effect ABI.
type ShaderType string

const (
	TypeF32     ShaderType = "f32"
	TypeU32     ShaderType = "u32"
	TypeI32     ShaderType = "i32"
	TypeVec2F32 ShaderType = "vec2<f32>"
	TypeVec3F32 ShaderType = "vec3<f32>"
	TypeVec4F32 ShaderType = "vec4<f32>"
)

// StructField describes one field in every element of a storage buffer.
type StructField struct {
	Name string     `json:"name"`
	Type ShaderType `json:"type"`
}

// StorageBufferSpec names the logical element buffer and selects ping-pong
// storage. Ping-pong shaders expose source_data and destination_data; in-place
// shaders expose particle_data to their compute body.
type StorageBufferSpec struct {
	Name           string `json:"name"`
	DoubleBuffered bool   `json:"double_buffered"`
}

// ParamRange is an optional numeric UI range hint.
type ParamRange struct {
	Min float64 `json:"min"`
	Max float64 `json:"max"`
}

// ColorUIHint describes how a vector parameter should be presented by a UI.
type ColorUIHint struct {
	ColorSpace string `json:"color_space,omitempty"`
	Alpha      bool   `json:"alpha,omitempty"`
}

// ParamSpec declares a typed uniform and optional editor metadata. Default may
// be a numeric scalar or a []float64 matching a vector parameter's width.
type ParamSpec struct {
	Name      string       `json:"name"`
	Type      ShaderType   `json:"type"`
	Default   any          `json:"default,omitempty"`
	Range     *ParamRange  `json:"range,omitempty"`
	ColorHint *ColorUIHint `json:"color_hint,omitempty"`
}

// StepBody contains equivalent snippets for each target language. Snippets are
// inserted inside the bounds-checked compute branch. The ping-pong names are
// source_data/destination_data; in-place effects use particle_data.
type StepBody struct {
	WGSL  string `json:"wgsl,omitempty"`
	Metal string `json:"metal,omitempty"`
}

// RenderSpec contains vertex and fragment snippets for the generated render
// entry points. WGSL snippets can update output; Metal snippets can update out.
type RenderSpec struct {
	VertexBody   StepBody `json:"vertex_body,omitempty"`
	FragmentBody StepBody `json:"fragment_body,omitempty"`
}

// EffectSpec is the complete portable description of one compute/render effect.
type EffectSpec struct {
	Name          string            `json:"name"`
	ElementCount  uint32            `json:"element_count"`
	WorkgroupSize uint32            `json:"workgroup_size"`
	Fields        []StructField     `json:"fields"`
	Storage       StorageBufferSpec `json:"storage"`
	Params        []ParamSpec       `json:"params,omitempty"`
	StepBody      StepBody          `json:"step_body"`
	Render        RenderSpec        `json:"render"`
}

// EffectRuntimeDescriptor is the stable, shader-independent runtime metadata
// consumed by hosts which allocate buffers and expose effect parameters.
type EffectRuntimeDescriptor struct {
	Name          string            `json:"name"`
	ElementCount  uint32            `json:"element_count"`
	WorkgroupSize uint32            `json:"workgroup_size"`
	Fields        []StructField     `json:"fields"`
	Storage       StorageBufferSpec `json:"storage"`
	Params        []ParamSpec       `json:"params,omitempty"`
}

var identifierRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

var wgslKeywords = map[string]bool{
	"alias": true, "break": true, "case": true, "const": true, "const_assert": true,
	"continue": true, "continuing": true, "default": true, "diagnostic": true,
	"discard": true, "else": true, "enable": true, "false": true, "fn": true,
	"for": true, "function": true, "if": true, "let": true, "loop": true,
	"override": true, "private": true, "read": true, "read_write": true,
	"return": true, "storage": true, "struct": true, "switch": true, "true": true,
	"uniform": true, "var": true, "while": true, "workgroup": true,
}

func validIdentifier(name string) bool {
	return identifierRE.MatchString(name) && !wgslKeywords[name]
}

func supportedType(t ShaderType) bool {
	switch t {
	case TypeF32, TypeU32, TypeI32, TypeVec2F32, TypeVec3F32, TypeVec4F32:
		return true
	default:
		return false
	}
}

func vectorWidth(t ShaderType) int {
	switch t {
	case TypeVec2F32:
		return 2
	case TypeVec3F32:
		return 3
	case TypeVec4F32:
		return 4
	default:
		return 0
	}
}

// Validate checks effect metadata, supported layouts, and the generated WGSL.
func (spec EffectSpec) Validate() error {
	if !validIdentifier(spec.Name) {
		return fmt.Errorf("sim: invalid effect name %q", spec.Name)
	}
	if spec.ElementCount == 0 {
		return fmt.Errorf("sim: element count must be positive")
	}
	if spec.WorkgroupSize == 0 || spec.WorkgroupSize > 256 {
		return fmt.Errorf("sim: workgroup size must be between 1 and 256")
	}
	if !validIdentifier(spec.Storage.Name) {
		return fmt.Errorf("sim: invalid storage buffer name %q", spec.Storage.Name)
	}
	if len(spec.Fields) == 0 {
		return fmt.Errorf("sim: at least one storage field is required")
	}
	fields := make(map[string]bool, len(spec.Fields))
	for _, field := range spec.Fields {
		if !validIdentifier(field.Name) {
			return fmt.Errorf("sim: invalid storage field name %q", field.Name)
		}
		if fields[field.Name] {
			return fmt.Errorf("sim: duplicate storage field %q", field.Name)
		}
		fields[field.Name] = true
		if !supportedType(field.Type) {
			return fmt.Errorf("sim: unsupported type %q for field %q", field.Type, field.Name)
		}
	}
	params := make(map[string]bool, len(spec.Params)+1)
	params["element_count"] = true
	for _, param := range spec.Params {
		if !validIdentifier(param.Name) {
			return fmt.Errorf("sim: invalid parameter name %q", param.Name)
		}
		if params[param.Name] {
			return fmt.Errorf("sim: duplicate or reserved parameter name %q", param.Name)
		}
		params[param.Name] = true
		if !supportedType(param.Type) {
			return fmt.Errorf("sim: unsupported type %q for parameter %q", param.Type, param.Name)
		}
		if param.Range != nil {
			if math.IsNaN(param.Range.Min) || math.IsNaN(param.Range.Max) || math.IsInf(param.Range.Min, 0) || math.IsInf(param.Range.Max, 0) || param.Range.Min > param.Range.Max {
				return fmt.Errorf("sim: invalid range for parameter %q", param.Name)
			}
			if value, ok := numericValue(param.Default); ok && (value < param.Range.Min || value > param.Range.Max) {
				return fmt.Errorf("sim: default for parameter %q is outside its range", param.Name)
			}
		}
		if param.ColorHint != nil && vectorWidth(param.Type) != 3 && vectorWidth(param.Type) != 4 {
			return fmt.Errorf("sim: color hint requires a vec3<f32> or vec4<f32> parameter %q", param.Name)
		}
		if err := validateDefault(param); err != nil {
			return err
		}
	}

	checked := wgslcheck.Validate(buildWGSL(spec))
	if err := checked.Err(); err != nil {
		return fmt.Errorf("sim: generated WGSL is invalid: %w", err)
	}
	return nil
}

func numericValue(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int32:
		return float64(v), true
	case int64:
		return float64(v), true
	case uint:
		return float64(v), true
	case uint32:
		return float64(v), true
	case uint64:
		return float64(v), true
	default:
		return 0, false
	}
}

func validateDefault(param ParamSpec) error {
	if param.Default == nil {
		return nil
	}
	if width := vectorWidth(param.Type); width != 0 {
		values, ok := param.Default.([]float64)
		if !ok || len(values) != width {
			return fmt.Errorf("sim: vector default for parameter %q must be a []float64 of length %d", param.Name, width)
		}
		for _, value := range values {
			if math.IsNaN(value) || math.IsInf(value, 0) {
				return fmt.Errorf("sim: non-finite default for parameter %q", param.Name)
			}
		}
		return nil
	}
	value, ok := numericValue(param.Default)
	if !ok || math.IsNaN(value) || math.IsInf(value, 0) {
		return fmt.Errorf("sim: scalar default for parameter %q must be a finite number", param.Name)
	}
	return nil
}

// MarshalRuntimeJSON serializes the allocation and UI metadata deterministically.
func (spec EffectSpec) MarshalRuntimeJSON() ([]byte, error) {
	if err := spec.Validate(); err != nil {
		return nil, err
	}
	descriptor := EffectRuntimeDescriptor{
		Name:          spec.Name,
		ElementCount:  spec.ElementCount,
		WorkgroupSize: spec.WorkgroupSize,
		Fields:        append([]StructField(nil), spec.Fields...),
		Storage:       spec.Storage,
		Params:        append([]ParamSpec(nil), spec.Params...),
	}
	return json.Marshal(descriptor)
}

func floatRange(min, max float64) *ParamRange {
	return &ParamRange{Min: min, Max: max}
}

var (
	// CurlNoiseParticlesSpec is a compact ping-pong particle advection preset.
	CurlNoiseParticlesSpec = EffectSpec{
		Name: "CurlNoiseParticles", ElementCount: 4096, WorkgroupSize: 64,
		Fields:  []StructField{{"position", TypeVec4F32}, {"velocity", TypeVec4F32}},
		Storage: StorageBufferSpec{Name: "particles", DoubleBuffered: true},
		Params:  []ParamSpec{{Name: "time_step", Type: TypeF32, Default: 0.016, Range: floatRange(0, 0.1)}, {Name: "curl_strength", Type: TypeF32, Default: 1, Range: floatRange(0, 4)}},
		StepBody: StepBody{
			WGSL:  `let current = source_data[index]; var next = current; next.position = vec4<f32>(current.position.xyz + current.velocity.xyz * sim_params.time_step, current.position.w); destination_data[index] = next;`,
			Metal: `SimElement current = source_data[index]; SimElement next = current; next.position = float4(current.position.xyz + current.velocity.xyz * sim_params.time_step, current.position.w); destination_data[index] = next;`,
		},
	}
	// SpringAttractorsSpec is a damped spring particle preset.
	SpringAttractorsSpec = EffectSpec{
		Name: "SpringAttractors", ElementCount: 2048, WorkgroupSize: 64,
		Fields:  []StructField{{"position", TypeVec4F32}, {"velocity", TypeVec4F32}},
		Storage: StorageBufferSpec{Name: "attractors", DoubleBuffered: true},
		Params:  []ParamSpec{{Name: "stiffness", Type: TypeF32, Default: 2, Range: floatRange(0, 10)}, {Name: "damping", Type: TypeF32, Default: 0.2, Range: floatRange(0, 1)}},
		StepBody: StepBody{
			WGSL:  `let current = source_data[index]; var next = current; let force = -current.position.xyz * sim_params.stiffness - current.velocity.xyz * sim_params.damping; next.velocity = vec4<f32>(current.velocity.xyz + force * 0.016, current.velocity.w); next.position = vec4<f32>(current.position.xyz + next.velocity.xyz * 0.016, current.position.w); destination_data[index] = next;`,
			Metal: `SimElement current = source_data[index]; SimElement next = current; float3 force = -current.position.xyz * sim_params.stiffness - current.velocity.xyz * sim_params.damping; next.velocity = float4(current.velocity.xyz + force * 0.016f, current.velocity.w); next.position = float4(current.position.xyz + next.velocity.xyz * 0.016f, current.position.w); destination_data[index] = next;`,
		},
	}
	// RippleHeightfieldSpec is a scalar height/velocity wave simulation preset.
	RippleHeightfieldSpec = EffectSpec{
		Name: "RippleHeightfield", ElementCount: 4096, WorkgroupSize: 128,
		Fields:  []StructField{{"height", TypeF32}, {"velocity", TypeF32}},
		Storage: StorageBufferSpec{Name: "heightfield", DoubleBuffered: true},
		Params:  []ParamSpec{{Name: "wave_speed", Type: TypeF32, Default: 1, Range: floatRange(0, 4)}, {Name: "damping", Type: TypeF32, Default: 0.02, Range: floatRange(0, 1)}},
		StepBody: StepBody{
			WGSL:  `let current = source_data[index]; var next = current; next.height = current.height + current.velocity * 0.016; next.velocity = current.velocity * (1.0 - sim_params.damping); destination_data[index] = next;`,
			Metal: `SimElement current = source_data[index]; SimElement next = current; next.height = current.height + current.velocity * 0.016f; next.velocity = current.velocity * (1.0f - sim_params.damping); destination_data[index] = next;`,
		},
	}
	// FlockingBoidsSpec is a minimal velocity-alignment boids update preset.
	FlockingBoidsSpec = EffectSpec{
		Name: "FlockingBoids", ElementCount: 2048, WorkgroupSize: 64,
		Fields:  []StructField{{"position", TypeVec4F32}, {"velocity", TypeVec4F32}},
		Storage: StorageBufferSpec{Name: "boids", DoubleBuffered: true},
		Params:  []ParamSpec{{Name: "alignment", Type: TypeF32, Default: 0.1, Range: floatRange(0, 2)}, {Name: "max_speed", Type: TypeF32, Default: 1, Range: floatRange(0, 8)}},
		StepBody: StepBody{
			WGSL:  `let current = source_data[index]; var next = current; next.position = vec4<f32>(current.position.xyz + current.velocity.xyz * 0.016, current.position.w); destination_data[index] = next;`,
			Metal: `SimElement current = source_data[index]; SimElement next = current; next.position = float4(current.position.xyz + current.velocity.xyz * 0.016f, current.position.w); destination_data[index] = next;`,
		},
	}
)
