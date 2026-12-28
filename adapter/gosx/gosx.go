// Package gosx adapts a Selena material into a GoSX scene.IRMaterial, filling
// the custom-shader slots for WebGL/WebGPU (GLSL/GLES and WGSL) and publishing
// emitted target artifacts — including Metal — and surface-hook metadata in
// ShaderLayout. Because the backend artifacts are populated from one source,
// the GoSX WebGPU honesty gate serves the material on all backends instead of
// degrading it (see scene.customShaderUnservedBackends). It also returns the
// binding layout the host uses to wire uniforms without hand-packing.
//
// New adapts a Selena compute kernel to a GoSX ExternalComputePass. GoSX
// owns the buffers and schedules the pass. HeadlessExecutor provides CPU
// execution for the specific instance layout used by ir.CullKernel.
//
// This is the only Selena package that depends on GoSX; the core
// (ir/lower/emit/bindings/hir/parse) stays free of it.
package gosx

import (
	"encoding/json"
	"fmt"

	gengine "m31labs.dev/gosx/engine"
	gscene "m31labs.dev/gosx/scene"

	"m31labs.dev/selena/bindings"
	"m31labs.dev/selena/emit/gles"
	"m31labs.dev/selena/emit/glsl"
	"m31labs.dev/selena/emit/metal"
	"m31labs.dev/selena/emit/wgsl"
	"m31labs.dev/selena/hir"
	"m31labs.dev/selena/ir"
	"m31labs.dev/selena/lower"
	"m31labs.dev/selena/result"
)

// Material lowers m (with optional reusable functions) and returns a GoSX
// IRMaterial with all default custom-shader slots filled (WGSL, GLSL/GLES, and
// Metal in ShaderLayout.programs), plus the binding layout.
//
// For surface-kind materials, GLES replaces WebGL 1 GLSL (which has no surface
// hook) and Layout.Surface.Metal is populated with the deterministic Metal
// surface-hook binding metadata alongside ShaderLayout["surface"].
func Material(m hir.Material, funcs []hir.FuncDecl) (gscene.IRMaterial, bindings.Layout, error) {
	return MaterialWithTargets(m, funcs)
}

// MaterialWithTargets lowers m (with optional reusable functions) and emits
// only the requested shader targets into the returned GoSX IRMaterial's custom
// slots and ShaderLayout["programs"]. When targets is empty, it uses the
// default set for the material kind: WGSL, GLSL, and Metal for standard
// materials; WGSL, GLES, and Metal for surface-kind materials.
//
// Unknown, duplicate, or unsupported targets return an error.
func MaterialWithTargets(m hir.Material, funcs []hir.FuncDecl, targets ...result.Target) (gscene.IRMaterial, bindings.Layout, error) {
	mod, layout, err := lower.LowerWith(m, funcs)
	if err != nil {
		return gscene.IRMaterial{}, bindings.Layout{}, err
	}
	if len(targets) == 0 {
		targets = defaultTargetsForKind(mod.Kind)
	}
	artifacts, err := emitTargets(mod, targets)
	if err != nil {
		return gscene.IRMaterial{}, bindings.Layout{}, err
	}

	if layout.Kind == bindings.SurfaceKindSurface && layout.Surface != nil && hasTarget(targets, result.TargetMetal) && layout.Surface.Metal == nil {
		ms := bindings.ComputeMetalSurfaceBinding(len(layout.Textures))
		hook := *layout.Surface
		hook.Metal = &ms
		layout.Surface = &hook
	}

	programs := make(map[string]any, len(artifacts))
	im := gscene.IRMaterial{
		Name:           mod.Name,
		Kind:           "custom",
		CustomUniforms: DefaultUniforms(layout),
		ShaderBackend:  "selena",
	}
	hasGLSL := false
	for _, art := range artifacts {
		programs[string(art.Target)] = gengine.ShaderProgram{
			Source:   art.Source,
			Vertex:   art.Vertex,
			Fragment: art.Fragment,
		}
		switch art.Target {
		case result.TargetWGSL:
			im.CustomFragmentWGSL = art.Source
			if mod.Kind == ir.KindSurface {
				im.CustomVertexWGSL = art.Vertex
			} else {
				im.CustomVertexWGSL = art.Source // one WGSL module exposes vertexMain + fragmentMain
			}
		case result.TargetGLSL:
			im.CustomVertex = art.Vertex
			im.CustomFragment = art.Fragment
			hasGLSL = true
		case result.TargetGLES:
			if !hasGLSL {
				im.CustomVertex = art.Vertex
				im.CustomFragment = art.Fragment
			}
		}
	}

	shaderLayout, err := shaderLayoutMap(layout, mod, programs)
	if err != nil {
		return gscene.IRMaterial{}, bindings.Layout{}, err
	}
	im.ShaderLayout = shaderLayout
	return im, layout, nil
}

func defaultTargetsForKind(kind ir.Kind) []result.Target {
	if kind == ir.KindSurface {
		return []result.Target{result.TargetWGSL, result.TargetGLES, result.TargetMetal}
	}
	return []result.Target{result.TargetWGSL, result.TargetGLSL, result.TargetMetal}
}

func hasTarget(targets []result.Target, want result.Target) bool {
	for _, t := range targets {
		if t == want {
			return true
		}
	}
	return false
}

func emitTargets(mod ir.Module, targets []result.Target) ([]result.Artifact, error) {
	seen := make(map[result.Target]bool, len(targets))
	artifacts := make([]result.Artifact, 0, len(targets))
	for _, target := range targets {
		if seen[target] {
			return nil, fmt.Errorf("target %q requested more than once", target)
		}
		seen[target] = true
		art, err := emitArtifact(mod, target)
		if err != nil {
			return nil, err
		}
		artifacts = append(artifacts, art)
	}
	return artifacts, nil
}

func emitArtifact(mod ir.Module, target result.Target) (result.Artifact, error) {
	switch target {
	case result.TargetWGSL:
		src, err := wgsl.Emit(mod)
		if err != nil {
			return result.Artifact{}, fmt.Errorf("emit wgsl: %w", err)
		}
		if mod.Kind == ir.KindSurface && mod.SurfaceHasDisplace {
			vsrc, err := wgsl.EmitSurfaceVertex(mod)
			if err != nil {
				return result.Artifact{}, fmt.Errorf("emit wgsl: %w", err)
			}
			return result.Artifact{Target: target, Source: src, Vertex: vsrc}, nil
		}
		return result.Artifact{Target: target, Source: src}, nil
	case result.TargetMetal:
		src, err := metal.Emit(mod)
		if err != nil {
			return result.Artifact{}, fmt.Errorf("emit metal: %w", err)
		}
		return result.Artifact{Target: target, Source: src}, nil
	case result.TargetGLSL:
		vertex, fragment, err := glsl.Emit(mod)
		if err != nil {
			return result.Artifact{}, fmt.Errorf("emit glsl: %w", err)
		}
		return result.Artifact{Target: target, Vertex: vertex, Fragment: fragment}, nil
	case result.TargetGLES:
		vertex, fragment, err := gles.Emit(mod)
		if err != nil {
			return result.Artifact{}, fmt.Errorf("emit gles: %w", err)
		}
		return result.Artifact{Target: target, Vertex: vertex, Fragment: fragment}, nil
	default:
		return result.Artifact{}, fmt.Errorf("unsupported target %q (supported: wgsl, glsl, gles, metal)", target)
	}
}

func shaderLayoutMap(layout bindings.Layout, mod ir.Module, programs map[string]any) (map[string]any, error) {
	raw, err := json.Marshal(layout)
	if err != nil {
		return nil, fmt.Errorf("marshal layout: %w", err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("decode layout map: %w", err)
	}
	if mod.Kind == ir.KindSurface && mod.SurfaceHasDisplace {
		if surfaceMap, ok := out["surface"].(map[string]any); ok {
			surfaceMap["displace"] = true
		}
	}
	out["programs"] = programs
	if mod.Capabilities != 0 {
		var capabilities []string
		for _, capability := range []struct {
			flag ir.Capability
			name string
		}{
			{ir.CapabilityF16, "f16"},
			{ir.CapabilitySubgroups, "subgroups"},
			{ir.CapabilityRayQueries, "rayQueries"},
			{ir.CapabilityMeshStages, "meshStages"},
		} {
			if mod.Capabilities.Has(capability.flag) {
				capabilities = append(capabilities, capability.name)
			}
		}
		out["capabilities"] = capabilities
	}
	if len(mod.ResourceArrays) > 0 {
		resources := make([]map[string]any, 0, len(mod.ResourceArrays))
		for _, resource := range mod.ResourceArrays {
			resources = append(resources, map[string]any{
				"name": resource.Name, "kind": resource.Kind, "count": resource.Count,
				"binding": resource.Binding, "descriptorIndexing": resource.DescriptorIndexing,
			})
		}
		out["resourceArrays"] = resources
	}
	return out, nil
}

// DefaultUniforms returns descriptor defaults in GoSX's CustomUniforms shape.
func DefaultUniforms(layout bindings.Layout) map[string]any {
	if len(layout.UniformBlock.Defaults) == 0 {
		return nil
	}
	out := make(map[string]any, len(layout.UniformBlock.Defaults))
	for _, d := range layout.UniformBlock.Defaults {
		if len(d.Values) == 1 {
			out[d.Name] = d.Values[0]
			continue
		}
		out[d.Name] = append([]float32(nil), d.Values...)
	}
	return out
}
