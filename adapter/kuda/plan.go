// Package kuda links Selena compute and render stages for a Kuda application.
// The stages have independent binding coordinates. Matching resource names
// refer to the same device allocation, including storage-to-vertex handoffs.
package kuda

import (
	"fmt"
	"sort"

	"m31labs.dev/selena/adapter/kuda/surface"
	"m31labs.dev/selena/bindings"
	"m31labs.dev/selena/compute"
	cir "m31labs.dev/selena/compute/ir"
	"m31labs.dev/selena/emit/wgsl"
	"m31labs.dev/selena/lower"
	"m31labs.dev/selena/pipeline"
	"m31labs.dev/selena/result"
)

const Schema = "selena.kuda.v1"

type Plan struct {
	Schema       string           `json:"schema"`
	Compute      *Compute         `json:"compute,omitempty"`
	Render       *Render          `json:"render,omitempty"`
	Layout       *bindings.Layout `json:"layout,omitempty"`
	DefaultFrame []float32        `json:"defaultFrame,omitempty"`
}

type Compute struct {
	Source  string   `json:"source"`
	Kernels []Kernel `json:"kernels"`
	Groups  Groups   `json:"groups"`
}
type Kernel struct {
	Name          string `json:"name"`
	WorkgroupSize [3]int `json:"workgroupSize"`
}
type Render struct {
	Source   string   `json:"source"`
	Vertex   string   `json:"vertex"`
	Fragment string   `json:"fragment"`
	Buffers  []Buffer `json:"buffers"`
	Groups   Groups   `json:"groups"`
	// A nil slice means ordinary color output. An explicit empty list
	// selects a depth-only pass. Preserve that distinction in JSON.
	Outputs []bindings.FragmentOutput `json:"outputs,omitzero"`
	bindings.PipelineState
}
type Buffer struct {
	Name        string      `json:"name"`
	ArrayStride int         `json:"arrayStride"`
	StepMode    string      `json:"stepMode"`
	Attributes  []Attribute `json:"attributes"`
}
type Attribute struct {
	ShaderLocation int    `json:"shaderLocation"`
	Offset         int    `json:"offset"`
	Format         string `json:"format"`
}

// Groups is indexed by group number. An empty group keeps later indices stable.
type Groups [][]Binding
type Binding struct {
	Name    string `json:"name"`
	Binding int    `json:"binding"`
	Kind    string `json:"kind"`
	Format  string `json:"format,omitempty"`
}

type resource struct {
	group int
	Binding
}

func slot(group, binding int, name, kind string) resource {
	return resource{group, Binding{Name: name, Binding: binding, Kind: kind}}
}

func groups(resources []resource) (Groups, error) {
	out := Groups{}
	names := map[string]bool{}
	for _, r := range resources {
		if r.group < 0 || r.group >= 4 || r.Binding.Binding < 0 || r.Binding.Binding >= 1000 {
			return nil, fmt.Errorf("%s: invalid WebGPU slot (%d, %d)", r.Name, r.group, r.Binding.Binding)
		}
		if r.Name == "" || names[r.Name] {
			return nil, fmt.Errorf("empty or duplicate resource name %q", r.Name)
		}
		names[r.Name] = true
		for len(out) <= r.group {
			out = append(out, []Binding{})
		}
		for _, b := range out[r.group] {
			if b.Binding == r.Binding.Binding {
				return nil, fmt.Errorf("bindings %q and %q overlap at (%d,%d)", r.Name, b.Name, r.group, b.Binding)
			}
		}
		out[r.group] = append(out[r.group], r.Binding)
	}
	for _, g := range out {
		sort.Slice(g, func(i, j int) bool { return g[i].Binding < g[j].Binding })
	}
	return out, nil
}

func computePlan(m *cir.Module) (*Compute, error) {
	src, err := compute.Emit(m, "wgsl")
	if err != nil {
		return nil, err
	}
	out := &Compute{Source: src}
	for _, k := range m.Kernels {
		size := k.WorkgroupSize
		if size[0] < 1 || size[0] > 256 || size[1] < 1 || size[1] > 256 || size[2] < 1 || size[2] > 64 || size[0]*size[1]*size[2] > 256 {
			return nil, fmt.Errorf("kernel %s exceeds portable WebGPU workgroup limits: %v", k.Name, size)
		}
		out.Kernels = append(out.Kernels, Kernel{k.Name, size})
	}
	if len(out.Kernels) == 0 {
		return nil, fmt.Errorf("compute module has no kernels")
	}
	var resources []resource
	for _, b := range m.Bindings {
		r := slot(b.Group, b.Binding, b.Name, "uniform")
		switch t := b.Type.(type) {
		case cir.StorageTexture:
			r.Kind = "storage-texture"
			r.Format = t.Format
		case cir.Texture2D:
			r.Kind = "texture-unfilterable"
		default:
			if b.Space == cir.Storage {
				r.Kind = "storage"
				if b.Access == cir.Read {
					r.Kind = "read-only-storage"
				}
			}
		}
		resources = append(resources, r)
	}
	out.Groups, err = groups(resources)
	return out, err
}

var formats = map[string]string{"float": "float32", "vec2": "float32x2", "vec3": "float32x3", "vec4": "float32x4", "int": "sint32", "uint": "uint32"}

func buffers(l bindings.Layout) ([]Buffer, error) {
	out := []Buffer{}
	attrs := l.Attributes
	if l.Kind == bindings.SurfaceKindSurface {
		attrs = []bindings.Attribute{{Name: "position", Location: 0, Type: "vec3"}, {Name: "normal", Location: 1, Type: "vec3"}, {Name: "uv", Location: 2, Type: "vec2"}}
	}
	seen := map[int]bool{}
	for _, mode := range []string{"vertex", "instance"} {
		b := Buffer{Name: "vertices", StepMode: mode}
		if mode == "instance" {
			b.Name = "instances"
		}
		add := func(name, typ string, loc, offset int) error {
			width, ok := bindings.InstanceAttributeSize(typ)
			if !ok || loc < 0 || loc >= 16 || seen[loc] || offset != b.ArrayStride {
				return fmt.Errorf("invalid %s attribute %q at location %d, offset %d", mode, name, loc, offset)
			}
			seen[loc] = true
			b.Attributes = append(b.Attributes, Attribute{loc, offset, formats[typ]})
			b.ArrayStride += width
			return nil
		}
		if mode == "vertex" {
			for _, a := range attrs {
				if err := add(a.Name, a.Type, a.Location, b.ArrayStride); err != nil {
					return nil, err
				}
			}
		} else {
			for _, a := range l.InstanceAttributes {
				if err := add(a.Name, a.Type, a.Location, a.Offset); err != nil {
					return nil, err
				}
			}
			if b.ArrayStride != l.InstanceStride {
				return nil, fmt.Errorf("declared instance stride %d differs from packed stride %d", l.InstanceStride, b.ArrayStride)
			}
		}
		if b.ArrayStride != 0 {
			out = append(out, b)
		}
	}
	return out, nil
}

func uniformSlot(l bindings.Layout) resource {
	return slot(l.WGSL.Group, l.WGSL.Binding, "uniforms", "uniform")
}

// ValidateSharing checks the cross-stage interface without emitting shader
// code. It works even when a caller requested an empty material target list.
func ValidateSharing(p pipeline.Program) error {
	if p.Compute == nil || p.Material == nil {
		return nil
	}
	l := p.Material.Layout
	if l.Kind == bindings.SurfaceKindFeedback {
		return fmt.Errorf("feedback already supplies a compute stage")
	}
	r, err := renderLayout(l)
	if err != nil {
		return err
	}
	return checkSharing(Plan{Render: r, Layout: &l}, p.Compute)
}

func renderLayout(l bindings.Layout) (*Render, error) {
	r := &Render{Vertex: l.EntryPoints.Vertex, Fragment: l.EntryPoints.Fragment}
	r.Blend = bindings.BlendOpaque
	if l.WritesDepth || len(l.FragmentOutputs) > 0 {
		var used [lower.MaxFragmentOutputs]bool
		r.Outputs = make([]bindings.FragmentOutput, len(l.FragmentOutputs))
		for i, o := range l.FragmentOutputs {
			if o.Location < 0 || o.Location >= len(used) || used[o.Location] {
				return nil, fmt.Errorf("invalid or duplicate fragment output location %d", o.Location)
			}
			switch o.Type {
			case "float", "vec2", "vec3", "vec4", "int", "uint", "color":
			default:
				return nil, fmt.Errorf("unsupported fragment output type %q", o.Type)
			}
			used[o.Location] = true
			r.Outputs[i] = o
		}
	}
	var resources []resource
	switch l.Kind {
	case bindings.SurfaceKindMesh:
	case bindings.SurfaceKindSurface:
		r.Vertex, r.Fragment = surface.VertexEntry, surface.FragmentEntry
		resources = append(resources, slot(0, 0, "frame", "uniform"))
		r.DepthTest, r.DepthWrite = true, true
	case bindings.SurfaceKindPost:
		resources = append(resources, slot(0, 0, "sceneColor", "texture"), slot(0, 1, "sceneColorSampler", "sampler"), slot(0, 2, "sceneDepth", "texture-depth"), slot(0, 3, "sceneDepthSampler", "sampler"))
	case bindings.SurfaceKindScreen:
		if l.Pipeline != nil {
			r.PipelineState = *l.Pipeline
		}
	case bindings.SurfaceKindPoints:
		r.Vertex = l.EntryPoints.VertexStorage
		resources = append(resources, slot(0, 0, "frame", "uniform"), slot(2, 0, "points", "uniform"), slot(2, 1, "particles", "read-only-storage"))
	default:
		return nil, fmt.Errorf("unsupported Kuda material kind %q", l.Kind)
	}
	if r.Vertex == "" || r.Fragment == "" {
		return nil, fmt.Errorf("incomplete entry points for %s", l.Material)
	}
	if l.WritesDepth {
		r.DepthTest, r.DepthWrite = true, true
	}
	if l.UniformBlock.Size > 0 {
		resources = append(resources, uniformSlot(l))
	}
	for i, t := range l.Textures {
		loc := t.WGSL
		if l.Kind == bindings.SurfaceKindSurface {
			loc = surface.TextureBinding(i)
		}
		kind, sampler := "texture", "sampler"
		switch t.Dimension {
		case "cube":
			kind = "texture-cube"
		case "depth2d":
			kind = "texture-depth"
		case "depth2d-array":
			kind = "texture-depth-array"
		case "2d":
			if t.Format == "rgba32float" || t.Format == "r32float" || t.SampleMode == "load" {
				kind, sampler = "texture-unfilterable", "non-filtering-sampler"
			}
		default:
			return nil, fmt.Errorf("unsupported %s texture dimension %q", t.Name, t.Dimension)
		}
		resources = append(resources, slot(loc.Group, loc.TextureBinding, t.Name, kind), slot(loc.Group, loc.SamplerBinding, t.Name+"Sampler", sampler))
	}
	if l.Grid != nil {
		g := l.Grid.WGSL
		resources = append(resources, slot(g.Group, g.Binding, "grid", "uniform"))
	}
	for _, s := range l.States {
		resources = append(resources, slot(s.WGSL.Group, s.WGSL.InBinding, s.Name, "texture-unfilterable"))
	}
	var err error
	r.Groups, err = groups(resources)
	if err != nil {
		return nil, err
	}
	r.Buffers, err = buffers(l)
	return r, err
}

// Link preserves the shader source unless the material is a surface hook,
// in which case it supplies the host vertex stage and PBR lighting.
func Link(p pipeline.Program) (Plan, error) {
	out := Plan{Schema: Schema}
	var err error
	if p.Compute != nil {
		out.Compute, err = computePlan(p.Compute)
		if err != nil {
			return Plan{}, err
		}
	}
	if p.Material == nil {
		if out.Compute == nil {
			return Plan{}, fmt.Errorf("empty shader program")
		}
		return out, nil
	}
	l := p.Material.Layout
	if l.SchemaVersion != bindings.DescriptorSchemaVersion || l.LanguageVersion != bindings.LanguageVersion {
		return Plan{}, fmt.Errorf("unsupported Selena descriptor or language version")
	}
	out.Layout = &l
	a, ok := p.Material.Artifact(result.TargetWGSL)
	if !ok || a.Source == "" {
		return Plan{}, fmt.Errorf("material %q needs WGSL", l.Material)
	}
	if l.Kind == bindings.SurfaceKindFeedback {
		if p.Compute != nil {
			return Plan{}, fmt.Errorf("feedback already supplies a compute stage")
		}
		rs := []resource{slot(0, 0, "grid", "uniform"), slot(0, 1, "inState", "read-only-storage"), slot(0, 2, "outState", "storage")}
		if l.UniformBlock.Size > 0 {
			rs = append(rs, uniformSlot(l))
		}
		g, err := groups(rs)
		if err != nil {
			return Plan{}, err
		}
		out.Compute = &Compute{Source: a.Source, Kernels: []Kernel{{l.EntryPoints.Compute, [3]int{wgsl.FeedbackWorkgroupSize, 1, 1}}}, Groups: g}
		return out, nil
	}
	out.Render, err = renderLayout(l)
	if err != nil {
		return Plan{}, err
	}
	out.Render.Source = a.Source
	if l.Kind == bindings.SurfaceKindSurface {
		out.Render.Source, err = surface.ComposeWithVertex(l, a.Source, a.Vertex)
		if err != nil {
			return Plan{}, err
		}
		frame := surface.DefaultFrame()
		out.DefaultFrame = frame[:]
	}
	if err := checkSharing(out, p.Compute); err != nil {
		return Plan{}, err
	}
	return out, nil
}
