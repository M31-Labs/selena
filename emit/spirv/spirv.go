// Package spirv translates complete WGSL shaders to SPIR-V 1.3 and validates
// them for Vulkan 1.1. Both naga and spirv-val must be on PATH at build time.
// The returned bytes can be written to a .spv file or embedded in a host.
// The normal Selena target set and artifact schema are unchanged.
package spirv

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"m31labs.dev/selena/bindings"
	"m31labs.dev/selena/result"
)

// Options selects a variant from a compiled Selena material.
type Options struct {
	// SpecularMRT selects the color/specular variant. Enable SpecularMRT
	// when compiling the mesh material to make this variant available.
	SpecularMRT bool
}

// EmitMaterial translates an existing WGSL artifact and checks that the binary
// exports the entry points named by its layout. A surface hook needs a host
// shader for lighting, texture declarations and the actual stage entry points.
func EmitMaterial(ctx context.Context, res result.Result, opts Options) ([]byte, error) {
	if res.Layout.Kind == bindings.SurfaceKindSurface {
		return nil, fmt.Errorf("spirv: %q is a surface hook; compose it with the host WGSL shader before calling spirv.Emit", res.Layout.Material)
	}
	a, ok := res.Artifact(result.TargetWGSL)
	if !ok {
		return nil, fmt.Errorf("spirv: material %q has no WGSL artifact", res.Layout.Material)
	}
	ep := res.Layout.EntryPoints
	if opts.SpecularMRT {
		if a.SpecularMRT == nil {
			return nil, fmt.Errorf("spirv: material %q has no specular MRT variant", res.Layout.Material)
		}
		a.Source = a.SpecularMRT.Source
		ep.Fragment = ep.FragmentSpecular
	}
	if res.Layout.Kind == bindings.SurfaceKindFeedback {
		return emit(ctx, a.Source, []entry{{compute, ep.Compute}})
	}
	required := []entry{{vertex, ep.Vertex}, {fragment, ep.Fragment}}
	if ep.VertexStorage != "" {
		required = append(required, entry{vertex, ep.VertexStorage})
	}
	return emit(ctx, a.Source, required)
}

// Emit translates a complete WGSL render or compute module, including
// host-composed surface shaders. Naga applies its standard Vulkan coordinate
// conversion. WGSL groups and bindings become descriptor sets and bindings.
func Emit(ctx context.Context, source string) ([]byte, error) {
	return emit(ctx, source, nil)
}

func emit(ctx context.Context, source string, required []entry) ([]byte, error) {
	if strings.TrimSpace(source) == "" {
		return nil, fmt.Errorf("spirv: empty WGSL module")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "selena-spirv-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, "shader.wgsl"), []byte(source), 0o600); err != nil {
		return nil, err
	}
	run := func(tool string, args ...string) error {
		cmd := exec.CommandContext(ctx, tool, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("spirv: %s: %w\n%s", tool, err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	if err := run("naga", "--spirv-version", "1.3", "shader.wgsl", "shader.spv"); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(dir, "shader.spv"))
	if err != nil {
		return nil, fmt.Errorf("spirv: read naga output: %w", err)
	}
	if err := checkEntries(data, required); err != nil {
		return nil, err
	}
	if err := run("spirv-val", "--target-env", "vulkan1.1", "shader.spv"); err != nil {
		return nil, err
	}
	return data, nil
}

// SPIR-V execution models used by WGSL.
const (
	vertex   = 0
	fragment = 4
	compute  = 5
)

type entry struct {
	model uint32
	name  string
}

// spirv-val accepts individual pipeline stages. Check the Selena contract
// against OpEntryPoint instructions so that a partial module cannot silently
// replace a complete material. A string in a WGSL comment is not an entry.
func checkEntries(data []byte, required []entry) error {
	const opEntryPoint = 15
	word := binary.LittleEndian.Uint32
	if len(data) < 20 || len(data)%4 != 0 || word(data) != 0x07230203 {
		return fmt.Errorf("spirv: invalid SPIR-V header from naga")
	}
	found := make(map[entry]bool)
	var hasVertex, hasFragment, hasCompute bool
	for rest := data[20:]; len(rest) > 0; {
		h := word(rest)
		n := int(h>>16) * 4
		if n == 0 || n > len(rest) {
			return fmt.Errorf("spirv: invalid instruction length")
		}
		if uint16(h) == opEntryPoint {
			if n < 16 {
				return fmt.Errorf("spirv: truncated OpEntryPoint")
			}
			name, _, ok := bytes.Cut(rest[12:n], []byte{0})
			if !ok || len(name) == 0 {
				return fmt.Errorf("spirv: invalid entry point name")
			}
			model := word(rest[4:])
			found[entry{model, string(name)}] = true
			switch model {
			case vertex:
				hasVertex = true
			case fragment:
				hasFragment = true
			case compute:
				hasCompute = true
			}
		}
		rest = rest[n:]
	}
	if hasVertex != hasFragment || (!hasVertex && !hasCompute) {
		return fmt.Errorf("spirv: incomplete module, expected a vertex/fragment pair or a compute entry point")
	}
	for _, e := range required {
		if !found[e] {
			return fmt.Errorf("spirv: missing entry point %q from the material layout", e.name)
		}
	}
	return nil
}
