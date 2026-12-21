package postchain

import (
	"encoding/json"
	"fmt"
	"strings"

	"m31labs.dev/selena/wgslcheck"
)

// PassShaders contains standalone shader sources for one pass.
type PassShaders struct {
	Index int      `json:"index"`
	Kind  PassKind `json:"kind"`
	Name  string   `json:"name"`
	WGSL  string   `json:"wgsl"`
	GLSL  string   `json:"glsl"`
	MSL   string   `json:"msl"`
}

// ShaderDescriptor describes one emitted pass and its bindings.
type ShaderDescriptor struct {
	Index    int                `json:"index"`
	Kind     PassKind           `json:"kind"`
	Name     string             `json:"name"`
	Inputs   []string           `json:"inputs"`
	Output   string             `json:"output"`
	Target   string             `json:"target"`
	Bindings []Binding          `json:"bindings"`
	Params   map[string]float64 `json:"parameters,omitempty"`
}

// Binding describes a shader resource binding shared by the generated backends.
type Binding struct {
	Name     string `json:"name"`
	Resource string `json:"resource"`
	Kind     string `json:"kind"`
	Index    int    `json:"index"`
}

// Bundle is a set of per-pass shader sources and the matching descriptor JSON.
type Bundle struct {
	Passes         []PassShaders `json:"passes"`
	DescriptorJSON string        `json:"descriptorJSON"`
}

// EmitBundle emits WGSL, GLSL ES 3.00, and Metal shaders for every pass in c.
// The WGSL validator is also run before a shader is returned, so malformed
// generated WGSL is surfaced as an error instead of being shipped silently.
func EmitBundle(c Chain) (Bundle, error) {
	plan := c.Plan()
	bundle := Bundle{Passes: make([]PassShaders, 0, len(c.passes))}
	descriptor := struct {
		Version int                `json:"version"`
		Inputs  []string           `json:"inputs"`
		Targets []RenderTarget     `json:"targets"`
		Passes  []ShaderDescriptor `json:"passes"`
		Output  string             `json:"output"`
	}{Version: 1, Inputs: plan.Inputs, Targets: plan.Targets, Output: plan.Output}
	for i, spec := range c.passes {
		if err := validateKind(spec.Kind); err != nil {
			return Bundle{}, err
		}
		planned := plan.Passes[i]
		wgsl := emitWGSL(spec.Kind)
		if result := wgslcheck.Validate(wgsl); !result.OK() {
			return Bundle{}, fmt.Errorf("postchain: invalid emitted WGSL for %s: %w", spec.Kind, result.Err())
		}
		bundle.Passes = append(bundle.Passes, PassShaders{
			Index: i, Kind: spec.Kind, Name: planned.Name,
			WGSL: wgsl, GLSL: emitGLSL(spec.Kind), MSL: emitMSL(spec.Kind, i),
		})
		inputs := append([]string(nil), planned.Inputs...)
		descriptor.Passes = append(descriptor.Passes, ShaderDescriptor{
			Index: i, Kind: spec.Kind, Name: planned.Name, Inputs: inputs,
			Output: planned.Output, Target: planned.Target,
			Bindings: []Binding{
				{Name: "sceneTexture", Resource: inputs[0], Kind: "texture2D", Index: 0},
				{Name: "sceneSampler", Resource: inputs[0], Kind: "sampler", Index: 0},
			},
			Params: clonePassSpec(spec).Parameters,
		})
	}
	encoded, err := json.MarshalIndent(descriptor, "", "  ")
	if err != nil {
		return Bundle{}, fmt.Errorf("postchain: marshal descriptor: %w", err)
	}
	bundle.DescriptorJSON = string(encoded)
	return bundle, nil
}

func emitWGSL(kind PassKind) string {
	return `// generated post-processing fragment shader
@group(0) @binding(0) var sceneTexture: texture_2d<f32>;
@group(0) @binding(1) var sceneSampler: sampler;

@fragment
fn fragmentMain(@location(0) uv: vec2<f32>) -> @location(0) vec4<f32> {
    let color = textureSample(sceneTexture, sceneSampler, uv);
    return ` + wgslEffect(kind) + `;
}
`
}

func emitGLSL(kind PassKind) string {
	return `#version 300 es
precision highp float;
uniform sampler2D sceneTexture;
in vec2 uv;
out vec4 fragmentColor;
void main() {
    vec4 color = texture(sceneTexture, uv);
    fragmentColor = ` + glslEffect(kind) + `;
}
`
}

func emitMSL(kind PassKind, index int) string {
	return fmt.Sprintf(`#include <metal_stdlib>
using namespace metal;

fragment float4 postFragment%d(float4 position [[position]],
                               texture2d<float> sceneTexture [[texture(0)]],
                               sampler sceneSampler [[sampler(0)]]) {
    float2 uv = position.xy / float2(float(sceneTexture.get_width()), float(sceneTexture.get_height()));
    float4 color = sceneTexture.sample(sceneSampler, uv);
    return %s;
}
`, index, mslEffect(kind))
}

func wgslEffect(kind PassKind) string {
	switch kind {
	case Bloom:
		return "vec4<f32>(color.rgb + max(color.rgb - vec3<f32>(0.7), vec3<f32>(0.0)) * 0.6, color.a)"
	case GodRays:
		return "vec4<f32>(color.rgb * (0.8 + 0.2 * uv.y), color.a)"
	case ChromaticAberration:
		return "vec4<f32>(textureSample(sceneTexture, sceneSampler, uv + vec2<f32>(0.002, 0.0)).r, textureSample(sceneTexture, sceneSampler, uv).g, textureSample(sceneTexture, sceneSampler, uv - vec2<f32>(0.002, 0.0)).b, color.a)"
	case LensFlare:
		return "vec4<f32>(color.rgb + vec3<f32>(0.15 * max(1.0 - length(uv - vec2<f32>(0.5)), 0.0)), color.a)"
	case Kuwahara:
		return "vec4<f32>(floor(color.rgb * 6.0) / 6.0, color.a)"
	case FilmGrain:
		return "vec4<f32>(color.rgb + vec3<f32>((fract(sin(dot(uv, vec2<f32>(12.9898, 78.233))) * 43758.5453) - 0.5) * 0.04), color.a)"
	case CRTScanline:
		return "vec4<f32>(color.rgb * (0.85 + 0.15 * sin(uv.y * 1200.0)), color.a)"
	case UnderwaterCaustics:
		return "vec4<f32>(color.rgb * (0.92 + 0.08 * sin((uv.x + uv.y) * 80.0)), color.a)"
	case AgXToneMap:
		return "vec4<f32>(clamp((color.rgb * (2.51 * color.rgb + vec3<f32>(0.03))) / (color.rgb * (2.43 * color.rgb + vec3<f32>(0.59)) + vec3<f32>(0.14)), vec3<f32>(0.0), vec3<f32>(1.0)), color.a)"
	default:
		return "color"
	}
}

func glslEffect(kind PassKind) string {
	switch kind {
	case Bloom:
		return "vec4(color.rgb + max(color.rgb - vec3(0.7), vec3(0.0)) * 0.6, color.a)"
	case GodRays:
		return "vec4(color.rgb * (0.8 + 0.2 * uv.y), color.a)"
	case ChromaticAberration:
		return "vec4(texture(sceneTexture, uv + vec2(0.002, 0.0)).r, texture(sceneTexture, uv).g, texture(sceneTexture, uv - vec2(0.002, 0.0)).b, color.a)"
	case LensFlare:
		return "vec4(color.rgb + vec3(0.15 * max(1.0 - length(uv - vec2(0.5)), 0.0)), color.a)"
	case Kuwahara:
		return "vec4(floor(color.rgb * 6.0) / 6.0, color.a)"
	case FilmGrain:
		return "vec4(color.rgb + vec3((fract(sin(dot(uv, vec2(12.9898, 78.233))) * 43758.5453) - 0.5) * 0.04), color.a)"
	case CRTScanline:
		return "vec4(color.rgb * (0.85 + 0.15 * sin(uv.y * 1200.0)), color.a)"
	case UnderwaterCaustics:
		return "vec4(color.rgb * (0.92 + 0.08 * sin((uv.x + uv.y) * 80.0)), color.a)"
	case AgXToneMap:
		return "vec4(clamp((color.rgb * (2.51 * color.rgb + vec3(0.03))) / (color.rgb * (2.43 * color.rgb + vec3(0.59)) + vec3(0.14)), vec3(0.0), vec3(1.0)), color.a)"
	default:
		return "color"
	}
}

func mslEffect(kind PassKind) string {
	switch kind {
	case Bloom:
		return "float4(color.rgb + max(color.rgb - float3(0.7), float3(0.0)) * 0.6, color.a)"
	case GodRays:
		return "float4(color.rgb * (0.8 + 0.2 * uv.y), color.a)"
	case ChromaticAberration:
		return "float4(sceneTexture.sample(sceneSampler, uv + float2(0.002, 0.0)).r, sceneTexture.sample(sceneSampler, uv).g, sceneTexture.sample(sceneSampler, uv - float2(0.002, 0.0)).b, color.a)"
	case LensFlare:
		return "float4(color.rgb + float3(0.15 * max(1.0 - length(uv - float2(0.5)), 0.0)), color.a)"
	case Kuwahara:
		return "float4(floor(color.rgb * 6.0) / 6.0, color.a)"
	case FilmGrain:
		return "float4(color.rgb + float3((fract(sin(dot(uv, float2(12.9898, 78.233))) * 43758.5453) - 0.5) * 0.04), color.a)"
	case CRTScanline:
		return "float4(color.rgb * (0.85 + 0.15 * sin(uv.y * 1200.0)), color.a)"
	case UnderwaterCaustics:
		return "float4(color.rgb * (0.92 + 0.08 * sin((uv.x + uv.y) * 80.0)), color.a)"
	case AgXToneMap:
		return "float4(clamp((color.rgb * (2.51 * color.rgb + float3(0.03))) / (color.rgb * (2.43 * color.rgb + float3(0.59)) + float3(0.14)), float3(0.0), float3(1.0)), color.a)"
	default:
		return "color"
	}
}

// Return a stable compact representation when a caller needs a single string
// for logging without embedding descriptor whitespace.
func (b Bundle) String() string {
	var out strings.Builder
	for _, pass := range b.Passes {
		fmt.Fprintf(&out, "%d:%s ", pass.Index, pass.Kind)
	}
	return strings.TrimSpace(out.String())
}
