// Package internal holds helpers shared by the four backend shader emitters
// (emit/wgsl, emit/glsl, emit/metal, emit/gles). It is importable only by
// packages under emit/.
//
// The emitters differ in stage scaffolding and surface spelling, but the
// IR->gputype mapping, the binding-name set, and the ir.Dialect Ref/TypeName/
// Call/Sample plumbing are identical (or cleanly parameterizable) across them.
// This package is where that shared machinery lives so each emitter does not
// carry its own copy.
package internal

import (
	"fmt"
	"strconv"
	"strings"

	"m31labs.dev/prism/dialect"
	"m31labs.dev/prism/gputype"
	"m31labs.dev/selena/ir"
)

// TypeToGPU maps a Selena ir.Type to a prism gputype.Type.
func TypeToGPU(t ir.Type) gputype.Type {
	switch t {
	case ir.Bool:
		return gputype.Bool
	case ir.Float:
		return gputype.F32
	case ir.Int:
		return gputype.I32
	case ir.Uint:
		return gputype.U32
	case ir.Vec2:
		return gputype.Vec{N: 2, Elem: gputype.F32}
	case ir.Vec3:
		return gputype.Vec{N: 3, Elem: gputype.F32}
	case ir.Vec4:
		return gputype.Vec{N: 4, Elem: gputype.F32}
	case ir.Half:
		return gputype.F32
	case ir.Half2:
		return gputype.Vec{N: 2, Elem: gputype.F32}
	case ir.Half3:
		return gputype.Vec{N: 3, Elem: gputype.F32}
	case ir.Half4:
		return gputype.Vec{N: 4, Elem: gputype.F32}
	case ir.Mat3:
		return gputype.Mat{Cols: 3, Rows: 3, Elem: gputype.F32}
	case ir.Mat4:
		return gputype.Mat{Cols: 4, Rows: 4, Elem: gputype.F32}
	default:
		return gputype.F32
	}
}

// NameSet collects the names of bs into a lookup set.
func NameSet(bs []ir.Binding) map[string]bool {
	m := make(map[string]bool, len(bs))
	for _, b := range bs {
		m[b.Name] = true
	}
	return m
}

// Resolver implements ir.Dialect for one emitter stage by delegating the
// surface spelling (TypeName/Call/Sample) to a prism dialect.Dialect and
// resolving references per the backend's reference model:
//
//   - Qualified backends (WGSL, Metal) address a uniform as u.x and a stage
//     input as in.x, falling back to a bare name for stage-locals.
//   - Bare backends (GLSL, GLES) address everything through bare globals, so
//     Ref returns the name unchanged.
//
// The name sets and Fragment flag drive the qualified case and are ignored when
// Qualified is false.
type Resolver struct {
	Dialect    dialect.Dialect
	Uniforms   map[string]bool
	Attributes map[string]bool
	Varyings   map[string]bool
	Fragment   bool
	Qualified  bool
	// PackedVec3 names uniforms the backend declares in a packed 12 byte vec3
	// form (Metal packed_float3). A read converts them back to the unpacked
	// vec3 type so every expression keeps its type.
	PackedVec3 map[string]bool
	// WideArrays maps a uniform array name to the accessor (".x", ".xy") that
	// takes the element value out of its widened 16 byte storage element. A
	// read of element i prints as u.name[i]<accessor>.
	WideArrays map[string]string
	// SceneSampleFn renders a SceneSample expression. When nil, SceneSample
	// falls back to a dummy expression. Each post-emitter sets this.
	SceneSampleFn func(name, uv string) string
	// StateSampleFn renders a feedback-kind StateSample (previous-state read at
	// the constant cell offset dx, dy). Each feedback emitter sets this to the
	// backend read form. When nil, StateSample falls back to a dummy expression.
	StateSampleFn func(dx, dy int64) string
	// StateSampleUVFn renders a by-uv statefield read (stateAt(uv)) given the
	// already-rendered uv expression. Each mesh/general emitter that supports a
	// statefield sets this per stage. When nil, StateSampleUV falls back to a
	// dummy expression. B4.
	StateSampleUVFn func(uv string) string
	// CellUVFn renders the normalized [0,1]×[0,1] UV of the current feedback
	// cell. GLSL/GLES feedback emitters set it to "vUV"; WGSL/Metal compute
	// emitters derive it from cellIndex and the injected grid uniforms.
	// When nil, CellUV falls back to a dummy expression.
	CellUVFn func() string
	// SceneSampleLevelFn renders an engine post-pass texture sample at an
	// explicit LOD. Each post emitter sets it. When nil, the call degrades to
	// SceneSampleFn (implicit LOD) so no backend emits an undefined function.
	SceneSampleLevelFn func(name, uv, lod string) string
	// SceneSizeFn renders the vec2 pixel size of the scene-color target. Each
	// post emitter sets it. When nil, SceneSize falls back to a dummy value.
	SceneSizeFn func() string
	// ReturnFn renders an early ir.ReturnCF statement given the already-
	// rendered (already vec4-packed) result value. When nil, emitStmt falls
	// back to "return <val>;" — correct for every stage whose entry function
	// already declares a vec4/float4 return type (WGSL/Metal mesh, points,
	// post). Stages whose entry is void (WGSL/Metal feedback compute; every
	// GLSL/GLES fragment main, which writes gl_FragColor/fragColor instead of
	// returning a value) set ReturnFn to write the output and then `return;`.
	ReturnFn func(val string) string
	// RefFn, when set, spells a reference before the qualified/bare rules
	// below; it returns ok=false to fall through. Surface hooks use it to read
	// params from their own uniform binding and geometry from the hook's
	// selenaGeo parameter.
	RefFn func(name string) (string, bool)
	// TypedUintLiterals makes a uint literal keep its "u" suffix on a backend
	// that otherwise prints bare digits. GLSL ES 3.00 has no implicit int to
	// uint conversion, so `vertexIndex & 1u` needs the suffix. Only materials
	// that use instancing set it (see ir.NeedsTypedUintLiterals); every other
	// material keeps its emitted source byte for byte.
	TypedUintLiterals bool
	// TextureNames renames IR textures in sample expressions (surface hooks
	// sample selenaSurfaceTex<i>, which the host binds). Nil keeps the names.
	TextureNames map[string]string
	// SampleArrayFn renders an indexed resource-array sample. Nil means this
	// backend does not support the operation and fails explicitly.
	SampleArrayFn func(array, index, uv, lod string) string
	// SubgroupOpFn renders an operation from the subgroup feature set. Nil means
	// this backend does not support subgroup operations and fails explicitly.
	SubgroupOpFn func(op, value, lane string) string
}

// IndexRead implements ir.IndexReader for widened uniform arrays.
func (r Resolver) IndexRead(name, arr, idx string) (string, bool) {
	acc, ok := r.WideArrays[name]
	if !ok || !r.Uniforms[name] {
		return "", false
	}
	return arr + "[" + idx + "]" + acc, true
}

func (r Resolver) tex(name string) string {
	if n, ok := r.TextureNames[name]; ok {
		return n
	}
	return name
}

// NewQualified builds a struct-qualified resolver (WGSL/Metal) for one stage.
// Both scalar uniforms (m.Uniforms) and array uniforms (m.ArrayUniforms) are
// included in the uniform name set so references like drops[i] resolve via
// the u. prefix in the emitted struct accessor.
func NewQualified(d dialect.Dialect, m ir.Module, fragment bool) Resolver {
	uniforms := NameSet(m.Uniforms)
	for _, au := range m.ArrayUniforms {
		uniforms[au.Name] = true
	}
	attrs := NameSet(m.Attributes)
	for _, a := range m.InstanceAttributes {
		attrs[a.Name] = true // instance attributes read as in.<name>, like vertex attributes
	}
	return Resolver{
		Dialect:    d,
		Uniforms:   uniforms,
		Attributes: attrs,
		Varyings:   NameSet(m.Varyings),
		Fragment:   fragment,
		Qualified:  true,
	}
}

// NewBare builds a bare-global resolver (GLSL/GLES).
func NewBare(d dialect.Dialect) Resolver {
	return Resolver{Dialect: d}
}

// TypeName spells an ir.Type for the backend. Half types use the backend's
// floating-point spelling as a base and are specialized where the target has a
// native half type (WGSL f16 and Metal half). Other dialects retain their normal
// float spelling as a safe fallback.
func (r Resolver) TypeName(t ir.Type) string {
	name := r.Dialect.TypeName(TypeToGPU(t))
	if !t.IsHalf() {
		return name
	}
	switch r.Dialect.(type) {
	case dialect.WGSL:
		return strings.Replace(name, "f32", "f16", 1)
	case dialect.Metal:
		if strings.HasPrefix(name, "float") {
			return "half" + strings.TrimPrefix(name, "float")
		}
	}
	return name
}

// Call renders a builtin/function call.
func (r Resolver) Call(name string, args []string) string {
	// Keep native math calls on each target so operand expressions run once.
	switch r.Dialect.(type) {
	case dialect.GLSL, dialect.GLES:
		switch name {
		case "faceForward":
			name = "faceforward"
		case "inverseSqrt":
			name = "inversesqrt"
		}
	case dialect.Metal:
		switch name {
		case "faceForward":
			name = "faceforward"
		case "inverseSqrt":
			name = "rsqrt"
		}
	}
	// Metal fmod is a truncating remainder; Selena mod uses floor modulo,
	// matching GLSL and WGSL even when the dividend is negative.
	if _, metal := r.Dialect.(dialect.Metal); metal && name == "mod" && len(args) == 2 {
		x, y := args[0], args[1]
		return "(" + x + " - (" + y + " * floor(" + x + " / " + y + ")))"
	}
	return r.Dialect.Builtin(name, args)
}

// glslNoScalarOverload is the set of component-wise builtins that lack a
// scalar-arg overload in GLSL/GLES. For these, scalar args must be expanded to
// match the vector width to avoid "no matching overloaded function" errors.
// Functions NOT in this set (max, min, clamp, mix, step, smoothstep, mod, …)
// have explicit genType/float overloads in GLSL 3.30 / GLES 3.00.
var glslNoScalarOverload = map[string]bool{
	"pow":     true,
	"reflect": true,
	"atan2":   true,
}

// CallTyped renders a builtin call with per-argument type information.
//
// WGSL requires all arguments to component-wise builtins (max, min, clamp,
// etc.) to have the same type. When the call has a vector+scalar mix, scalar
// float args are wrapped in vecN<f32>(scalar) to satisfy this requirement.
// Exceptions: mix(vecN, vecN, f32) and refract(vecN, vecN, f32) have native
// WGSL overloads where the last argument stays scalar.
//
// GLSL/GLES have explicit scalar-arg overloads for most component-wise
// builtins. The few that do not (pow, reflect, atan2) also receive a splat.
// Metal broadcasts scalar args implicitly and never needs a splat.
func (r Resolver) CallTyped(name string, args []string, argTypes []ir.Type) string {
	_, isWGSL := r.Dialect.(dialect.WGSL)
	_, isGLSL := r.Dialect.(dialect.GLSL)
	_, isGLES := r.Dialect.(dialect.GLES)

	needsSplat := isWGSL || ((isGLSL || isGLES) && glslNoScalarOverload[name])
	if !needsSplat {
		// Metal or GLSL/GLES with a native scalar overload — pass args unchanged.
		return r.Call(name, args)
	}

	// Find the base vector type: the first vec2/vec3/vec4 among the arg types.
	baseVec := ir.Type("")
	for _, t := range argTypes {
		if t == ir.Vec2 || t == ir.Vec3 || t == ir.Vec4 {
			baseVec = t
			break
		}
	}
	if baseVec == "" {
		// All scalar — no splat needed regardless of backend.
		return r.Call(name, args)
	}

	// mix(vecN, vecN, f32) and refract(vecN, vecN, f32) are valid WGSL overloads;
	// the last argument may remain scalar. GLSL pow/reflect/atan2 have no such
	// exception — all scalar args must match the vector width.
	exemptLastArg := isWGSL && (name == "mix" || name == "refract")

	vecTypeName := r.TypeName(baseVec)
	splatted := make([]string, len(args))
	for i, arg := range args {
		if argTypes[i] == ir.Float && !(exemptLastArg && i == len(args)-1) {
			splatted[i] = vecTypeName + "(" + arg + ")"
		} else {
			splatted[i] = arg
		}
	}
	return r.Call(name, splatted)
}

// Sample renders a 2D texture sample.
func (r Resolver) Sample(tex, uv string) string { return r.Dialect.Sample(r.tex(tex), uv) }

// SampleArray renders a sample from a runtime-indexed resource array.
func (r Resolver) SampleArray(array, index, uv, lod string) string {
	if r.SampleArrayFn == nil {
		panic(&ir.EmitError{Code: ir.CodeEmitUnwiredNode, Message: "backend dialect does not support resource array sampling"})
	}
	return r.SampleArrayFn(r.tex(array), index, uv, lod)
}

// SubgroupOp renders a subgroup operation. lane is empty for reductions.
func (r Resolver) SubgroupOp(op, value, lane string) string {
	if r.SubgroupOpFn == nil {
		panic(&ir.EmitError{Code: ir.CodeEmitUnwiredNode, Message: "backend dialect does not support subgroup operations"})
	}
	return r.SubgroupOpFn(op, value, lane)
}

// SampleLevel renders a 2D texture sample at an explicit LOD (mip level),
// bypassing the dialect's implicit-LOD Sample. This is a selena-only
// extension layered on top of the prism dialect.Dialect interface (which has
// no SampleLevel method), spelled here directly per backend — the same
// pattern IntLit/UintLit/Discard already use to add backend-specific
// behaviour prism doesn't carry.
//
// WGSL:         textureSampleLevel(tex, texSampler, uv, lod) — unlike
//
//	textureSample (Sample), this form is valid inside non-uniform
//	control flow under naga's validator.
//
// GLSL ES 1.00: texture2DLod(tex, uv, lod) — per the GLSL ES 1.00 spec this
//
//	form is only defined in the vertex stage unless the
//	GL_EXT_shader_texture_lod extension is enabled; no current
//	selena GLSL emitter enables that extension, so fragment-stage
//	use requires the caller to arrange for it.
//
// GLSL ES 3.00 (GLES): textureLod(tex, uv, lod) — valid in any stage.
// Metal:        tex.sample(texSampler, uv, level(lod)).
func (r Resolver) SampleLevel(tex, uv, lod string) string {
	tex = r.tex(tex)
	switch r.Dialect.(type) {
	case dialect.WGSL:
		return "textureSampleLevel(" + tex + ", " + tex + "Sampler, " + uv + ", " + lod + ")"
	case dialect.Metal:
		return tex + ".sample(" + tex + "Sampler, " + uv + ", level(" + lod + "))"
	case dialect.GLES:
		return "textureLod(" + tex + ", " + uv + ", " + lod + ")"
	default:
		// dialect.GLSL (GLSL ES 1.00): fragment explicit LOD uses GL_EXT_shader_texture_lod.
		if r.Fragment {
			return "texture2DLodEXT(" + tex + ", " + uv + ", " + lod + ")"
		}
		return "texture2DLod(" + tex + ", " + uv + ", " + lod + ")"
	}
}

// SampleGrad renders a 2D texture sample with explicit screen-space derivatives
// (dx, dy) across every backend.
func (r Resolver) SampleGrad(tex, uv, dx, dy string) string {
	tex = r.tex(tex)
	switch r.Dialect.(type) {
	case dialect.WGSL:
		return "textureSampleGrad(" + tex + ", " + tex + "Sampler, " + uv + ", " + dx + ", " + dy + ")"
	case dialect.Metal:
		return tex + ".sample(" + tex + "Sampler, " + uv + ", gradient2d(" + dx + ", " + dy + "))"
	case dialect.GLES:
		return "textureGrad(" + tex + ", " + uv + ", " + dx + ", " + dy + ")"
	default:
		return "texture2DGradEXT(" + tex + ", " + uv + ", " + dx + ", " + dy + ")"
	}
}

// SampleDepth renders a read of a depth texture at uv, returning a float. It
// reads the base level with no derivatives, so it is legal in the vertex stage.
//
// WGSL:         textureLoad(tex, texel, 0) where texel is uv scaled to the texture
//
//	size and clamped to the edge texel, matching CLAMP_TO_EDGE
//
// GLSL ES 1.00: texture2D(tex, uv).x (the sampler must use NEAREST filtering;
//
//	WebGL 1 needs the WEBGL_depth_texture extension to create one)
//
// GLSL ES 3.00: textureLod(tex, uv, 0.0).x
// Metal:        tex.sample(texSampler, uv, level(0.0))
func (r Resolver) SampleDepth(tex, uv string) string {
	switch r.Dialect.(type) {
	case dialect.WGSL:
		size := "vec2<f32>(textureDimensions(" + tex + "))"
		return "textureLoad(" + tex + ", vec2<i32>(clamp(floor((" + uv + ") * " + size + "), vec2<f32>(0.0), " + size + " - vec2<f32>(1.0))), 0)"
	case dialect.Metal:
		return tex + ".sample(" + tex + "Sampler, " + uv + ", level(0.0))"
	case dialect.GLES:
		return "textureLod(" + tex + ", " + uv + ", 0.0).x"
	default:
		return "texture2D(" + tex + ", " + uv + ").x"
	}
}

// SampleDepthLayer renders a read of one layer of a layered depth texture at
// uv, returning a float. Like SampleDepth it reads the base level with no
// derivatives.
//
// WGSL:         textureLoad(tex, texel, layer, 0), texel as in SampleDepth
// GLSL ES 3.00: textureLod(tex, vec3(uv, float(layer)), 0.0).x (sampler2DArray)
// Metal:        tex.sample(texSampler, uv, uint(layer), level(0.0))
// GLSL ES 1.00: texture2D(tex, uv).x; WebGL 1 has no array textures, so the
//
//	host binds layer 0 as a 2D depth texture and the layer is ignored
func (r Resolver) SampleDepthLayer(tex, uv, layer string) string {
	switch r.Dialect.(type) {
	case dialect.WGSL:
		size := "vec2<f32>(textureDimensions(" + tex + "))"
		return "textureLoad(" + tex + ", vec2<i32>(clamp(floor((" + uv + ") * " + size + "), vec2<f32>(0.0), " + size + " - vec2<f32>(1.0))), " + layer + ", 0)"
	case dialect.Metal:
		return tex + ".sample(" + tex + "Sampler, " + uv + ", uint(" + layer + "), level(0.0))"
	case dialect.GLES:
		return "textureLod(" + tex + ", vec3(" + uv + ", float(" + layer + ")), 0.0).x"
	default:
		return "texture2D(" + tex + ", " + uv + ").x"
	}
}

// SampleCube renders a cube-map texture sample by a vec3 direction vector.
func (r Resolver) SampleCube(tex, dir string) string { return r.Dialect.SampleCube(tex, dir) }

// SampleCubeLevel preserves explicit mip selection on every backend.
func (r Resolver) SampleCubeLevel(tex, dir, lod string) string {
	switch r.Dialect.(type) {
	case dialect.WGSL:
		return "textureSampleLevel(" + tex + ", " + tex + "Sampler, " + dir + ", " + lod + ")"
	case dialect.Metal:
		return tex + ".sample(" + tex + "Sampler, " + dir + ", level(" + lod + "))"
	case dialect.GLES:
		return "textureLod(" + tex + ", " + dir + ", " + lod + ")"
	default:
		name := "textureCubeLod"
		if r.Fragment {
			name += "EXT"
		}
		return name + "(" + tex + ", " + dir + ", " + lod + ")"
	}
}

// SceneSample renders a post-pass engine scene texture sample.
func (r Resolver) SceneSample(name, uv string) string {
	if r.SceneSampleFn != nil {
		return r.SceneSampleFn(name, uv)
	}
	return r.unwired("SceneSample")
}

// SceneSampleLevel renders a post-pass engine scene texture sample at an
// explicit LOD (mip level). It is the backdrop counterpart of SampleLevel: one
// tap of a pre-filtered mip in place of an N-tap blur kernel.
func (r Resolver) SceneSampleLevel(name, uv, lod string) string {
	if r.SceneSampleLevelFn != nil {
		return r.SceneSampleLevelFn(name, uv, lod)
	}
	// Degrade to the implicit-LOD form rather than emit an undefined function.
	return r.SceneSample(name, uv)
}

// SceneSize renders the vec2 pixel size of the engine scene-color target.
func (r Resolver) SceneSize() string {
	if r.SceneSizeFn != nil {
		return r.SceneSizeFn()
	}
	return r.unwired("SceneSize")
}

// StateSample renders a feedback-kind previous-state read at the constant cell
// offset (dx, dy).
func (r Resolver) StateSample(dx, dy int64) string {
	if r.StateSampleFn != nil {
		return r.StateSampleFn(dx, dy)
	}
	return r.unwired("StateSample")
}

// StateSampleUV renders a by-uv statefield read given the rendered uv expression.
func (r Resolver) StateSampleUV(uv string) string {
	if r.StateSampleUVFn != nil {
		return r.StateSampleUVFn(uv)
	}
	return r.unwired("StateSampleUV")
}

// CellUV renders the normalized [0,1]×[0,1] UV of the current feedback cell.
func (r Resolver) CellUV() string {
	if r.CellUVFn != nil {
		return r.CellUVFn()
	}
	return r.unwired("CellUV")
}

// unwired reports that an ir.Expr node reached this Resolver stage without the
// Fn field its rendering needs (fnName names that field's method, e.g.
// "CellUV" for CellUVFn). lower/ only ever produces one of these nodes inside
// a stage/kind whose emitter wires the matching Fn, so every one of these five
// call sites is unreachable for a program lower/ accepts today. Each used to
// return a plausible-looking zero value here instead — exactly the silent
// "compile succeeds, shader is wrong" failure mode this project exists to
// remove — so a lowering bug that let one leak into the wrong stage would
// have rendered a black/zero pixel with no diagnostic. Fail loudly instead;
// each backend's top-level Emit recovers this into a normal error (see
// ir.EmitError, ir.CodeEmitUnwiredNode).
func (r Resolver) unwired(fnName string) string {
	panic(&ir.EmitError{
		Code:    ir.CodeEmitUnwiredNode,
		Message: fmt.Sprintf("%s: no renderer wired for this stage (nil %sFn)", fnName, fnName),
	})
}

// Ternary renders a conditional expression, delegating to the backend dialect.
// WGSL: select(alt, then, cond); GLSL/GLES/Metal: (cond ? then : alt).
func (r Resolver) Ternary(cond, then, alt string) string {
	return r.Dialect.Ternary(cond, then, alt)
}

// Discard renders the fragment-discard statement spelling. Metal uses the
// function form discard_fragment(); every other backend (WGSL, GLSL, GLES) uses
// the discard keyword. The trailing semicolon is included.
func (r Resolver) Discard() string {
	if _, ok := r.Dialect.(dialect.Metal); ok {
		return "discard_fragment();"
	}
	return "discard;"
}

// IntLit renders a signed integer literal. WGSL uses the "i" suffix; all other
// backends use plain decimal digits.
func (r Resolver) IntLit(v int64) string {
	s := strconv.FormatInt(v, 10)
	if _, ok := r.Dialect.(dialect.WGSL); ok {
		return s + "i"
	}
	return s
}

// UintLit renders an unsigned integer literal. WGSL uses the "u" suffix.
func (r Resolver) UintLit(v uint64) string {
	s := strconv.FormatUint(v, 10)
	if _, ok := r.Dialect.(dialect.WGSL); ok {
		return s + "u"
	}
	if r.TypedUintLiterals {
		return s + "u"
	}
	return s
}

// Ref resolves a reference in the current stage scope.
func (r Resolver) Ref(name string) string {
	if r.RefFn != nil {
		if s, ok := r.RefFn(name); ok {
			return s
		}
	}
	if !r.Qualified {
		return name
	}
	switch {
	case r.Uniforms[name]:
		if r.PackedVec3[name] {
			return r.Dialect.TypeName(TypeToGPU(ir.Vec3)) + "(u." + name + ")"
		}
		return "u." + name
	case !r.Fragment && r.Attributes[name]:
		return "in." + name
	case r.Fragment && r.Varyings[name]:
		return "in." + name
	default:
		return name // stage-local
	}
}

// EmitStmtList writes all IR statements in stmts into b, using d for expression
// rendering. indent is prepended to each line. When wgsl is true the function
// uses WGSL `let`/`var` declaration syntax; otherwise it uses C-style `type name`
// syntax (GLSL, GLES, Metal).
//
// d.Fragment and d.Varyings jointly gate the one place vertex and fragment
// bodies differ in shape: when d.Fragment is false (an authored vertex() body,
// B4/B5) and a CF-less statement's Target names a declared varying, it is
// rendered as an output write (out.<name> = expr for qualified/WGSL+Metal
// backends, a bare <name> = expr for GLSL/GLES) instead of a let/var/typed
// declaration. Every existing call site renders a fragment body (d.Fragment is
// always true there), so this branch is unreachable for fragment/surface
// codegen and those call sites are unaffected byte-for-byte. Control flow (if/
// for) recurses with the same d, so a varying write nested inside a vertex-body
// if/for block is rendered identically.
func EmitStmtList(b *strings.Builder, stmts []ir.Stmt, d Resolver, indent string, wgsl bool) {
	for i := range stmts {
		emitStmt(b, &stmts[i], d, indent, wgsl)
	}
}

func emitStmt(b *strings.Builder, s *ir.Stmt, d Resolver, indent string, wgsl bool) {
	if s.CF == nil {
		if !d.Fragment && d.Varyings[s.Target] {
			// Authored vertex() varying write.
			if d.Qualified {
				fmt.Fprintf(b, "%sout.%s = ", indent, s.Target)
				ir.PrintTo(b, s.Value, d)
				b.WriteString(";\n")
			} else {
				fmt.Fprintf(b, "%s%s = ", indent, s.Target)
				ir.PrintTo(b, s.Value, d)
				b.WriteString(";\n")
			}
			return
		}
		if wgsl {
			if s.Mutable {
				fmt.Fprintf(b, "%svar %s : %s = ", indent, s.Target, d.TypeName(s.Type))
			} else {
				fmt.Fprintf(b, "%slet %s = ", indent, s.Target)
			}
		} else {
			fmt.Fprintf(b, "%s%s %s = ", indent, d.TypeName(s.Type), s.Target)
		}
		ir.PrintTo(b, s.Value, d)
		b.WriteString(";\n")
		return
	}
	switch cf := s.CF.(type) {
	case ir.VarArrayCF:
		// Array declaration — backend-specific syntax.
		elemStr := d.TypeName(cf.ElemType)
		if wgsl {
			// WGSL: var name : array<elemType, N>;  (zero-initialised)
			fmt.Fprintf(b, "%svar %s : array<%s, %d>;\n", indent, cf.Target, elemStr, cf.Size)
		} else {
			// GLSL/GLES/Metal: elemType name[N];  (C-style, uninitialised)
			fmt.Fprintf(b, "%s%s %s[%d];\n", indent, elemStr, cf.Target, cf.Size)
		}
	case ir.IndexAssignCF:
		// Array element write — identical syntax across all four backends.
		fmt.Fprintf(b, "%s%s[", indent, cf.Target)
		ir.PrintTo(b, cf.Index, d)
		b.WriteString("] = ")
		ir.PrintTo(b, cf.Value, d)
		b.WriteString(";\n")
	case ir.ContinueCF:
		fmt.Fprintf(b, "%scontinue;\n", indent)
	case ir.BreakCF:
		// Same spelling on WGSL, GLSL, GLES and Metal.
		fmt.Fprintf(b, "%sbreak;\n", indent)
	case ir.ReturnCF:
		val := ir.Print(cf.Value, d)
		if d.ReturnFn != nil {
			fmt.Fprintf(b, "%s%s\n", indent, d.ReturnFn(val))
		} else {
			fmt.Fprintf(b, "%sreturn %s;\n", indent, val)
		}
	case ir.DiscardCF:
		// Fragment discard — spelling is backend-specific (Metal uses
		// discard_fragment(); others use discard;).
		fmt.Fprintf(b, "%s%s\n", indent, d.Discard())
	case ir.AssignCF:
		fmt.Fprintf(b, "%s%s = ", indent, cf.Target)
		ir.PrintTo(b, cf.Value, d)
		b.WriteString(";\n")
	case ir.IfCF:
		fmt.Fprintf(b, "%sif (", indent)
		ir.PrintTo(b, cf.Cond, d)
		b.WriteString(") {\n")
		EmitStmtList(b, cf.Then, d, indent+"  ", wgsl)
		if len(cf.Else) > 0 {
			fmt.Fprintf(b, "%s} else {\n", indent)
			EmitStmtList(b, cf.Else, d, indent+"  ", wgsl)
		}
		fmt.Fprintf(b, "%s}\n", indent)
	case ir.ForCF:
		initVal := ir.Print(cf.InitValue, d)
		cond := ir.Print(cf.Cond, d)
		// WebGL 1 only accepts ++, --, += or -= for the loop update.
		// Both author spellings reach this point as the same assignment IR.
		postOp, postExpr := "=", cf.PostValue
		if _, webgl1 := d.Dialect.(dialect.GLSL); webgl1 {
			if bin, ok := cf.PostValue.(ir.Binary); ok && (bin.Op == "+" || bin.Op == "-") {
				if ref, ok := bin.L.(ir.Ref); ok && ref.Name == cf.PostTarget {
					postOp, postExpr = bin.Op+"=", bin.R
				}
			}
		}
		postVal := ir.Print(postExpr, d)
		typStr := d.TypeName(cf.InitType)
		var initDecl string
		if wgsl {
			initDecl = "var " + cf.InitTarget + " : " + typStr + " = " + initVal
		} else {
			initDecl = typStr + " " + cf.InitTarget + " = " + initVal
		}
		fmt.Fprintf(b, "%sfor (%s; %s; %s %s %s) {\n",
			indent, initDecl, cond, cf.PostTarget, postOp, postVal)
		EmitStmtList(b, cf.Body, d, indent+"  ", wgsl)
		fmt.Fprintf(b, "%s}\n", indent)
	default:
		// Every ir.StmtCF variant has a case above. Reaching here means a new
		// variant's rendering was never added: the switch would otherwise
		// just skip the statement, silently dropping it from the emitted
		// source while the compile still reports success — worse than a
		// missing extension directive, the class of bug this switch already
		// caused once (see ir/uses.go's file doc comment). Fail loudly
		// instead; each backend's top-level Emit recovers this into a normal
		// error (see ir.EmitError, ir.CodeEmitUnknownStmt).
		panic(&ir.EmitError{
			Code:    ir.CodeEmitUnknownStmt,
			Message: fmt.Sprintf("emitStmt: no rendering for control-flow statement of type %T", s.CF),
		})
	}
}

// Recover runs fn and converts a panicked *ir.EmitError into a normal error
// return. ir.Print and this package's shared statement emitter raise
// *ir.EmitError by panicking (see ir.EmitError's doc comment) rather than
// threading an error return through every call in an expression tree; each
// backend's single-source Emit function (wgsl.Emit, metal.Emit) wraps its
// whole body in this so that mechanism never crosses its package boundary as
// anything other than a normal Go error. A panic that is not an *ir.EmitError
// is a real bug, not a diagnosed emission failure, and is re-raised unchanged
// rather than swallowed.
func Recover(fn func() (string, error)) (out string, err error) {
	defer func() {
		if r := recover(); r == nil {
			return
		} else if ee, ok := r.(*ir.EmitError); ok {
			err = ee
		} else {
			panic(r)
		}
	}()
	return fn()
}

// RecoverSplit is Recover for the vertex+fragment backends (glsl.Emit,
// gles.Emit), which return two source strings instead of one.
func RecoverSplit(fn func() (string, string, error)) (vertex, fragment string, err error) {
	defer func() {
		if r := recover(); r == nil {
			return
		} else if ee, ok := r.(*ir.EmitError); ok {
			err = ee
		} else {
			panic(r)
		}
	}()
	return fn()
}

// IsIntegral reports whether t is int or uint. An integer value passed between
// stages must be declared flat: the rasterizer cannot interpolate it.
func IsIntegral(t ir.Type) bool { return t == ir.Int || t == ir.Uint }
