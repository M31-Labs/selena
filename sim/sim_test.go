package sim

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"m31labs.dev/selena/mslcheck"
	"m31labs.dev/selena/wgslcheck"
)

func TestBuiltInEffectsEmitValidShaders(t *testing.T) {
	presets := []EffectSpec{
		CurlNoiseParticlesSpec,
		SpringAttractorsSpec,
		RippleHeightfieldSpec,
		FlockingBoidsSpec,
	}
	for _, spec := range presets {
		t.Run(spec.Name, func(t *testing.T) {
			wgsl, err := EmitWGSL(spec)
			if err != nil {
				t.Fatalf("EmitWGSL: %v", err)
			}
			if result := wgslcheck.Validate(wgsl); !result.OK() {
				t.Fatalf("wgslcheck rejected output: %v\n%s", result.Err(), wgsl)
			}
			metal, err := EmitMetal(spec)
			if err != nil {
				t.Fatalf("EmitMetal: %v", err)
			}
			if !strings.Contains(wgsl, "@group(0) @binding(2)") || !strings.Contains(metal, "[[buffer(2)]]") {
				t.Fatalf("expected matching group-0 binding layout in both shader outputs")
			}
			if !strings.Contains(wgsl, "struct SimElement") || !strings.Contains(metal, "struct SimElement") {
				t.Fatalf("storage element struct missing from one shader output")
			}
			result, err := mslcheck.Compile(metal)
			if err != nil {
				t.Fatalf("mslcheck rejected output: %v\n%s", err, result.Output)
			}
		})
	}
}

func TestRuntimeJSONIsDeterministic(t *testing.T) {
	first, err := CurlNoiseParticlesSpec.MarshalRuntimeJSON()
	if err != nil {
		t.Fatal(err)
	}
	second, err := CurlNoiseParticlesSpec.MarshalRuntimeJSON()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, second) {
		t.Fatalf("runtime JSON differs across calls:\n%s\n%s", first, second)
	}
	var descriptor EffectRuntimeDescriptor
	if err := json.Unmarshal(first, &descriptor); err != nil {
		t.Fatalf("invalid descriptor JSON: %v", err)
	}
	if descriptor.Name != CurlNoiseParticlesSpec.Name || descriptor.ElementCount != CurlNoiseParticlesSpec.ElementCount || len(descriptor.Fields) != 2 {
		t.Fatalf("unexpected descriptor: %+v", descriptor)
	}
}

func TestValidateRejectsInvalidSpecs(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*EffectSpec)
	}{
		{"zero elements", func(s *EffectSpec) { s.ElementCount = 0 }},
		{"zero workgroup", func(s *EffectSpec) { s.WorkgroupSize = 0 }},
		{"unsupported field type", func(s *EffectSpec) { s.Fields[0].Type = "mat4x4<f32>" }},
		{"reserved field name", func(s *EffectSpec) { s.Fields[0].Name = "active" }},
		{"duplicate field", func(s *EffectSpec) { s.Fields = append(s.Fields, s.Fields[0]) }},
		{"invalid parameter range", func(s *EffectSpec) { s.Params[0].Range = &ParamRange{Min: 2, Max: 1} }},
		{"default outside range", func(s *EffectSpec) { s.Params[0].Default = 1000.0 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spec := CurlNoiseParticlesSpec
			spec.Fields = append([]StructField(nil), spec.Fields...)
			spec.Params = append([]ParamSpec(nil), spec.Params...)
			tc.mutate(&spec)
			if err := spec.Validate(); err == nil {
				t.Fatal("Validate accepted invalid effect spec")
			}
		})
	}
}

func TestEmittersSupportInPlaceAndTypedColorParameters(t *testing.T) {
	spec := EffectSpec{
		Name: "ColorField", ElementCount: 32, WorkgroupSize: 8,
		Fields:  []StructField{{Name: "color", Type: TypeVec4F32}},
		Storage: StorageBufferSpec{Name: "colors"},
		Params:  []ParamSpec{{Name: "tint", Type: TypeVec4F32, Default: []float64{1, 0.5, 0.25, 1}, ColorHint: &ColorUIHint{ColorSpace: "linear", Alpha: true}}},
	}
	wgsl, err := EmitWGSL(spec)
	if err != nil {
		t.Fatal(err)
	}
	metal, err := EmitMetal(spec)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(wgsl, "binding(2)") || strings.Contains(metal, "buffer(2)") {
		t.Fatal("in-place effect unexpectedly emitted a second storage binding")
	}
	if !strings.Contains(wgsl, "particle_data") || !strings.Contains(metal, "particle_data") {
		t.Fatal("in-place compute buffer is missing")
	}
}
