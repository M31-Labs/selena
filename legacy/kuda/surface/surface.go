// Package surface composes a Selena surface hook with a Kuda WebGPU host.
// It consumes the compiled descriptor and WGSL from the same trusted artifact.
// The output is a standalone module with linear RGB and straight alpha.
// The renderer owns depth, blending, tone mapping and the display transfer.
package surface

import (
	_ "embed"
	"fmt"
	"strings"

	"m31labs.dev/selena/bindings"
	"m31labs.dev/selena/ir"
	"m31labs.dev/selena/wgslcheck"
)

const (
	VertexEntry   = "vertexMain"
	FragmentEntry = "fragmentMain"

	// VertexStride is the size of one interleaved Kuda Scene3D vertex.
	// Locations 0, 1 and 2 hold position.xyz, normal.xyz and uv.xy.
	VertexStride = 32

	// FrameSize is the byte size of group 0, binding 0, visible to both stages.
	// Pack column-major matrices and vectors as little-endian float32 values.
	FrameSize = 208
)

// DefaultFrame sets identity transforms, a camera at (0, 0, 3) and white
// directional light from +Z. Vectors and colors are in world and linear space.
func DefaultFrame() [FrameSize / 4]float32 {
	return [FrameSize / 4]float32{
		0: 1, 5: 1, 10: 1, 15: 1, // byte 0, view-projection
		16: 1, 21: 1, 26: 1, 31: 1, // byte 64, model
		32: 0, 0, 3, 0, // byte 128, camera.xyz and time
		36: 0, 0, 1, 1, // byte 144, direction toward light and intensity
		40: 1, 1, 1, 1, // byte 160, light RGB and exposure
		44: 0.08, 0.08, 0.08, 0, // byte 176, ambient RGB and padding
		48: 1, 1, 1, 1, // byte 192, draw color and opacity
	}
}

// TextureBinding assigns group 1 slots for layout.Textures[i]. Surface
// descriptors leave these coordinates to the host. Reserve binding zero.
func TextureBinding(i int) bindings.WGSLTexBinding {
	return bindings.WGSLTexBinding{Group: 1, TextureBinding: 1 + 2*i, SamplerBinding: 2 + 2*i}
}

//go:embed host.wgsl.tmpl
var host string

// Compose assembles a fragment-only surface with the standard vertex stage.
// Use ComposeWithVertex when the descriptor declares displacement.
func Compose(layout bindings.Layout, hook string) (string, error) {
	return ComposeWithVertex(layout, hook, "")
}

// ComposeWithVertex accepts the WGSL artifact's Source and Vertex fields.
// Bind the frame, then the textures from TextureBinding, then the optional
// material block at group 2, binding 0. Use explicit layouts to preserve
// inactive slots, including an empty group 1 when only params are present.
//
// Lighting uses one directional source and constant ambient radiance.
// Transmission models thin, backlit surfaces. Dispersion changes per-channel
// Fresnel reflectance. There is no scene refraction, environment map or shadow
// map in this profile. Validate the module with the target device before use.
func ComposeWithVertex(layout bindings.Layout, hook, vertexHook string) (string, error) {
	if err := validate(layout, hook, vertexHook); err != nil {
		return "", fmt.Errorf("kuda surface %q: %w", layout.Material, err)
	}
	var b strings.Builder
	for i, name := range layout.Surface.TextureNames {
		slot := TextureBinding(i)
		fmt.Fprintf(&b, "@group(%d) @binding(%d) var %s : texture_2d<f32>;\n", slot.Group, slot.TextureBinding, name)
		fmt.Fprintf(&b, "@group(%d) @binding(%d) var %sSampler : sampler;\n", slot.Group, slot.SamplerBinding, name)
	}
	b.WriteString(hook)
	b.WriteByte('\n')
	b.WriteString(vertexHook)
	b.WriteByte('\n')

	displace := ""
	if vertexHook != "" {
		displace = "pos = selenaDisplace(pos, norm, uv, kudaFrame.cameraTime.w);"
		if strings.Contains(vertexHook, "-> SelenaDisplaceOut") {
			displace = "let displaced = selenaDisplace(pos, norm, uv, kudaFrame.cameraTime.w);\n  pos = displaced.position;\n  norm = displaced.normal;"
		}
	}
	// A hook which already reads geo.color owns tinting, as in the GoSX host.
	albedo := "s.baseColor * kudaFrame.color.rgb"
	if strings.Contains(hook, "selenaGeo.color") {
		albedo = "s.baseColor"
	}
	// V1 surfaces lack these fields. Keep the same neutral lobe defaults as
	// lower/surface.go so adding just a vertex hook cannot change lighting.
	extras := "vec3f(0.0), 0.5, 0.0, 1.3, 400.0, 0.0, 0.0, 0.0"
	if layout.Surface.ABI == bindings.SurfaceABIv2 {
		extras = "s.sheenColor, s.sheenRoughness, s.iridescence, s.iridescenceIOR, s.iridescenceThickness, s.anisotropy, s.anisotropyRotation, s.dispersion"
	}
	b.WriteString(strings.NewReplacer("{{displace}}", displace, "{{albedo}}", albedo, "{{extras}}", extras).Replace(host))
	module := b.String()
	if err := wgslcheck.Validate(module).Err(); err != nil {
		return "", fmt.Errorf("kuda surface %q: %w", layout.Material, err)
	}
	return module, nil
}

func validate(layout bindings.Layout, hook, vertexHook string) error {
	s := layout.Surface
	if layout.Kind != bindings.SurfaceKindSurface || s == nil {
		return fmt.Errorf("expected a surface descriptor")
	}
	if layout.SchemaVersion != bindings.DescriptorSchemaVersion || layout.LanguageVersion != bindings.LanguageVersion {
		return fmt.Errorf("unsupported descriptor %q or language %q", layout.SchemaVersion, layout.LanguageVersion)
	}
	switch s.ABI {
	case bindings.SurfaceABI:
		if s.Version != 0 || len(s.Outputs) != 0 || layout.EntryPoints.Vertex != "" {
			return fmt.Errorf("inconsistent v1 surface metadata")
		}
	case bindings.SurfaceABIv2:
		if s.Version != bindings.SurfaceV2Version {
			return fmt.Errorf("invalid v2 surface version %d", s.Version)
		}
	default:
		return fmt.Errorf("unsupported surface ABI %q", s.ABI)
	}
	if s.Function != "selenaSurface" || layout.EntryPoints.Fragment != s.Function || !strings.Contains(hook, "fn selenaSurface(") {
		return fmt.Errorf("expected WGSL selenaSurface hook")
	}
	if v := layout.EntryPoints.Vertex; v != "" && v != "selenaDisplace" {
		return fmt.Errorf("unknown vertex hook %q", v)
	}
	if (layout.EntryPoints.Vertex == "") != (vertexHook == "") || vertexHook != "" && !strings.Contains(vertexHook, "fn selenaDisplace(") {
		return fmt.Errorf("selenaDisplace hook and descriptor do not match")
	}
	if layout.WGSL != (bindings.WGSLBinding{Group: 2, Binding: 0}) {
		return fmt.Errorf("expected material parameters at group 2 binding 0")
	}
	size := layout.UniformBlock.Size
	if size < 0 || size%16 != 0 || (size > 0) != strings.Contains(hook, "var<uniform> selenaParams") {
		return fmt.Errorf("material uniform block and hook do not match")
	}
	if len(layout.Textures) > bindings.SurfaceMaxTextures || len(layout.Textures) != len(s.TextureNames) {
		return fmt.Errorf("invalid surface texture count")
	}
	for i, t := range layout.Textures {
		if s.TextureNames[i] != ir.SurfaceTextureName(i) || t.Dimension != "2d" || t.Engine != "" || (t.Format != "" && t.Format != "rgba8unorm") {
			return fmt.Errorf("unsupported surface texture %d (%q)", i, t.Name)
		}
	}
	return nil
}
