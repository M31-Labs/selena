package ir

import (
	"strconv"
	"strings"
)

// Type is a shader value type. The set is intentionally small for the first
// slice; it grows as the language does.
type Type string

const (
	Bool  Type = "bool"
	Float Type = "float"
	Int   Type = "int"
	Uint  Type = "uint"
	Vec2  Type = "vec2"
	Vec3  Type = "vec3"
	Vec4  Type = "vec4"
	Mat3  Type = "mat3"
	Mat4  Type = "mat4"
	Half  Type = "half"
	Half2 Type = "half2"
	Half3 Type = "half3"
	Half4 Type = "half4"
)

// IsHalf reports whether t is one of the half-precision floating-point types.
func (t Type) IsHalf() bool {
	switch t {
	case Half, Half2, Half3, Half4:
		return true
	default:
		return false
	}
}

// Kind identifies which surface pipeline a Module targets.
type Kind string

const (
	// KindMesh is the default: vertex+fragment stages for triangle meshes.
	KindMesh Kind = "mesh"
	// KindPoints is a billboard quad point/particle appearance surface.
	// The emitter bakes billboard quad expansion and the engine point
	// uniforms; the author-body runs inside the fragment stage.
	KindPoints Kind = "points"
	// KindPost is a fullscreen post-process pass. The emitter generates a
	// fullscreen triangle vertex stage; the author-body is the fragment.
	KindPost Kind = "post"
	// KindFeedback is a per-cell simulation step over a vec4-per-cell statefield.
	// The author body is a pure GATHER (outState[self] from inState[neighbours]),
	// so it lowers to BOTH a WGSL @compute kernel (writing outState) and a
	// GLSL/GLES fullscreen fragment ping-pong pass (writing the stage output).
	KindFeedback Kind = "feedback"
	// KindSurface is a typed-surface fragment hook. The module has no vertex
	// stage of its own: the host's standard vertex shader feeds the hook a
	// SurfaceGeo record, and the hook returns the Surface record that the host's
	// standard lighting shades. The fragment body ends with one local per
	// SurfaceFields entry, named in Module.SurfaceOutputs.
	KindSurface Kind = "surface"
)

// SurfaceField is one field of a record in the surface hook ABI.
type SurfaceField struct {
	Name string
	Type Type
}

// SurfaceFields is the baseline Surface record a KindSurface hook returns, in
// ABI order (bindings.SurfaceABI). Colors are linear RGB; normal is a unit
// world-space vector; the scalars are 0..1.
var SurfaceFields = []SurfaceField{
	{"baseColor", Vec3},
	{"alpha", Float},
	{"normal", Vec3},
	{"roughness", Float},
	{"metallic", Float},
	{"occlusion", Float},
	{"emissive", Vec3},
	{"clearcoat", Float},
	{"clearcoatRoughness", Float},
	{"sheen", Float},
	{"transmission", Float},
}

// SurfaceV2ExtraFields are the Wave B physical PBR lobe fields appended after
// SurfaceFields in ABI order when a surface material uses selena.surface.v2.
var SurfaceV2ExtraFields = []SurfaceField{
	{"sheenColor", Vec3},
	{"sheenRoughness", Float},
	{"iridescence", Float},
	{"iridescenceIOR", Float},
	{"iridescenceThickness", Float},
	{"anisotropy", Float},
	{"anisotropyRotation", Float},
	{"dispersion", Float},
}

// SurfaceV2Fields returns the complete 19-field Surface record in ABI order.
func SurfaceV2Fields() []SurfaceField {
	out := make([]SurfaceField, 0, len(SurfaceFields)+len(SurfaceV2ExtraFields))
	out = append(out, SurfaceFields...)
	out = append(out, SurfaceV2ExtraFields...)
	return out
}

// ActiveSurfaceFields returns the Surface record fields emitted for m: the 11
// baseline fields for v1 (SurfaceABIVersion < 2) or all 19 fields for v2.
func (m Module) ActiveSurfaceFields() []SurfaceField {
	if m.SurfaceABIVersion >= 2 {
		return SurfaceV2Fields()
	}
	return SurfaceFields
}

// SurfaceTextureName is the identifier a KindSurface hook uses for its i-th
// texture. WGSL samples it with the sampler SurfaceTextureName(i) + "Sampler".
func SurfaceTextureName(i int) string { return "selenaSurfaceTex" + strconv.Itoa(i) }

// SurfaceGeoFields is the geometry record the host passes to a KindSurface
// hook, in ABI order. Positions and vectors are world space; viewDir points
// from the surface toward the camera; color is the instance/vertex color.
var SurfaceGeoFields = []SurfaceField{
	{"worldPos", Vec3},
	{"worldNormal", Vec3},
	{"uv", Vec2},
	{"tangent", Vec3},
	{"bitangent", Vec3},
	{"viewDir", Vec3},
	{"color", Vec4},
}

// SurfaceDisplaceFields are the host vertex inputs passed to selenaDisplace.
var SurfaceDisplaceFields = []SurfaceField{
	{Name: "position", Type: Vec3},
	{Name: "normal", Type: Vec3},
	{Name: "uv", Type: Vec2},
	{Name: "time", Type: Float},
}

// Capability is a typed feature bit supported by a shader module. Capabilities are
// opt-in: emitters must not add target-specific declarations when no bit is set.
type Capability uint32

const (
	CapabilityF16 Capability = 1 << iota
	CapabilitySubgroups
	CapabilityRayQueries
	CapabilityMeshStages
)

// Has reports whether c includes capability want.
func (c Capability) Has(want Capability) bool { return c&want == want }

// ResourceKind identifies the element type represented by a resource array.
type ResourceKind string

const (
	ResourceTexture2D     ResourceKind = "texture2d"
	ResourceTextureCube   ResourceKind = "texture_cube"
	ResourceStorageBuffer ResourceKind = "storage_buffer"
)

// ResourceArray describes a fixed-size shader resource binding array. Binding
// and Count are host-visible descriptor metadata; DescriptorIndexing marks
// arrays whose element is selected dynamically by shader code.
type ResourceArray struct {
	Name               string
	Kind               ResourceKind
	Count              int
	Binding            int
	DescriptorIndexing bool
}

// Module is a complete material shader: a declared interface (uniforms,
// per-vertex attributes, vertex->fragment varyings, sampled textures) plus the
// two stages.
type Module struct {
	FragmentOutputs []FragmentOutput // empty preserves legacy single-color emission
	Name            string
	Kind            Kind            // KindMesh / KindPoints / KindPost; zero == KindMesh
	Uniforms        []Binding       // shared constants (mvp, color, light, ...)
	ArrayUniforms   []ArrayBinding  // fixed-size uniform arrays (B3.2)
	ResourceArrays  []ResourceArray // fixed-size resource/descriptor arrays
	Capabilities    Capability      // opt-in target capabilities used by this module
	Attributes      []Binding       // per-vertex inputs (position, normal, uv, ...)
	Varyings        []Binding       // interpolated vertex -> fragment values
	Textures        []Texture       // sampled textures (fragment stage)
	Vertex          Stage
	Fragment        Stage
	Specular        *Stage // optional linear RGB companion, packed as vec4 internally
	SpecularMRT     bool   // select the additive color0/specular1 emission variant
	// StateField is the name of the vec4-per-cell statefield. For KindFeedback the
	// feedback body is carried in Fragment and state(dx, dy) reads lower to
	// StateSample. For mesh/general modules a statefield enables stateAt(uv) reads
	// (StateSampleUV) in the vertex and fragment stages; empty otherwise. B4.
	StateField string
	// VertexAuthored is true when the material authored its own vertex() stage
	// (B4). The mesh emitters then emit the author-controlled vertex entry (clip
	// position from the body, author varyings, optional vertexIndex builtin)
	// instead of the default mvp*position transform. False for every legacy mesh
	// material, keeping their emitted source byte-identical.
	VertexAuthored bool
	// UsesVertexIndex is true when the authored vertex stage references the
	// vertexIndex builtin (procedural geometry). Each backend then wires its
	// vertex-index source: WGSL @builtin(vertex_index), GLES gl_VertexID, Metal
	// [[vertex_id]], GLSL (WebGL1) a host-supplied a_vertexIndex attribute. B4.
	UsesVertexIndex bool
	// InstanceAttributes are the per-instance inputs an authored vertex() reads
	// by name, in declaration order. Their locations follow Attributes. Empty
	// for every material that declares no `instance`.
	InstanceAttributes []Binding
	// InstanceBase is the location of the first instance attribute when the
	// compile options set one; zero means directly after Attributes.
	InstanceBase int
	// UsesInstanceIndex is true when the authored vertex stage references the
	// instanceIndex builtin: WGSL @builtin(instance_index), GLES gl_InstanceID,
	// Metal [[instance_id]]. GLSL ES 1.00 has none and rejects it.
	UsesInstanceIndex bool
	// SurfaceOutputs names, for a KindSurface module, the fragment local that
	// holds each ActiveSurfaceFields() entry, in the same order. Empty otherwise.
	SurfaceOutputs []string
	// SurfaceABIVersion is 0/1 for selena.surface.v1 and 2 for selena.surface.v2.
	SurfaceABIVersion int
	// SurfaceHasDisplace is true when a KindSurface module authored a
	// vertex(geo) -> vec3/Displace displacement; the host then runs
	// selenaDisplace before its standard lighting.
	SurfaceHasDisplace    bool
	SurfaceDisplaceNormal bool
	SurfaceDisplacePos    Expr
	SurfaceDisplaceNorm   Expr
}

// FragmentOutput declares a typed fragment result field. Depth selects the
// fragment-depth builtin instead of a color attachment at Location.
type FragmentOutput struct {
	Name     string
	Type     Type
	Location int
	Depth    bool
}

// Texture is a sampled texture used by the fragment stage. Backends bind it
// differently (WGSL/Metal split texture + sampler; GLSL/GLES use a combined
// sampler2D/samplerCube) — the emitters and the binding descriptor encode that.
// When Cube is true the texture is a cube map: WGSL emits texture_cube<f32>,
// GLSL/GLES emit samplerCube, Metal emits texturecube<float>, and
// sampleCube(tex, dir) lowers to ir.SampleCube rather than ir.Sample.
type Texture struct {
	Name string
	Cube bool // true = cube-map texture; false (default) = 2D texture
	// Depth marks a 2D depth texture: WGSL texture_depth_2d, Metal depth2d<float>,
	// GLSL a sampler2D over a depth format. It is read with SampleDepth.
	Depth bool
	// Layered marks a Depth texture as a 2D array: WGSL texture_depth_2d_array,
	// Metal depth2d_array<float>, GLSL ES 3.00 sampler2DArray. GLSL ES 1.00 has
	// no array textures and binds layer 0 as a sampler2D. Read with SampleDepth
	// and a Layer.
	Layered bool
	// Format is the declared storage format of a 2D texture
	// (`param t : texture2d format r16float`); empty means the default,
	// rgba8unorm. It does not change the emitted shader source (every float
	// format reads as texture_2d<f32> / sampler2D / texture2d<float>); it feeds
	// the binding descriptor and the rule that rejects sampling 32-bit floats.
	Format string
}

// Binding is a named, typed interface slot.
type Binding struct {
	Name string
	Type Type
}

// ArrayBinding is a named, fixed-size uniform array: a field inside the
// shader's uniform block that holds Count elements of ElemType. In WGSL it
// emits as `name : array<elemType, Count>,`; in GLSL/GLES as
// `uniform elemType name[Count];`; in Metal as `elemType name[Count];`.
// std140 rule: every array element is padded to 16 bytes (stride == 16). B3.2.
type ArrayBinding struct {
	Name     string
	ElemType Type
	Count    int
}

// Stage is one shader stage: a sequence of statements followed by the stage's
// output expression. The vertex Output is clip-space position (vec4); the
// fragment Output is the fragment color (vec4).
type Stage struct {
	Body   []Stmt
	Output Expr
}

// Stmt is one IR statement. For simple let/var assignments (CF == nil) it
// carries Target/Type/Value/Mutable. When CF is non-nil this is a control-flow
// node (AssignCF, IfCF, or ForCF) and the other fields are ignored.
//
// Using a struct union avoids changing the Stage.Body slice type and preserves
// backwards compatibility for hand-built IR samples that only use simple assigns.
type Stmt struct {
	// For let/var declarations (CF == nil):
	Target  string
	Type    Type
	Value   Expr
	Mutable bool // true → var (mutable); false → let (immutable)

	// For control-flow statements (CF != nil):
	CF StmtCF
}

// StmtCF is the control-flow payload of an ir.Stmt. Every implementation must
// also provide exprs and nestedStmts (see ir/uses.go), which every "does this
// stage use X?" walker in this package dispatches through instead of a type
// switch. A new control-flow variant that omits these methods does not
// satisfy StmtCF, so any composite literal assigning it to a Stmt.CF field
// fails to compile — the walker cannot silently forget a variant the way
// ir/uses.go's stmtMatches once forgot ReturnCF (see
// spore.2026-07-27.selena-ir-cf-walker-convention).
type StmtCF interface {
	isStmtCF()
	// exprs returns the expressions this control-flow node evaluates directly
	// (not including expressions nested inside child statement blocks).
	exprs() []Expr
	// nestedStmts returns the child statement blocks this control-flow node
	// contains (e.g. an if's Then/Else, a for's Body). Leaf nodes return nil.
	nestedStmts() [][]Stmt
}

// AssignCF reassigns an existing mutable variable: Target = Value.
type AssignCF struct {
	Target string
	Value  Expr
}

// IfCF is an if/else statement.
type IfCF struct {
	Cond Expr
	Then []Stmt
	Else []Stmt // nil if no else branch
}

// ForCF is a bounded for loop:
//
//	for (var InitTarget : InitType = InitValue; Cond; PostTarget = PostValue) { Body }
type ForCF struct {
	InitTarget string
	InitType   Type
	InitValue  Expr
	Cond       Expr
	PostTarget string
	PostValue  Expr
	Body       []Stmt
}

// VarArrayCF declares a mutable local fixed-size array.
//
//	WGSL:        var Target : array<ElemTypeName, Size>;
//	GLSL/GLES:   ElemTypeName Target[Size];
//	Metal:       ElemTypeName Target[Size];
//
// No initializer: WGSL zero-initialises; GLSL/Metal leave it uninitialised
// (authors must write all elements before reading). B2b.
type VarArrayCF struct {
	Target   string
	ElemType Type
	Size     int
}

// IndexAssignCF writes to an array element: Target[Index] = Value.
type IndexAssignCF struct {
	Target string
	Index  Expr
	Value  Expr
}

// DiscardCF discards the current fragment. It carries no payload; each backend
// renders it through Dialect.Discard (WGSL/GLSL/GLES `discard;`, Metal
// `discard_fragment();`).
type DiscardCF struct{}

// BreakCF exits the innermost enclosing loop. It carries no payload and emits as
// `break;` on every backend (WGSL, GLSL, GLES, Metal all spell it the same).
type BreakCF struct{}

// ContinueCF advances the innermost loop to its update.
type ContinueCF struct{}

// ReturnCF exits the current fragment/compute entry immediately with Value as
// the packed (vec4) result. Backends render it through Resolver.ReturnFn (see
// emit/internal): WGSL/Metal mesh, points, and post entries default to
// `return Value;` since their entry functions already return a vec4/float4.
// WGSL/Metal feedback compute kernels return void, so their ReturnFn writes
// `outState[cellIndex] = Value; return;` instead. GLSL/GLES fragment mains
// also return void, so their ReturnFn writes the output global assignment
// (`gl_FragColor = Value;` / `fragColor = Value;`) followed by `return;`.
type ReturnCF struct{ Value Expr }

// Index reads an array element: Arr[Idx].
// Emits identically across all four backends as Arr[Idx].
type Index struct {
	Arr Expr
	Idx Expr
}

func (AssignCF) isStmtCF()      {}
func (IfCF) isStmtCF()          {}
func (ForCF) isStmtCF()         {}
func (VarArrayCF) isStmtCF()    {}
func (IndexAssignCF) isStmtCF() {}
func (DiscardCF) isStmtCF()     {}
func (ContinueCF) isStmtCF()    {}
func (BreakCF) isStmtCF()       {}
func (ReturnCF) isStmtCF()      {}
func (Index) isExpr()           {}

// Expr is the typed expression graph. It is total by construction (no loops,
// no recursion) so every backend can emit it deterministically. Every
// implementation must also provide children (see ir/uses.go): the direct
// child expressions a usage walker must recurse into. A new Expr variant that
// omits children does not satisfy Expr, so any composite literal assigning it
// to an Expr-typed field fails to compile instead of silently defeating a
// usage walker that recurses over children by hand.
type Expr interface {
	isExpr()
	// children returns e's direct child expressions (nil for leaves).
	children() []Expr
}

// Ref references a uniform, attribute, varying, or stage-local by name.
type Ref struct{ Name string }

// Lit is a scalar float literal.
type Lit struct{ Value float64 }

// IntLit is a signed integer (i32) literal.
type IntLit struct{ Value int64 }

// UintLit is an unsigned integer (u32) literal.
type UintLit struct{ Value uint64 }

// Construct builds a vector/matrix value, e.g. vec4(rgb, 1.0).
type Construct struct {
	Type Type
	Args []Expr
}

// Call is a builtin function call. Dialects render the backend spelling through
// Dialect.Call so future builtins do not need to change the generic IR printer.
//
// ArgTypes carries the IR type of each argument when the lowerer can determine
// them at compile time. When non-nil and non-empty, Print dispatches to
// Dialect.CallTyped instead of Dialect.Call, allowing the WGSL emitter to
// auto-splat scalar arguments to the base vector type for functions like max,
// min, clamp, etc. that require all arguments to have the same type in WGSL.
// GLSL/GLES/Metal ignore ArgTypes and receive the same scalar literal.
type Call struct {
	Func     string
	Args     []Expr
	ArgTypes []Type // optional; nil/empty means use CallTyped fallback to Call
}

// Binary is an infix operator shared across backends: + - * / (including
// matrix*vector and vector*scalar).
type Binary struct {
	Op   string
	L, R Expr
}

// Unary is a prefix operator: -x. Spelled identically in every backend.
type Unary struct {
	Op string
	E  Expr
}

// Swizzle selects components, e.g. position.xyz or color.rgb.
type Swizzle struct {
	E     Expr
	Field string
}

// Sample samples Texture at UV. Each backend renders it differently (see
// Dialect.Sample); the named texture must be declared in Module.Textures.
type Sample struct {
	Texture string
	UV      Expr
}

// SampleArray samples one element of a declared resource array. LOD is optional;
// nil selects implicit-derivative sampling and a non-nil expression requests an
// explicit mip level. Backends provide the resource-array access syntax.
type SampleArray struct {
	Array string
	Index Expr
	UV    Expr
	LOD   Expr
}

// SubgroupOp is a subgroup collective or lane operation. Op is one of add, min,
// max, broadcast, or shuffle. Lane is used by broadcast and shuffle and may be
// nil for reductions.
type SubgroupOp struct {
	Op    string
	Value Expr
	Lane  Expr
}

// SampleLevel samples Texture at UV using an explicit LOD (mip level),
// bypassing the implicit derivative-based LOD selection Sample uses. Each
// backend renders it differently (see Dialect.SampleLevel); the named texture
// must be declared in Module.Textures. The explicit-LOD form is legal inside
// non-uniform (data-dependent) control flow on every backend — WGSL's
// textureSample (what Sample lowers to) requires uniform control flow under
// naga's validator, but textureSampleLevel does not — so authors move a
// sample() that must live inside an if/for into sampleLevel() instead. Only
// safe when the sampler's effective LOD is already known to be constant
// (e.g. a non-mipmapped texture/sampler), since forcing LOD changes the
// result wherever the implicit form would have picked a different level.
type SampleLevel struct {
	Texture string
	UV      Expr
	LOD     Expr
}

// SampleDepth reads the depth value of a Depth texture at UV and returns a
// float. No derivatives or filtering are involved (it reads the base level), so
// it is legal in the vertex stage and inside non-uniform control flow.
// WGSL:         textureLoad(tex, texel, 0) (texel = clamped uv times the size)
// GLSL ES 1.00: texture2D(tex, uv).x
// GLSL ES 3.00: textureLod(tex, uv, 0.0).x
// Metal:        tex.sample(texSampler, uv, level(0.0))
//
// Layer, when set, selects an array layer of a Layered depth texture (an int
// expression). It is nil for a plain 2D depth texture.
type SampleDepth struct {
	Texture string
	UV      Expr
	Layer   Expr
}

// DepthDialect is the optional Dialect extension that renders SampleDepth.
type DepthDialect interface {
	SampleDepth(tex, uv string) string
}

// DepthArrayDialect is the optional Dialect extension that renders a
// SampleDepth with a Layer.
type DepthArrayDialect interface {
	SampleDepthLayer(tex, uv, layer string) string
}

// SampleCube samples a cube-map Texture by a vec3 direction vector. Each
// backend renders it differently (see Dialect.SampleCube); the named texture
// must be declared in Module.Textures with Cube == true.
// WGSL:         textureSample(tex, texSampler, dir)
// GLSL ES 1.00: textureCube(tex, dir)
// GLSL ES 3.00: texture(tex, dir)
// Metal:        tex.sample(texSampler, dir)
type SampleCube struct {
	Texture string
	Dir     Expr
}

// SampleCubeLevel samples a cubemap at an explicit mip level.
type SampleCubeLevel struct {
	Texture  string
	Dir, LOD Expr
}

// CubeLevelDialect is optional so existing custom dialects remain compatible.
// A backend without explicit cube LOD support fails emission rather than
// silently ignoring roughness.
type CubeLevelDialect interface {
	SampleCubeLevel(tex, dir, lod string) string
}

// SampleGrad samples Texture at UV with explicit screen-space gradients DX and DY,
// preserving anisotropic filtering without requiring uniform control flow in WGSL.
type SampleGrad struct {
	Texture    string
	UV, DX, DY Expr
}

// GradDialect is optional so custom dialects remain compatible.
type GradDialect interface {
	SampleGrad(tex, uv, dx, dy string) string
}

// SceneSample samples one of the engine-provided post-pass textures at UV.
// Name is "sceneColor" or "sceneDepth". These are NOT in Module.Textures —
// they are at fixed engine binding slots the post emitter knows. The return
// type of sceneColor is vec4; sceneDepth is float (depth buffer read).
type SceneSample struct {
	Name string // "sceneColor" or "sceneDepth"
	UV   Expr
}

// SceneSampleLevel samples an engine-provided post-pass texture at UV using an
// explicit LOD (mip level). Name is "sceneColor" (the only mipped engine
// target). It is the backdrop counterpart of SampleLevel: one tap of a
// pre-filtered mip replaces an N-tap blur kernel.
//
// A non-zero or dynamic LOD requires the host to supply a scene-color target
// that HAS mips and a sampler with a mipmap min filter. Without them every
// backend clamps to level 0 and the pass renders unblurred, so bindings.Layout
// records the requirement in Layout.Requires (see
// bindings.Requirements.SceneColorMips) for the host to honour or refuse. A
// literal level-zero tap is still useful because WGSL permits
// textureSampleLevel in non-uniform control flow.
type SceneSampleLevel struct {
	Name string // "sceneColor"
	UV   Expr
	LOD  Expr
}

// SceneSize is the pixel size (vec2) of the engine scene-color target. It lets a
// post author write a kernel radius in pixels instead of hand-correcting UV by
// an app-supplied aspect uniform.
//
// WGSL, GLSL ES 3.00 and Metal read the dimension off the bound texture.
// GLSL ES 1.00 has no textureSize, so that emitter declares a `uniform vec2
// _sceneSize` the host must set; bindings.Layout records it in
// Layout.Requires.GLSceneSizeUniform.
type SceneSize struct{}

// Conditional is a ternary expression: Cond ? Then : Alt. Cond is bool;
// Then and Alt have the same type; result is that type.
// Backends render this differently: WGSL emits select(Alt, Then, Cond)
// while GLSL, GLES, and Metal emit (Cond ? Then : Alt).
type Conditional struct {
	Cond Expr
	Then Expr
	Alt  Expr
}

// StateSample reads the previous statefield value at the current cell offset by
// the compile-time-constant integers (DX, DY); result type is vec4. DX/DY are
// resolved to constants at lowering so each backend can address the state grid
// directly: WGSL/Metal index the inState buffer (cellIndex + DX + DY*gridWidth,
// clamped); GLSL/GLES sample stateTex at (vUV + vec2(DX, DY)*texelSize).
type StateSample struct {
	DX int64
	DY int64
}

// StateSampleUV reads the statefield at an arbitrary uv (vec2 in [0,1]); result
// type is vec4. Unlike StateSample (the feedback kind's compile-time-constant
// neighbour gather) this addresses the grid by a runtime uv, so it is usable in
// both the vertex stage (vertex texture fetch / displacement) and the fragment
// stage of mesh/general materials. Each backend renders it through
// Dialect.StateSampleUV: WGSL/Metal index the inState storage buffer (uv ->
// linear cell index via the state-grid dimensions); GLSL/GLES sample stateTex at
// uv (textureLod in the vertex stage). B4.
type StateSampleUV struct {
	UV Expr
}

// CellUV is the normalized [0,1]×[0,1] UV of the current feedback cell.
// Each backend renders it differently: GLSL/GLES emit the fragment varying
// `vUV` (already in scope from the fullscreen-quad vertex pass); WGSL/Metal
// derive it from the compute cellIndex and the injected grid dimensions.
// Result type is vec2.
type CellUV struct{}

func (Ref) isExpr()             {}
func (Lit) isExpr()             {}
func (IntLit) isExpr()          {}
func (UintLit) isExpr()         {}
func (Construct) isExpr()       {}
func (Call) isExpr()            {}
func (Binary) isExpr()          {}
func (Unary) isExpr()           {}
func (Swizzle) isExpr()         {}
func (Sample) isExpr()          {}
func (SampleArray) isExpr()     {}
func (SubgroupOp) isExpr()      {}
func (SampleLevel) isExpr()     {}
func (SampleDepth) isExpr()     {}
func (SampleCube) isExpr()      {}
func (SampleCubeLevel) isExpr() {}
func (SampleGrad) isExpr()      {}
func (SceneSample) isExpr()     {}

func (SceneSampleLevel) isExpr() {}
func (SceneSize) isExpr()        {}

func (Conditional) isExpr()   {}
func (StateSample) isExpr()   {}
func (StateSampleUV) isExpr() {}
func (CellUV) isExpr()        {}

// New composite expressions keep their child traversal adjacent to their type
// declarations; the established expression children remain in uses.go.
func (x SampleArray) children() []Expr {
	children := []Expr{x.Index, x.UV}
	if x.LOD != nil {
		children = append(children, x.LOD)
	}
	return children
}

func (x SubgroupOp) children() []Expr {
	children := []Expr{x.Value}
	if x.Lane != nil {
		children = append(children, x.Lane)
	}
	return children
}

// IndexReader is an optional Dialect extension. A backend whose array storage
// element differs from the element type (a Metal float array widened to float4
// to keep the 16 byte uniform stride) renders the read of element idx of the
// array named name, given the already-rendered array and index. It returns
// ok=false to use the plain arr[idx] form.
type IndexReader interface {
	IndexRead(name, arr, idx string) (string, bool)
}

// Dialect spells the backend-specific parts of expression printing: how a type
// name renders (vec4 vs vec4<f32>) and how a reference renders in the current
// stage scope (a uniform as u.x in WGSL vs a bare global in GLSL). Operators,
// builtins, literals, and the overall expression structure are shared — see
// Print. The two backends differing only in Dialect (and stage scaffolding) is
// the property this slice is meant to validate.
type Dialect interface {
	TypeName(Type) string
	Ref(name string) string
	Call(name string, args []string) string
	// CallTyped renders a builtin call when per-argument type information is
	// available. WGSL requires all arguments to component-wise builtins (max,
	// min, clamp, etc.) to have the same type; CallTyped wraps scalar float
	// args in vecN<f32>(scalar) when the call has a vector+scalar mix.
	// GLSL/GLES/Metal broadcast scalar args natively so they fall back to Call.
	CallTyped(name string, args []string, argTypes []Type) string
	// Sample renders a 2D texture sample given the texture name and the
	// already-rendered UV expression (WGSL: textureSample(t, tSampler, uv);
	// GLSL ES1: texture2D(t, uv); GLSL ES3: texture(t, uv); Metal: t.sample(tSampler, uv)).
	Sample(tex, uv string) string
	// SampleLevel renders a 2D texture sample at an explicit LOD given the
	// texture name and the already-rendered UV and LOD expressions (WGSL:
	// textureSampleLevel(t, tSampler, uv, lod); GLSL ES1: texture2DLod(t, uv,
	// lod); GLSL ES3: textureLod(t, uv, lod); Metal: t.sample(tSampler, uv,
	// level(lod))). Unlike Sample, this form is legal inside non-uniform
	// control flow under WGSL/naga.
	SampleLevel(tex, uv, lod string) string
	// SampleCube renders a cube-map texture sample given the texture name and the
	// already-rendered direction expression (vec3).
	// WGSL: textureSample(t, tSampler, dir); GLSL ES1: textureCube(t, dir);
	// GLSL ES3/GLES: texture(t, dir); Metal: t.sample(tSampler, dir).
	SampleCube(tex, dir string) string
	// SceneSample renders an engine-provided post-pass scene texture sample.
	// name is "sceneColor" or "sceneDepth"; each backend uses its own fixed
	// binding names for these engine-provided textures.
	SceneSample(name, uv string) string
	// StateSample renders a feedback-kind previous-state read at the constant
	// cell offset (dx, dy). WGSL/Metal index the inState buffer; GLSL/GLES
	// sample stateTex at vUV + vec2(dx, dy)*texelSize.
	StateSample(dx, dy int64) string
	// StateSampleUV renders a by-uv statefield read given the already-rendered uv
	// expression. WGSL/Metal index the inState storage buffer (uv -> cell index);
	// GLSL/GLES sample stateTex at uv. B4.
	StateSampleUV(uv string) string
	// Ternary renders a conditional expression. WGSL emits select(alt, then, cond);
	// GLSL, GLES, and Metal emit (cond ? then : alt).
	Ternary(cond, then, alt string) string
	// IntLit renders a signed integer literal. WGSL uses "0i" suffix;
	// GLSL, GLES, and Metal use plain decimal digits.
	IntLit(v int64) string
	// UintLit renders an unsigned integer literal. WGSL uses "0u" suffix;
	// GLSL, GLES, and Metal use plain decimal digits.
	UintLit(v uint64) string
	// CellUV renders the normalized [0,1]×[0,1] UV of the current feedback cell.
	// GLSL/GLES: the fragment varying vUV; WGSL/Metal: derived from cellIndex and
	// the injected grid dimensions.
	CellUV() string
	// Discard renders the fragment-discard statement spelling, including its
	// trailing semicolon: WGSL/GLSL/GLES `discard;`, Metal `discard_fragment();`.
	Discard() string
}

// SampleArrayDialect is the optional dialect extension for dynamic resource
// array sampling. lod is empty for implicit-derivative sampling.
type SampleArrayDialect interface {
	SampleArray(array, index, uv, lod string) string
}

// SubgroupOpDialect is the optional dialect extension for subgroup operations.
// lane is empty for reductions and rendered for broadcast/shuffle.
type SubgroupOpDialect interface {
	SubgroupOp(op, value, lane string) string
}

// PostDialect is the optional part of Dialect that post-pass emitters
// implement. It is kept separate from Dialect so that adding backdrop-LOD
// sampling and the backdrop-size query does not invalidate an existing
// Dialect implementation: Print type-asserts for it and falls back when absent.
type PostDialect interface {
	// SceneSampleLevel renders an engine post-pass texture sample at an
	// explicit LOD. name is "sceneColor".
	// WGSL:         textureSampleLevel(tex, samp, uv, lod)
	// GLSL ES 3.00: textureLod(tex, uv, lod)
	// GLSL ES 1.00: texture2DLodEXT(tex, uv, lod) (GL_EXT_shader_texture_lod)
	// Metal:        tex.sample(samp, uv, level(lod))
	SceneSampleLevel(name, uv, lod string) string
	// SceneSize renders the vec2 pixel size of the scene-color target.
	SceneSize() string
}

// Print renders e using d for the backend-specific spellings.
func Print(e Expr, d Dialect) string {
	var b strings.Builder
	PrintTo(&b, e, d)
	return b.String()
}

// PrintTo writes e using d for backend-specific spellings.
func PrintTo(b *strings.Builder, e Expr, d Dialect) {
	switch x := e.(type) {
	case Ref:
		b.WriteString(d.Ref(x.Name))
	case Lit:
		b.WriteString(formatFloat(x.Value))
	case IntLit:
		b.WriteString(d.IntLit(x.Value))
	case UintLit:
		b.WriteString(d.UintLit(x.Value))
	case Construct:
		b.WriteString(d.TypeName(x.Type))
		b.WriteByte('(')
		writeArgs(b, x.Args, d)
		b.WriteByte(')')
	case Call:
		parts := printArgs(x.Args, d)
		if len(x.ArgTypes) > 0 {
			b.WriteString(d.CallTyped(x.Func, parts, x.ArgTypes))
		} else {
			b.WriteString(d.Call(x.Func, parts))
		}
	case Binary:
		b.WriteByte('(')
		PrintTo(b, x.L, d)
		b.WriteByte(' ')
		b.WriteString(x.Op)
		b.WriteByte(' ')
		PrintTo(b, x.R, d)
		b.WriteByte(')')
	case Unary:
		b.WriteByte('(')
		b.WriteString(x.Op)
		PrintTo(b, x.E, d)
		b.WriteByte(')')
	case Swizzle:
		if _, ok := x.E.(CellUV); ok {
			b.WriteByte('(')
			PrintTo(b, x.E, d)
			b.WriteString(").")
		} else {
			PrintTo(b, x.E, d)
			b.WriteByte('.')
		}
		b.WriteString(x.Field)
	case Sample:
		b.WriteString(d.Sample(x.Texture, Print(x.UV, d)))
	case SampleArray:
		sd, ok := d.(SampleArrayDialect)
		if !ok {
			emitPanic(CodeEmitUnwiredNode, "dialect does not support resource array sampling")
		}
		lod := ""
		if x.LOD != nil {
			lod = Print(x.LOD, d)
		}
		b.WriteString(sd.SampleArray(x.Array, Print(x.Index, d), Print(x.UV, d), lod))
	case SubgroupOp:
		switch x.Op {
		case "add", "min", "max":
		case "broadcast", "shuffle":
			if x.Lane == nil {
				emitPanic(CodeEmitUnwiredNode, "subgroup %s requires a lane expression", x.Op)
			}
		default:
			emitPanic(CodeEmitUnwiredNode, "unsupported subgroup operation %q", x.Op)
		}
		sd, ok := d.(SubgroupOpDialect)
		if !ok {
			emitPanic(CodeEmitUnwiredNode, "dialect does not support subgroup operations")
		}
		lane := ""
		if x.Lane != nil {
			lane = Print(x.Lane, d)
		}
		b.WriteString(sd.SubgroupOp(x.Op, Print(x.Value, d), lane))
	case SampleLevel:
		b.WriteString(d.SampleLevel(x.Texture, Print(x.UV, d), Print(x.LOD, d)))
	case Load:
		b.WriteString(printLoad(x, d))
	case TextureSize:
		b.WriteString(printTextureSize(x, d))
	case SampleDepth:
		if x.Layer != nil {
			if dd, ok := d.(DepthArrayDialect); ok {
				b.WriteString(dd.SampleDepthLayer(x.Texture, Print(x.UV, d), Print(x.Layer, d)))
				return
			}
			emitPanic(CodeEmitUnwiredNode, "dialect does not support layered depth texture reads")
			return
		}
		if dd, ok := d.(DepthDialect); ok {
			b.WriteString(dd.SampleDepth(x.Texture, Print(x.UV, d)))
			return
		}
		emitPanic(CodeEmitUnwiredNode, "dialect does not support depth texture reads")
	case SampleGrad:
		if gd, ok := d.(GradDialect); ok {
			b.WriteString(gd.SampleGrad(x.Texture, Print(x.UV, d), Print(x.DX, d), Print(x.DY, d)))
		} else {
			b.WriteString(d.Sample(x.Texture, Print(x.UV, d)))
		}
	case SampleCubeLevel:
		if cd, ok := d.(CubeLevelDialect); ok {
			b.WriteString(cd.SampleCubeLevel(x.Texture, Print(x.Dir, d), Print(x.LOD, d)))
		} else {
			emitPanic(CodeEmitUnwiredNode, "dialect does not support explicit cubemap LOD")
		}
	case SampleCube:
		b.WriteString(d.SampleCube(x.Texture, Print(x.Dir, d)))
	case SceneSample:
		b.WriteString(d.SceneSample(x.Name, Print(x.UV, d)))
	case SceneSampleLevel:
		if pd, ok := d.(PostDialect); ok {
			b.WriteString(pd.SceneSampleLevel(x.Name, Print(x.UV, d), Print(x.LOD, d)))
		} else {
			b.WriteString(d.SceneSample(x.Name, Print(x.UV, d)))
		}
	case SceneSize:
		if pd, ok := d.(PostDialect); ok {
			b.WriteString(pd.SceneSize())
		} else {
			b.WriteString("vec2(0.0, 0.0)")
		}
	case Conditional:
		b.WriteString(d.Ternary(Print(x.Cond, d), Print(x.Then, d), Print(x.Alt, d)))
	case StateSample:
		b.WriteString(d.StateSample(x.DX, x.DY))
	case StateSampleUV:
		b.WriteString(d.StateSampleUV(Print(x.UV, d)))
	case CellUV:
		b.WriteString(d.CellUV())
	case Index:
		arr, idx := Print(x.Arr, d), Print(x.Idx, d)
		if r, ok := x.Arr.(Ref); ok {
			if rd, ok := d.(IndexReader); ok {
				if s, ok := rd.IndexRead(r.Name, arr, idx); ok {
					b.WriteString(s)
					return
				}
			}
		}
		b.WriteString(arr)
		b.WriteByte('[')
		b.WriteString(idx)
		b.WriteByte(']')
	default:
		emitPanic(CodeEmitUnknownExpr, "ir.Print: no rendering for expression of type %T", e)
	}
}

func writeArgs(b *strings.Builder, args []Expr, d Dialect) {
	for i, a := range args {
		if i > 0 {
			b.WriteString(", ")
		}
		PrintTo(b, a, d)
	}
}

func printArgs(args []Expr, d Dialect) []string {
	parts := make([]string, len(args))
	for i, a := range args {
		parts[i] = Print(a, d)
	}
	return parts
}

func joinArgs(parts []string) string {
	var b strings.Builder
	for i, p := range parts {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(p)
	}
	return b.String()
}

// formatFloat renders a float literal with a decimal point, as both WGSL and
// GLSL require for float constants (1 -> "1.0").
func formatFloat(v float64) string {
	s := strconv.FormatFloat(v, 'f', -1, 64)
	for i := 0; i < len(s); i++ {
		if s[i] == '.' {
			return s
		}
	}
	return s + ".0"
}
