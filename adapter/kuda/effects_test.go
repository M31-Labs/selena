package kuda_test

import (
	"math"
	"slices"
	"strings"
	"testing"

	"m31labs.dev/selena/adapter/kuda"
	"m31labs.dev/selena/internal/shadertest"
	"m31labs.dev/selena/postchain"
	"m31labs.dev/selena/sim"
)

func checkEffectShader(t *testing.T, source string) {
	t.Helper()
	t.Run("naga", func(t *testing.T) {
		shadertest.Shader(t, "naga", source, ".wgsl", nil)
	})
}

func TestLinkEffectPresets(t *testing.T) {
	for _, spec := range []sim.EffectSpec{sim.CurlNoiseParticlesSpec, sim.RippleHeightfieldSpec, sim.SpringAttractorsSpec, sim.FlockingBoidsSpec} {
		t.Run(spec.Name, func(t *testing.T) {
			p, err := kuda.LinkEffect(spec)
			if err != nil {
				t.Fatal(err)
			}
			if p.Schema != kuda.Schema || p.Render != nil || p.Compute == nil || p.Effect.Name != spec.Name ||
				p.ElementStride != 32 || p.Workgroups != spec.ElementCount/spec.WorkgroupSize ||
				p.Compute.Kernels[0] != (kuda.Kernel{Name: "computeMain", WorkgroupSize: [3]int{int(spec.WorkgroupSize), 1, 1}}) {
				t.Fatalf("wrong simulation plan: %+v", p)
			}
			if !slices.Equal(p.Compute.Groups[0], []kuda.Binding{
				{Name: "sim_params", Kind: "uniform"},
				{Name: "source_data", Kind: "read-only-storage", Binding: 1},
				{Name: "destination_data", Kind: "storage", Binding: 2},
			}) {
				t.Fatalf("wrong resources: %v", p.Compute.Groups)
			}
			checkEffectShader(t, p.Compute.Source)
		})
	}
}

func TestLinkEffectCustom(t *testing.T) {
	spec := sim.CurlNoiseParticlesSpec
	spec.ElementCount = 65
	spec.Render.VertexBody.WGSL = "output.clip_pos = source_data[vertex_index].position;"
	p, err := kuda.LinkEffect(spec)
	if err != nil {
		t.Fatal(err)
	}
	if p.Workgroups != 2 || p.Render == nil || p.Render.Source != p.Compute.Source || p.Render.Groups[0][1].Name != "source_data" {
		t.Fatalf("unexpected custom plan: %+v", p)
	}
	checkEffectShader(t, p.Render.Source)

	spec.StepBody = sim.StepBody{}
	spec.Render = sim.RenderSpec{}
	spec.Storage.DoubleBuffered = false
	spec.Params = []sim.ParamSpec{
		{Name: "speed", Type: sim.TypeF32, Default: 0.5},
		{Name: "offset", Type: sim.TypeI32, Default: -2},
		{Name: "limit", Type: sim.TypeU32, Default: uint32(17)},
		{Name: "direction", Type: sim.TypeVec2F32, Default: []float64{-1, 1}},
	}
	p, err = kuda.LinkEffect(spec)
	if err != nil {
		t.Fatal(err)
	}
	want := []uint32{65, 0, 0, 0, math.Float32bits(.5), 0, 0, 0, 0xfffffffe, 0, 0, 0, 17, 0, 0, 0, math.Float32bits(-1), math.Float32bits(1), 0, 0}
	if !slices.Equal(p.DefaultParams, want) {
		t.Errorf("packed defaults %v, want %v", p.DefaultParams, want)
	}
	g := p.Compute.Groups[0]
	if len(g) != 2 || g[1].Kind != "storage" || g[1].Name != "particle_data" {
		t.Fatalf("expected in-place bindings: %v", g)
	}
	checkEffectShader(t, p.Compute.Source)
}

func TestLinkEffectRejectsInvalidInput(t *testing.T) {
	for _, change := range []func(*sim.EffectSpec){
		func(s *sim.EffectSpec) { s.ElementCount = 0 },
		func(s *sim.EffectSpec) { s.ElementCount = math.MaxUint32 },
		func(s *sim.EffectSpec) {
			s.Render.VertexBody.WGSL = "output.clip_pos = destination_data[vertex_index].position;"
		},
		func(s *sim.EffectSpec) { s.Render.FragmentBody.WGSL = "let tint = input.tint;" },
		func(s *sim.EffectSpec) { s.Params = []sim.ParamSpec{{Name: "num", Type: sim.TypeU32, Default: -1}} },
		func(s *sim.EffectSpec) { s.Params = []sim.ParamSpec{{Name: "num", Type: sim.TypeI32, Default: 0.5}} },
		func(s *sim.EffectSpec) {
			s.Params = []sim.ParamSpec{{Name: "num", Type: sim.TypeF32, Default: math.MaxFloat64}}
		},
	} {
		s := sim.CurlNoiseParticlesSpec
		change(&s)
		if _, err := kuda.LinkEffect(s); err == nil {
			t.Errorf("accepted invalid simulation: %+v", s)
		}
	}
}

func TestLinkPostChainPresets(t *testing.T) {
	for name, chain := range postchain.Presets() {
		t.Run(name, func(t *testing.T) {
			p, err := kuda.LinkPostChain(chain)
			if err != nil {
				t.Fatal(err)
			}
			if len(p.Passes) != chain.Len() {
				t.Fatalf("got %d passes, want %d", len(p.Passes), chain.Len())
			}
			previous := postchain.SceneColor
			for i, pass := range p.Passes {
				r := pass.Render
				if pass.Schema != kuda.Schema || pass.Compute != nil || r == nil || len(r.Buffers) != 0 ||
					r.Vertex != "vertexMain" || r.Fragment != "fragmentMain" || !strings.Contains(r.Source, "@vertex") {
					t.Fatalf("pass %d: %+v", i, pass)
				}
				if !slices.Equal(r.Groups[0], []kuda.Binding{
					{Name: previous, Kind: "texture"},
					{Name: "sceneColorSampler", Kind: "sampler", Binding: 1},
				}) || previous == p.Graph.Passes[i].Target {
					t.Fatalf("pass %d: incorrect ping-pong bindings: %v", i, r.Groups)
				}
				previous = p.Graph.Passes[i].Target
				checkEffectShader(t, r.Source)
			}
			if p.Output != previous {
				t.Fatalf("output %q, want %q", p.Output, previous)
			}
		})
	}
}

func TestLinkPostChainMetadata(t *testing.T) {
	empty, err := kuda.LinkPostChain(postchain.NewChain())
	if err != nil || len(empty.Passes) != 0 || empty.Output != postchain.SceneColor {
		t.Fatalf("expected a passthrough, got %+v, %v", empty, err)
	}
	if _, err := kuda.LinkPostChain(postchain.NewChain().Add(postchain.PassSpec{Kind: "unknown"})); err == nil {
		t.Fatal("accepted unsupported pass")
	}
	p, err := kuda.LinkPostChain(postchain.NewChain().Add(postchain.PassSpec{
		Name: "light", Kind: postchain.Bloom, Parameters: map[string]float64{"amount": 0.2},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if p.Graph.Passes[0].Name != "light" || !slices.Contains(p.Graph.Inputs, postchain.BloomInput) || p.Passes[0].Parameters["amount"] != 0.2 {
		t.Fatal("lost pass metadata")
	}
}
