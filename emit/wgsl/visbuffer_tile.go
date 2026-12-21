package wgsl

import (
	"fmt"
	"strings"

	"m31labs.dev/selena/emit/internal"
	"m31labs.dev/selena/ir"
)

// VisBufferTileConfig describes the visibility inputs and deferred outputs for
// one material's tile-classified compute pass. Each workgroup consumes one
// coordinate from TileCoords; coordinates are in 8x8-tile units. A visibility
// record is two packed u32 words: material ID followed by IEEE-754 depth bits.
// Zero-valued group/binding fields select the documented defaults.
type VisBufferTileConfig struct {
	Width, Height uint32
	MaterialID    uint32

	Group             uint32
	TileCoordsBinding uint32
	VisBufferBinding  uint32
	GBufferBinding    uint32
	HDRBinding        uint32
}

const visBufferTileDefaultGroup = 3

type normalizedVisBufferTileConfig struct {
	VisBufferTileConfig
	group, tileBinding, visBinding, gbufferBinding, hdrBinding uint32
}

func normalizeVisBufferTileConfig(cfg VisBufferTileConfig) (normalizedVisBufferTileConfig, error) {
	if cfg.Width == 0 || cfg.Height == 0 {
		return normalizedVisBufferTileConfig{}, fmt.Errorf("visbuffer tile: width and height must be non-zero")
	}
	group := cfg.Group
	if group == 0 {
		group = visBufferTileDefaultGroup
	}
	tileBinding, visBinding := cfg.TileCoordsBinding, cfg.VisBufferBinding
	gbufferBinding, hdrBinding := cfg.GBufferBinding, cfg.HDRBinding
	if tileBinding == 0 {
		tileBinding = 4
	}
	if visBinding == 0 {
		visBinding = 5
	}
	if gbufferBinding == 0 {
		gbufferBinding = 6
	}
	if hdrBinding == 0 {
		hdrBinding = 7
	}
	bindings := []uint32{tileBinding, visBinding, gbufferBinding, hdrBinding}
	for i, binding := range bindings {
		for _, other := range bindings[:i] {
			if binding == other {
				return normalizedVisBufferTileConfig{}, fmt.Errorf("visbuffer tile: storage binding %d is used more than once", binding)
			}
		}
	}
	return normalizedVisBufferTileConfig{VisBufferTileConfig: cfg, group: group, tileBinding: tileBinding, visBinding: visBinding, gbufferBinding: gbufferBinding, hdrBinding: hdrBinding}, nil
}

// EmitVisBufferTileWGSL emits a compute entry point which dispatches one
// 8x8 workgroup per compacted tile, evaluates only pixels belonging to the
// configured material, and writes the full surface record plus emissive HDR.
func EmitVisBufferTileWGSL(m ir.Module, cfg VisBufferTileConfig) (string, error) {
	return internal.Recover(func() (string, error) {
		nc, err := normalizeVisBufferTileConfig(cfg)
		if err != nil {
			return "", err
		}
		if m.Kind != ir.KindSurface {
			return "", fmt.Errorf("visbuffer tile: expected a surface module, got %q", m.Kind)
		}
		if m.SurfaceABIVersion < 0 || m.SurfaceABIVersion > 2 {
			return "", fmt.Errorf("visbuffer tile: unsupported surface ABI version %d", m.SurfaceABIVersion)
		}
		if len(m.SurfaceOutputs) != len(m.ActiveSurfaceFields()) {
			return "", fmt.Errorf("visbuffer tile: got %d surface outputs for %d ABI fields", len(m.SurfaceOutputs), len(m.ActiveSurfaceFields()))
		}
		for i, name := range m.SurfaceOutputs {
			if name == "" {
				return "", fmt.Errorf("visbuffer tile: surface output %d has an empty local name", i)
			}
		}
		hook, err := emitSurface(m)
		if err != nil {
			return "", err
		}
		hook = wgslComputeTextureSamples(hook)

		var b strings.Builder
		fmt.Fprintf(&b, `struct SelenaTileCoordBuffer { values : array<vec2<u32>>, };
@group(%d) @binding(%d) var<storage, read> selenaTileCoords : SelenaTileCoordBuffer;

struct SelenaVisPixel { visIDDepth : vec2<u32>, };
struct SelenaVisBuffer { pixels : array<SelenaVisPixel>, };
@group(%d) @binding(%d) var<storage, read> selenaVisBuffer : SelenaVisBuffer;

struct SelenaGBuffer { pixels : array<SelenaSurface>, };
@group(%d) @binding(%d) var<storage, read_write> selenaGBuffer : SelenaGBuffer;
struct SelenaHDRBuffer { pixels : array<vec4<f32>>, };
@group(%d) @binding(%d) var<storage, read_write> selenaHDR : SelenaHDRBuffer;
`, nc.group, nc.tileBinding, nc.group, nc.visBinding, nc.group, nc.gbufferBinding, nc.group, nc.hdrBinding)
		writeWGSLTileTextures(&b, m)
		b.WriteString(hook)
		fmt.Fprintf(&b, `
@compute @workgroup_size(8, 8, 1)
fn selenaVisBufferTile(@builtin(workgroup_id) workgroupID : vec3<u32>, @builtin(local_invocation_id) localID : vec3<u32>) {
  let tile = selenaTileCoords.values[workgroupID.x];
  let pixel = tile * vec2<u32>(8u, 8u) + localID.xy;
  if (pixel.x >= %du || pixel.y >= %du) { return; }
  let pixelIndex = pixel.y * %du + pixel.x;
  let vis = selenaVisBuffer.pixels[pixelIndex];
  if (vis.visIDDepth.x != %du) { return; }
  let depth = bitcast<f32>(vis.visIDDepth.y);
  let uv = vec2<f32>(f32(pixel.x) / f32(%du), f32(pixel.y) / f32(%du));
  let geo = SelenaSurfaceGeo(
    vec3<f32>(f32(pixel.x), f32(pixel.y), depth),
    vec3<f32>(0.0, 0.0, 1.0), uv,
    vec3<f32>(1.0, 0.0, 0.0), vec3<f32>(0.0, 1.0, 0.0),
    vec3<f32>(0.0, 0.0, 1.0), vec4<f32>(1.0));
  let surface = selenaSurface(geo);
  selenaGBuffer.pixels[pixelIndex] = surface;
  selenaHDR.pixels[pixelIndex] = vec4<f32>(surface.emissive, surface.alpha);
}
`, cfg.Width, cfg.Height, cfg.Width, cfg.MaterialID, cfg.Width, cfg.Height)
		return withCapabilityPrelude(m, b.String()), nil
	})
}

func writeWGSLTileTextures(b *strings.Builder, m ir.Module) {
	for i, tex := range m.Textures {
		name := ir.SurfaceTextureName(i)
		typ := "texture_2d<f32>"
		if tex.Cube {
			typ = "texture_cube<f32>"
		} else if tex.Depth {
			typ = "texture_depth_2d"
			if tex.Layered {
				typ = "texture_depth_2d_array"
			}
		}
		fmt.Fprintf(b, "@group(1) @binding(%d) var %s : %s;\n", 1+2*i, name, typ)
		if !tex.Depth {
			fmt.Fprintf(b, "@group(1) @binding(%d) var %sSampler : sampler;\n", 2+2*i, name)
		}
	}
}

// wgslComputeTextureSamples converts implicit-derivative texture samples from
// a surface hook to level-zero samples, which are legal in a compute stage.
func wgslComputeTextureSamples(src string) string {
	const call = "textureSample("
	var out strings.Builder
	for len(src) > 0 {
		i := strings.Index(src, call)
		if i < 0 {
			out.WriteString(src)
			break
		}
		out.WriteString(src[:i])
		out.WriteString("textureSampleLevel(")
		rest := src[i+len(call):]
		depth, closeAt := 1, -1
		for j, r := range rest {
			switch r {
			case '(':
				depth++
			case ')':
				depth--
				if depth == 0 {
					closeAt = j
				}
			}
			if closeAt >= 0 {
				break
			}
		}
		if closeAt < 0 {
			out.WriteString(rest)
			break
		}
		out.WriteString(rest[:closeAt])
		out.WriteString(", 0.0)")
		src = rest[closeAt+1:]
	}
	return out.String()
}
