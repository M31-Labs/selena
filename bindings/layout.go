// Package bindings computes and represents the host-facing binding layout for a
// material: the std140 uniform-block byte map, vertex attributes, textures, and
// per-backend binding coordinates. It is the artifact that lets a host wire
// uniforms with zero hand-packing — the generated form of the byte layout that
// would otherwise be hand-written (and mis-aligned) per material.
package bindings

import (
	"encoding/json"

	"m31labs.dev/selena/ir"
)

const (
	// DescriptorSchemaVersion identifies the JSON binding descriptor contract.
	DescriptorSchemaVersion = "selena.descriptor.v1"
	// LanguageVersion identifies the authored .sel language contract.
	LanguageVersion = "selena.lang.v1"
)

// SurfaceKind identifies which pipeline the compiled material targets.
type SurfaceKind string

const (
	SurfaceKindMesh     SurfaceKind = "mesh"
	SurfaceKindPoints   SurfaceKind = "points"
	SurfaceKindPost     SurfaceKind = "post"
	SurfaceKindFeedback SurfaceKind = "feedback"
	// SurfaceKindSurface is a typed-surface fragment hook shaded by the
	// host's standard lighting. Layout.Surface describes the hook.
	SurfaceKindSurface SurfaceKind = "surface"
)

// SurfaceABI versions the baseline surface hook contract (11 PBR fields): the
// SelenaSurfaceGeo and SelenaSurface records, the selenaSurface entry function,
// and the texture and uniform naming below.
const SurfaceABI = "selena.surface.v1"

// SurfaceABIv2 versions the extended surface hook contract (19 PBR fields),
// adding the Wave B physical lobes (sheenColor, sheenRoughness, iridescence,
// iridescenceIOR, iridescenceThickness, anisotropy, anisotropyRotation,
// dispersion). Selena selects v1 automatically when a material uses only the
// baseline fields and promotes to v2 when any Wave B lobe is authored.
const SurfaceABIv2 = "selena.surface.v2"

// SurfaceV2Version is the SurfaceHook.Version value stamped for SurfaceABIv2.
const SurfaceV2Version = 2

// SurfaceMaxTextures is the number of 2D textures a surface hook may sample.
// Hosts bind them in their standard material texture slots.
const SurfaceMaxTextures = 6

// SurfaceMetalParamsBuffer is the Metal [[buffer(i)]] index for a surface
// hook's parameter uniform struct (SelenaSurfaceParams), matching
// emit/metal/surface.go. Texture/sampler pair i binds at [[texture(i)]] /
// [[sampler(i)]].
const SurfaceMetalParamsBuffer = 2

// MetalSurfaceBinding describes the deterministic Metal host resource slots for
// a surface-kind hook (see emit/metal/surface.go). Because a Metal surface
// hook is a helper called by the host's fragment entry point, these slots tell
// the host where to bind the optional params struct and each texture/sampler
// pair when invoking selenaSurface (and selenaDisplace).
type MetalSurfaceBinding struct {
	// ParamsBuffer is the [[buffer(i)]] index for SelenaSurfaceParams.
	ParamsBuffer int `json:"paramsBuffer"`
	// Textures lists the [[texture(i)]] / [[sampler(i)]] pairs in
	// Layout.Textures / SurfaceHook.TextureNames order.
	Textures []MetalTexBinding `json:"textures,omitempty"`
}

// ComputeMetalSurfaceBinding returns the deterministic Metal binding layout for
// a surface hook with textureCount textures, matching emit/metal/surface.go:
// params at [[buffer(2)]] and texture/sampler pair i at [[texture(i)]] /
// [[sampler(i)]]. Callers validate textureCount against SurfaceMaxTextures.
func ComputeMetalSurfaceBinding(textureCount int) MetalSurfaceBinding {
	var textures []MetalTexBinding
	if textureCount > 0 {
		textures = make([]MetalTexBinding, textureCount)
		for i := 0; i < textureCount; i++ {
			textures[i] = MetalTexBinding{Texture: i, Sampler: i}
		}
	}
	return MetalSurfaceBinding{
		ParamsBuffer: SurfaceMetalParamsBuffer,
		Textures:     textures,
	}
}

// SurfaceHook describes a surface-kind material's fragment hook. The hook
// source declares the SelenaSurfaceGeo and SelenaSurface records, the param
// uniforms, and fn selenaSurface(geo) -> SelenaSurface; it does not declare
// its textures, which the host binds.
type SurfaceHook struct {
	ABI string `json:"abi"`
	// Version is omitted for v1 and set to 2 for selena.surface.v2.
	Version int `json:"version,omitempty"`
	// Function is the hook entry name, "selenaSurface".
	Function string `json:"function"`
	// Outputs lists the active Wave B lobe fields for selena.surface.v2 hooks.
	// Omitted for v1 hooks so v1 descriptors remain byte-identical.
	Outputs []string `json:"outputs,omitempty"`
	// TextureNames is the identifier the hook uses for each texture, in
	// Layout.Textures order: selenaSurfaceTex0, selenaSurfaceTex1, ... WGSL
	// and Metal sample texture i with the sampler named
	// TextureNames[i] + "Sampler". The host declares or renames them to its
	// own bindings.
	TextureNames []string `json:"textureNames,omitempty"`
	// GLUniformPrefix is prepended to every uniform-block field name in the
	// GLES hook, so params cannot collide with host shader globals. WGSL reads
	// the same fields from the struct at Layout.WGSL; Metal reads them from
	// SelenaSurfaceParams at SurfaceMetalParamsBuffer ([[buffer(2)]]).
	GLUniformPrefix string `json:"glUniformPrefix"`
	// Metal describes the deterministic Metal host binding slots (params
	// buffer 2, texture/sampler pairs 0..N-1) for this surface hook. Omitted
	// when nil so existing WGSL/GLES descriptors remain unchanged.
	Metal *MetalSurfaceBinding `json:"metal,omitempty"`
}

// EntryPoints names the shader entry functions in the emitted source.
// For WGSL the vertex+fragment entries are in the same source file; for GLSL/GLES
// the same names apply in the respective split files.
//
// VertexStorage is non-empty only for points WGSL modules, where a second vertex
// entry point ("vertexStorageMain") reads particle data from a storage buffer
// instead of vertex attributes. GLSL/GLES emit only the attribute variant.
type EntryPoints struct {
	FragmentSpecular string `json:"fragmentSpecular,omitempty"`
	Vertex           string `json:"vertex"`
	Fragment         string `json:"fragment"`
	VertexStorage    string `json:"vertexStorage,omitempty"`
	// Compute is non-empty only for feedback-kind modules, where the WGSL and
	// Metal artifacts are a @compute / kernel entry (no vertex/fragment). The
	// GLSL/GLES feedback artifacts still use Vertex+Fragment (fullscreen pass).
	Compute string `json:"compute,omitempty"`
}

// Layout is the complete host descriptor for one material.
// SpecularOutput describes the opt-in MRT companion. Location 0 remains the
// ordinary surface; location 1 contains linear RGB with the surface's alpha.
// No authored companion means zero RGB, never a luminance-derived substitute.
type SpecularOutput struct {
	Semantic   string `json:"semantic"`
	Location   int    `json:"location"`
	Type       string `json:"type"`
	ColorSpace string `json:"colorSpace"`
	Authored   bool   `json:"authored"`
	// Additional requirements for the GLSL ES 1.00 variant only.
	GLExtensions []string `json:"glExtensions,omitempty"`
}

type Layout struct {
	FragmentOutputs []FragmentOutput `json:"fragmentOutputs,omitempty"`
	WritesDepth     bool             `json:"writesDepth,omitempty"`
	SpecularOutput  *SpecularOutput  `json:"specularOutput,omitempty"`
	SchemaVersion   string           `json:"schemaVersion"`
	LanguageVersion string           `json:"languageVersion"`
	Material        string           `json:"material"`
	Kind            SurfaceKind      `json:"kind"`
	EntryPoints     EntryPoints      `json:"entryPoints"`
	UniformBlock    UniformBlock     `json:"uniformBlock"`
	Attributes      []Attribute      `json:"attributes"`
	Textures        []Texture        `json:"textures"`
	WGSL            WGSLBinding      `json:"wgsl"`
	Metal           MetalBinding     `json:"metal"`
	// States carries the feedback-kind statefield bindings (empty otherwise).
	// Each entry tells the host to allocate a ping-pong pair: two storage
	// buffers (WebGPU) or two float FBOs sampled through one sampler2D (WebGL).
	States []StateField `json:"states,omitempty"`
	// Grid describes the kind-injected grid uniforms a feedback dispatch needs:
	// the WGSL/Metal { gridWidth, gridLen } uniform block, and the GL texelSize
	// (=1/resolution) vec2 uniform. Nil for non-feedback materials.
	Grid *GridBinding `json:"grid,omitempty"`
	// Context lists the names of the declared engine-injected uniforms (the
	// material's `context { ... }` block), in declaration order — a convenience
	// so a host can enumerate required per-frame values without scanning every
	// UniformBlock.Field for Class == "context". Empty for materials with no
	// context block.
	Context []string `json:"context,omitempty"`
	// Requires lists what the host must arrange for this shader to run as
	// authored. It is empty for every material that needs nothing beyond the
	// standard contract. See Requirements.
	Requires Requirements `json:"requires,omitzero"`
	// EngineVersion is EngineVersion when the material declares at least one
	// engine input (a field with Source "engine" or a texture with Engine set).
	// Empty otherwise, so descriptors for other materials are unchanged.
	EngineVersion string `json:"engineVersion,omitempty"`
	// Surface describes the fragment hook of a surface-kind material. Nil for
	// every other kind.
	Surface *SurfaceHook `json:"surface,omitempty"`
	// Pipeline is the blend and depth state a screen-kind material declares in
	// its render block. Nil for every other kind, so their descriptors are
	// unchanged. Selena only declares it; the host applies it.
	Pipeline *PipelineState `json:"pipeline,omitempty"`
	// InstanceAttributes lists the per-instance vertex attributes of a mesh
	// material that declares `instance` attributes, with the byte offset of each
	// in one packed instance record. Nil for every other material, so their
	// descriptors are unchanged. See InstanceAttribute.
	InstanceAttributes []InstanceAttribute `json:"instanceAttributes,omitempty"`
	// InstanceStride is the size in bytes of one packed instance record: the
	// array stride a host sets for the instance-rate vertex buffer. Zero when
	// the material declares no instance attributes.
	InstanceStride int `json:"instanceStride,omitempty"`
}

// FragmentOutput identifies an authored color attachment. Depth is recorded
// separately by Layout.WritesDepth. Omitted on legacy single-output materials.
type FragmentOutput struct {
	Name     string `json:"name"`
	Location int    `json:"location"`
	Type     string `json:"type"`
}

// Requirements is the host-side contract a compiled material needs beyond
// uniforms, attributes and textures. Selena can emit the shader call; it cannot
// enable a WebGL extension, build a mip chain, or measure a render target. When
// a host ignores one of these the pass does not fail loudly — it silently loses
// the effect (an unblurred backdrop) or fails to compile in the browser only
// (a derivative call on WebGL). Declaring the requirement is what makes that
// divergence visible before a page is loaded.
type Requirements struct {
	// GLExtensions names the WebGL extensions the host must request with
	// gl.getExtension(...) BEFORE compiling the GLSL (WebGL 1 / GLSL ES 1.00)
	// artifact. A shader `#extension` directive alone is not enough: WebGL only
	// honours it when the matching extension object has been requested.
	//
	//   OES_standard_derivatives — dpdx / dpdy / fwidth
	//   EXT_shader_texture_lod   — sceneColorLevel (fragment-stage explicit LOD)
	//   WEBGL_depth_texture      — a textureDepth2d engine texture (opaqueDepth)
	//
	// The GLES (GLSL ES 3.00), WGSL and Metal artifacts have all of this in
	// core and need nothing.
	GLExtensions []string `json:"glExtensions,omitempty"`
	// SceneColorMips is true when the material samples the backdrop at an explicit
	// non-zero or dynamic mip level (sceneColorLevel). The host must render the
	// post source into a texture WITH a mip chain, regenerate the mips each frame
	// before the pass, and bind a sampler whose minification filter walks mips
	// (LINEAR_MIPMAP_LINEAR / GPUFilterMode "linear" with mipmapFilter
	// "linear"). Without a mip chain every backend clamps to level 0 and the
	// pass renders unblurred. Literal level-zero taps still use explicit LOD, but
	// do not require the host to create mips.
	SceneColorMips bool `json:"sceneColorMips,omitempty"`
	// GLSceneSizeUniform is non-empty when the GLSL (WebGL 1 / GLSL ES 1.00)
	// artifact declares a host-set backdrop-size uniform, because GLSL ES 1.00
	// has no textureSize. The host must set it to the scene-color target size in
	// pixels each time the target is resized. WGSL, GLES and Metal read the size
	// off the bound texture and need nothing.
	GLSceneSizeUniform string `json:"glSceneSizeUniform,omitempty"`
	// GLVertexTextureUnits is the number of vertex-stage texture units the GLSL
	// ES 1.00 (WebGL 1) artifact needs: the count of textures with
	// Texture.VertexStage. GLSL ES 1.00 allows MAX_VERTEX_TEXTURE_IMAGE_UNITS to
	// be 0, and some WebGL 1 devices report 0. A host must compare it with
	// gl.getParameter(gl.MAX_VERTEX_TEXTURE_IMAGE_UNITS) and, when the device
	// has fewer, choose another material or the WebGL 2 (GLES) artifact instead
	// of compiling the GLSL one, which would fail to link. Selena cannot check
	// the device, so it emits the shader and declares the need here. The GLES
	// (GLSL ES 3.00) artifact guarantees at least 16 vertex units, and the WGSL
	// and Metal artifacts have no such limit below their per-stage texture
	// caps (WebGPU default 16, Metal 31), so they need nothing.
	GLVertexTextureUnits int `json:"glVertexTextureUnits,omitempty"`
	// GLTexSizeUniforms lists the vec2 uniforms the GLSL ES 1.00 (WebGL 1)
	// artifact declares for textures read with load() or queried with size():
	// GLSL ES 1.00 has no texelFetch or textureSize, so load() becomes a
	// texture2D read at the texel centre divided by this size. The host must set
	// each uniform to its texture's size in texels (and again after a resize) and
	// bind a NEAREST sampler. Names are "_texSize_<texture>". WGSL, GLES and
	// Metal read the size off the bound texture and need nothing.
	GLTexSizeUniforms []string `json:"glTexSizeUniforms,omitempty"`
}

// IsZero reports whether r carries no host requirement. It also drives
// `json:"omitzero"` on Layout.Requires so that descriptors for materials with
// no extra host contract are byte-identical to the pre-Requirements form.
func (r Requirements) IsZero() bool {
	return len(r.GLExtensions) == 0 && !r.SceneColorMips && r.GLSceneSizeUniform == "" && r.GLVertexTextureUnits == 0 && len(r.GLTexSizeUniforms) == 0
}

// StateField is one feedback-kind vec4-per-cell statefield with its per-backend
// binding coordinates. WebGPU uses two storage buffers (in: read, out:
// read_write) that the host ping-pongs; WebGL/GLES sample the previous-state
// float texture through one combined sampler2D and render the next state into
// the bound float FBO (the host swaps which texture/FBO is in/out each step).
type StateField struct {
	Name  string            `json:"name"`
	WGSL  WGSLStateBinding  `json:"wgsl"`
	GL    GLStateBinding    `json:"gl"`
	Metal MetalStateBinding `json:"metal"`
}

// WGSLStateBinding gives the bind-group slots for the read (in) and read_write
// (out) resources of one statefield.
//
// InKind says what resource the host must bind at InBinding, because the two differ:
//   - "texture" (render materials, OutBinding < 0): a texture_2d<f32> read with
//     textureLoad. Render materials tap stateAt() in dependent chains, so these reads
//     must go through the texture cache -- which is what WebGL has always done via
//     GLStateBinding's sampler2D.
//   - "storage" (feedback materials): a read-only storage buffer paired with the
//     read_write out buffer the dispatch writes, ping-ponged by the host.
type WGSLStateBinding struct {
	Group      int    `json:"group"`
	InBinding  int    `json:"inBinding"`
	OutBinding int    `json:"outBinding"`
	InKind     string `json:"inKind,omitempty"`
}

// GLStateBinding gives the combined previous-state sampler2D uniform name and
// its texture unit. The next state is written to the bound float FBO (the
// fragment output), so only the read sampler needs a name.
type GLStateBinding struct {
	Uniform string `json:"uniform"`
	Unit    int    `json:"unit"`
}

// MetalStateBinding gives the [[buffer(i)]] indices for the in/out state buffers.
type MetalStateBinding struct {
	InBuffer  int `json:"inBuffer"`
	OutBuffer int `json:"outBuffer"`
}

// GridBinding locates the kind-injected grid uniforms a feedback dispatch needs.
// WGSL/Metal read a { gridWidth:u32, gridLen:u32 } uniform block (compute index
// math); WebGL/GLES read a vec2 texelSize uniform (=1/resolution, fragment UV
// stepping). GLTexelUniform names that GL uniform.
type GridBinding struct {
	WGSL           WGSLBinding  `json:"wgsl"`
	Metal          MetalBinding `json:"metal"`
	GLTexelUniform string       `json:"glTexelUniform"`
}

// UniformBlock is the packed std140 uniform block.
type UniformBlock struct {
	Size     int            `json:"size"` // total size in bytes, rounded to 16
	Fields   []Field        `json:"fields"`
	Defaults []DefaultValue `json:"defaults,omitempty"`
}

// Field is one uniform at a computed byte offset.
//
// For scalar/vector/matrix fields, Count == 0 and Stride == 0 (omitted in
// JSON). For fixed-size array fields (B3.2), Count > 1 and Stride == 16 (the
// std140 array stride: every element padded to 16 bytes), Size == Count*Stride.
type Field struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Offset int    `json:"offset"`
	Size   int    `json:"size"`
	Count  int    `json:"count,omitempty"`  // number of elements (0 or 1 = scalar)
	Stride int    `json:"stride,omitempty"` // bytes per array element (std140: 16)
	// Class distinguishes provenance: "" (author param, the default/zero
	// value) or "context" (engine-injected, declared in a `context { ... }`
	// block — the host is expected to supply this value every frame). A
	// "context" field never carries a UniformBlock.Defaults entry, so it is
	// never surfaced as a customUniforms default. "auto" (mvp/normalMatrix) is
	// reserved for future use and not currently emitted.
	Class string `json:"class,omitempty"`
	// Source is "engine" when the field is a registered engine input (see
	// EngineInputs): the renderer supplies it by name, with the type and meaning
	// the registry gives it. Empty for author params and host-custom context
	// fields.
	Source string `json:"source,omitempty"`
}

// DefaultValue is a host-packable default for one uniform field. Values are
// scalar components in shader order; mat3/mat4 use column-major order.
type DefaultValue struct {
	Name   string    `json:"name"`
	Type   string    `json:"type"`
	Values []float32 `json:"values"`
}

// Attribute is a per-vertex input with its assigned location.
type Attribute struct {
	Name     string `json:"name"`
	Location int    `json:"location"`
	Type     string `json:"type"`
}

// Texture is a sampled texture with its per-backend binding coordinates. The
// backends disagree on how textures bind, so the descriptor carries all three:
// WGSL/Metal split the texture and its sampler into separate bindings; GLSL/GLES
// use a single combined sampler2D/samplerCube uniform set from a texture unit.
// Dimension is "2d" for a regular 2D texture or "cube" for a cube-map texture;
// it tells the host which GPU texture view and bind-group-layout entry to use.
type Texture struct {
	Name      string          `json:"name"`
	Dimension string          `json:"dimension"` // "2d" or "cube"
	WGSL      WGSLTexBinding  `json:"wgsl"`
	GL        GLTexBinding    `json:"gl"`
	Metal     MetalTexBinding `json:"metal"`
	// VertexStage is true when the authored vertex() stage samples this texture
	// (sampleLevel). The binding coordinates are the same in both stages; the
	// host must make the binding visible to the vertex stage: WebGPU bind-group
	// layout visibility GPUShaderStage.VERTEX | FRAGMENT for the texture and its
	// sampler, Metal setVertexTexture/setVertexSamplerState at the same indices,
	// WebGL the same texture unit (see Requirements.GLVertexTextureUnits). Absent
	// (false) means fragment-only, as in every descriptor before this field.
	VertexStage bool `json:"vertexStage,omitempty"`
	// Engine names the engine input the renderer binds to this texture (see
	// EngineInputs), for a texture declared in `context { ... }`. Empty for an
	// author texture param, which the host binds from the material's own values.
	Engine string `json:"engine,omitempty"`
	// Format is the storage format the author declared for a 2D texture
	// (`format r16float`): rgba8unorm, rgba16float, rgba32float, r16float or
	// r32float. Absent means the author declared none, and the host default
	// (rgba8unorm) applies, as in every descriptor before this field. The host
	// creates the GPU texture in this format. WebGPU cannot filter rgba32float
	// or r32float without the float32-filterable feature, so the bind-group
	// entry for those is unfilterable-float with a non-filtering sampler.
	Format string `json:"format,omitempty"`
	// SampleMode says how the material reads the texture: "load" (only load(),
	// so the host should bind a nearest, non-filtering sampler), or "both"
	// (load() and a sampling call). Absent means "sample", the only mode before
	// this field, and also covers a texture the material only queries with
	// size().
	SampleMode string `json:"sampleMode,omitempty"`
}

// WGSLTexBinding gives the bind-group slots for the texture and its sampler.
type WGSLTexBinding struct {
	Group          int `json:"group"`
	TextureBinding int `json:"textureBinding"`
	SamplerBinding int `json:"samplerBinding"`
}

// GLTexBinding gives the sampler2D uniform name and the texture unit.
type GLTexBinding struct {
	Uniform string `json:"uniform"`
	Unit    int    `json:"unit"`
}

// MetalTexBinding gives the [[texture(i)]] / [[sampler(i)]] indices.
type MetalTexBinding struct {
	Texture int `json:"texture"`
	Sampler int `json:"sampler"`
}

// ComputeTextures assigns per-backend binding coordinates to the given 2D
// textures in order, matching the conventions the emitters use: WGSL group 0
// with the uniform block at binding 0, then texture i at 1+2i and its sampler
// at 2+2i; GL texture unit i; Metal texture/sampler index i. All textures are
// marked Dimension "2d". Use ComputeTexturesMixed when cube-map textures are
// present.
func ComputeTextures(names []string) []Texture {
	out := make([]Texture, len(names))
	for i, n := range names {
		out[i] = Texture{
			Name:      n,
			Dimension: "2d",
			WGSL:      WGSLTexBinding{Group: 0, TextureBinding: 1 + 2*i, SamplerBinding: 2 + 2*i},
			GL:        GLTexBinding{Uniform: n, Unit: i},
			Metal:     MetalTexBinding{Texture: i, Sampler: i},
		}
	}
	return out
}

// ComputeTexturesMixed assigns per-backend binding coordinates to the given
// textures in order. cubeMap maps texture names to true for cube-map textures
// (Dimension "cube") and false/absent for regular 2D textures (Dimension "2d").
// Binding arithmetic is identical to ComputeTextures; only Dimension differs.
// The GoSX host uses Dimension to select the correct texture view dimension
// (GPUTextureViewDimension "cube" vs "2d") and bind-group-layout entry type.
func ComputeTexturesMixed(names []string, cubeMap map[string]bool) []Texture {
	out := make([]Texture, len(names))
	for i, n := range names {
		dim := "2d"
		if cubeMap != nil && cubeMap[n] {
			dim = "cube"
		}
		out[i] = Texture{
			Name:      n,
			Dimension: dim,
			WGSL:      WGSLTexBinding{Group: 0, TextureBinding: 1 + 2*i, SamplerBinding: 2 + 2*i},
			GL:        GLTexBinding{Uniform: n, Unit: i},
			Metal:     MetalTexBinding{Texture: i, Sampler: i},
		}
	}
	return out
}

// WGSLBinding is where the uniform block lives in the WGSL bind-group space.
type WGSLBinding struct {
	Group   int `json:"group"`
	Binding int `json:"binding"`
}

// MetalBinding is the Metal buffer index for the uniform block.
type MetalBinding struct {
	Buffer int `json:"buffer"`
}

// NamedType is an ordered (name, type) uniform-block member input.
//
// When Count > 1 the member is a fixed-size array: ComputeUniformBlock packs
// it at std140 array stride (16 bytes per element, alignment 16). Count == 0
// is treated as a scalar (same as Count == 1).
type NamedType struct {
	Name  string
	Type  ir.Type
	Count int // 0 or 1 = scalar; >1 = fixed-size array with std140 stride 16
}

// std140 returns the (alignment, size) of t in the std140 uniform layout. The
// painful cases this centralizes: vec3 occupies 12 bytes but aligns to 16, and
// mat3 is three 16-byte-aligned columns = 48 bytes (not 36).
func std140(t ir.Type) (align, size int) {
	switch t {
	case ir.Float:
		return 4, 4
	case ir.Vec2:
		return 8, 8
	case ir.Vec3:
		return 16, 12
	case ir.Vec4:
		return 16, 16
	case ir.Mat3:
		return 16, 48
	case ir.Mat4:
		return 16, 64
	default:
		return 4, 4
	}
}

func roundUp(n, a int) int {
	if a <= 0 {
		return n
	}
	return (n + a - 1) / a * a
}

// ComputeUniformBlock packs fields under std140 rules, assigning each a byte
// offset and recording the total (16-aligned) size.
//
// Fields are packed scalars/vectors/matrices first (in declaration order),
// then fixed-size arrays (in declaration order) — NOT raw declaration order.
// This mirrors every backend emitter (WGSL/GLSL/GLES/Metal), which all render
// a material's uniform-block struct as its scalar members followed by its
// array members (see lower.toBindings/toArrayBindings, which split a
// declaration-ordered field list into exactly those two groups for the
// emitters to concatenate). If ComputeUniformBlock instead offset fields in
// raw declaration order, a material declaring a scalar after an array would
// get a descriptor whose offsets disagree with the emitted struct's actual
// member order — a host packing the uniform buffer per the descriptor would
// write scalar fields to the wrong bytes.
//
// When f.Count > 1 the field is a fixed-size array: every element is padded
// to 16 bytes (std140 array stride), and the array itself aligns to 16 bytes.
// This is correct for all element types (float, vec2, vec3, vec4).
func ComputeUniformBlock(fields []NamedType) UniformBlock {
	ordered := make([]NamedType, 0, len(fields))
	for _, f := range fields {
		if f.Count <= 1 {
			ordered = append(ordered, f)
		}
	}
	for _, f := range fields {
		if f.Count > 1 {
			ordered = append(ordered, f)
		}
	}

	offset := 0
	out := make([]Field, 0, len(ordered))
	for _, f := range ordered {
		if f.Count > 1 {
			// std140 array: align to 16, stride 16 per element.
			const arrayStride = 16
			offset = roundUp(offset, 16)
			size := f.Count * arrayStride
			out = append(out, Field{
				Name:   f.Name,
				Type:   string(f.Type),
				Offset: offset,
				Size:   size,
				Count:  f.Count,
				Stride: arrayStride,
			})
			offset += size
		} else {
			a, sz := std140(f.Type)
			offset = roundUp(offset, a)
			out = append(out, Field{Name: f.Name, Type: string(f.Type), Offset: offset, Size: sz})
			offset += sz
		}
	}
	return UniformBlock{Size: roundUp(offset, 16), Fields: out}
}

// JSON renders the descriptor as indented JSON for embedding/host consumption.
func (l Layout) JSON() (string, error) {
	b, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// MarshalJSON fills version metadata for hand-built Layout values too.
func (l Layout) MarshalJSON() ([]byte, error) {
	type layout Layout
	out := layout(l)
	if out.SchemaVersion == "" {
		out.SchemaVersion = DescriptorSchemaVersion
	}
	if out.LanguageVersion == "" {
		out.LanguageVersion = LanguageVersion
	}
	return json.Marshal(out)
}
