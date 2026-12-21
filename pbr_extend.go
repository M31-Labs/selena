package selena

import (
	"fmt"

	"m31labs.dev/selena/emit/gles"
	"m31labs.dev/selena/emit/metal"
	"m31labs.dev/selena/emit/wgsl"
	"m31labs.dev/selena/hir"
	"m31labs.dev/selena/lower"
	"m31labs.dev/selena/parse"
	"m31labs.dev/selena/result"
)

// PBRModifierResult is the complete lowered form of a PBR modifier. The
// embedded result.Result exposes the generated program, surface material,
// module, bindings, and emitted target artifacts.
type PBRModifierResult struct {
	result.Result
	MotionVectorsRequired bool
}

// CompilePBRModifier builds and compiles a modifier. When targets is omitted,
// it emits the three backends that currently support KindSurface hooks (WGSL,
// Metal, and GLES). GLSL ES 1.00 has no Surface hook ABI and is rejected by the
// existing GLSL emitter; passing it explicitly returns that emitter's error.
func CompilePBRModifier(spec hir.PBRModifierSpec, targets ...result.Target) (PBRModifierResult, error) {
	source, err := hir.BuildPBRModifierSource(spec)
	if err != nil {
		return PBRModifierResult{}, err
	}
	program, err := parse.Program([]byte(source))
	if err != nil {
		return PBRModifierResult{}, fmt.Errorf("parse PBR modifier: %w", err)
	}
	if len(program.Materials) != 1 {
		return PBRModifierResult{}, fmt.Errorf("PBR modifier source produced %d materials, want one", len(program.Materials))
	}
	material := program.Materials[0]
	module, layout, err := lower.LowerWith(material, program.Funcs)
	if err != nil {
		return PBRModifierResult{}, fmt.Errorf("lower PBR modifier: %w", err)
	}
	if len(targets) == 0 {
		targets = []result.Target{result.TargetWGSL, result.TargetMetal, result.TargetGLES}
	}
	artifacts := make([]result.Artifact, 0, len(targets))
	seen := map[result.Target]bool{}
	for _, target := range targets {
		if seen[target] {
			return PBRModifierResult{}, fmt.Errorf("duplicate PBR modifier target %q", target)
		}
		seen[target] = true
		var artifact result.Artifact
		artifact.Target = target
		switch target {
		case result.TargetWGSL:
			artifact.Source, err = wgsl.Emit(module)
		case result.TargetMetal:
			artifact.Source, err = metal.Emit(module)
		case result.TargetGLES:
			artifact.Vertex, artifact.Fragment, err = gles.Emit(module)
		case result.TargetGLSL:
			return PBRModifierResult{}, fmt.Errorf("compile PBR modifier: GLSL ES 1.00 has no surface hook; use WGSL, Metal, or GLES")
		default:
			return PBRModifierResult{}, fmt.Errorf("unknown PBR modifier target %q", target)
		}
		if err != nil {
			return PBRModifierResult{}, fmt.Errorf("emit %s PBR modifier: %w", target, err)
		}
		artifacts = append(artifacts, artifact)
	}
	resultData := result.Result{
		Program: program, Material: material, Module: module, Layout: layout,
		Artifacts: artifacts,
	}
	displaceExpr := spec.DisplaceExpr
	if displaceExpr == "" {
		for _, field := range append(append([]hir.PBRModifierField(nil), spec.Fields...), spec.Overrides...) {
			if field.Name == "displace" {
				displaceExpr = field.Expr
				break
			}
		}
	}
	return PBRModifierResult{
		Result:                resultData,
		MotionVectorsRequired: hir.PBRModifierMotionVectorsRequired(displaceExpr, spec.Params, spec.Context),
	}, nil
}
