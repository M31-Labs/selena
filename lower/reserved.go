package lower

import (
	"strings"

	"m31labs.dev/selena/hir"
	"m31labs.dev/selena/ir"
)

func validateAuthorName(kind, name string, span hir.Span) error {
	if reason, ok := reservedBackendName(name); ok {
		return diagnostic(CodeReservedName, span, "%s %q is reserved for %s", kind, name, reason)
	}
	return nil
}

func reservedBackendName(name string) (string, bool) {
	if reason, ok := generatedNames[name]; ok {
		return reason, true
	}
	if _, ok := surfaceOutputNames[name]; ok {
		return "generated Surface output", true
	}
	if reason, ok := shaderReservedNames[name]; ok {
		return reason, true
	}
	// load and size are builtins, but existing materials (the material library
	// among them) name locals `size`, and a local never shadows a call, so they
	// stay legal author names.
	if _, ok := stdlib.builtin(name); ok && name != "load" && name != "size" {
		return "Selena stdlib builtin", true
	}
	if strings.HasPrefix(name, "_selenaPad") {
		return "generated Metal uniform padding", true
	}
	switch name {
	case "rgb", "sample", "state", "stateAt":
		return "Selena stdlib builtin", true
	case "vertexIndex":
		return "Selena vertex-index builtin", true
	}
	return "", false
}

// surfaceOutputNames is exactly the set of trailing fragment locals the
// surface lowering emits (selenaOut_<field> for every field in
// ir.SurfaceV2Fields(), i.e. the v1 fields plus the v2 extras). It is not a
// prefix reservation: selenaOut_foo, selenaOut_sheenColor1 and bare field
// names such as sheenColor stay legal author names. Only author names are
// checked (validateAuthorName); generated internals never pass through it.
var surfaceOutputNames = func() map[string]bool {
	m := make(map[string]bool, len(ir.SurfaceV2Fields()))
	for _, f := range ir.SurfaceV2Fields() {
		m[surfaceOutputPrefix+f.Name] = true
	}
	return m
}()

var generatedNames = map[string]string{
	"selenaMRTColor":       "generated MRT surface result",
	"selenaMRTSpecular":    "generated MRT companion result",
	"selenaSurface":        "generated MRT surface helper",
	"selenaSpecular":       "generated MRT specular helper",
	"SelenaFragmentOutput": "generated MRT output struct",
	"specularColor":        "generated MRT output",
	"fragmentMainSpecular": "generated MRT entry point",
	"Uniforms":             "generated uniform struct",
	"VertexIn":             "generated Metal vertex input struct",
	"VertexInput":          "generated WGSL vertex input struct",
	"VertexOut":            "generated Metal vertex output struct",
	"VertexOutput":         "generated WGSL vertex output struct",
	"fragColor":            "generated GLES fragment output",
	"fragmentMain":         "generated shader entry point",
	"gl_FragColor":         "generated GLSL fragment output",
	"gl_Position":          "generated vertex position output",
	"in":                   "generated stage input binding",
	"main":                 "generated GLSL entry point",
	"mvp":                  "generated transform uniform",
	"normalMatrix":         "generated transform uniform",
	"out":                  "generated stage output binding",
	"position":             "generated vertex position attribute",
	"u":                    "generated uniform binding",
	"vertexMain":           "generated shader entry point",
	// Feedback-kind injected names.
	"computeMain": "generated compute entry point",
	"inState":     "generated statefield input buffer",
	"outState":    "generated statefield output buffer",
	"stateTex":    "generated statefield sampler",
	"cellIndex":   "generated cell index",
	"gridWidth":   "generated grid uniform",
	"gridLen":     "generated grid uniform",
	"texelSize":   "generated grid uniform",
	"vUV":         "generated fragment uv varying",
	"_grid":       "generated grid uniform block",
	// B4 mesh/general statefield-read (stateAt) + authored-vertex injected names.
	"_inState":      "generated statefield input buffer",
	"_stateGrid":    "generated state-grid uniform block",
	"StateGrid":     "generated state-grid uniform struct",
	"gridHeight":    "generated grid uniform",
	"a_vertexIndex": "generated GLSL vertex-index attribute",
	"vertexIndex":   "generated vertex-index builtin",
	// Instancing.
	"instanceIndex": "generated instance-index builtin",
	// Surface-kind hook names (bindings.SurfaceABI).
	"selenaGeo":           "generated surface hook geometry parameter",
	"selenaParams":        "generated surface hook uniform binding",
	"SelenaSurface":       "generated surface hook record",
	"SelenaSurfaceGeo":    "generated surface hook geometry record",
	"SelenaSurfaceParams": "generated surface hook uniform struct",
	"pbr":                 "Selena Surface constructor",
	"mixSurface":          "Selena Surface builtin",
	"withBaseColor":       "Selena Surface builtin",
	"withAlpha":           "Selena Surface builtin",
	"withNormal":          "Selena Surface builtin",
	"withRoughness":       "Selena Surface builtin",
	"withMetallic":        "Selena Surface builtin",
	"withOcclusion":       "Selena Surface builtin",
	"withEmissive":        "Selena Surface builtin",
	"withClearcoat":       "Selena Surface builtin",
	"withSheen":           "Selena Surface builtin",
	"withSheenColor":      "Selena Surface builtin",
	"withSheenRoughness":  "Selena Surface builtin",
	"withIridescence":     "Selena Surface builtin",
	"withAnisotropy":      "Selena Surface builtin",
	"withDispersion":      "Selena Surface builtin",
	"withTransmission":    "Selena Surface builtin",
}

var shaderReservedNames = map[string]string{
	"active":      "WGSL reserved word",
	"alias":       "WGSL keyword",
	"array":       "WGSL keyword",
	"attribute":   "GLSL keyword",
	"bool":        "shader type keyword",
	"case":        "shader control-flow keyword",
	"const":       "shader keyword",
	"constant":    "Metal address-space keyword",
	"continue":    "shader control-flow keyword",
	"default":     "shader control-flow keyword",
	"device":      "Metal address-space keyword",
	"discard":     "shader control-flow keyword",
	"do":          "WGSL reserved word",
	"else":        "shader control-flow keyword",
	"enum":        "WGSL reserved word",
	"export":      "WGSL reserved word",
	"f32":         "WGSL scalar type",
	"false":       "shader literal",
	"float":       "shader scalar type",
	"float2":      "Metal vector type",
	"float3":      "Metal vector type",
	"float4":      "Metal vector type",
	"for":         "shader control-flow keyword",
	"fragment":    "Metal/WGSL stage keyword",
	"fn":          "WGSL function keyword",
	"highp":       "GLSL precision keyword",
	"i32":         "WGSL scalar type",
	"if":          "shader control-flow keyword",
	"import":      "WGSL reserved word",
	"inline":      "WGSL reserved word",
	"inout":       "shader parameter keyword",
	"int":         "shader scalar type",
	"kernel":      "Metal stage keyword",
	"let":         "WGSL binding keyword",
	"loop":        "WGSL control-flow keyword",
	"lowp":        "GLSL precision keyword",
	"macro":       "WGSL reserved word",
	"match":       "WGSL reserved word",
	"mat3":        "shader matrix type",
	"mat3x3":      "WGSL matrix type",
	"mat4":        "shader matrix type",
	"mat4x4":      "WGSL matrix type",
	"mediump":     "GLSL precision keyword",
	"metal":       "Metal namespace",
	"module":      "WGSL reserved word",
	"mutable":     "WGSL reserved word",
	"namespace":   "Metal keyword",
	"null":        "WGSL reserved word",
	"override":    "WGSL keyword",
	"package":     "WGSL reserved word",
	"precision":   "GLSL keyword",
	"readonly":    "WGSL reserved word",
	"return":      "shader control-flow keyword",
	"sampler":     "shader sampler type",
	"sampler2D":   "GLSL sampler type",
	"self":        "WGSL reserved word",
	"shared":      "WGSL reserved word",
	"sizeof":      "WGSL reserved word",
	"static":      "WGSL reserved word",
	"struct":      "shader declaration keyword",
	"switch":      "shader control-flow keyword",
	"target":      "WGSL reserved word",
	"texture":     "GLES builtin function",
	"texture2D":   "GLSL builtin function",
	"texture_2d":  "WGSL texture type",
	"thread":      "Metal address-space keyword",
	"threadgroup": "Metal address-space keyword",
	"trait":       "WGSL reserved word",
	"true":        "shader literal",
	"try":         "WGSL reserved word",
	"type":        "WGSL keyword",
	"typedef":     "WGSL reserved word",
	"typeof":      "WGSL reserved word",
	"u32":         "WGSL scalar type",
	"uniform":     "GLSL keyword",
	"union":       "WGSL reserved word",
	"unsafe":      "WGSL reserved word",
	"using":       "Metal keyword",
	"var":         "WGSL binding keyword",
	"varying":     "GLSL keyword",
	"vec2":        "shader vector type",
	"vec3":        "shader vector type",
	"vec4":        "shader vector type",
	"vertex":      "Metal/WGSL stage keyword",
	"virtual":     "WGSL reserved word",
	"void":        "shader return type",
	"volatile":    "WGSL reserved word",
	"wgsl":        "WGSL reserved word",
	"while":       "shader control-flow keyword",
	"writeonly":   "WGSL reserved word",
	"yield":       "WGSL reserved word",
}
