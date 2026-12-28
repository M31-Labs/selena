package kuda

import (
	"fmt"
	"math"
	"reflect"
	"regexp"
	"strings"

	"m31labs.dev/selena/bindings"
	"m31labs.dev/selena/postchain"
	"m31labs.dev/selena/sim"
	"m31labs.dev/selena/wgslcheck"
)

// EffectPlan embeds a device pipeline. Upload DefaultParams as uint32 words
// to sim_params. Each field and parameter occupies one 16-byte slot, with
// the first uniform slot reserved for element_count.
type EffectPlan struct {
	Plan
	Effect        sim.EffectRuntimeDescriptor `json:"effect"`
	ElementStride int                         `json:"elementStride"`
	DefaultParams []uint32                    `json:"defaultParams"`
	Workgroups    uint32                      `json:"workgroups"`
}

var writableVertexBuffer = regexp.MustCompile(`\b(destination_data|particle_data)\b`)

// LinkEffect builds one compute dispatch and, if a vertex body is present,
// a render stage. For double buffering, bind distinct source_data and
// destination_data buffers and exchange them after each step. A vertex
// shader reading source_data sees the current input until the host swaps.
func LinkEffect(spec sim.EffectSpec) (EffectPlan, error) {
	src, err := sim.EmitWGSL(spec)
	if err != nil {
		return EffectPlan{}, err
	}
	count := 1 + (spec.ElementCount-1)/spec.WorkgroupSize
	if count > 65535 {
		return EffectPlan{}, fmt.Errorf("%s requires %d workgroups, exceeding WebGPU's portable limit", spec.Name, count)
	}
	words, err := effectParams(spec)
	if err != nil {
		return EffectPlan{}, err
	}
	rs := []resource{slot(0, 0, "sim_params", "uniform")}
	if spec.Storage.DoubleBuffered {
		rs = append(rs, slot(0, 1, "source_data", "read-only-storage"), slot(0, 2, "destination_data", "storage"))
	} else {
		rs = append(rs, slot(0, 1, "particle_data", "storage"))
	}
	g, err := groups(rs)
	if err != nil {
		return EffectPlan{}, err
	}
	plan := Plan{Schema: Schema, Compute: &Compute{
		Source: src, Groups: g,
		Kernels: []Kernel{{"computeMain", [3]int{int(spec.WorkgroupSize), 1, 1}}},
	}}
	// The emitter's fallback vertex body places every vertex at the origin.
	// Omit that empty draw for compute-only simulations.
	if vertex := strings.TrimSpace(spec.Render.VertexBody.WGSL); vertex != "" {
		if name := writableVertexBuffer.FindString(vertex); name != "" {
			return EffectPlan{}, fmt.Errorf("%s: vertex shaders cannot access writable storage %s", spec.Name, name)
		}
		plan.Render = effectRender(src, g)
	} else if strings.TrimSpace(spec.Render.FragmentBody.WGSL) != "" {
		return EffectPlan{}, fmt.Errorf("%s: a fragment body needs a vertex body", spec.Name)
	}
	return EffectPlan{
		Plan: plan, Workgroups: count, ElementStride: len(spec.Fields) * 16,
		DefaultParams: words,
		Effect: sim.EffectRuntimeDescriptor{
			Name: spec.Name, ElementCount: spec.ElementCount, WorkgroupSize: spec.WorkgroupSize,
			Fields: spec.Fields, Storage: spec.Storage, Params: spec.Params,
		},
	}, nil
}

// sim.Validate has already checked the scalar types and vector widths.
func effectParams(spec sim.EffectSpec) ([]uint32, error) {
	words := make([]uint32, 4*(1+len(spec.Params)))
	words[0] = spec.ElementCount
	for i, p := range spec.Params {
		if p.Default == nil {
			continue
		}
		values, ok := p.Default.([]float64)
		if !ok {
			v := reflect.ValueOf(p.Default).Convert(reflect.TypeFor[float64]())
			values = []float64{v.Float()}
		}
		for j, v := range values {
			dst := &words[4*(i+1)+j]
			switch p.Type {
			case sim.TypeI32:
				if v != math.Trunc(v) || v < math.MinInt32 || v > math.MaxInt32 {
					return nil, fmt.Errorf("invalid i32 default for %s", p.Name)
				}
				*dst = uint32(int32(v))
			case sim.TypeU32:
				if v != math.Trunc(v) || v < 0 || v > math.MaxUint32 {
					return nil, fmt.Errorf("invalid u32 default for %s", p.Name)
				}
				*dst = uint32(v)
			default:
				if math.Abs(v) > math.MaxFloat32 {
					return nil, fmt.Errorf("invalid f32 default for %s", p.Name)
				}
				*dst = math.Float32bits(float32(v))
			}
		}
	}
	return words, nil
}

// PostChainPlan pairs each graph pass with a device plan at the same index.
// Output is the physical target holding the last result, or sceneColor for
// an empty chain. The host owns the targets and their lifetimes.
type PostChainPlan struct {
	Graph  postchain.RenderGraphPlan `json:"graph"`
	Passes []PostPass                `json:"passes"`
	Output string                    `json:"output"`
}

type PostPass struct {
	Plan
	Parameters map[string]float64 `json:"parameters,omitempty"`
}

// LinkPostChain links the existing postchain fragments to fullscreen
// triangles. For each pass, draw three vertices to Graph.Passes[i].Target
// using its graph format. The current shaders sample only the previous
// color with sceneColorSampler. Extra inputs and parameters stay metadata.
func LinkPostChain(chain postchain.Chain) (PostChainPlan, error) {
	bundle, err := postchain.EmitBundle(chain)
	if err != nil {
		return PostChainPlan{}, err
	}
	specs := chain.Passes()
	out := PostChainPlan{
		Graph: chain.Plan(), Passes: make([]PostPass, chain.Len()), Output: postchain.SceneColor,
	}
	for i, shader := range bundle.Passes {
		g, err := groups([]resource{slot(0, 0, out.Output, "texture"), slot(0, 1, "sceneColorSampler", "sampler")})
		if err != nil {
			return PostChainPlan{}, err
		}
		src := postTriangle + shader.WGSL
		if err := wgslcheck.Validate(src).Err(); err != nil {
			return PostChainPlan{}, fmt.Errorf("post pass %s: %w", shader.Name, err)
		}
		out.Passes[i] = PostPass{
			Plan:       Plan{Schema: Schema, Render: effectRender(src, g)},
			Parameters: specs[i].Parameters,
		}
		out.Output = out.Graph.Passes[i].Target
	}
	return out, nil
}

func effectRender(src string, g Groups) *Render {
	return &Render{
		Source: src, Vertex: "vertexMain", Fragment: "fragmentMain", Groups: g, Buffers: []Buffer{},
		PipelineState: bindings.PipelineState{Blend: bindings.BlendOpaque},
	}
}

// WebGPU textures start at the upper left, clip-space Y increases upwards.
const postTriangle = `struct PostVertex {
    @builtin(position) position: vec4<f32>,
    @location(0) uv: vec2<f32>,
}

@vertex
fn vertexMain(@builtin(vertex_index) index: u32) -> PostVertex {
    let xy = vec2<f32>(f32((index << 1u) & 2u), f32(index & 2u));
    return PostVertex(vec4<f32>(2.0 * xy - vec2<f32>(1.0), 0.0, 1.0), vec2<f32>(xy.x, 1.0 - xy.y));
}

`
