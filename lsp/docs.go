package lsp

import (
	"strings"

	"m31labs.dev/selena/lower"
)

// builtinDoc documents one Selena builtin. T stands for float or a float
// vector; a "T or float" argument may also be a scalar.
type builtinDoc struct {
	Signature string
	Doc       string
}

func unary(name, what string) builtinDoc {
	return builtinDoc{name + "(x: T) -> T", what + ", per component."}
}

// builtinDocs covers every name lower.Builtins returns; a test keeps them equal.
var builtinDocs = map[string]builtinDoc{
	"abs":             unary("abs", "Absolute value"),
	"acos":            unary("acos", "Arc cosine in radians"),
	"asin":            unary("asin", "Arc sine in radians"),
	"atan":            unary("atan", "Arc tangent in radians"),
	"atan2":           {"atan2(y: T, x: T) -> T", "Arc tangent of y/x in radians, using both signs to pick the quadrant."},
	"ceil":            unary("ceil", "Smallest integer value not less than x"),
	"clamp":           {"clamp(x: T, lo: T or float, hi: T or float) -> T", "Limits x to the range lo..hi."},
	"cos":             unary("cos", "Cosine of an angle in radians"),
	"cross":           {"cross(a: vec3, b: vec3) -> vec3", "Cross product."},
	"distance":        {"distance(a: T, b: T) -> float", "Distance between two points."},
	"dot":             {"dot(a: T, b: T) -> float", "Dot product."},
	"dpdx":            unary("dpdx", "Screen-space derivative along x (surface() only)"),
	"dpdy":            unary("dpdy", "Screen-space derivative along y (surface() only)"),
	"exp":             unary("exp", "Natural exponent e^x"),
	"exp2":            unary("exp2", "Base-2 exponent 2^x"),
	"float":           {"float(x: int or uint) -> float", "Converts an integer to float."},
	"floor":           unary("floor", "Largest integer value not greater than x"),
	"fract":           unary("fract", "Fractional part x - floor(x)"),
	"fwidth":          unary("fwidth", "abs(dpdx(x)) + abs(dpdy(x)), the per-pixel change (surface() only)"),
	"int":             {"int(x: float or uint) -> int", "Converts to a signed integer, truncating toward zero."},
	"length":          {"length(v: T) -> float", "Length of a vector."},
	"load":            {"load(tex: texture2d, ix: int, iy: int) -> vec4", "Reads texel (ix, iy) of the base level exactly, with no filtering. One-channel formats return (r, 0, 0, 1). Clamp the coordinates: out-of-range reads differ per target."},
	"log":             unary("log", "Natural logarithm"),
	"log2":            unary("log2", "Base-2 logarithm"),
	"max":             {"max(a: T, b: T or float) -> T", "Larger of two values, per component."},
	"min":             {"min(a: T, b: T or float) -> T", "Smaller of two values, per component."},
	"mix":             {"mix(a: T, b: T, t: T or float) -> T", "Linear blend a*(1-t) + b*t."},
	"mod":             {"mod(x: T, y: T or float) -> T", "x - y*floor(x/y), the same on every target."},
	"normalize":       {"normalize(v: T) -> T", "Unit vector in the direction of v."},
	"pow":             {"pow(x: T, y: T or float) -> T", "x raised to y; undefined for x < 0."},
	"reflect":         {"reflect(i: T, n: T) -> T", "Reflects incident direction i about normal n."},
	"faceForward":     {"faceForward(n: T, incident: T, reference: T) -> T", "Returns n when dot(reference, incident) is negative and -n otherwise. All three vectors must have the same width."},
	"inverseSqrt":     {"inverseSqrt(x: T) -> T", "Reciprocal square root of a positive float or each component of a positive vector."},
	"refract":         {"refract(i: T, n: T, eta: float) -> T", "Refracts incident direction i through normal n with index ratio eta."},
	"rgb":             {"rgb(r: float, g: float, b: float) -> color", "Builds a linear color. rgb(r, g, b, a) builds a vec4 with alpha, as post materials return."},
	"round":           unary("round", "Nearest integer value"),
	"sample":          {"sample(tex: texture2d, uv: vec2) -> vec4", "Filtered texture read with automatic mip selection. surface() only; inside branches and in vertex() use sampleLevel."},
	"sampleCube":      {"sampleCube(tex: textureCube, dir: vec3) -> vec4", "Samples a cube map along a direction."},
	"sampleCubeLevel": {"sampleCubeLevel(tex: textureCube, dir: vec3, lod: float) -> vec4", "Samples a cube map at an explicit mip level, for roughness-filtered environments."},
	"sampleDepth":     {"sampleDepth(tex: textureDepth2d, uv: vec2) -> float", "Reads depth 0..1 from an engine depth texture at its base level. sampleDepth(tex, uv, layer) reads one cascade of a textureDepth2dArray shadow map. Works in vertex() and inside branches."},
	"sampleGrad":      {"sampleGrad(tex: texture2d, uv: vec2, dx: vec2, dy: vec2) -> vec4", "Filtered texture read using explicit screen-space UV gradients. Preserves anisotropic mips inside branches and triplanar blends."},
	"sampleLevel":     {"sampleLevel(tex: texture2d, uv: vec2, lod: float) -> vec4", "Filtered texture read at an explicit mip level. Allowed in vertex() and inside branches."},
	"saturate":        {"saturate(x: T) -> T", "clamp(x, 0.0, 1.0), per component; x is evaluated once. T is float or vec2/vec3/vec4. Don't saturate HDR radiance before tonemapping/exposure unless that clipping is intended."},
	"sceneColor":      {"sceneColor(uv: vec2) -> vec4", "Backdrop color at a screen uv. Post materials only."},
	"sceneColorLevel": {"sceneColorLevel(uv: vec2, lod: float) -> vec4", "Backdrop color at a mip level, one pre-filtered tap instead of a blur kernel. Post materials only; sets requires.sceneColorMips."},
	"sceneDepth":      {"sceneDepth(uv: vec2) -> float", "Backdrop depth at a screen uv. Post materials only."},
	"sceneSize":       {"sceneSize() -> vec2", "Backdrop size in pixels. Post materials only."},
	"screenSize":      {"screenSize() -> vec2", "Size in pixels of the target rectangle a screen pass draws into. Screen materials only; the host writes it every draw (class context in the descriptor)."},
	"sign":            unary("sign", "-1, 0 or 1 by the sign of x"),
	"sin":             unary("sin", "Sine of an angle in radians"),
	"size":            {"size(tex: texture2d) -> vec2", "Width and height of the base level in texels."},
	"smoothstep":      {"smoothstep(e0: T or float, e1: T or float, x: T) -> T", "Hermite step from 0 at e0 to 1 at e1."},
	"sqrt":            unary("sqrt", "Square root"),
	"srgb8":           {"srgb8(r, g, b) -> color; srgb8(r, g, b, a) -> vec4", "Compile-time sRGB swatch: 3 or 4 whole literal channels, each 0-255 (for example srgb8(207, 157, 80)). Converts encoded sRGB to linear RGB at compile time; the optional alpha is straight linear alpha, simply divided by 255, not sRGB-decoded. Dynamic values, variables and expressions are never interpreted, so use rgb() or vec3f()/vec4f() for shader-computed color. Usable in param defaults and surface expressions."},
	"state":           {"state(dx: int, dy: int) -> vec4", "Previous step's statefield value at the cell offset (dx, dy). Feedback materials only."},
	"stateAt":         {"stateAt(uv: vec2) -> vec4", "Live statefield value at a uv, in mesh materials that declare a statefield and author vertex()."},
	"step":            {"step(edge: T or float, x: T) -> T", "0 where x < edge, else 1."},
	"tan":             unary("tan", "Tangent of an angle in radians"),
	"uint":            {"uint(x: float or int) -> uint", "Converts to an unsigned integer."},
	"vec2":            {"vec2(x: float, y: float) -> vec2; vec2(value: float) -> vec2", "Alias for vec2f. Builds a vec2. The one-argument form splats value into both components; value is evaluated once. Arguments must total two components."},
	"vec2f":           {"vec2f(x: float, y: float) -> vec2; vec2f(value: float) -> vec2", "Builds a vec2. The one-argument form splats value into both components; value is evaluated once. Arguments must total two components."},
	"vec3":            {"vec3(x, y, z) -> vec3; vec3(value: float) -> vec3", "Alias for vec3f. Builds a vec3 from three floats, or from a vec2 and a float. The one-argument form splats value into all components; value is evaluated once. Arguments must total three components."},
	"vec3f":           {"vec3f(x, y, z) -> vec3; vec3f(value: float) -> vec3", "Builds a vec3 from three floats, or from a vec2 and a float. The one-argument form splats value into all components; value is evaluated once. Arguments must total three components."},
	"vec4":            {"vec4(x, y, z, w) -> vec4; vec4(value: float) -> vec4", "Alias for vec4f. Builds a vec4 from components that add up to four: floats, vec2 and floats, or a vec3 and a float. The one-argument form splats value into all components; value is evaluated once. Arguments must total four components."},
	"vec4f":           {"vec4f(x, y, z, w) -> vec4; vec4f(value: float) -> vec4", "Builds a vec4 from components that add up to four: floats, vec2 and floats, or a vec3 and a float. The one-argument form splats value into all components; value is evaluated once. Arguments must total four components."},
}

// typeDocs documents the type names a declaration can use.
var typeDocs = map[string]string{
	"float":               "32-bit float. Literals without a suffix are floats: `1`, `0.5`.",
	"int":                 "Signed integer. Literals take an `i` suffix: `0i`, `8i`. Array indices and loop counters use it.",
	"uint":                "Unsigned integer. Literals take a `u` suffix: `0u`.",
	"vec2":                "Two-component float vector. Build with `vec2(x, y)`, `vec2f(x, y)`, or splat one value with `vec2(0.5)` / `vec2f(0.5)`; splats are valid uniform defaults.",
	"vec3":                "Three-component float vector. Build with `vec3(x, y, z)`, `vec3f(x, y, z)`, or splat one value with `vec3(0.25)` / `vec3f(0.25)`; splats are valid uniform defaults.",
	"vec4":                "Four-component float vector. Build with `vec4(x, y, z, w)`, `vec4f(x, y, z, w)`, or splat one value with `vec4(1.0)` / `vec4f(1.0)`; splats are valid uniform defaults.",
	"mat3":                "3x3 float matrix, column-major.",
	"mat4":                "4x4 float matrix, column-major.",
	"color":               "Linear RGB color, lowered as vec3. Write a linear default with `rgb(r, g, b)`, or pick a designer swatch with compile-time `srgb8(r, g, b)` and let Selena convert sRGB to linear.",
	"Sun":                 "Directional light record: `dir` (vec3, toward the light) and `ambient` (float). Expands into the uniforms light_dir and light_ambient.",
	"Surface":             "Typed shading record returned by a surface material's surface(geo): base color, normal, roughness, metallic, occlusion, emissive, alpha and optional clearcoat/sheen/iridescence/anisotropy/transmission lobes. Build one with pbr(...) and adjust it with with* setters; it never reaches the IR as a color.",
	"texture2d":           "2D texture with a sampler. Read with sample, sampleLevel, or load and size for data textures. `format` sets the storage format.",
	"textureCube":         "Cube-map texture. Read with sampleCube or sampleCubeLevel.",
	"textureDepth2d":      "Engine depth texture (context only), read with sampleDepth.",
	"textureDepth2dArray": "Layered engine depth texture (context only), one layer per shadow cascade, read with sampleDepth(tex, uv, layer).",
	"array":               "Fixed-size array: `array<T, N>`. Params and context fields pack each element at a 16-byte stride. Index with `[i]` and an int. IR resource arrays are separate descriptor metadata; see `resourceArrays`.",
}

var irCapabilityDocs = map[string]string{
	"f16":            "IR capability enabling 16-bit floating-point operations in target shader source. This is IR Module metadata, not a Selena source type.",
	"subgroups":      "IR capability enabling subgroup operations in target shader source. This is IR Module metadata; it does not add Selena builtins.",
	"rayQueries":     "IR capability enabling ray-query shader support. This is IR Module metadata consumed by capable backends.",
	"meshStages":     "IR capability enabling mesh-stage shader support. This is IR Module metadata consumed by capable backends.",
	"resourceArrays": "IR Module metadata describing fixed-size resource arrays, including resource kind, count, binding, and whether descriptor indexing is used.",
}

// keywordList is Selena syntax keywords offered during completion.
var keywordList = []string{
	"material", "extends", "kind", "param", "context", "varying", "state",
	"surface", "vertex", "specular", "feedback", "fn", "let", "var", "if",
	"else", "for", "return", "break", "continue", "discard", "format", "super",
	"render", "instance",
}

// vertexBuiltinDocs documents the values only vertex() can read.
var vertexBuiltinDocs = map[string]string{
	"vertexIndex":   "uint. Index of the vertex being shaded; use it for procedural geometry. GLSL ES 1.00 reads a host-supplied `a_vertexIndex` float attribute.",
	"instanceIndex": "uint. Index of the instance being drawn. Not available on GLSL ES 1.00: pass an index as an instance attribute instead.",
}

var kindDocs = map[string]string{
	"mesh":     "Triangle mesh material: vertex and fragment stages. The default kind.",
	"points":   "Billboard point and particle surface.",
	"post":     "Fullscreen post pass over the rendered scene; reads sceneColor and sceneDepth.",
	"screen":   "Fullscreen pass that draws a color with alpha into a rectangle the host chooses. Takes texture2d and array params, reads screen.uv and screenSize(), and declares blend and depth state in a render block.",
	"feedback": "Per-cell simulation step over a statefield grid; reads state(dx, dy).",
	"surface":  "Host-lit material: surface(geo) returns a typed Surface record built with pbr(...) and with* setters (withNormal, withSheenColor, withAnisotropy, ...). geo carries worldPos, worldNormal, uv, tangent, bitangent, viewDir and color.",
}

var textureFormats = []string{"rgba8unorm", "rgba16float", "rgba32float", "r16float", "r32float"}

// surfaceArgNames spells each surface builtin's arguments after the leading
// Surface value (pbr/mixSurface have none). surfaceDocs() checks the count
// against lower.SurfaceBuiltins() so a registry arity change cannot silently
// drift from these signatures.
var surfaceArgNames = map[string][]string{
	"pbr":                {"baseColor: color", "roughness: float", "metallic: float"},
	"mixSurface":         {"a: Surface", "b: Surface", "t: float"},
	"withAlpha":          {"s: Surface", "alpha: float"},
	"withAnisotropy":     {"s: Surface", "strength: float", "rotation: float"},
	"withBaseColor":      {"s: Surface", "baseColor: color"},
	"withClearcoat":      {"s: Surface", "amount: float", "roughness: float"},
	"withDispersion":     {"s: Surface", "amount: float"},
	"withEmissive":       {"s: Surface", "emissive: color"},
	"withIridescence":    {"s: Surface", "amount: float", "ior: float", "thicknessNm: float"},
	"withMetallic":       {"s: Surface", "metallic: float"},
	"withNormal":         {"s: Surface", "normal: vec3"},
	"withOcclusion":      {"s: Surface", "occlusion: float"},
	"withRoughness":      {"s: Surface", "roughness: float"},
	"withSheen":          {"s: Surface", "sheen: float"},
	"withSheenColor":     {"s: Surface", "color: color"},
	"withSheenRoughness": {"s: Surface", "roughness: float"},
	"withTransmission":   {"s: Surface", "amount: float"},
}

var surfaceDocText = map[string]string{
	"pbr":                "Creates a Surface from base color, roughness and metallic.",
	"mixSurface":         "Linearly blends two Surfaces by t.",
	"withAlpha":          "Sets Surface alpha.",
	"withAnisotropy":     "Sets anisotropic highlight strength and rotation (v2 lobe).",
	"withBaseColor":      "Sets Surface base color.",
	"withClearcoat":      "Sets clearcoat amount and roughness.",
	"withDispersion":     "Sets dispersion amount (v2 lobe).",
	"withEmissive":       "Sets Surface emissive color.",
	"withIridescence":    "Sets iridescence amount, IOR and thin-film thickness in nm (v2 lobe).",
	"withMetallic":       "Sets Surface metallic.",
	"withNormal":         "Sets Surface shading normal.",
	"withOcclusion":      "Sets Surface ambient occlusion.",
	"withRoughness":      "Sets Surface roughness.",
	"withSheen":          "Sets sheen amount.",
	"withSheenColor":     "Sets sheen color (v2 lobe).",
	"withSheenRoughness": "Sets sheen roughness (v2 lobe).",
	"withTransmission":   "Sets transmission amount.",
}

// surfaceDocs is built from the lowerer's registry: one entry per surface
// builtin, signature arity taken from lower.SurfaceBuiltins().
var surfaceDocs = buildSurfaceDocs()

func buildSurfaceDocs() map[string]builtinDoc {
	out := make(map[string]builtinDoc, len(surfaceArgNames))
	for name, arity := range lower.SurfaceBuiltins() {
		args := surfaceArgNames[name]
		if len(args) != arity {
			// Fall back to a generated arity-correct signature rather than a
			// wrong one if the registry grows before this table does.
			args = make([]string, arity)
			for i := range args {
				args[i] = "arg" + string(rune('a'+i)) + ": float"
			}
			if arity > 0 && name != "pbr" && name != "mixSurface" {
				args[0] = "s: Surface"
			}
		}
		doc := surfaceDocText[name]
		if doc == "" {
			doc = "Surface builtin (surface materials only)."
		}
		out[name] = builtinDoc{name + "(" + strings.Join(args, ", ") + ") -> Surface", doc + " Surface materials only."}
	}
	return out
}

func isSurfaceBuiltin(name string) bool {
	_, ok := surfaceDocs[name]
	return ok
}
