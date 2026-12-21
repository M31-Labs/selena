// Package postchain builds deterministic, composable post-processing render chains.
package postchain

import (
	"encoding/json"
	"fmt"
	"sort"
)

// PassKind identifies a built-in post-processing operation.
type PassKind string

const (
	Bloom               PassKind = "bloom"
	GodRays             PassKind = "godRays"
	ChromaticAberration PassKind = "chromaticAberration"
	LensFlare           PassKind = "lensFlare"
	Kuwahara            PassKind = "kuwahara"
	FilmGrain           PassKind = "filmGrain"
	CRTScanline         PassKind = "crtScanline"
	UnderwaterCaustics  PassKind = "underwaterCaustics"
	AgXToneMap          PassKind = "agxToneMap"
)

// Standard external resources accepted by a chain. sceneColor is the initial
// input; the other resources are optional effect inputs.
const (
	SceneColor    = "sceneColor"
	SceneDepth    = "sceneDepth"
	SceneNormal   = "sceneNormal"
	SceneVelocity = "sceneVelocity"
	BloomInput    = "bloomInput"
)

var standardResources = []string{SceneColor, SceneDepth, SceneNormal, SceneVelocity, BloomInput}

// PassSpec describes one operation. Inputs adds external resources beyond the
// resources implied by Kind; Parameters are retained in descriptors for
// renderer-specific tuning.
type PassSpec struct {
	Kind       PassKind           `json:"kind"`
	Name       string             `json:"name,omitempty"`
	Inputs     []string           `json:"inputs,omitempty"`
	Parameters map[string]float64 `json:"parameters,omitempty"`
}

// Chain is an immutable-style builder: Add returns an extended copy, so preset
// chains can be safely reused as starting points for other chains.
type Chain struct {
	passes []PassSpec
}

// NewChain creates an empty chain.
func NewChain() Chain { return Chain{} }

// Add returns a copy of c with spec appended.
func (c Chain) Add(spec PassSpec) Chain {
	c.passes = append(append([]PassSpec(nil), c.passes...), clonePassSpec(spec))
	return c
}

// Len reports the number of passes.
func (c Chain) Len() int { return len(c.passes) }

// Passes returns a defensive copy of the chain's pass specifications.
func (c Chain) Passes() []PassSpec {
	out := make([]PassSpec, len(c.passes))
	for i, spec := range c.passes {
		out[i] = clonePassSpec(spec)
	}
	return out
}

func clonePassSpec(spec PassSpec) PassSpec {
	spec.Inputs = append([]string(nil), spec.Inputs...)
	if spec.Parameters != nil {
		params := make(map[string]float64, len(spec.Parameters))
		for key, value := range spec.Parameters {
			params[key] = value
		}
		spec.Parameters = params
	}
	return spec
}

// RenderTarget is a physical, reusable render target in the plan.
type RenderTarget struct {
	Name   string `json:"name"`
	Format string `json:"format"`
}

// PlannedPass is a scheduled pass. Output is its logical resource name and
// Target is the physical ping-pong target to which it writes.
type PlannedPass struct {
	Index  int      `json:"index"`
	Kind   PassKind `json:"kind"`
	Name   string   `json:"name"`
	Inputs []string `json:"inputs"`
	Output string   `json:"output"`
	Target string   `json:"target"`
}

// ResourceAlias associates a logical pass output with its reusable physical
// target. Multiple outputs may intentionally alias a target at different times.
type ResourceAlias struct {
	Resource string `json:"resource"`
	Target   string `json:"target"`
}

// RenderGraphPlan is a deterministic linear render graph using at most two
// intermediate targets. The targets alternate so each pass reads and writes
// distinct textures; logical outputs reuse target storage once no longer live.
type RenderGraphPlan struct {
	Inputs  []string        `json:"inputs"`
	Targets []RenderTarget  `json:"targets"`
	Passes  []PlannedPass   `json:"passes"`
	Aliases []ResourceAlias `json:"aliases"`
	Output  string          `json:"output"`
}

// Plan constructs the deterministic ping-pong render graph for c.
func (c Chain) Plan() RenderGraphPlan {
	plan := RenderGraphPlan{Inputs: c.InputResources(), Output: SceneColor}
	if len(c.passes) == 0 {
		return plan
	}
	plan.Targets = []RenderTarget{{Name: "postTarget0", Format: "rgba16float"}, {Name: "postTarget1", Format: "rgba16float"}}
	previous := SceneColor
	for i, spec := range c.passes {
		name := spec.Name
		if name == "" {
			name = fmt.Sprintf("pass_%d_%s", i+1, spec.Kind)
		}
		inputs := []string{previous}
		for _, resource := range additionalInputs(spec) {
			inputs = appendUnique(inputs, resource)
		}
		target := plan.Targets[i%2].Name
		output := fmt.Sprintf("pass%d", i+1)
		plan.Passes = append(plan.Passes, PlannedPass{
			Index: i, Kind: spec.Kind, Name: name, Inputs: inputs,
			Output: output, Target: target,
		})
		plan.Aliases = append(plan.Aliases, ResourceAlias{Resource: output, Target: target})
		previous = output
	}
	plan.Output = previous
	return plan
}

// RenderGraphPlan is an explicit synonym for Plan for call sites that prefer
// the full terminology.
func (c Chain) RenderGraphPlan() RenderGraphPlan { return c.Plan() }

// InputResources returns all external resources needed by c in a stable order.
func (c Chain) InputResources() []string {
	set := map[string]bool{SceneColor: true}
	for _, spec := range c.passes {
		for _, resource := range additionalInputs(spec) {
			set[resource] = true
		}
	}
	var out []string
	for _, resource := range standardResources {
		if set[resource] {
			out = append(out, resource)
			delete(set, resource)
		}
	}
	var extras []string
	for resource := range set {
		extras = append(extras, resource)
	}
	sort.Strings(extras)
	return append(out, extras...)
}

func additionalInputs(spec PassSpec) []string {
	var inputs []string
	switch spec.Kind {
	case Bloom:
		inputs = append(inputs, BloomInput)
	case GodRays, UnderwaterCaustics:
		inputs = append(inputs, SceneDepth)
	case Kuwahara:
		inputs = append(inputs, SceneNormal)
	}
	for _, resource := range spec.Inputs {
		if resource != SceneColor {
			inputs = appendUnique(inputs, resource)
		}
	}
	return inputs
}

func appendUnique(values []string, value string) []string {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

// MarshalJSON serializes the chain and its reproducible render graph together.
func (c Chain) MarshalJSON() ([]byte, error) {
	type chainJSON struct {
		Passes []PassSpec      `json:"passes"`
		Plan   RenderGraphPlan `json:"plan"`
	}
	return json.Marshal(chainJSON{Passes: c.Passes(), Plan: c.Plan()})
}

// validateKind reports whether kind has a built-in shader implementation.
func validateKind(kind PassKind) error {
	switch kind {
	case Bloom, GodRays, ChromaticAberration, LensFlare, Kuwahara, FilmGrain, CRTScanline, UnderwaterCaustics, AgXToneMap:
		return nil
	default:
		return fmt.Errorf("postchain: unsupported pass kind %q", kind)
	}
}

// orderedInputSet returns a sorted copy of arbitrary resources.
func orderedInputSet(inputs []string) []string {
	out := append([]string(nil), inputs...)
	sort.Strings(out)
	return out
}

var _ json.Marshaler = Chain{}

// Keep the compiler from silently treating a typo in the declared standard
// resource set as unused if that list is changed in the future.
var _ = orderedInputSet
