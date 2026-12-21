package metal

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
// Zero-valued group/binding fields select the documented defaults. Group is
// used by WGSL; Metal uses the binding fields as [[buffer(n)]] indices.
type VisBufferTileConfig struct {
	Width, Height uint32
	MaterialID    uint32

	Group             uint32
	TileCoordsBinding uint32
	VisBufferBinding  uint32
	GBufferBinding    uint32
	HDRBinding        uint32
}

const (
	visBufferTileDefaultGroup  = 3
	surfaceParamsBufferForTile = 2
)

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

// EmitVisBufferTileMetal emits a Metal kernel which dispatches one 8x8
// threadgroup per compacted tile and writes matching surface records to the
// deferred G-buffer plus the surface emissive value to HDR.
func EmitVisBufferTileMetal(m ir.Module, cfg VisBufferTileConfig) (string, error) {
	return internal.Recover(func() (string, error) {
		nc, err := normalizeVisBufferTileConfig(cfg)
		if err != nil {
			return "", err
		}
		if m.Kind != ir.KindSurface {
			return "", fmt.Errorf("visbuffer tile: expected a surface module, got %q", m.Kind)
		}
		if err := validateSurfaceModule(m); err != nil {
			return "", err
		}

		var b strings.Builder
		b.WriteString("#include <metal_stdlib>\nusing namespace metal;\n\n")
		b.WriteString(metalSurfaceRecords(m.ActiveSurfaceFields()))
		hasParams := len(m.Uniforms) > 0 || len(m.ArrayUniforms) > 0
		if hasParams {
			if err := writeUniformStruct(&b, "SelenaSurfaceParams", m); err != nil {
				return "", fmt.Errorf("surface material %q params: %w", m.Name, err)
			}
		}
		b.WriteString("struct SelenaVisPixel { uint2 visIDDepth; };\n\n")

		r := surfaceResolver(m, true)
		fmt.Fprintf(&b, "SelenaSurface selenaSurface(SelenaSurfaceGeo selenaGeo%s) {\n", metalSurfaceResourceArgs(m, hasParams))
		internal.EmitStmtList(&b, m.Fragment.Body, r, "  ", false)
		fmt.Fprintf(&b, "  return SelenaSurface{%s};\n}\n\n", strings.Join(m.SurfaceOutputs, ", "))

		b.WriteString("kernel void selenaVisBufferTile(")
		args := []string{
			fmt.Sprintf("device const uint2* selenaTileCoords [[buffer(%d)]]", nc.tileBinding),
			fmt.Sprintf("device const SelenaVisPixel* selenaVisBuffer [[buffer(%d)]]", nc.visBinding),
			fmt.Sprintf("device SelenaSurface* selenaGBuffer [[buffer(%d)]]", nc.gbufferBinding),
			fmt.Sprintf("device float4* selenaHDR [[buffer(%d)]]", nc.hdrBinding),
		}
		if hasParams {
			args = append(args, fmt.Sprintf("constant SelenaSurfaceParams& selenaParams [[buffer(%d)]]", surfaceParamsBufferForTile))
		}
		for i, tex := range m.Textures {
			name := ir.SurfaceTextureName(i)
			args = append(args, fmt.Sprintf("%s %s [[texture(%d)]]", metalTextureType(tex), name, i))
			if !tex.Depth {
				args = append(args, fmt.Sprintf("sampler %sSampler [[sampler(%d)]]", name, i))
			}
		}
		args = append(args, "uint3 localID [[thread_position_in_threadgroup]]", "uint3 groupID [[threadgroup_position_in_grid]]")
		fmt.Fprintf(&b, "%s) {\n", strings.Join(args, ",\n    "))
		fmt.Fprintf(&b, `  const uint2 tile = selenaTileCoords[groupID.x];
  const uint2 pixel = tile * 8u + localID.xy;
  if (pixel.x >= %du || pixel.y >= %du) return;
  const uint pixelIndex = pixel.y * %du + pixel.x;
  const SelenaVisPixel vis = selenaVisBuffer[pixelIndex];
  if (vis.visIDDepth.x != %du) return;
  const float depth = as_type<float>(vis.visIDDepth.y);
  const float2 uv = float2(float(pixel.x) / float(%du), float(pixel.y) / float(%du));
  const SelenaSurfaceGeo geo = SelenaSurfaceGeo{
    float3(float(pixel.x), float(pixel.y), depth),
    float3(0.0f, 0.0f, 1.0f), uv,
    float3(1.0f, 0.0f, 0.0f), float3(0.0f, 1.0f, 0.0f),
    float3(0.0f, 0.0f, 1.0f), float4(1.0f)};
`, cfg.Width, cfg.Height, cfg.Width, cfg.MaterialID, cfg.Width, cfg.Height)
		callArgs := []string{"geo"}
		if hasParams {
			callArgs = append(callArgs, "selenaParams")
		}
		for i := range m.Textures {
			name := ir.SurfaceTextureName(i)
			callArgs = append(callArgs, name)
			if !m.Textures[i].Depth {
				callArgs = append(callArgs, name+"Sampler")
			}
		}
		fmt.Fprintf(&b, "  const SelenaSurface surface = selenaSurface(%s);\n", strings.Join(callArgs, ", "))
		b.WriteString("  selenaGBuffer[pixelIndex] = surface;\n  selenaHDR[pixelIndex] = float4(surface.emissive, surface.alpha);\n}\n")
		return b.String(), nil
	})
}

var _ = visBufferTileDefaultGroup
var _ = normalizedVisBufferTileConfig{}
var _ = ir.KindSurface
