package postchain

import (
	"encoding/json"
	"strings"
	"testing"

	"m31labs.dev/selena/mslcheck"
	"m31labs.dev/selena/wgslcheck"
)

func TestAllPresetsEmitValidatedShaders(t *testing.T) {
	for name, chain := range Presets() {
		t.Run(name, func(t *testing.T) {
			if chain.Len() == 0 {
				t.Fatal("preset must contain at least one pass")
			}
			bundle, err := EmitBundle(chain)
			if err != nil {
				t.Fatalf("EmitBundle: %v", err)
			}
			if len(bundle.Passes) != chain.Len() {
				t.Fatalf("emitted %d shaders for %d passes", len(bundle.Passes), chain.Len())
			}
			for _, pass := range bundle.Passes {
				if result := wgslcheck.Validate(pass.WGSL); !result.OK() {
					t.Errorf("%s WGSL: %v", pass.Kind, result.Err())
				}
				if !strings.HasPrefix(pass.GLSL, "#version 300 es\n") {
					t.Errorf("%s GLSL does not declare ES 3.00", pass.Kind)
				}
				if !strings.Contains(pass.GLSL, "void main()") || !strings.Contains(pass.GLSL, "out vec4") {
					t.Errorf("%s GLSL is missing fragment entry point/output", pass.Kind)
				}
				result, err := mslcheck.Compile(pass.MSL)
				if err != nil {
					t.Errorf("%s MSL: %v", pass.Kind, err)
				}
				if result.Skipped && !strings.Contains(pass.MSL, "fragment float4") {
					t.Errorf("%s MSL is missing fragment entry point", pass.Kind)
				}
			}
			var descriptor struct {
				Inputs []string `json:"inputs"`
				Passes []struct {
					Kind PassKind `json:"kind"`
				} `json:"passes"`
			}
			if err := json.Unmarshal([]byte(bundle.DescriptorJSON), &descriptor); err != nil {
				t.Fatalf("invalid descriptor JSON: %v", err)
			}
			if len(descriptor.Passes) != chain.Len() {
				t.Fatalf("descriptor has %d passes, want %d", len(descriptor.Passes), chain.Len())
			}
		})
	}
}

func TestPlanPingPongTargetsAndResourceAliasing(t *testing.T) {
	chain := NewChain().
		Add(PassSpec{Kind: Bloom}).
		Add(PassSpec{Kind: GodRays}).
		Add(PassSpec{Kind: FilmGrain}).
		Add(PassSpec{Kind: CRTScanline}).
		Add(PassSpec{Kind: Kuwahara})
	plan := chain.Plan()
	if len(plan.Targets) != 2 || len(plan.Passes) != 5 || len(plan.Aliases) != 5 {
		t.Fatalf("unexpected plan dimensions: %+v", plan)
	}
	wantTargets := []string{"postTarget0", "postTarget1", "postTarget0", "postTarget1", "postTarget0"}
	for i, pass := range plan.Passes {
		if pass.Target != wantTargets[i] {
			t.Errorf("pass %d writes %q, want %q", i, pass.Target, wantTargets[i])
		}
		if i > 0 && pass.Inputs[0] != plan.Passes[i-1].Output {
			t.Errorf("pass %d input = %q, want previous output %q", i, pass.Inputs[0], plan.Passes[i-1].Output)
		}
	}
	if plan.Output != plan.Passes[len(plan.Passes)-1].Output {
		t.Errorf("output = %q", plan.Output)
	}
	if got := strings.Join(chain.InputResources(), ","); got != "sceneColor,sceneDepth,sceneNormal,bloomInput" {
		t.Errorf("declared inputs = %q", got)
	}
	first, _ := json.Marshal(chain)
	second, _ := json.Marshal(chain)
	if string(first) != string(second) {
		t.Fatal("chain JSON is not deterministic")
	}
}

func TestEmptyChainAndDefensiveBuilder(t *testing.T) {
	inputs := []string{"customBuffer"}
	params := map[string]float64{"strength": 0.5}
	chain := NewChain().Add(PassSpec{Kind: FilmGrain, Inputs: inputs, Parameters: params})
	inputs[0] = "mutated"
	params["strength"] = 1
	if got := chain.Passes()[0].Inputs[0]; got != "customBuffer" {
		t.Fatalf("builder retained caller input mutation: %q", got)
	}
	if got := chain.Passes()[0].Parameters["strength"]; got != 0.5 {
		t.Fatalf("builder retained caller parameter mutation: %v", got)
	}
	empty, err := EmitBundle(NewChain())
	if err != nil || len(empty.Passes) != 0 {
		t.Fatalf("empty bundle = %+v, %v", empty, err)
	}
}
